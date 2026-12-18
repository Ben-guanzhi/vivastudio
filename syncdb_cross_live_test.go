package main

// syncdb_cross_live_test.go — whole-database sync across two REAL servers,
// PostgreSQL -> MySQL, gated by the same env vars as live_engines_test.go.
//
// The SQLite live tests prove the logic; this proves the part that SQLite
// cannot: the source's declared types are used in the target's CREATE, with
// a portable fallback when a dialect rejects them, and values (including
// ones that look like SQL) cross engines byte-for-byte. Nothing is asserted
// that the servers did not actually do.
//
// Run with:
//  1. Start the WSL containers: wsl docker start poly-pg dbcore-mysql
//  2. Arm the test: create build/.cross-sync-live (any content)
//  3. go test -run TestSyncCrossPostgresToMySQL -v .
//  4. Remove the marker and stop the containers when done.
//
// The marker keeps this test out of normal full-suite runs (where no live
// servers are up): without it the test skips. The windowed Go toolchain in
// this environment drops inherited env into test subprocesses, so the DSNs
// and plugin paths are set inside the test once armed.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// crossSyncPair opens the two live servers, or skips when either env var is
// absent. Tables are given unique names so repeated runs cannot collide.
func crossSyncPair(t *testing.T) (*dbConn, *dbConn, string) {
	t.Helper()
	// The live test needs a marker file the lifecycle script writes before it
	// starts the containers. Without it (a normal full-suite run) the test
	// skips, so it never fails merely because no live servers are running.
	if _, err := os.Stat(`D:\tools\db\vivastudio\build\.cross-sync-live`); err != nil {
		// Name the marker. This said only "no marker file" until 2026-12-18, and
		// that cost a real misread: the DDL suite arms on build/.ddl-live, so an
		// operator who armed that one and ran this test got a SKIP that read exactly
		// like "it ran and something blocked it". A SKIP has two causes (not armed /
		// the stale-binary guard) and only the wording tells them apart, so the
		// wording has to name the file to create.
		t.Skip("cross-sync live target not armed (no build/.cross-sync-live marker)")
	}
	// The windowed Go toolchain drops inherited env into its test subprocess
	// in this environment, so the DSNs and plugin paths are set here.
	// 2026-12-17：端口改为「环境变量优先、缺省对齐本机真机容器」。
	// 原来把 PG 写死在 5432，而本机容器发布在 55432，这条跨引擎同步因此长期
	// 连不上源库、只能算没跑过。VIVASTUDIO_LIVE_PG / VIVASTUDIO_LIVE_MYSQL
	// 可整体覆盖 DSN；VIVASTUDIO_LIVE_HOST 只换主机名。
	host := strings.TrimSpace(os.Getenv("VIVASTUDIO_LIVE_HOST"))
	if host == "" {
		host = "127.0.0.1"
	}
	if v := strings.TrimSpace(os.Getenv("VIVASTUDIO_LIVE_PG")); v != "" {
		t.Setenv("VIVASTUDIO_LIVE_PG", v)
	} else {
		// 本机 dbcore-pg 的 postgres 口令是 dbcore（ddl_live_test.go 同一份凭据）；
		// 原来这里既没端口也没口令，即使端口对上也会 SASL 认证失败。
		t.Setenv("VIVASTUDIO_LIVE_PG", "postgres://postgres:dbcore@"+host+":55432/dbcore")
	}
	if v := strings.TrimSpace(os.Getenv("VIVASTUDIO_LIVE_MYSQL")); v != "" {
		t.Setenv("VIVASTUDIO_LIVE_MYSQL", v)
	} else {
		t.Setenv("VIVASTUDIO_LIVE_MYSQL", "root:dbcore@tcp("+host+":53306)/dbcore")
	}
	plugin := `D:\tools\db\vivastudio\build\vivastudio-sqlplugin.exe`
	// Same guard as ddl_live_test.go: both halves of a cross-engine sync run in
	// the plugin process, so a stale binary would test code that no longer exists
	// while still reporting a clean result.
	if stale, name := pluginArtifactStale(); stale {
		t.Skipf("plugin binary predates cmd/viva-sqlplugin/%s: rebuild it before "+
			"trusting a live result (see BUILD.md)", name)
	}
	t.Setenv("VIVASTUDIO_PLUGIN_POSTGRESQL", plugin+";postgresql")
	t.Setenv("VIVASTUDIO_PLUGIN_MYSQL", plugin+";mysql")
	src := liveOpen(t, "VIVASTUDIO_LIVE_PG", "postgresql")
	dst := liveOpen(t, "VIVASTUDIO_LIVE_MYSQL", "mysql")
	return src, dst, "sync_x_" + itoa(int(time.Now().UnixNano()%1000000000))
}

// crossSyncDDLs seeds a table with types that survive across PG -> MySQL:
// integer, variable text, double, boolean and a timestamp. The PK is what
// makes the second run deduplicate.
func crossSyncDDLs(table string) string {
	return "CREATE TABLE " + table + " (" +
		"id INTEGER PRIMARY KEY, " +
		"name VARCHAR(128), " +
		"score DOUBLE PRECISION, " +
		"active BOOLEAN, " +
		"created TIMESTAMP" +
		")"
}

func crossSyncExec(t *testing.T, conn *dbConn, sqlText string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, _, err := conn.runScript(ctx, sqlText); err != nil {
		t.Fatalf("exec %q: %v", sqlText, err)
	}
}

func crossSyncCount(t *testing.T, conn *dbConn, table string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	view, err := conn.execOne(ctx, "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if len(view.Rows) == 0 || len(view.Rows[0]) == 0 {
		return 0
	}
	n, _ := leadingInt(view.Rows[0][0])
	return n
}

func TestSyncCrossPostgresToMySQL(t *testing.T) {
	src, dst, table := crossSyncPair(t)
	crossSyncExec(t, src, crossSyncDDLs(table))
	// A value that looks like SQL, a newline, and non-ASCII text: binding must
	// keep them as data, and the target's real types must accept them.
	crossSyncExec(t, src, "INSERT INTO "+table+" (id,name,score,active,created) VALUES "+
		"(1, 'plain', 1.5, TRUE, '2026-01-02 03:04:05'), "+
		"(2, 'O''Brien); DROP TABLE "+table+"; --', 2.5, FALSE, '2026-02-03 04:05:06'), "+
		"(3, '中文 emoji ✅', 3.5, TRUE, '2026-03-04 05:06:07')")

	// Read the source's columns through the client's own catalog path, which
	// is exactly what the sync wizard does.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cols, ok := src.tableColumns(ctx, "", table)
	if !ok || len(cols) != 5 {
		t.Fatalf("source columns = %v", cols)
	}

	out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: table, Columns: cols}})
	if len(out.Tables) != 1 {
		t.Fatalf("results = %d", len(out.Tables))
	}
	r := out.Tables[0]
	if r.Err != "" {
		t.Fatalf("sync: %s", r.Err)
	}
	if got := crossSyncCount(t, dst, table); got != 3 {
		t.Fatalf("target rows = %d, want 3", got)
	}

	// Type fidelity: the target must not be all TEXT. The exact spelling can
	// differ (PG DOUBLE PRECISION -> MySQL DOUBLE), so check the semantics.
	tcols, ok := dst.tableColumns(ctx, "", table)
	if !ok || len(tcols) != 5 {
		t.Fatalf("target columns = %v", tcols)
	}
	types := map[string]string{}
	for _, c := range tcols {
		types[c.Name] = strings.ToUpper(c.Type)
	}
	if !strings.Contains(types["id"], "INT") {
		t.Errorf("id type = %q, want an integer type", types["id"])
	}
	if !strings.Contains(types["score"], "DOUBLE") && !strings.Contains(types["score"], "REAL") {
		t.Errorf("score type = %q, want a floating type", types["score"])
	}
	if !strings.Contains(types["name"], "CHAR") && !strings.Contains(types["name"], "TEXT") {
		t.Errorf("name type = %q, want a text type", types["name"])
	}

	// The injected text landed as data: the table still exists and the value
	// came back verbatim.
	view, err := dst.execOne(ctx, "SELECT name FROM "+table+" WHERE id = 2")
	if err != nil {
		t.Fatalf("read injected value: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != "O'Brien); DROP TABLE "+table+"; --" {
		t.Fatalf("injected value changed: %v", view.Rows)
	}

	// Re-run converges: the primary key is preserved so nothing doubles.
	second := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: table, Columns: cols}})
	if second.Tables[0].Err != "" {
		t.Fatalf("second run: %s", second.Tables[0].Err)
	}
	if got := crossSyncCount(t, dst, table); got != 3 {
		t.Fatalf("rows after re-run = %d, want 3", got)
	}
	if second.Tables[0].Inserted != 0 {
		t.Fatalf("second run inserted %d, want 0", second.Tables[0].Inserted)
	}
}
