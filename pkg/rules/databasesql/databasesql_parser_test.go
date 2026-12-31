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

import "testing"

func TestParseDSNMySQLAuthorityCases(t *testing.T) {
	cases := []struct {
		dsn     string
		want    string
		wantErr bool
	}{
		{"test:test@tcp(127.0.0.1:3306)/test", "127.0.0.1:3306", false},
		{"test:test@tcp(127.0.0.1:4000)/test", "127.0.0.1:4000", false},
		{"test:test@tcp(localhost)/test", "localhost", false}, // no port — Open authority case
		{"test:test@unix(/tmp/mysql.sock)/test", "/tmp/mysql.sock", false},
		{"test:test@tcp([::1]:3306)/test", "[::1]:3306", false},
		{"test:test@/test", "", true},       // no parenthesized address
		{"test:test@tcp()/test", "", false}, // empty inside parens
	}
	for _, tc := range cases {
		got, err := parseDSN("mysql", tc.dsn)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("parseDSN(%q) err=nil, want error", tc.dsn)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseDSN(%q) unexpected err: %v", tc.dsn, err)
		}
		if got != tc.want {
			t.Fatalf("parseDSN(%q)=%q, want %q", tc.dsn, got, tc.want)
		}
	}
}
