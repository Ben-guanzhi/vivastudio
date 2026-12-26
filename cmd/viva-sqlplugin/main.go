// Command viva-sqlplugin is the generic SQL engine plugin for VivaStudio.
//
// The host keeps SQLite in-process (its one built-in engine) and delegates
// every other engine to this child process over dbcore's connection-oriented
// plugin protocol. One binary serves all engines; the engine is its first
// argument, so the host registers the same executable under several types:
//
//	vivastudio-sqlplugin.exe mysql
//	vivastudio-sqlplugin.exe postgresql
//	...
//
// The banner's Kind must agree with the argument, which is why the provider
// is resolved before the banner is printed. Each request is served in its own
// goroutine (a long query must not block a later cancel), with a write mutex
// so interleaved replies cannot tear a JSON line.
//
// Status: stable. Stage: split on 2026-12-26 (docs/evolution-plan-2.md C2):
// entry, banner and engine mapping stay here; wire method dispatch lives in
// dispatch.go, connection lifecycle in conn.go, result/catalog shaping in results.go.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"

	_ "github.com/Ben-guanzhi/dbcore/clickhouse"
	_ "github.com/Ben-guanzhi/dbcore/dm"
	_ "github.com/Ben-guanzhi/dbcore/duckdb"
	_ "github.com/Ben-guanzhi/dbcore/mongo"
	_ "github.com/Ben-guanzhi/dbcore/mssql"
	_ "github.com/Ben-guanzhi/dbcore/mysql"
	_ "github.com/Ben-guanzhi/dbcore/oracle"
	_ "github.com/Ben-guanzhi/dbcore/postgres"
	_ "github.com/Ben-guanzhi/dbcore/trino"

	// go-ora is the wire driver dbcore/oracle's DSNs are written for; the
	// kernel package does not register it (its factory only renders the DSN),
	// so the plugin must — otherwise sql.Open answers "unknown driver".
	_ "github.com/sijms/go-ora/v2"
)

func main() {
	engine := "mysql"
	if len(os.Args) > 1 {
		engine = strings.ToLower(os.Args[1])
	}
	kind, ok := dbcoreKind(engine)
	if !ok {
		fmt.Fprintf(os.Stderr, "viva-sqlplugin: unknown engine %q (want mysql/mariadb/postgresql/mssql/oracle/dm/mongo/clickhouse/trino/duckdb)\n", engine)
		os.Exit(2)
	}

	out := bufio.NewWriter(os.Stdout)
	banner, _ := json.Marshal(plugindriver.Banner{
		Proto:   plugindriver.ProtocolName,
		Version: plugindriver.ProtocolVersion,
		Kind:    engine, // the host registered this exact spelling
		Name:    "Viva SQL Plugin (" + engine + ")",
	})
	fmt.Fprintln(out, string(banner))
	_ = out.Flush()

	srv := &server{kind: kind, engine: engine, conns: map[string]*dbcore.Driver{}, specs: map[string]dbcore.ConnSpec{}, txs: map[string]*sql.Tx{}, scopes: map[string]string{}, catalogVersions: map[string]string{}, cancels: map[int64]context.CancelFunc{}}
	in := bufio.NewReader(os.Stdin)
	var wmu sync.Mutex
	// Stage 3: bound in-flight requests instead of spawning an unbounded
	// goroutine per wire line. The permits are released when handle returns,
	// so a burst of UI actions queues rather than exhausting the process.
	// A blocked cancel/openSlot still gets a permit because this acquire
	// runs before spawning; request handlers never call acquire recursively.
	sem := make(chan struct{}, 32)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			var req plugindriver.Request
			if json.Unmarshal(line, &req) == nil {
				sem <- struct{}{}
				go func(req plugindriver.Request) {
					defer func() { <-sem }()
					srv.handle(out, &wmu, req)
				}(req)
			}
		}
		if err != nil {
			return
		}
	}
}

// dbcoreKind maps the host's engine spelling onto the kernel's enum.
// "postgresql" (the host's env suffix) is the notable alias for "postgres";
// "mariadb" rides the kernel's MySQL wire driver, which supports MariaDB.
func dbcoreKind(engine string) (dbcore.DatabaseKind, bool) {
	switch engine {
	case "postgresql", "postgres":
		return dbcore.KindPostgres, true
	case "mysql", "mariadb":
		return dbcore.KindMySQL, true
	case "mssql":
		return dbcore.KindMSSQL, true
	case "oracle":
		return dbcore.KindOracle, true
	case "dm":
		return dbcore.KindDM, true
	case "duckdb":
		return dbcore.KindDuckDB, true
	case "trino":
		return dbcore.KindTrino, true
	case "clickhouse":
		return dbcore.KindClickHouse, true
	case "mongo", "mongodb":
		return dbcore.KindMongo, true
	}
	return "", false
}
