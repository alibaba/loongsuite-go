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

package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"reflect"
	"strings"

	"github.com/alibaba/loongsuite-go/pkg/testaccess"
	"github.com/alibaba/loongsuite-go/test/verifier"
	"github.com/go-sql-driver/mysql"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func dbInjected(db *sql.DB, field string) string {
	v := reflect.ValueOf(db).Elem().FieldByName(field)
	if !v.IsValid() || v.Kind() != reflect.String {
		return ""
	}
	return v.String()
}

func dbMetricCountByOp() map[string]uint64 {
	counts := map[string]uint64{}
	mi, err := testaccess.GetTestMetrics()
	if err != nil {
		return counts
	}
	mrs, ok := mi.(metricdata.ResourceMetrics)
	if !ok {
		return counts
	}
	for _, sm := range mrs.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "db.client.request.duration" {
				continue
			}
			hist, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				continue
			}
			for _, dp := range hist.DataPoints {
				attrs := dp.Attributes.ToSlice()
				op := verifier.GetAttribute(attrs, "db.operation.name").AsString()
				counts[op] += dp.Count
			}
		}
	}
	return counts
}

func totalDBMetricCount(counts map[string]uint64) uint64 {
	var n uint64
	for _, c := range counts {
		n += c
	}
	return n
}

func verifyDBOperations(openDB func() (*sql.DB, error), expectedAddr, expectedDSN string) {
	before := dbMetricCountByOp()
	beforeTotal := totalDBMetricCount(before)

	db, err := openDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	verifier.Assert(dbInjected(db, "DriverName") == "mysql",
		"DriverName=%q, want mysql", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "Endpoint") == expectedAddr,
		"Endpoint=%q, want %q", dbInjected(db, "Endpoint"), expectedAddr)
	verifier.Assert(dbInjected(db, "DSN") == expectedDSN,
		"DSN=%q, want %q", dbInjected(db, "DSN"), expectedDSN)

	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS opendb_users (id char(255))`); err != nil {
		log.Fatal(err)
	}
	row := db.QueryRowContext(ctx, `SELECT 1`)
	var n int
	if err := row.Scan(&n); err != nil {
		log.Fatal(err)
	}

	verifier.WaitAndAssertTraces(func(stubs []tracetest.SpanStubs) {
		verifier.Assert(len(stubs) == 3, "expected 3 traces, got %d", len(stubs))
		for i, tr := range stubs {
			verifier.Assert(len(tr) == 1, "trace %d: expected 1 span, got %d", i, len(tr))
		}
		verifier.VerifyDbAttributes(stubs[0][0], "ping", "mysql", expectedAddr, "ping", "ping", "", nil)
		verifier.VerifyDbAttributes(stubs[1][0], "CREATE", "mysql", expectedAddr,
			"CREATE TABLE IF NOT EXISTS opendb_users (id char(255))", "CREATE", "", nil)
		verifier.VerifyDbAttributes(stubs[2][0], "SELECT", "mysql", expectedAddr, "SELECT 1", "SELECT", "", nil)

		for _, tr := range stubs {
			addr := verifier.GetAttribute(tr[0].Attributes, "server.address").AsString()
			verifier.Assert(addr == expectedAddr,
				"server.address=%q, want exact %q", addr, expectedAddr)
		}
	}, 3)

	after := dbMetricCountByOp()
	afterTotal := totalDBMetricCount(after)
	verifier.Assert(afterTotal-beforeTotal == 3,
		"expected metrics count delta 3, got %d (before=%d after=%d)",
		afterTotal-beforeTotal, beforeTotal, afterTotal)

	for _, op := range []string{"ping", "CREATE", "SELECT"} {
		delta := after[op] - before[op]
		verifier.Assert(delta == 1, "operation %s count delta=%d, want 1", op, delta)
	}

	// Spot-check metric attributes on the latest datapoints for these ops.
	mi, err := testaccess.GetTestMetrics()
	if err != nil {
		log.Fatal(err)
	}
	mrs := mi.(metricdata.ResourceMetrics)
	found := map[string]bool{}
	for _, sm := range mrs.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "db.client.request.duration" {
				continue
			}
			hist := m.Data.(metricdata.Histogram[float64])
			for _, dp := range hist.DataPoints {
				attrs := dp.Attributes.ToSlice()
				op := verifier.GetAttribute(attrs, "db.operation.name").AsString()
				if op != "ping" && op != "CREATE" && op != "SELECT" {
					continue
				}
				if verifier.GetAttribute(attrs, "db.system.name").AsString() != "mysql" {
					continue
				}
				if verifier.GetAttribute(attrs, "server.address").AsString() != expectedAddr {
					continue
				}
				found[op] = true
			}
		}
	}
	for _, op := range []string{"ping", "CREATE", "SELECT"} {
		verifier.Assert(found[op], "missing metric attrs for operation %s", op)
	}
}

func mysqlPort() string {
	return os.Getenv("MYSQL_PORT")
}

func dbOpenPath() {
	addr := "127.0.0.1:" + mysqlPort()
	dsn := "test:test@tcp(" + addr + ")/test"
	verifyDBOperations(func() (*sql.DB, error) {
		return sql.Open("mysql", dsn)
	}, addr, dsn)
}

func dbOpenDBPath() {
	addr := "127.0.0.1:" + mysqlPort()
	verifyDBOperations(func() (*sql.DB, error) {
		cfg := mysql.NewConfig()
		cfg.User = "test"
		cfg.Passwd = "test"
		cfg.Net = "tcp"
		cfg.Addr = addr
		cfg.DBName = "test"
		connector, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, err
		}
		return sql.OpenDB(connector), nil
	}, addr, "")
}

// dbOpenDBPortPreserve checks TiDB-like :4000 is kept on injected fields without dialing.
func dbOpenDBPortPreserve() {
	cfg := mysql.NewConfig()
	cfg.User = "test"
	cfg.Passwd = "test"
	cfg.Net = "tcp"
	cfg.Addr = "127.0.0.1:4000"
	cfg.DBName = "test"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		log.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	verifier.Assert(dbInjected(db, "DriverName") == "mysql",
		"DriverName=%q, want mysql", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "Endpoint") == "127.0.0.1:4000",
		"Endpoint=%q, want 127.0.0.1:4000", dbInjected(db, "Endpoint"))
	verifier.Assert(dbInjected(db, "DSN") == "",
		"DSN=%q, want empty", dbInjected(db, "DSN"))
}

// dbOpenAuthorityOverride ensures afterOpen wins over OpenDB-normalized Addr.
func dbOpenAuthorityOverride() {
	// MySQL normalizes missing port to :3306 on Connector; parseDSN keeps "localhost".
	dsn := "test:test@tcp(localhost)/test"
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	verifier.Assert(dbInjected(db, "Endpoint") == "localhost",
		"Endpoint=%q, want localhost (Open authority over OpenDB localhost:3306)",
		dbInjected(db, "Endpoint"))
	verifier.Assert(dbInjected(db, "DriverName") == "mysql",
		"DriverName=%q, want mysql", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "DSN") == dsn, "DSN mismatch")

	// No host in DSN → parseDSN endpoint empty; must overwrite Connector default addr.
	dsnEmpty := "test:test@/test"
	db2, err := sql.Open("mysql", dsnEmpty)
	if err != nil {
		log.Fatal(err)
	}
	defer db2.Close()
	verifier.Assert(dbInjected(db2, "Endpoint") == "",
		"Endpoint=%q, want empty to prove afterOpen overwrites OpenDB default",
		dbInjected(db2, "Endpoint"))
}

func dbOpenDBDisabled() {
	beforeSpans := testaccess.GetTestSpans().(*tracetest.SpanStubs)
	beforeLen := len(*beforeSpans)
	beforeMetrics := totalDBMetricCount(dbMetricCountByOp())

	cfg := mysql.NewConfig()
	cfg.User = "test"
	cfg.Passwd = "test"
	cfg.Net = "tcp"
	cfg.Addr = "127.0.0.1:" + mysqlPort()
	cfg.DBName = "test"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		log.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	verifier.Assert(dbInjected(db, "DriverName") == "",
		"DriverName should be empty when disabled, got %q", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "Endpoint") == "",
		"Endpoint should be empty when disabled, got %q", dbInjected(db, "Endpoint"))
	verifier.Assert(dbInjected(db, "DSN") == "",
		"DSN should be empty when disabled, got %q", dbInjected(db, "DSN"))

	// sql.Open path must also stay metadata-empty when disabled.
	dsn := "test:test@tcp(127.0.0.1:" + mysqlPort() + ")/test"
	dbOpen, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer dbOpen.Close()
	verifier.Assert(dbInjected(dbOpen, "DriverName") == "",
		"Open DriverName should be empty when disabled, got %q", dbInjected(dbOpen, "DriverName"))
	verifier.Assert(dbInjected(dbOpen, "Endpoint") == "",
		"Open Endpoint should be empty when disabled, got %q", dbInjected(dbOpen, "Endpoint"))
	verifier.Assert(dbInjected(dbOpen, "DSN") == "",
		"Open DSN should be empty when disabled, got %q", dbInjected(dbOpen, "DSN"))

	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS opendb_disabled (id char(255))`); err != nil {
		log.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT 1`).Scan(&n); err != nil {
		log.Fatal(err)
	}

	spans := testaccess.GetTestSpans().(*tracetest.SpanStubs)
	verifier.Assert(len(*spans) == beforeLen,
		"expected no new spans when disabled, before=%d after=%d", beforeLen, len(*spans))

	afterMetrics := totalDBMetricCount(dbMetricCountByOp())
	verifier.Assert(afterMetrics == beforeMetrics,
		"expected no new db metrics when disabled, before=%d after=%d", beforeMetrics, afterMetrics)
}

// dbOpenDBNoOpsNoSpans ensures OpenDB/Open themselves create no spans or metrics.
func dbOpenDBNoOpsNoSpans() {
	beforeSpans := testaccess.GetTestSpans().(*tracetest.SpanStubs)
	beforeLen := len(*beforeSpans)
	beforeMetrics := totalDBMetricCount(dbMetricCountByOp())

	cfg := mysql.NewConfig()
	cfg.User = "test"
	cfg.Passwd = "secret-password"
	cfg.Net = "tcp"
	cfg.Addr = "127.0.0.1:4000"
	cfg.DBName = "test"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		log.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	dsn := "test:secret-password@tcp(localhost)/test"
	db2, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db2.Close()

	spans := testaccess.GetTestSpans().(*tracetest.SpanStubs)
	verifier.Assert(len(*spans) == beforeLen,
		"Open/OpenDB must not create spans, before=%d after=%d", beforeLen, len(*spans))
	afterMetrics := totalDBMetricCount(dbMetricCountByOp())
	verifier.Assert(afterMetrics == beforeMetrics,
		"Open/OpenDB must not create metrics, before=%d after=%d", beforeMetrics, afterMetrics)
}

// dbOpenDBDSNSecrecy ensures credentials never land in injected DSN on OpenDB path.
func dbOpenDBDSNSecrecy() {
	cfg := mysql.NewConfig()
	cfg.User = "test"
	cfg.Passwd = "super-secret"
	cfg.Net = "tcp"
	cfg.Addr = "127.0.0.1:4000"
	cfg.DBName = "test"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		log.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	dsn := dbInjected(db, "DSN")
	verifier.Assert(dsn == "", "OpenDB DSN must be empty, got %q", dsn)
	verifier.Assert(!strings.Contains(dsn, "super-secret"),
		"OpenDB DSN must not contain password")
	verifier.Assert(dbInjected(db, "DriverName") == "mysql", "DriverName=%q", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "Endpoint") == "127.0.0.1:4000",
		"Endpoint=%q", dbInjected(db, "Endpoint"))
}

// dbOpenDBDefaultAddr documents mysql.NewConnector normalizing empty Addr.
func dbOpenDBDefaultAddr() {
	cfg := mysql.NewConfig()
	cfg.User = "test"
	cfg.Passwd = "test"
	cfg.Net = "tcp"
	cfg.Addr = "" // driver normalizes to 127.0.0.1:3306
	cfg.DBName = "test"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		log.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()

	verifier.Assert(dbInjected(db, "DriverName") == "mysql",
		"DriverName=%q, want mysql", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "Endpoint") == "127.0.0.1:3306",
		"Endpoint=%q, want driver-normalized 127.0.0.1:3306", dbInjected(db, "Endpoint"))
	verifier.Assert(dbInjected(db, "DSN") == "", "DSN must stay empty")
}

// dbOpenAuthorityUnixSocket ensures parseDSN host from unix(...) wins over Connector.
func dbOpenAuthorityUnixSocket() {
	dsn := "test:test@unix(/tmp/mysql.sock)/test"
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	verifier.Assert(dbInjected(db, "Endpoint") == "/tmp/mysql.sock",
		"Endpoint=%q, want /tmp/mysql.sock from parseDSN", dbInjected(db, "Endpoint"))
	verifier.Assert(dbInjected(db, "DriverName") == "mysql",
		"DriverName=%q, want mysql", dbInjected(db, "DriverName"))
	verifier.Assert(dbInjected(db, "DSN") == dsn, "DSN mismatch")
}
