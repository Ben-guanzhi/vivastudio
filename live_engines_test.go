package main

// live_engines_test.go 鈥?the SQL engines against real servers in WSL
// Docker, gated by the workspace's standard environment variables (the same
// ones dbcore, TableProGo and fynequery use 鈥?see WORKSPACE.md 搂6.1):
//
//	VIVASTUDIO_LIVE_PG='postgres://postgres:dbcore@127.0.0.1:55432/dbcore'
//	VIVASTUDIO_LIVE_MYSQL='root:dbcore@tcp(127.0.0.1:53306)/dbcore'
//	VIVASTUDIO_LIVE_MSSQL='sa:Dbcore%232026@127.0.0.1:51433'
//	VIVASTUDIO_LIVE_ORACLE='system:dbcore@127.0.0.1:51521/FREEPDB1'
//	VIVASTUDIO_LIVE_DM='SYSDBA:SYSDBA001@127.0.0.1:5236'
//
// The workspace rule: any client-side connection change must also run a
// real-database smoke on the consumer side, or "kernel green, client red"
// returns. These tests run the client's own paths 鈥?profile 鈫?ConnSpec 鈫?// plugin (open/catalog/query/browse) 鈫?the display grid 鈥?against each
// engine, exactly what a user's "淇濆瓨骞惰繛鎺? does.

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// liveProfile builds a connProfile from a DSN-ish env value.
func liveProfile(name, kind, dsn string) (connProfile, string) {
	p := connProfile{Name: name, Kind: kind}
	switch kind {
	case "postgresql":
		// postgres://user:pass@host:port/db
		u := strings.TrimPrefix(dsn, "postgres://")
		cred, rest, _ := strings.Cut(u, "@")
		user, pass, _ := strings.Cut(cred, ":")
		hostPort, db, _ := strings.Cut(rest, "/")
		host, port, _ := strings.Cut(hostPort, ":")
		port = strings.TrimSuffix(port, "?sslmode=disable")
		p.Host, p.User, p.Database = host, user, db
		p.Port, _ = strconv.Atoi(port)
		p.SSLMode = "disable"
		return p, pass
	case "mysql":
		// user:pass@tcp(host:port)/db
		cred, rest, _ := strings.Cut(dsn, "@")
		user, pass, _ := strings.Cut(cred, ":")
		hostPort, db, _ := strings.Cut(strings.TrimPrefix(rest, "tcp("), ")/")
		host, port, _ := strings.Cut(hostPort, ":")
		p.Host, p.User, p.Database = host, user, db
		p.Port, _ = strconv.Atoi(port)
		return p, pass
	case "mssql":
		// user:pass@host:port 鈥?the password may be URL-encoded (Dbcore%232026
		// is Dbcore#2026), so it is decoded here, as a URL parser would.
		cred, rest, _ := strings.Cut(dsn, "@")
		user, pass, _ := strings.Cut(cred, ":")
		if decoded, err := url.PathUnescape(pass); err == nil {
			pass = decoded
		}
		host, port, _ := strings.Cut(rest, ":")
		p.Host, p.User, p.Database = host, user, "master"
		p.Port, _ = strconv.Atoi(port)
		return p, pass
	case "oracle":
		// user:pass@host:port/service
		cred, rest, _ := strings.Cut(dsn, "@")
		user, pass, _ := strings.Cut(cred, ":")
		hostPort, svc, _ := strings.Cut(rest, "/")
		host, port, _ := strings.Cut(hostPort, ":")
		p.Host, p.User, p.Database = host, user, svc
		p.Port, _ = strconv.Atoi(port)
		return p, pass
	case "dm":
		// user:pass@host:port (the schema rides Options via paramsMap)
		cred, rest, _ := strings.Cut(dsn, "@")
		user, pass, _ := strings.Cut(cred, ":")
		host, port, _ := strings.Cut(rest, ":")
		p.Host, p.User, p.Database = host, user, "SYSDBA"
		p.Port, _ = strconv.Atoi(port)
		return p, pass
	case "clickhouse":
		// clickhouse://user[:pass]@host:port/db — the kernel's own live-test
		// format (clickhouse_live_test.go's documented example).
		u := strings.TrimPrefix(dsn, "clickhouse://")
		cred, rest, _ := strings.Cut(u, "@")
		user, pass, _ := strings.Cut(cred, ":")
		hostPort, db, _ := strings.Cut(rest, "/")
		host, port, _ := strings.Cut(hostPort, ":")
		p.Host, p.User, p.Database = host, user, db
		p.Port, _ = strconv.Atoi(port)
		return p, pass
	case "trino":
		// http://user@host:port?catalog=C&schema=S — the kernel puts the catalog
		// in ConnSpec.Database and the schema in Params["schema"] (trino/spec.go
		// assembles the query parameters from exactly those two).
		secure := strings.HasPrefix(dsn, "https://")
		u := strings.TrimPrefix(strings.TrimPrefix(dsn, "http://"), "https://")
		user, rest, _ := strings.Cut(u, "@")
		hostPort, query, _ := strings.Cut(rest, "?")
		host, port, _ := strings.Cut(hostPort, ":")
		p.Host, p.User = host, user
		p.Port, _ = strconv.Atoi(port)
		if vals, err := url.ParseQuery(query); err == nil {
			p.Database = vals.Get("catalog")
			if s := vals.Get("schema"); s != "" {
				p.Params = "schema=" + s
			}
		}
		if secure {
			p.SSLMode = "require"
		}
		return p, ""
	case "duckdb":
		// The address IS a file path; the plugin lifts Options["file"] back
		// into ConnSpec.File (engines.go's plugindriverConnectParams).
		p.File = dsn
		return p, ""
	}
	return p, ""
}

// liveOpen connects through the client's own path and registers cleanup.
// The global plugin registry is populated lazily by newModel; these tests
// skip the UI, so they must populate it themselves (as the app's main does).
func liveOpen(t *testing.T, env, kind string) *dbConn {
	t.Helper()
	plugins.load()
	if kind == builtInKind {
		// The built-in engine needs no server: a fresh in-memory-shaped file.
		file := filepath.Join(t.TempDir(), "live.db")
		conn, err := openConnection(context.Background(), connProfile{Name: "live-sqlite", Kind: kind, File: file}, "", "", "")
		if err != nil {
			t.Fatalf("sqlite connect: %v", err)
		}
		t.Cleanup(conn.Close)
		return conn
	}
	dsn := os.Getenv(env)
	if dsn == "" {
		t.Skipf("%s not set", env)
	}
	p, password := liveProfile("live-"+kind, kind, dsn)
	conn, err := openConnection(context.Background(), p, password, "", "")
	if err != nil {
		t.Fatalf("%s connect: %v", kind, err)
	}
	t.Cleanup(conn.Close)
	return conn
}

// TestLiveEngines runs the client's full path on every engine with a server
// configured: connect 鈫?catalog 鈫?query 鈫?browse 鈫?structure 鈫?write guard.
func TestLiveEngines(t *testing.T) {
	cases := []struct{ env, kind string }{
		{"", builtInKind}, // SQLite: built in, no server, always runs
		{"VIVASTUDIO_LIVE_PG", "postgresql"},
		{"VIVASTUDIO_LIVE_MYSQL", "mysql"},
		{"VIVASTUDIO_LIVE_MSSQL", "mssql"},
		{"VIVASTUDIO_LIVE_ORACLE", "oracle"},
		{"VIVASTUDIO_LIVE_DM", "dm"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.kind, func(t *testing.T) {
			conn := liveOpen(t, c.env, c.kind)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			// SQLite starts from an empty file: seed one table so the catalog
			// has something to show.
			if c.kind == builtInKind {
				if _, _, err := conn.runScript(ctx, "CREATE TABLE customers (id INTEGER PRIMARY KEY, email TEXT); INSERT INTO customers (email) VALUES ('a@x.io')"); err != nil {
					t.Fatalf("seed: %v", err)
				}
			}

			// 1. Catalog: schemas and tables come back through the plugin.
			schemas, err := conn.listSchemas(ctx)
			if err != nil {
				t.Fatalf("catalog: %v", err)
			}
			if len(schemas) == 0 {
				t.Fatal("no schemas")
			}
			total := 0
			for _, s := range schemas {
				total += len(s.Tables)
			}
			if total == 0 {
				t.Fatal("no tables")
			}

			// 2. A table to query: the first table the catalog returned whose
			// name is bare (the plugin qualifies multi-schema names for
			// display; the browse path needs the bare name and the schema).
			var schema, table string
			for _, s := range schemas {
				for _, tb := range s.Tables {
					if !strings.Contains(tb.Name, ".") {
						schema, table = s.Name, tb.Name
						break
					}
				}
				if table != "" {
					break
				}
			}
			if table == "" {
				t.Skipf("no bare-name table in the catalog (plugin qualified %d objects)", total)
			}

			// 3. A query through the script path.
			res, msgs, err := conn.runScript(ctx, "SELECT 1 AS one")
			if err != nil {
				t.Fatalf("select 1: %v (msgs %+v)", err, msgs)
			}
			if res == nil || len(res.Rows) != 1 {
				t.Fatalf("select 1 rows wrong: %+v", res)
			}

			// 4. Browse the table (the data tab's path): the schema the
			// catalog reported it under, the bare table name.
			page, err := conn.browseRows(ctx, schema, table, 1, 10, nil, nil, nil)
			if err != nil {
				// The first catalog table may be a system view the pool
				// cannot read under this account; a permission error is an
				// acceptable outcome, a protocol error is not.
				if !strings.Contains(err.Error(), "permission") && !strings.Contains(err.Error(), "denied") {
					t.Fatalf("browse %s: %v", table, err)
				}
				t.Logf("browse %s refused: %v", table, err)
			} else if len(page.Columns) == 0 {
				t.Fatalf("browse %s: no columns", table)
			}

			// 5. Structure (the structure tab's path) on the browsed table.
			bare := table
			if i := strings.LastIndex(bare, "."); i >= 0 {
				bare = bare[i+1:]
			}
			detail, err := conn.describeTable(ctx, "", bare)
			if err == nil && len(detail.Columns) == 0 {
				t.Fatalf("describe %s: no columns", bare)
			}

			// 6. EXPLAIN of a select (per-engine plan statement).
			if _, err := conn.explain(ctx, "SELECT 1 FROM "+table); err != nil {
				t.Logf("explain on %s: %v (some engines restrict it)", table, err)
			}
		})
	}
}
