package main

// sqlexport_test.go — the SQL-text exporter renders literals the target engine
// reads back UNCHANGED. Whether a backslash inside a quoted string is an escape
// is a dialect fact, verified on live servers (see sqlexport.go's table):
// doubling it unconditionally — the obvious fix — silently changes the stored
// bytes on PostgreSQL, Oracle, SQL Server and SQLite, while NOT doubling it
// makes the statement a syntax error on MySQL and ClickHouse.
//
// So these tests pin both halves: the engines that need doubling, and the
// engines where doubling would be the bug.

import (
	"fmt"
	"strings"
	"testing"
)

// TestExportEscapesBackslashOnlyWhereItIsAnEscape pins the dialect split.
func TestExportEscapesBackslashOnlyWhereItIsAnEscape(t *testing.T) {
	// Verified escaping: live MySQL 8.4 rejected 'tail\' with ERROR 1064, and
	// live ClickHouse 24.8 rejected it as "Single quoted string is not closed".
	for _, d := range []string{"mysql", "mariadb", "clickhouse"} {
		if !exportEscapesBackslash(d) {
			t.Fatalf("%s must double backslash (verified on live servers)", d)
		}
	}
	// Verified literal: live PG 16 (standard_conforming_strings=on) stored
	// 'tail\\' as 6 characters, live Oracle 23 as 6, live MSSQL as 6, and
	// SQLite as 6 — so doubling there is not neutral, it corrupts.
	for _, d := range []string{"sqlite", "postgres", "postgresql", "oracle", "dm", "mssql",
		"duckdb", "trino", ""} {
		if exportEscapesBackslash(d) {
			t.Fatalf("%s must NOT double backslash: it reads \\ literally", d)
		}
	}
}

// TestExportLiteralDialectSplit shows the same value rendered per engine.
func TestExportLiteralDialectSplit(t *testing.T) {
	v := `tail\`
	// MySQL/ClickHouse: doubled, so the server reads back one backslash.
	if got := exportLiteral(v, nil, false, "mysql", true); got != `'tail\\'` {
		t.Fatalf("mysql literal = %s, want 'tail\\\\'", got)
	}
	// Everything else: untouched, because it already means one backslash.
	if got := exportLiteral(v, nil, false, "postgres", false); got != `'tail\'` {
		t.Fatalf("postgres literal = %s, want 'tail\\'", got)
	}
	if got := exportLiteral(v, nil, false, "sqlite", false); got != `'tail\'` {
		t.Fatalf("sqlite literal = %s, want 'tail\\'", got)
	}
	// The quote doubles on every engine (ANSI, and MySQL too).
	if got := exportLiteral("O'Brien", nil, false, "mysql", true); got != `'O''Brien'` {
		t.Fatalf("quote doubling lost: %s", got)
	}
	// A value that is both must survive both rules at once.
	if got := exportLiteral(`it\'s`, nil, false, "mysql", true); got != `'it\\''s'` {
		t.Fatalf("combined escaping = %s", got)
	}
	// The NULL glyph is the keyword, not the string 'NULL'.
	if got := exportLiteral(NULLMark, nil, false, "mysql", true); got != "NULL" {
		t.Fatalf("null glyph = %s", got)
	}
}

// TestExportViewEscapesOverrideIsOneWay pins that a session setting can only
// turn escaping OFF. A hand-made view claiming the opposite must not be able to
// make the exporter corrupt data on an engine that reads \ literally.
func TestExportViewEscapesOverrideIsOneWay(t *testing.T) {
	// MySQL with NO_BACKSLASH_ESCAPES: the dialect says escape, the session says
	// no — the session wins, and the value goes out literally.
	my := &resultView{Columns: []string{"v"}, Rows: [][]string{{`tail\`}}}
	my.Dialect = "mysql"
	my.NoBackslashEscapes = true
	if exportViewEscapes(my) {
		t.Fatal("NO_BACKSLASH_ESCAPES was ignored: this file would store tail\\\\")
	}
	// The same view without the flag does double it.
	my.NoBackslashEscapes = false
	if !exportViewEscapes(my) {
		t.Fatal("plain MySQL lost its doubling")
	}
	// SQLite with the flag wrongly set: the dialect has no escaping to remove,
	// and the flag must not ADD any.
	lite := &resultView{Columns: []string{"v"}, Rows: [][]string{{`tail\`}}}
	lite.Dialect = builtInKind
	lite.NoBackslashEscapes = true
	if exportViewEscapes(lite) {
		t.Fatal("a no-escaping engine cannot gain escaping from a session flag")
	}
	// A view with no connection at all (a test, a hand-made result) reads as
	// ANSI — which is exactly right for the built-in engine.
	bare := &resultView{Columns: []string{"v"}, Rows: [][]string{{`tail\`}}}
	if exportViewEscapes(bare) {
		t.Fatal("an unknown dialect must default to the ANSI reading")
	}
}

// TestExportIdentQuotesPerDialect pins the identifier rule. Quoting is
// unconditional because the app's keyword list is not a reserved-word list (it
// was checked: USER, DESC, ASC, RANGE, INTERVAL, DEFAULT and CHECK are all
// absent from complete.go), and quoting the catalog's own spelling matches the
// name the engine actually holds.
func TestExportIdentQuotesPerDialect(t *testing.T) {
	// MySQL reads "x" as a STRING unless ANSI_QUOTES is on, so it needs backticks.
	if got := exportIdent("order", "mysql"); got != "`order`" {
		t.Fatalf("mysql ident = %s", got)
	}
	if got := exportIdent("users", "mysql"); got != "`users`" {
		t.Fatalf("mysql plain ident = %s", got)
	}
	// SQL Server takes brackets: a live 2022 instance rejected "order" when
	// QUOTED_IDENTIFIER is OFF (sqlcmd's default), and the engine's own Go driver
	// emits brackets for identifiers. An export file must replay through any
	// client, not only one that turns the session option on.
	if got := exportIdent("order", "mssql"); got != "[order]" {
		t.Fatalf("mssql ident = %s", got)
	}
	if got := exportIdent("a]b", "mssql"); got != "[a]]b]" {
		t.Fatalf("mssql ident with a bracket = %s", got)
	}
	// The rest take ANSI double quotes.
	for _, d := range []string{"postgres", builtInKind, "oracle", "clickhouse"} {
		if got := exportIdent("order", d); got != `"order"` {
			t.Fatalf("%s ident = %s", d, got)
		}
	}
	// An embedded quote of the engine's own style must not end the identifier.
	if got := exportIdent("a`b", "mysql"); got != "`a``b`" {
		t.Fatalf("mysql ident with backtick = %s", got)
	}
	if got := exportIdent(`a"b`, "postgres"); got != `"a""b"` {
		t.Fatalf("postgres ident with quote = %s", got)
	}
}

// TestExportBlobLiteralPerDialect pins the binary literal forms. Each was
// verified to land raw bytes on a live server: X'..' on MySQL (5 bytes) and
// ClickHouse, the \x form on PostgreSQL (octet_length 5), 0x.. on MSSQL
// (DATALENGTH 5), HEXTORAW('..') on Oracle (5 bytes).
func TestExportBlobLiteralPerDialect(t *testing.T) {
	b := []byte("Hello")
	cases := []struct {
		dialect string
		want    string
	}{
		{"mysql", "X'48656C6C6F'"},
		{"clickhouse", "X'48656C6C6F'"},
		{builtInKind, "X'48656C6C6F'"},
		{"duckdb", "X'48656C6C6F'"},
		{"postgres", `'\x48656c6c6f'`},
		{"mssql", "0x48656C6C6F"},
		{"oracle", "HEXTORAW('48656C6C6F')"},
	}
	for _, c := range cases {
		if got := exportBlobLiteral(b, c.dialect); got != c.want {
			t.Fatalf("%s blob literal = %s, want %s", c.dialect, got, c.want)
		}
	}
	// Empty bytes are still a value, not NULL.
	if got := exportBlobLiteral(nil, "mysql"); got != "X''" {
		t.Fatalf("empty blob = %s", got)
	}
}

// TestLooksLikeBlobLabel pins the recognition of the grid's display form.
func TestLooksLikeBlobLabel(t *testing.T) {
	yes := []string{"<blob 11 bytes>", "<blob 0 bytes>"}
	no := []string{"<blob bytes>", "<blob x bytes>", "blob 3 bytes", "",
		"<blob 3 bytes", " <blob 3 bytes>", "<blob 3 bytes> ", "1"}
	for _, s := range yes {
		if !looksLikeBlobLabel(s) {
			t.Fatalf("%q is the kernel's own label and was not recognised", s)
		}
	}
	for _, s := range no {
		if looksLikeBlobLabel(s) {
			t.Fatalf("%q is data, not a label", s)
		}
	}
}

// TestSQLOfExportsBlobBytesNotTheLabel is the data-corruption case: the grid
// shows "<blob 5 bytes>", and the export used to write that sentence as the
// value. The bytes are available, so they must be what lands.
func TestSQLOfExportsBlobBytesNotTheLabel(t *testing.T) {
	res := &resultView{
		Columns: []string{"id", "data"},
		Rows:    [][]string{{"1", "<blob 5 bytes>"}},
		Blobs:   map[int][]byte{1: []byte("Hello")}, // row 0, column 1
		Dialect: "mysql",
	}
	got := string(sqlOf(res, "t"))
	if !strings.Contains(got, "X'48656C6C6F'") {
		t.Fatalf("blob exported as: %q", got)
	}
	if strings.Contains(got, "blob 5 bytes") {
		t.Fatalf("the display label leaked into the export: %q", got)
	}
}

// TestSQLOfRefusesLabelWithoutBytes pins the honest fallback. Writing the label
// would export a sentence; writing NULL would drop data the user asked for. The
// file must say which cell could not be written.
func TestSQLOfRefusesLabelWithoutBytes(t *testing.T) {
	res := &resultView{
		Columns: []string{"id", "data"},
		Rows:    [][]string{{"1", "<blob 5 bytes>"}},
	}
	got := string(sqlOf(res, "t"))
	if !strings.Contains(got, "BLOB") {
		t.Fatalf("the gap is silent: %q", got)
	}
	if strings.Contains(got, "<blob 5 bytes>") {
		t.Fatalf("the label was exported as if it were the value: %q", got)
	}
}

// TestSQLOfShape pins the generated statement: quoted identifiers, quoted
// values, NULL for the glyph, one statement per row.
func TestSQLOfShape(t *testing.T) {
	res := &resultView{
		Columns: []string{"id", "name", "note"},
		Rows: [][]string{
			{"1", "a,b", NULLMark},
			{`2`, `say "hi"`, "x"},
		},
	}
	got := string(sqlOf(res, "t"))
	want := `INSERT INTO "t" ("id", "name", "note") VALUES ('1', 'a,b', NULL);` + "\n" +
		`INSERT INTO "t" ("id", "name", "note") VALUES ('2', 'say "hi"', 'x');` + "\n"
	if got != want {
		t.Fatalf("export shape:\n got %q\nwant %q", got, want)
	}
	// A nil result is empty output, not a panic.
	if sqlOf(nil, "t") != nil {
		t.Fatal("a nil view must export nothing")
	}
	// No table name still means a usable one.
	one := &resultView{Columns: []string{"a"}, Rows: [][]string{{"1"}}}
	if !strings.Contains(string(sqlOf(one, "")), `INSERT INTO "exported"`) {
		t.Fatal("the fallback table name is gone")
	}
	// A short row reads as an empty cell rather than dropping a placeholder, so
	// the value count still matches the column count.
	short := &resultView{Columns: []string{"a", "b"}, Rows: [][]string{{"1"}}}
	if !strings.Contains(string(sqlOf(short, "t")), "VALUES ('1', '')") {
		t.Fatalf("short row: %q", string(sqlOf(short, "t")))
	}
}

// TestSQLOfReservedNamesIsReplayable is the defect the quoting fixes: a table or
// column named with a reserved word used to produce a file that could not be
// replayed. Verified on live SQLite, where CREATE TABLE order (select INTEGER)
// fails with `near "order": syntax error`.
func TestSQLOfReservedNamesIsReplayable(t *testing.T) {
	res := &resultView{Columns: []string{"order"}, Rows: [][]string{{"1"}}}
	res.Dialect = builtInKind
	got := string(sqlOf(res, "select"))
	if !strings.Contains(got, `INSERT INTO "select" ("order")`) {
		t.Fatalf("reserved names not quoted: %q", got)
	}
	// On MySQL the same names take backticks.
	res.Dialect = "mysql"
	got = string(sqlOf(res, "select"))
	if !strings.Contains(got, "INSERT INTO `select` (`order`)") {
		t.Fatalf("mysql reserved names: %q", got)
	}
}

// TestSQLOfHostileValueStaysDataPerDialect is the point of the whole file: one
// value, exported for each engine, must read back as itself on that engine.
func TestSQLOfHostileValueStaysDataPerDialect(t *testing.T) {
	hostile := `evil\'); DROP TABLE items; --`
	cases := []struct {
		dialect string
		want    string
		why     string
	}{
		{"mysql", `'evil\\''); DROP TABLE items; --'`,
			"backslash doubled so the quote is not swallowed"},
		{"clickhouse", `'evil\\''); DROP TABLE items; --'`,
			"same escape rule as MySQL"},
		{"postgres", `'evil\''); DROP TABLE items; --'`,
			"backslash literal: doubling would store two"},
		{builtInKind, `'evil\''); DROP TABLE items; --'`,
			"SQLite reads it literally too"},
		{"oracle", `'evil\''); DROP TABLE items; --'`, "Oracle reads it literally"},
		{"mssql", `'evil\''); DROP TABLE items; --'`, "MSSQL reads it literally"},
	}
	for _, c := range cases {
		res := &resultView{Columns: []string{"name"}, Rows: [][]string{{hostile}}}
		res.Dialect = c.dialect
		got := string(sqlOf(res, "items"))
		if !strings.Contains(got, c.want) {
			t.Fatalf("%s (%s):\n got %q\nwant %s", c.dialect, c.why, got, c.want)
		}
		// Exactly one statement per row: a value that could terminate the
		// literal would produce a second one.
		if n := strings.Count(got, "INSERT INTO"); n != 1 {
			t.Fatalf("%s: the value split the statement (%d INSERTs): %q", c.dialect, n, got)
		}
	}
}

// TestSQLOfCarriesDialectThroughProjection guards the copy path: an export of
// only the visible columns still has to escape for the engine the data came
// from, or a MySQL export of a hidden-column view loses its doubling.
func TestSQLOfCarriesDialectThroughProjection(t *testing.T) {
	res := &resultView{
		Columns: []string{"id", "v"},
		Rows:    [][]string{{"1", `tail\`}},
		Dialect: "mysql",
	}
	proj := projectResultColumns(res, []int{1})
	if proj.Dialect != "mysql" {
		t.Fatalf("projection lost the dialect: %q", proj.Dialect)
	}
	got := string(sqlOf(proj, "t"))
	if !strings.Contains(got, `'tail\\'`) {
		t.Fatalf("projected MySQL export lost its doubling: %q", got)
	}
}

// TestSQLOfRoundTripsOnSQLite replays the generated file through the built-in
// engine: what the exporter writes for SQLite must store what the grid showed,
// including a value carrying a quote, a backslash and a statement separator.
func TestSQLOfRoundTripsOnSQLite(t *testing.T) {
	conn, ctx := boundLiveConn(t)
	if _, err := conn.execOne(ctx,
		`CREATE TABLE "order" ("select" TEXT, note TEXT)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	values := []string{`it\'s; -- done`, `tail\`, NULLMark, "多字节 ✓"}
	for _, v := range values {
		res := &resultView{
			Columns: []string{"select", "note"},
			Rows:    [][]string{{v, "keep"}},
			Dialect: conn.dialectName(),
		}
		script := string(sqlOf(res, "order"))
		if _, _, err := conn.runScript(ctx, script); err != nil {
			t.Fatalf("replay of %q: %v\nscript: %s", v, err, script)
		}
	}
	view, err := conn.execOne(ctx, `SELECT "select" FROM "order" ORDER BY rowid`)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != len(values) {
		t.Fatalf("rows = %d, want %d: %v", len(view.Rows), len(values), view.Rows)
	}
	for i, want := range values {
		if want == NULLMark {
			if view.Rows[i][0] != NULLMark {
				t.Fatalf("row %d: the NULL glyph became %q", i, view.Rows[i][0])
			}
			continue
		}
		if view.Rows[i][0] != want {
			t.Fatalf("row %d: stored %q, want %q", i, view.Rows[i][0], want)
		}
	}
}

// TestSQLOfBlobRoundTripsOnSQLite proves the binary literal is not decoration:
// the bytes land as the bytes that were shown, NUL and backslash included.
func TestSQLOfBlobRoundTripsOnSQLite(t *testing.T) {
	conn, ctx := boundLiveConn(t)
	if _, err := conn.execOne(ctx, "CREATE TABLE pics (id INTEGER PRIMARY KEY, data BLOB)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	raw := []byte{0x00, 0x01, 'A', '\'', '\\', 0xff}
	wantHex := fmt.Sprintf("%X", raw)
	res := &resultView{
		Columns: []string{"id", "data"},
		Rows:    [][]string{{"1", "<blob 6 bytes>"}},
		Blobs:   map[int][]byte{1: raw},
		Dialect: conn.dialectName(),
	}
	if _, _, err := conn.runScript(ctx, string(sqlOf(res, "pics"))); err != nil {
		t.Fatalf("replay: %v", err)
	}
	// The grid renders a BLOB as a label, so the assertion is on the bytes the
	// server holds: same length, same hex.
	v, err := conn.execOne(ctx, "SELECT HEX(data), LENGTH(data) FROM pics WHERE id = 1")
	if err != nil {
		t.Fatalf("hex read: %v", err)
	}
	if len(v.Rows) != 1 {
		t.Fatalf("row missing: %v", v.Rows)
	}
	if v.Rows[0][0] != wantHex {
		t.Fatalf("stored hex = %s, want %s", v.Rows[0][0], wantHex)
	}
	if v.Rows[0][1] != "6" {
		t.Fatalf("stored %s bytes, want 6", v.Rows[0][1])
	}
}
