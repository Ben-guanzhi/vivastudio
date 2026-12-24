package main

// gridbind_test.go — the grid's row-level DML binds its values (铁律二), and
// the bound statements reach the server with the TARGET ENGINE's placeholder
// marker. Two things are pinned here:
//
//   1. bindPlaceholders: the kernel's Execute does not translate `?`, so a
//      bound write silently fails on PostgreSQL ($n), SQL Server (@pn) and
//      Oracle/DM (:n). This is the one dialect fact the host must own — and
//      the hole that also affected the pre-existing syncdb and search paths.
//   2. The end-to-end round trip on a real SQLite database: a value that
//      would end a SQL literal (quote, backslash, statement separator) must
//      land byte-for-byte as DATA and must never change what executes.

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func TestBindPlaceholdersPerDialect(t *testing.T) {
	sql := "UPDATE t SET a = ? WHERE id = ? AND owner = ?"
	cases := []struct {
		dialect string
		want    []string
	}{
		{"sqlite", []string{"?", "?", "?"}}, // native: unchanged
		{"mysql", []string{"?", "?", "?"}},  // native: unchanged
		{"duckdb", []string{"?", "?", "?"}}, // native: unchanged
		{"clickhouse", []string{"?", "?", "?"}},
		{"trino", []string{"?", "?", "?"}},
		{"postgres", []string{"$1", "$2", "$3"}},
		{"postgresql", []string{"$1", "$2", "$3"}},
		{"mssql", []string{"@p1", "@p2", "@p3"}},
		{"oracle", []string{":1", ":2", ":3"}},
		{"dm", []string{":1", ":2", ":3"}},
		{"mariadb", []string{"?", "?", "?"}}, // rides the MySQL wire
	}
	for _, c := range cases {
		got := bindPlaceholders(sql, c.dialect)
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Fatalf("bindPlaceholders(%q) = %q, missing %q", c.dialect, got, want)
			}
		}
		// No `?` may survive on a dialect that does not bind with one — a
		// leftover marker is a statement the server rejects.
		if c.dialect != "sqlite" && c.dialect != "mysql" && c.dialect != "mariadb" &&
			c.dialect != "duckdb" && c.dialect != "clickhouse" && c.dialect != "trino" {
			if strings.Contains(got, "?") {
				t.Fatalf("%s still carries a ? marker: %q", c.dialect, got)
			}
		}
	}
}

func TestBindPlaceholdersSkipsQuotedText(t *testing.T) {
	// A `?` inside a string literal or a quoted identifier is data, not a
	// placeholder: rewriting it would corrupt the statement.
	sql := `SELECT "what? " FROM t WHERE a = ? AND b = 'really?'`
	got := bindPlaceholders(sql, "postgres")
	if !strings.Contains(got, `"what? "`) {
		t.Fatalf("a quoted identifier's ? was rewritten: %q", got)
	}
	if !strings.Contains(got, "'really?'") {
		t.Fatalf("a string literal's ? was rewritten: %q", got)
	}
	if !strings.Contains(got, "a = $1") {
		t.Fatalf("the real placeholder was not rewritten: %q", got)
	}
}

func TestBindPlaceholdersNoOpsWithoutArgs(t *testing.T) {
	// execOneArgs only calls this when it has values. A statement with no
	// placeholder is returned untouched (nothing to bind, nothing to name).
	if got := bindPlaceholders("SELECT 1", "postgres"); got != "SELECT 1" {
		t.Fatalf("a plain statement changed: %q", got)
	}
}

// boundLiveConn opens a real SQLite file with a seeded table.
func boundLiveConn(t *testing.T) (*dbConn, context.Context) {
	t.Helper()
	dbFile := filepath.Join(t.TempDir(), "bound.db")
	conn, err := openConnection(t.Context(), connProfile{Name: "b", Kind: builtInKind, File: dbFile}, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	if _, err := conn.execOne(ctx,
		"CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, note TEXT)"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := conn.execOne(ctx,
		"INSERT INTO users (id, name, note) VALUES (1,'ann','keep'), (2,'bob','keep')"); err != nil {
		t.Fatalf("seed rows: %v", err)
	}
	return conn, ctx
}

func TestBoundInsertCarriesHostileValueVerbatim(t *testing.T) {
	conn, ctx := boundLiveConn(t)
	cols := []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "name", Type: "TEXT"},
		{Name: "note", Type: "TEXT"},
	}
	// Every shape that broke the literal path: a quote, a trailing backslash,
	// a statement terminator, and an injection attempt.
	hostile := `O'Brien"; DROP TABLE users; --\`
	stmt, err := insertRowStmt("users", cols, []string{"9", hostile, NULLMark}, "")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if strings.Contains(stmt.SQL, "DROP") || strings.Contains(stmt.SQL, "O'Brien") {
		t.Fatalf("user bytes reached the executed text: %q", stmt.SQL)
	}
	// Three columns carried a value (the empty text omitted its column, the
	// NULL glyph binds NULL — exactly the old builder's shape).
	if len(stmt.Args) != 3 {
		t.Fatalf("args = %+v, want id/name/note", stmt.Args)
	}
	if stmt.Args[2].Kind != dbcore.ValNull {
		t.Fatalf("the NULL glyph must bind NULL: %+v", stmt.Args[2])
	}
	if _, err := conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); err != nil {
		t.Fatalf("run: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT name, note FROM users WHERE id = 9")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != hostile {
		t.Fatalf("value not stored byte-for-byte: %q", view.Rows)
	}
	if len(view.Rows) == 1 && view.Rows[0][1] != NULLMark {
		t.Fatalf("the NULL glyph landed as text: %q", view.Rows[0][1])
	}
	// The table survived its own data.
	if _, err := conn.execOne(ctx, "SELECT COUNT(*) FROM users"); err != nil {
		t.Fatalf("users table gone: %v", err)
	}
}

func TestBoundDeleteKeysOffTheRealType(t *testing.T) {
	conn, ctx := boundLiveConn(t)
	pks := []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}}
	stmt := deleteRowStmt("users", pks, []string{"2"}, "")
	if stmt.SQL != `DELETE FROM "users" WHERE "id" = ?` {
		t.Fatalf("template wrong: %q", stmt.SQL)
	}
	if stmt.Args[0].Kind != dbcore.ValInt || stmt.Args[0].I != 2 {
		t.Fatalf("an INTEGER key must bind as a number: %+v", stmt.Args[0])
	}
	if _, err := conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); err != nil {
		t.Fatalf("run: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT id FROM users ORDER BY id")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != "1" {
		t.Fatalf("wrong row deleted: %v", view.Rows)
	}
}

func TestBoundDeleteTextKeyBindsText(t *testing.T) {
	// The old builder forced "int" for every key. A non-numeric UUID is TEXT
	// and was quoted correctly by the literal path anyway (ParseInt failed,
	// so it fell through to a string) — this case pins that the new path keeps
	// binding it as text rather than as a number.
	pks := []dbcore.ColumnInfo{{Name: "uid", Type: "TEXT", IsPrimaryKey: true}}
	stmt := deleteRowStmt("t", pks, []string{"a1b2-c3d4"}, "")
	if stmt.Args[0].Kind != dbcore.ValText || stmt.Args[0].S != "a1b2-c3d4" {
		t.Fatalf("a TEXT key must bind as text: %+v", stmt.Args[0])
	}
}

func TestBoundNumericLookingTextKeyStaysText(t *testing.T) {
	// The actual defect the type-aware key fixes: an employee-number PRIMARY
	// KEY TEXT holding "007". The old literal path forced the "int" hint,
	// ParseInt succeeded, and emitted a BARE 007 — PostgreSQL then rejects the
	// comparison with "operator does not exist: text = integer". Bound as the
	// catalog's declared TEXT type it stays a string parameter, which PG
	// compares fine.
	pks := []dbcore.ColumnInfo{{Name: "emp_no", Type: "TEXT", IsPrimaryKey: true}}
	stmt := deleteRowStmt("staff", pks, []string{"007"}, "")
	if stmt.Args[0].Kind != dbcore.ValText || stmt.Args[0].S != "007" {
		t.Fatalf("a TEXT key holding digits must bind as text, not a number: %+v", stmt.Args[0])
	}
	// The review text quotes it too, so what the user reads matches what runs.
	if got := stmt.display(); got != `DELETE FROM "staff" WHERE "emp_no" = '007'` {
		t.Fatalf("display lost the quotes: %q", got)
	}
}

func TestBindValueKeepsExactNumericPrecision(t *testing.T) {
	// A DECIMAL column stores digits exactly; float64 would silently round
	// them. The literal path this replaces passed the digits through, so
	// binding must not lose what the old path kept (铁律一: precision loss is
	// data corruption, not a rounding detail).
	cases := []struct {
		name, text, colType string
		wantKind            dbcore.ValueKind
		want                string
	}{
		{"money beyond float64", "123456789012345678.55", "DECIMAL(20,2)", dbcore.ValDecimal, "123456789012345678.55"},
		{"numeric trailing digits", "0.10", "NUMERIC", dbcore.ValDecimal, "0.10"},
		{"oracle number", "99999999999999999999", "NUMBER", dbcore.ValDecimal, "99999999999999999999"},
		{"integer column stays int", "42", "INTEGER", dbcore.ValInt, "42"},
		{"float column binds float", "3.5", "REAL", dbcore.ValFloat, "3.5"},
		{"text column keeps string", "123", "TEXT", dbcore.ValText, "123"},
		{"non-numeric on decimal falls to text", "abc", "DECIMAL", dbcore.ValText, "abc"},
	}
	for _, c := range cases {
		v := bindValue(c.text, c.colType)
		if v.Kind != c.wantKind {
			t.Fatalf("%s: kind = %v, want %v (%+v)", c.name, v.Kind, c.wantKind, v)
		}
		got := v.S
		if c.wantKind == dbcore.ValInt {
			got = strconv.FormatInt(v.I, 10)
		} else if c.wantKind == dbcore.ValFloat {
			got = strconv.FormatFloat(v.F, 'g', -1, 64)
		}
		if got != c.want {
			t.Fatalf("%s: value = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBoundDisplayShowsDecimalBare(t *testing.T) {
	// The review text must read like SQL: an exact numeric stays a bare number
	// (quoting it would make the server cast text into the column).
	stmt := batchUpdateStmt("orders", "amount", "DECIMAL(20,2)",
		[]dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}},
		[]string{"7"}, "123456789012345678.55", "")
	if got := stmt.display(); got != `UPDATE "orders" SET "amount" = 123456789012345678.55 WHERE "id" = 7` {
		t.Fatalf("decimal display wrong: %q", got)
	}
}

func TestBoundDecimalSendsExactDigitsToTheServer(t *testing.T) {
	// What the HOST owes: the digits leave unaltered. Whether the server keeps
	// them is the engine's own semantics — SQLite gives a DECIMAL(20,2) column
	// NUMERIC affinity and stores it as REAL, so 123456789012345678.55 comes
	// back as ...5680. That happens on the literal path too (a bare numeric
	// literal parses as REAL); it is not something binding can fix, and
	// claiming otherwise would be a lie about the engine (铁律一).
	//
	// A TEXT column proves the host's half: the exact digit string arrives and
	// is stored byte-for-byte. An engine with a real exact-numeric type (PG's
	// NUMERIC, Oracle's NUMBER) keeps it for the same reason.
	conn, ctx := boundLiveConn(t)
	if _, err := conn.execOne(ctx, "CREATE TABLE money (id INTEGER PRIMARY KEY, amount TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := conn.execOne(ctx, "INSERT INTO money (id, amount) VALUES (1, '0')"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// The column is TEXT on disk, but the catalog type drives the binding: a
	// DECIMAL declaration must send digits, not a quoted string.
	stmt := updateCellStmt("money", "amount", "DECIMAL(20,2)", "id", "INTEGER",
		"123456789012345678.55", "1", "")
	if stmt.Args[0].Kind != dbcore.ValDecimal {
		t.Fatalf("an exact-numeric column must bind ValDecimal: %+v", stmt.Args[0])
	}
	if _, err := conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); err != nil {
		t.Fatalf("run: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT amount FROM money WHERE id = 1")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != "123456789012345678.55" {
		t.Fatalf("the host altered the digits in transit: %q", view.Rows)
	}
}

func TestBoundDecimalOnSQLiteNumericAffinityIsTheEnginesOwn(t *testing.T) {
	// Records the SQLite behaviour the test above refuses to pretend away: a
	// DECIMAL(20,2) column has NUMERIC affinity, so SQLite coerces the value to
	// INTEGER or REAL and the extra digits are gone. Pinned so nobody "fixes" it
	// by claiming the client preserves precision the engine does not have.
	conn, ctx := boundLiveConn(t)
	if _, err := conn.execOne(ctx, "CREATE TABLE m2 (id INTEGER PRIMARY KEY, amount DECIMAL(20,2))"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := conn.execOne(ctx, "INSERT INTO m2 (id, amount) VALUES (1, 0)"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	stmt := updateCellStmt("m2", "amount", "DECIMAL(20,2)", "id", "INTEGER",
		"123456789012345678.55", "1", "")
	if _, err := conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); err != nil {
		t.Fatalf("run: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT typeof(amount), amount FROM m2 WHERE id = 1")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][1] == "123456789012345678.55" {
		t.Fatalf("SQLite was expected to coerce the digits away: %q", view.Rows)
	}
	coerced := view.Rows[0][1]
	// The same value written as a bare literal lands the same way: the client
	// is not the one losing precision.
	if _, err := conn.execOne(ctx, "UPDATE m2 SET amount = 123456789012345678.55 WHERE id = 1"); err != nil {
		t.Fatalf("literal write: %v", err)
	}
	view, err = conn.execOne(ctx, "SELECT amount FROM m2 WHERE id = 1")
	if err != nil {
		t.Fatalf("read back literal: %v", err)
	}
	if view.Rows[0][0] != coerced {
		t.Fatalf("the literal path should lose precision identically: bound=%q literal=%q",
			coerced, view.Rows[0][0])
	}
}

func TestBoundUpdateCellAndPasteRoundTrip(t *testing.T) {
	conn, ctx := boundLiveConn(t)
	up := updateCellStmt("users", "note", "TEXT", "id", "INTEGER", `it's a \ test; --`, "1", "")
	if _, err := conn.execOneArgs(ctx, up.SQL, up.Args...); err != nil {
		t.Fatalf("cell update: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT note FROM users WHERE id = 1")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if view.Rows[0][0] != `it's a \ test; --` {
		t.Fatalf("cell value not verbatim: %q", view.Rows[0][0])
	}

	// The paste path keeps its quoted-identifier contract and binds both sides.
	ps, ok := pasteUpdate("users", "name", "id", `"; DROP TABLE users; --`, "2", "")
	if !ok {
		t.Fatal("paste refused")
	}
	if _, err := conn.execOneArgs(ctx, ps.SQL, ps.Args...); err != nil {
		t.Fatalf("paste update: %v", err)
	}
	view, err = conn.execOne(ctx, "SELECT name FROM users WHERE id = 2")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if view.Rows[0][0] != `"; DROP TABLE users; --` {
		t.Fatalf("pasted value not verbatim: %q", view.Rows[0][0])
	}
}

func TestBoundDisplayKeepsTheOldReviewShape(t *testing.T) {
	// The confirm dialog and the history pane show the FILLED statement, and
	// users read that text. It must look like the SQL the literal path used to
	// generate — same shape, values quoted — even though the run binds.
	up := batchUpdateStmt("items", "name", "TEXT",
		[]dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}},
		[]string{"3"}, "x", "")
	if got := up.display(); got != `UPDATE "items" SET "name" = 'x' WHERE "id" = 3` {
		t.Fatalf("display changed shape: %q", got)
	}
	// A value that itself contains a `?` must not shift the substitution —
	// the naive strings.Replace would keep replacing and corrupt the preview.
	tricky := batchUpdateStmt("items", "name", "TEXT",
		[]dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}},
		[]string{"5"}, "how? why?", "")
	if got := tricky.display(); got != `UPDATE "items" SET "name" = 'how? why?' WHERE "id" = 5` {
		t.Fatalf("a ? in the value shifted the display: %q", got)
	}
}

func TestBoundEncodeRoundTrip(t *testing.T) {
	// The effect key carries JSON: what the worker decodes must equal what the
	// model encoded, or a bound write silently changes type on the way.
	in := []boundStmt{
		{SQL: "INSERT INTO t (a, b, c) VALUES (?, ?, ?)", Args: []dbcore.Value{
			{Kind: dbcore.ValInt, I: -7},
			{Kind: dbcore.ValFloat, F: 3.5},
			{Kind: dbcore.ValText, S: "quote' and \\ backslash and ? mark"},
		}},
		{SQL: "DELETE FROM t WHERE id = ?", Args: []dbcore.Value{{Kind: dbcore.ValNull}}},
	}
	out := decodeBound(encodeBound(in))
	if len(out) != 2 {
		t.Fatalf("statements lost: %+v", out)
	}
	if out[0].SQL != in[0].SQL || len(out[0].Args) != 3 {
		t.Fatalf("first statement changed: %+v", out[0])
	}
	if out[0].Args[0].Kind != dbcore.ValInt || out[0].Args[0].I != -7 {
		t.Fatalf("int round trip: %+v", out[0].Args[0])
	}
	if out[0].Args[1].Kind != dbcore.ValFloat || out[0].Args[1].F != 3.5 {
		t.Fatalf("float round trip: %+v", out[0].Args[1])
	}
	if out[0].Args[2].Kind != dbcore.ValText || out[0].Args[2].S != in[0].Args[2].S {
		t.Fatalf("text round trip: %+v", out[0].Args[2])
	}
	if out[1].Args[0].Kind != dbcore.ValNull {
		t.Fatalf("null round trip: %+v", out[1].Args[0])
	}
	// Empty encodes to "" so an unbound run stays unbound.
	if encodeBound(nil) != "" || decodeBound("") != nil {
		t.Fatal("the empty payload must stay empty")
	}
}

func TestBoundScriptRefusedWithoutWhere(t *testing.T) {
	// The write guard still sees the STRUCTURE of a bound statement: a DELETE
	// with no WHERE is refused outright at level 3, exactly as the text path
	// refused it — binding did not open a hole around the guard.
	m := newTestModel(t)
	m.settings.GuardLevel = 3
	conn, _ := boundLiveConn(t)
	conn.readOnly = false
	m.conns["b"] = conn
	m.activeKey = "b"
	m.runGuardedBound([]boundStmt{{SQL: "DELETE FROM users"}})
	if m.runErr == "" {
		t.Fatal("a keyless bound DELETE was not refused")
	}
}

func TestBoundConfirmCarriesTheBoundPayload(t *testing.T) {
	// Level 1 asks for EVERY write. The dialog shows the filled review text
	// but must carry the bound payload — confirming then executes parameters,
	// never the display text.
	m := newTestModel(t)
	m.settings.GuardLevel = 1
	conn, _ := boundLiveConn(t)
	m.conns["b"] = conn
	m.activeKey = "b"
	stmt := deleteRowStmt("users",
		[]dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}}, []string{"1"}, "")
	m.runGuardedBound([]boundStmt{stmt})
	if !m.confirmOpen {
		t.Fatal("level 1 did not ask")
	}
	if m.qKey.gen != 0 {
		t.Fatal("the run armed before the user confirmed")
	}
	if m.confirmBound == "" {
		t.Fatal("the confirmation lost the bound payload and would run the display text")
	}
	if !strings.Contains(m.confirmStmts, `WHERE "id" = 1`) {
		t.Fatalf("the review text is not the filled form: %q", m.confirmStmts)
	}
	// Confirming executes the parameters.
	m.startBoundRun(decodeBound(m.confirmBound))
	if m.qKey.gen == 0 || m.qKey.bound == "" {
		t.Fatalf("confirm did not arm the bound run: %+v", m.qKey)
	}
	// The executed statement is the template; the key rides as an argument.
	runStmts := decodeBound(m.qKey.bound)
	if len(runStmts) != 1 || runStmts[0].SQL != `DELETE FROM "users" WHERE "id" = ?` {
		t.Fatalf("confirmed run executes the wrong text: %+v", runStmts)
	}
	if len(runStmts[0].Args) != 1 || runStmts[0].Args[0].I != 1 {
		t.Fatalf("the key did not ride as a parameter: %+v", runStmts[0].Args)
	}
}

func TestBoundRunThroughTheModelLands(t *testing.T) {
	// The whole loop: arm through the model, pump the page, the write reaches
	// the database with a hostile value intact.
	m := newTestModel(t)
	driver := open(t, m)
	conn, ctx := boundLiveConn(t)
	m.conns["b"] = conn
	m.activeKey = "b"
	m.settings.GuardLevel = 0 // no confirmation in the test path
	stmt := deleteRowStmt("users",
		[]dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}}, []string{"1"}, "")
	m.runGuardedBound([]boundStmt{stmt})
	settleLong(t, driver, func() bool { return !m.running })
	if m.runErr != "" {
		t.Fatalf("run failed: %s", m.runErr)
	}
	view, err := conn.execOne(ctx, "SELECT id FROM users")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != "2" {
		t.Fatalf("the bound delete did not land: %v", view.Rows)
	}
	// History recorded the review form, not the template.
	h := m.history.filterRecent(5, "")
	if len(h) == 0 || !strings.Contains(h[0].SQL, `WHERE "id" = 1`) {
		t.Fatalf("history lost the readable form: %+v", h)
	}
}
