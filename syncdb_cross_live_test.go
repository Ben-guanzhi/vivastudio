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
// KNOWN BLOCKER (dbcore v0.20.0): this test currently FAILS at the bound
// INSERT, and that failure is deliberately left visible - hiding it would be
// dishonest. The cause is in the published kernel, not here:
// plugindriver.Conn.ExecuteIn encodes bind values into CellPayloads but
// ConnQueryParams has no Args field, and the plugin's connQuery handler calls
// sqlD.Execute(ctx, p.SQL) without them. So EVERY parameterized statement on
// a plugin connection loses its arguments. CREATE TABLE (fixed here to quote
// backticks for MySQL), catalog read, paging and type read-back all pass;
// only the bound INSERT fails. The fix belongs in dbcore and a new release;
// client-side SQL-literal splicing would violate the no-splicing iron rule.
//
// 	VIVASTUDIO_LIVE_PG='postgres://postgres:dbcore@127.0.0.1:55432/dbcore'
//	VIVASTUDIO_LIVE_MYSQL='root:dbcore@tcp(127.0.0.1:53306)/dbcore'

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
	if os.Getenv("VIVASTUDIO_LIVE_PG") == "" || os.Getenv("VIVASTUDIO_LIVE_MYSQL") == "" {
		t.Skip("VIVASTUDIO_LIVE_PG / VIVASTUDIO_LIVE_MYSQL not set")
	}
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
