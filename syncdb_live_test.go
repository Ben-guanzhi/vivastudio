package main

// syncdb_live_test.go — whole-database sync against two real SQLite files.
//
// The pure logic has its own tests; this proves the parts that only show up
// with a live driver: the target table really gets the source's types, pages
// are read until the table is exhausted, a second run inserts nothing because
// the primary keys already exist, and a keyless table that is already loaded
// is refused rather than silently doubled.

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// openSyncPair gives a source and a target, both in-process SQLite files.
func openSyncPair(t *testing.T) (*dbConn, *dbConn) {
	t.Helper()
	mk := func(name string) *dbConn {
		file := filepath.Join(t.TempDir(), name)
		conn, err := openConnection(context.Background(),
			connProfile{Name: name, Kind: builtInKind, File: file}, "", "", "")
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		t.Cleanup(conn.Close)
		return conn
	}
	return mk("src.db"), mk("dst.db")
}

func syncSeed(t *testing.T, conn *dbConn, script string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, _, err := conn.runScript(ctx, script); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func syncCount(t *testing.T, conn *dbConn, table string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	view, err := conn.execOne(ctx, "SELECT COUNT(*) AS n FROM "+table)
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if len(view.Rows) == 0 || len(view.Rows[0]) == 0 {
		return 0
	}
	n, _ := leadingInt(view.Rows[0][0])
	return n
}

func TestSyncDatabaseCreatesAndCopies(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `
		CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, score REAL);
		INSERT INTO users (id, name, score) VALUES (1,'a',1.5),(2,'b',2.5),(3,'c',3.5);
		CREATE TABLE orders (id INTEGER PRIMARY KEY, uid INTEGER, total REAL);
		INSERT INTO orders (id, uid, total) VALUES (10,1,9.9),(11,2,8.8);`)

	out := syncDatabase(context.Background(), src, dst, []syncPlan{
		{Table: "users"}, {Table: "orders"},
	})
	if len(out.Tables) != 2 {
		t.Fatalf("results = %d", len(out.Tables))
	}
	for _, r := range out.Tables {
		if r.Err != "" {
			t.Fatalf("%s: %s", r.Table, r.Err)
		}
		if !r.Created {
			t.Errorf("%s was not created", r.Table)
		}
	}
	if got := syncCount(t, dst, "users"); got != 3 {
		t.Fatalf("users = %d, want 3", got)
	}
	if got := syncCount(t, dst, "orders"); got != 2 {
		t.Fatalf("orders = %d, want 2", got)
	}

	// The target kept the source's types, not all TEXT.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cols, ok := dst.tableColumns(ctx, "", "users")
	if !ok || len(cols) != 3 {
		t.Fatalf("target columns = %v", cols)
	}
	types := map[string]string{}
	for _, c := range cols {
		types[c.Name] = c.Type
	}
	if types["id"] != "INTEGER" || types["name"] != "TEXT" || types["score"] != "REAL" {
		t.Fatalf("types were not preserved: %v", types)
	}
	// The primary key survived, which is what makes the next run deduplicate.
	if len(pkIndexes(cols)) != 1 {
		t.Fatalf("the target lost its primary key: %v", cols)
	}
}

func TestSyncDatabaseReRunSkipsDuplicates(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `
		CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT);
		INSERT INTO t (id, v) VALUES (1,'a'),(2,'b');`)

	first := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "t"}})
	if first.Tables[0].Inserted != 2 {
		t.Fatalf("first run inserted %d", first.Tables[0].Inserted)
	}

	// A second run must converge: everything already exists by key.
	second := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "t"}})
	r := second.Tables[0]
	if r.Err != "" {
		t.Fatalf("second run: %s", r.Err)
	}
	if r.Created {
		t.Fatal("the table was re-created on the second run")
	}
	if r.Inserted != 0 {
		t.Fatalf("second run inserted %d, want 0", r.Inserted)
	}
	if r.Skipped != 2 {
		t.Fatalf("second run skipped %d, want 2", r.Skipped)
	}
	if got := syncCount(t, dst, "t"); got != 2 {
		t.Fatalf("rows after re-run = %d, want 2", got)
	}
}

func TestSyncDatabaseCopiesNewRowsOnly(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT);
		INSERT INTO t VALUES (1,'a'),(2,'b');`)
	syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "t"}})

	// Grow the source; the run should bring across just the new key.
	syncSeed(t, src, `INSERT INTO t VALUES (3,'c');`)
	out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "t"}})
	r := out.Tables[0]
	if r.Inserted != 1 || r.Skipped != 2 {
		t.Fatalf("inserted=%d skipped=%d, want 1 and 2", r.Inserted, r.Skipped)
	}
	if got := syncCount(t, dst, "t"); got != 3 {
		t.Fatalf("rows = %d, want 3", got)
	}
}

func TestSyncDatabasePagesPastOneThousand(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE big (id INTEGER PRIMARY KEY, v TEXT);`)
	// 2500 rows: three sync pages at syncPageSize.
	for start := 1; start <= 2500; start += 500 {
		var chunk []string
		for i := start; i < start+500 && i <= 2500; i++ {
			chunk = append(chunk, "("+itoa(i)+",'v')")
		}
		syncSeed(t, src, "INSERT INTO big VALUES "+joinStrings(chunk, ","))
	}
	out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "big"}})
	if out.Tables[0].Err != "" {
		t.Fatalf("sync: %s", out.Tables[0].Err)
	}
	if got := syncCount(t, dst, "big"); got != 2500 {
		t.Fatalf("rows = %d, want 2500 across pages", got)
	}
}

func TestSyncKeylessLoadedTargetIsRefused(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE nk (a TEXT); INSERT INTO nk VALUES ('x'),('y');`)
	syncSeed(t, dst, `CREATE TABLE nk (a TEXT); INSERT INTO nk VALUES ('already');`)

	out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "nk"}})
	r := out.Tables[0]
	if r.Dedupable {
		t.Fatal("a keyless table was treated as dedupable")
	}
	if r.Err == "" {
		t.Fatal("a keyless table with existing data was copied silently")
	}
	// The pre-existing row must survive untouched.
	if got := syncCount(t, dst, "nk"); got != 1 {
		t.Fatalf("target rows = %d, want the original 1", got)
	}
}

func TestSyncCancelledStops(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT);
		INSERT INTO t VALUES (1,'a');`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled before the run
	out := syncDatabase(ctx, src, dst, []syncPlan{{Table: "t"}})
	if out.Tables[0].Err == "" {
		t.Fatal("a cancelled sync reported no error")
	}
}

// joinStrings keeps the seeding loop readable without pulling in strings here.
func joinStrings(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// TestSyncValuesAreBoundNotSpliced is the point of binding parameters: a value
// that LOOKS like SQL arrives as data. On the literal-splicing path the same
// text would have closed the statement and dropped a table.
func TestSyncValuesAreBoundNotSpliced(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE payload (id INTEGER PRIMARY KEY, body TEXT);`)
	nasty := []string{
		"O'Brien); DROP TABLE payload; --",
		"multi\nline\tvalue",
		"中文与 emoji ✅",
		"%s and ? placeholders",
		`backslash \ and "quotes"`,
	}
	var values []string
	for i, v := range nasty {
		values = append(values, "("+itoa(i+1)+", "+sqlLiteral(v, "TEXT")+")")
	}
	syncSeed(t, src, "INSERT INTO payload (id, body) VALUES "+joinStrings(values, ","))

	out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "payload"}})
	if out.Tables[0].Err != "" {
		t.Fatalf("sync: %s", out.Tables[0].Err)
	}
	// The table still exists: the embedded DROP was data, not a statement.
	if got := syncCount(t, dst, "payload"); got != len(nasty) {
		t.Fatalf("rows = %d, want %d", got, len(nasty))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	view, err := dst.execOne(ctx, "SELECT id, body FROM payload ORDER BY id")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != len(nasty) {
		t.Fatalf("read back %d rows", len(view.Rows))
	}
	for i, row := range view.Rows {
		if row[1] != nasty[i] {
			t.Errorf("row %d value = %q, want %q", i, row[1], nasty[i])
		}
	}
}

// TestSyncNullStaysNull: an empty cell must not become an empty string, or the
// copy silently changes what the source says about missing data.
func TestSyncNullStaysNull(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE n (id INTEGER PRIMARY KEY, v TEXT);
		INSERT INTO n (id, v) VALUES (1, NULL), (2, 'x');`)
	if out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "n"}}); out.Tables[0].Err != "" {
		t.Fatalf("sync: %s", out.Tables[0].Err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	view, err := dst.execOne(ctx, "SELECT id FROM n WHERE v IS NULL")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != "1" {
		t.Fatalf("NULL rows = %v, want the row with id 1", view.Rows)
	}
}

// TestSyncNumericTextLandsTypedColumn: values bind as text (the same convention
// the parameter dialog uses), so the engine's affinity must still store them in
// the INTEGER column as numbers.
func TestSyncNumericTextLandsTypedColumn(t *testing.T) {
	src, dst := openSyncPair(t)
	syncSeed(t, src, `CREATE TABLE nums (id INTEGER PRIMARY KEY, qty INTEGER, price REAL);
		INSERT INTO nums VALUES (1, 42, 3.5);`)
	if out := syncDatabase(context.Background(), src, dst, []syncPlan{{Table: "nums"}}); out.Tables[0].Err != "" {
		t.Fatalf("sync: %s", out.Tables[0].Err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	view, err := dst.execOne(ctx, "SELECT qty*2 FROM nums WHERE id = 1")
	if err != nil {
		t.Fatalf("arithmetic on a copied integer column: %v", err)
	}
	if len(view.Rows) == 0 || view.Rows[0][0] != "84" {
		t.Fatalf("integer affinity failed: %v", view.Rows)
	}
}
