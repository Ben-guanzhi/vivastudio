package main

// sqlexport_live_test.go — 铁律三: the exporter's OWN output is replayed against
// real servers. The dialect table in sqlexport.go came from live probes; this
// closes the loop by feeding each engine what sqlOf emits and comparing the
// stored bytes, so an escaping or identifier rule that is wrong for that engine
// fails a test instead of corrupting a user's export.
//
// Two fixtures, because one column cannot hold both kinds: text values go to a
// text column, and a BLOB goes to a binary column. Mixing them would test the
// engine's own coercion (PostgreSQL reads a text literal as bytea in its escape
// format) rather than the exporter.
//
// Gated like the repo's other live work (live_engines_test.go): it needs a
// server, so it skips without one. TestExportScriptsAreWellFormed always runs and
// logs each dialect's script in full, so the exact bytes are available to replay
// by hand against an engine this machine cannot reach.
//
//	VIVASTUDIO_LIVE_MYSQL='root:dbcore@tcp(127.0.0.1:53306)/dbcore'
//	VIVASTUDIO_LIVE_PG='postgres://postgres:dbcore@127.0.0.1:55432/dbcore'

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// textHostileValues are the rows a literal renderer must not break on: a
// trailing backslash (MySQL/ClickHouse swallow the closing quote), a quote plus
// a statement separator (the injection shape), both together, the NULL glyph,
// and a multi-byte value.
var textHostileValues = []string{
	`tail\`,
	`evil'); DROP TABLE zz_exp; --`,
	`both\'; --`,
	NULLMark,
	"多字节 ✓",
}

// exportTextFixture is the text half: one column, one row per hostile value.
func exportTextFixture(dialect string) *resultView {
	rows := make([][]string, len(textHostileValues))
	for i, v := range textHostileValues {
		rows[i] = []string{fmt.Sprint(i + 1), v}
	}
	return &resultView{Columns: []string{"id", "v"}, Rows: rows, Dialect: dialect}
}

// exportBlobFixture is the binary half: the grid's label text plus the bytes it
// stands for, which is exactly what a browsed BLOB column hands the exporter.
func exportBlobFixture(dialect string) *resultView {
	raw := []byte{0x00, 0x01, 'A', '\'', '\\', 0xff}
	return &resultView{
		Columns: []string{"id", "data"},
		Rows:    [][]string{{"1", fmt.Sprintf("<blob %d bytes>", len(raw))}},
		Blobs:   map[int][]byte{1: raw},
		Dialect: dialect,
	}
}

// exportExpectedHex is what each text row must read back as, in hex, so the
// comparison does not depend on how the grid renders control bytes.
func exportExpectedHex() []string {
	out := make([]string, len(textHostileValues))
	for i, v := range textHostileValues {
		if v == NULLMark {
			out[i] = ""
			continue
		}
		out[i] = fmt.Sprintf("%X", v)
	}
	return out
}

// TestExportScriptsAreWellFormed pins the generated shape per dialect. It always
// runs (no server needed) and writes each script to the test's own temp dir, so
// a reviewer can replay one by hand against an engine this machine cannot
// reach; the path is logged rather than left in the repo.
func TestExportScriptsAreWellFormed(t *testing.T) {
	dir := t.TempDir()
	// Identifier style per engine, each verified live: MySQL needs backticks (it
	// reads "x" as a string unless ANSI_QUOTES is set), SQL Server needs brackets
	// (a live 2022 rejected "order" with QUOTED_IDENTIFIER OFF, sqlcmd's default),
	// PostgreSQL and ClickHouse take ANSI double quotes (a live CH accepted
	// "order" as both an alias and a column name).
	cases := []struct {
		dialect, file, ident, blob string
		doubles                    bool
	}{
		{"mysql", "export_probe_mysql.sql", "`zz_exp`", "X'000141275CFF'", true},
		{"postgresql", "export_probe_pg.sql", `"zz_exp"`, `'\x000141275cff'`, false},
		{"mssql", "export_probe_mssql.sql", "[zz_exp]", "0x000141275CFF", false},
		{"clickhouse", "export_probe_ch.sql", `"zz_exp"`, "X'000141275CFF'", true},
	}
	for _, c := range cases {
		text := string(sqlOf(exportTextFixture(c.dialect), "zz_exp"))
		binary := string(sqlOf(exportBlobFixture(c.dialect), "zz_blob"))
		if !strings.Contains(text, c.ident) {
			t.Fatalf("%s: identifier style wrong:\n%s", c.dialect, text)
		}
		if !strings.Contains(binary, c.blob) {
			t.Fatalf("%s: blob literal wrong:\n%s", c.dialect, binary)
		}
		// The backslash rule, in both directions.
		if c.doubles && !strings.Contains(text, `'tail\\'`) {
			t.Fatalf("%s: a backslash value must be doubled:\n%s", c.dialect, text)
		}
		if !c.doubles && !strings.Contains(text, `'tail\'`) {
			t.Fatalf("%s: doubling here would change the stored bytes:\n%s", c.dialect, text)
		}
		// One statement per row. A value that escaped its literal would change
		// the count, which is exactly how an injection lands.
		if n := strings.Count(text, "INSERT INTO"); n != len(textHostileValues) {
			t.Fatalf("%s: %d INSERTs for %d rows:\n%s", c.dialect, n, len(textHostileValues), text)
		}
		for _, line := range strings.Split(text, "\n") {
			if line != "" && !strings.HasSuffix(line, ");") {
				t.Fatalf("%s: line does not close a statement: %q", c.dialect, line)
			}
		}
		// Written to the test's own temp dir (never the repo) and logged in
		// full: the log is the artifact, the file is only a convenience for
		// piping into a client during the run.
		script := "-- text rows\n" + text + "\n-- blob row (needs a binary column)\n" + binary
		path := filepath.Join(dir, c.file)
		if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		t.Logf("%s script (%s):\n%s", c.dialect, path, script)
	}
}

// replayAndCompare feeds one generated script to a live connection and compares
// the stored bytes. createSQL is the engine's own DDL for the text table.
func replayAndCompare(t *testing.T, conn *dbConn, dialect, createSQL, script string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = conn.execOne(ctx, "DROP TABLE IF EXISTS zz_exp")
	defer func() { _, _ = conn.execOne(context.Background(), "DROP TABLE IF EXISTS zz_exp") }()
	if _, err := conn.execOne(ctx, createSQL); err != nil {
		t.Fatalf("%s: create: %v", dialect, err)
	}
	if _, _, err := conn.runScript(ctx, script); err != nil {
		t.Fatalf("%s: replay of the generated script failed: %v\n%s", dialect, err, script)
	}
	// HEX of the stored value is the byte-level answer; PostgreSQL spells the
	// function differently, so both spellings are tried.
	var view *resultView
	for _, q := range []string{
		"SELECT id, HEX(v) FROM zz_exp ORDER BY id",
		"SELECT id, encode(convert_to(v,'UTF8'),'hex') FROM zz_exp ORDER BY id",
		"SELECT id, CONVERT(varchar(200), v, 2) FROM zz_exp ORDER BY id", // MSSQL
		"SELECT id, RAWTOHEX(v) FROM zz_exp ORDER BY id",                 // Oracle / DM8
	} {
		var err error
		view, err = conn.execOne(ctx, q)
		if err == nil {
			break
		}
	}
	if view == nil {
		t.Fatalf("%s: read back failed on all hex spellings", dialect)
	}
	want := exportExpectedHex()
	if len(view.Rows) != len(want) {
		t.Fatalf("%s: rows = %d, want %d: %v", dialect, len(view.Rows), len(want), view.Rows)
	}
	for i, row := range view.Rows {
		if want[i] == "" {
			if row[1] != NULLMark && !strings.EqualFold(row[1], "NULL") {
				t.Fatalf("%s: row %d expected NULL, got %q", dialect, i+1, row[1])
			}
			continue
		}
		if !strings.EqualFold(row[1], want[i]) {
			t.Fatalf("%s: row %d stored %s, want %s\nscript:\n%s",
				dialect, i+1, row[1], want[i], script)
		}
	}
	// The injected DROP never ran: the table is still there, with every row.
	count, err := conn.execOne(ctx, "SELECT COUNT(*) FROM zz_exp")
	if err != nil {
		t.Fatalf("%s: the table was dropped by its own data: %v", dialect, err)
	}
	if len(count.Rows) == 0 || count.Rows[0][0] != fmt.Sprint(len(want)) {
		t.Fatalf("%s: row count = %v, want %d", dialect, count.Rows, len(want))
	}
}

func TestExportLiveMySQL(t *testing.T) {
	conn := liveOpen(t, "VIVASTUDIO_LIVE_MYSQL", "mysql")
	dialect := conn.dialectName()
	script := string(sqlOf(exportTextFixture(dialect), "zz_exp"))
	// A default 8.4 session escapes backslashes; the connect-time read is what
	// decides, so print it rather than trusting the constant.
	t.Logf("mysql dialect=%q escapes=%v", dialect, exportViewEscapes(&resultView{Dialect: dialect}))
	replayAndCompare(t, conn, "mysql",
		"CREATE TABLE zz_exp (id INT PRIMARY KEY, v TEXT)", script)
}

func TestExportLivePostgres(t *testing.T) {
	conn := liveOpen(t, "VIVASTUDIO_LIVE_PG", "postgresql")
	dialect := conn.dialectName()
	script := string(sqlOf(exportTextFixture(dialect), "zz_exp"))
	t.Logf("pg dialect=%q escapes=%v", dialect, exportViewEscapes(&resultView{Dialect: dialect}))
	replayAndCompare(t, conn, "postgresql",
		"CREATE TABLE zz_exp (id int PRIMARY KEY, v text)", script)
}

// TestExportLiveMySQLNoBackslashEscapes proves the session override is honoured:
// with NO_BACKSLASH_ESCAPES the same value must go out UNDOUBLED and still land
// as one backslash. This is the case a dialect constant alone would get wrong.
func TestExportLiveMySQLNoBackslashEscapes(t *testing.T) {
	conn := liveOpen(t, "VIVASTUDIO_LIVE_MYSQL", "mysql")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := conn.execOne(ctx,
		"SET SESSION sql_mode = CONCAT(@@sql_mode, ',NO_BACKSLASH_ESCAPES')"); err != nil {
		t.Fatalf("set mode: %v", err)
	}
	res := exportTextFixture("mysql")
	res.NoBackslashEscapes = true // what the connect-time read would have found
	if exportViewEscapes(res) {
		t.Fatal("the view still asks for doubling despite the session flag")
	}
	script := string(sqlOf(res, "zz_exp"))
	if strings.Contains(script, `'tail\\'`) {
		t.Fatalf("the value was doubled anyway:\n%s", script)
	}
	replayAndCompare(t, conn, "mysql (NO_BACKSLASH_ESCAPES)",
		"CREATE TABLE zz_exp (id INT PRIMARY KEY, v TEXT)", script)
}

// TestExportLiveBlobRoundTrip sends the binary literal to a binary column and
// reads the bytes back: the label must never be what lands.
func TestExportLiveBlobRoundTrip(t *testing.T) {
	cases := []struct {
		env, kind, create, read string
	}{
		// The column is named as the fixture names it: the generated INSERT
		// carries the catalog's own column name, quoted for the engine.
		{"VIVASTUDIO_LIVE_MYSQL", "mysql",
			"CREATE TABLE zz_blob (id INT PRIMARY KEY, data BLOB)",
			"SELECT id, HEX(`data`) FROM zz_blob"},
		{"VIVASTUDIO_LIVE_PG", "postgresql",
			"CREATE TABLE zz_blob (id int PRIMARY KEY, data bytea)",
			"SELECT id, encode(data,'hex') FROM zz_blob"},
	}
	want := fmt.Sprintf("%X", []byte{0x00, 0x01, 'A', '\'', '\\', 0xff})
	for _, c := range cases {
		conn := liveOpen(t, c.env, c.kind)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if _, err := conn.execOne(ctx, "DROP TABLE IF EXISTS zz_blob"); err != nil {
			t.Fatalf("%s: drop: %v", c.kind, err)
		}
		if _, err := conn.execOne(ctx, c.create); err != nil {
			t.Fatalf("%s: create: %v", c.kind, err)
		}
		dialect := conn.dialectName()
		script := string(sqlOf(exportBlobFixture(dialect), "zz_blob"))
		if _, _, err := conn.runScript(ctx, script); err != nil {
			t.Fatalf("%s: blob replay: %v\n%s", c.kind, err, script)
		}
		view, err := conn.execOne(ctx, c.read)
		if err != nil {
			t.Fatalf("%s: read: %v", c.kind, err)
		}
		if len(view.Rows) != 1 || !strings.EqualFold(view.Rows[0][1], want) {
			t.Fatalf("%s: stored %v, want %s\nscript:\n%s", c.kind, view.Rows, want, script)
		}
		if _, err := conn.execOne(context.Background(), "DROP TABLE IF EXISTS zz_blob"); err != nil {
			t.Fatalf("%s: cleanup: %v", c.kind, err)
		}
		cancel()
	}
}
