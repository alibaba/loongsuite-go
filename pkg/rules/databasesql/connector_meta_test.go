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

func TestMySQLConnectorEndpoint(t *testing.T) {
	c := &mockMySQLConnector{cfg: &mockMySQLConfig{Addr: "127.0.0.1:4000"}}
	if got := mysqlConnectorEndpoint(c); got != "127.0.0.1:4000" {
		t.Fatalf("endpoint=%q, want 127.0.0.1:4000", got)
	}

	if got := mysqlConnectorEndpoint(&mockMySQLConnector{}); got != "" {
		t.Fatalf("nil cfg endpoint=%q, want empty", got)
	}
	if got := mysqlConnectorEndpoint(nil); got != "" {
		t.Fatalf("nil connector endpoint=%q, want empty", got)
	}

	bad := &mockMySQLConnector{cfg: &mockMySQLConfig{}}
	// Addr zero value is fine; missing/wrong type covered by empty string field.
	if got := mysqlConnectorEndpoint(bad); got != "" {
		t.Fatalf("empty Addr endpoint=%q, want empty", got)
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
}
