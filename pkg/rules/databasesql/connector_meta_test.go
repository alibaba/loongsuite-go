// Copyright (c) 2024 Alibaba Group Holding Ltd.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package databasesql

import (
	"context"
	"database/sql/driver"
	"reflect"
	"testing"
)

func TestDriverNameFromPkgPath(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"github.com/go-sql-driver/mysql", "mysql"},
		{"github.com/lib/pq", "postgresql"},
		{"github.com/jackc/pgx/v4/stdlib", "postgresql"},
		{"github.com/jackc/pgx/v5/stdlib", "postgresql"},
		{"github.com/example/unknown", ""},
		{"github.com/go-sql-driver/mysql/v2", ""}, // prefix must not fuzzy-match
		{"github.com/go-sql-driver/mysql/", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := driverNameFromPkgPath(tc.path); got != tc.want {
			t.Fatalf("driverNameFromPkgPath(%q)=%q, want %q", tc.path, got, tc.want)
		}
	}
}

type unknownConnector struct{}

func (unknownConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (unknownConnector) Driver() driver.Driver                        { return nil }

type panicDriverConnector struct{}

func (panicDriverConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (panicDriverConnector) Driver() driver.Driver {
	panic("Driver() must not be called by connector meta extraction")
}

func TestConnectorDriverNameUnknown(t *testing.T) {
	if got := connectorDriverName(unknownConnector{}); got != "" {
		t.Fatalf("unknown connector driverName=%q, want empty", got)
	}
	if got := connectorDriverName(nil); got != "" {
		t.Fatalf("nil connector driverName=%q, want empty", got)
	}
	var typedNil *unknownConnector
	var c driver.Connector = typedNil
	if got := connectorDriverName(c); got != "" {
		t.Fatalf("typed-nil connector driverName=%q, want empty", got)
	}
}

func TestConnectorDriverNameDoesNotCallDriver(t *testing.T) {
	// Must not panic: identification uses PkgPath only.
	_ = connectorDriverName(panicDriverConnector{})
	_ = extractConnectorMeta(panicDriverConnector{})
}

// Local struct mirrors go-sql-driver/mysql connector layout for Addr reflection.
type mockMySQLConfig struct {
	Addr string
}

type mockMySQLConnector struct {
	cfg               *mockMySQLConfig
	encodedAttributes string
}

func (m *mockMySQLConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (m *mockMySQLConnector) Driver() driver.Driver                        { return nil }

// unexportedCfgConnector mirrors mysql's unexported cfg field (same package so
// FieldByName works; CanInterface must still be false for unexported fields).
type unexportedCfgConnector struct {
	cfg *mockMySQLConfig
}

func (u *unexportedCfgConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (u *unexportedCfgConnector) Driver() driver.Driver                        { return nil }

type badAddrConfig struct {
	Addr int
}

type badAddrConnector struct {
	cfg *badAddrConfig
}

func (b *badAddrConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (b *badAddrConnector) Driver() driver.Driver                        { return nil }

type noAddrConfig struct {
	Host string
}

type noAddrConnector struct {
	cfg *noAddrConfig
}

func (n *noAddrConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (n *noAddrConnector) Driver() driver.Driver                        { return nil }

type valueCfgConnector struct {
	cfg mockMySQLConfig
}

func (v *valueCfgConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (v *valueCfgConnector) Driver() driver.Driver                        { return nil }

type noCfgConnector struct {
	other string
}

func (n *noCfgConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (n *noCfgConnector) Driver() driver.Driver                        { return nil }

// valueReceiverConnector is stored as a non-pointer in a driver.Connector interface.
type valueReceiverConnector struct {
	cfg *mockMySQLConfig
}

func (v valueReceiverConnector) Connect(context.Context) (driver.Conn, error) { return nil, nil }
func (v valueReceiverConnector) Driver() driver.Driver                        { return nil }

func TestMySQLConnectorEndpoint(t *testing.T) {
	cases := []struct {
		name string
		c    driver.Connector
		want string
	}{
		{
			name: "tidb_port",
			c:    &mockMySQLConnector{cfg: &mockMySQLConfig{Addr: "127.0.0.1:4000"}},
			want: "127.0.0.1:4000",
		},
		{
			name: "ipv6_literal",
			c:    &mockMySQLConnector{cfg: &mockMySQLConfig{Addr: "[::1]:3306"}},
			want: "[::1]:3306",
		},
		{
			name: "unix_socket_path",
			c:    &mockMySQLConnector{cfg: &mockMySQLConfig{Addr: "/tmp/mysql.sock"}},
			want: "/tmp/mysql.sock",
		},
		{
			name: "nil_connector",
			c:    nil,
			want: "",
		},
		{
			name: "nil_cfg",
			c:    &mockMySQLConnector{},
			want: "",
		},
		{
			name: "empty_addr",
			c:    &mockMySQLConnector{cfg: &mockMySQLConfig{}},
			want: "",
		},
		{
			name: "non_pointer_connector",
			c:    valueReceiverConnector{cfg: &mockMySQLConfig{Addr: "127.0.0.1:3306"}},
			want: "",
		},
		{
			name: "value_cfg_not_pointer",
			c:    &valueCfgConnector{cfg: mockMySQLConfig{Addr: "127.0.0.1:3306"}},
			want: "",
		},
		{
			name: "missing_cfg_field",
			c:    &noCfgConnector{other: "x"},
			want: "",
		},
		{
			name: "addr_wrong_type",
			c:    &badAddrConnector{cfg: &badAddrConfig{Addr: 4000}},
			want: "",
		},
		{
			name: "addr_field_missing",
			c:    &noAddrConnector{cfg: &noAddrConfig{Host: "127.0.0.1"}},
			want: "",
		},
		{
			name: "unexported_cfg_string_not_interface",
			c:    &unexportedCfgConnector{cfg: &mockMySQLConfig{Addr: "10.0.0.1:4000"}},
			want: "10.0.0.1:4000",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mysqlConnectorEndpoint(tc.c); got != tc.want {
				t.Fatalf("endpoint=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnexportedCfgCanInterfaceFalse(t *testing.T) {
	c := &unexportedCfgConnector{cfg: &mockMySQLConfig{Addr: "127.0.0.1:4000"}}
	v := reflect.ValueOf(c).Elem().FieldByName("cfg")
	if !v.IsValid() {
		t.Fatal("cfg field missing")
	}
	if v.CanInterface() {
		t.Fatal("unexported cfg unexpectedly allows Interface(); test would not catch Interface() misuse")
	}
	// Endpoint extraction must still succeed via String() on Addr.
	if got := mysqlConnectorEndpoint(c); got != "127.0.0.1:4000" {
		t.Fatalf("endpoint=%q, want 127.0.0.1:4000", got)
	}
}

func TestExtractConnectorMetaUnknown(t *testing.T) {
	// Local mock is not in go-sql-driver/mysql package path, so driverName stays empty
	// even though layout matches; real mysql.NewConnector is covered by integration tests.
	c := &mockMySQLConnector{cfg: &mockMySQLConfig{Addr: "127.0.0.1:4000"}}
	meta := extractConnectorMeta(c)
	if meta.driverName != "" || meta.endpoint != "" {
		t.Fatalf("unexpected meta for unknown pkg path: %+v", meta)
	}

	meta = extractConnectorMeta(nil)
	if meta.driverName != "" || meta.endpoint != "" {
		t.Fatalf("unexpected meta for nil: %+v", meta)
	}

	var typedNil *mockMySQLConnector
	meta = extractConnectorMeta(typedNil)
	if meta.driverName != "" || meta.endpoint != "" {
		t.Fatalf("unexpected meta for typed-nil: %+v", meta)
	}
}

func TestExtractConnectorMetaDoesNotReflectNonMySQL(t *testing.T) {
	// Even if a non-mysql connector happens to have cfg.Addr, endpoint must stay empty
	// because extractConnectorMeta only reflects when driverName == "mysql".
	c := &mockMySQLConnector{cfg: &mockMySQLConfig{Addr: "127.0.0.1:4000"}}
	if mysqlConnectorEndpoint(c) != "127.0.0.1:4000" {
		t.Fatal("precondition: layout should be readable by mysqlConnectorEndpoint")
	}
	meta := extractConnectorMeta(c)
	if meta.endpoint != "" {
		t.Fatalf("non-mysql pkg path must not set endpoint, got %q", meta.endpoint)
	}
}
