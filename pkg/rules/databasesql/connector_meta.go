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
	"database/sql/driver"
	"reflect"
)

type connectorMeta struct {
	driverName string
	endpoint   string
}

func extractConnectorMeta(c driver.Connector) connectorMeta {
	var meta connectorMeta
	if c == nil {
		return meta
	}
	// Typed nil: non-nil interface holding a nil pointer.
	rv := reflect.ValueOf(c)
	if rv.Kind() == reflect.Ptr && rv.IsNil() {
		return meta
	}

	meta.driverName = connectorDriverName(c)
	if meta.driverName == "mysql" {
		meta.endpoint = mysqlConnectorEndpoint(c)
	}
	return meta
}

func connectorDriverName(c driver.Connector) string {
	t := reflect.TypeOf(c)
	if t == nil {
		return ""
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return driverNameFromPkgPath(t.PkgPath())
}

func driverNameFromPkgPath(path string) string {
	switch path {
	case "github.com/go-sql-driver/mysql":
		return "mysql"
	case "github.com/lib/pq",
		"github.com/jackc/pgx/v4/stdlib",
		"github.com/jackc/pgx/v5/stdlib":
		return "postgresql"
	default:
		return ""
	}
}

// mysqlConnectorEndpoint reads go-sql-driver/mysql connector's unexported
// cfg.Addr via reflection. Must not use Interface() on fields reached through
// unexported cfg (CanInterface is false).
func mysqlConnectorEndpoint(c driver.Connector) string {
	v := reflect.ValueOf(c)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return ""
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return ""
	}

	cfg := v.FieldByName("cfg")
	if cfg.Kind() != reflect.Ptr || cfg.IsNil() {
		return ""
	}
	cfg = cfg.Elem()
	if cfg.Kind() != reflect.Struct {
		return ""
	}

	addr := cfg.FieldByName("Addr")
	if addr.Kind() != reflect.String {
		return ""
	}
	return addr.String()
}
