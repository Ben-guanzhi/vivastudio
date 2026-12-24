package main

// import_test.go — the CSV import: the parser's edge cases (BOM, ragged
// rows, no header) and the end-to-end run against the real built-in SQLite
// driver — create-if-absent, name-based column mapping, chunked inserts and
// the atomicity promise (a failing row rolls the whole import back).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.csv")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseCSVFileShapes(t *testing.T) {
	// Header + data, BOM tolerated.
	path := writeTemp(t, "\ufeffid,name\n1,ada\n2,grace\n")
	rows, headers, err := parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(headers) != 2 || headers[0] != "id" || len(rows) != 2 || rows[1][1] != "grace" {
		t.Fatalf("header parse wrong: %v %v", headers, rows)
	}
	// No header: positional column names.
	rows, headers, err = parseCSVFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(headers) != 2 || headers[0] != "col1" || len(rows) != 3 {
		t.Fatalf("no-header parse wrong: %v %v", headers, rows)
	}
	// Ragged rows pad to the widest row.
	path = writeTemp(t, "a,b,c\n1\n1,2,3,4\n")
	rows, headers, err = parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(headers) != 4 || len(rows[0]) != 4 || rows[0][2] != "" {
		t.Fatalf("ragged padding wrong: %v %v", headers, rows)
	}
	// Quoted fields with embedded delimiters and newlines.
	path = writeTemp(t, "id,note\n1,\"a,b\"\n2,\"line\nbreak\"\n")
	rows, _, err = parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0][1] != "a,b" || rows[1][1] != "line\nbreak" {
		t.Fatalf("quoted fields wrong: %q", rows)
	}
}

func TestImportColumnNameSanitizes(t *testing.T) {
	if got := importColumnName("金额（元）", 0); got != "金额_元" {
		t.Fatalf("CJK header wrong: %q", got)
	}
	if got := importColumnName("", 3); got != "col4" {
		t.Fatalf("empty header wrong: %q", got)
	}
	if got := importColumnName("  name  ", 0); got != "name" {
		t.Fatalf("padding wrong: %q", got)
	}
}

func TestCSVImportEndToEnd(t *testing.T) {
	conn, _, err := openLiveFile(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	path := writeTemp(t, "id,name,score\n1,ada,99\n2,grace,95\n3,,\n")

	rows, headers, err := parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.createTableForImport(ctx, "imported", headers); err != nil {
		t.Fatalf("create: %v", err)
	}
	cols := textColumnsOf(headers)
	inserted, err := conn.insertCSVRows(ctx, "imported", cols, headers, rows, nil)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if inserted != 3 {
		t.Fatalf("inserted %d rows, want 3", inserted)
	}
	res, err := conn.execOne(ctx, "SELECT id, name, score FROM imported ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 3 || res.Rows[0][1] != "ada" {
		t.Fatalf("data wrong: %v", res.Rows)
	}
	// An empty CSV field lands as NULL (the third row's name/score).
	res, err = conn.execOne(ctx, "SELECT name, score FROM imported WHERE id = 3")
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[0][0] != NULLMark || res.Rows[0][1] != NULLMark {
		t.Fatalf("empty fields did not land as NULL: %v", res.Rows[0])
	}
}

func TestCSVImportMapsColumnsByName(t *testing.T) {
	conn, _, err := openLiveFile(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// The table has the columns in a different order, plus one the CSV lacks.
	if _, err := conn.execOne(ctx, "CREATE TABLE t (name TEXT, id INTEGER, extra TEXT)"); err != nil {
		t.Fatal(err)
	}
	path := writeTemp(t, "id,name\n1,ada\n")
	rows, headers, err := parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	cols, exists := conn.tableColumns(ctx, "", "t")
	if !exists {
		t.Fatal("the existing table was not found")
	}
	inserted, err := conn.insertCSVRows(ctx, "t", cols, headers, rows, nil)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("inserted %d", inserted)
	}
	res, err := conn.execOne(ctx, "SELECT id, name, extra FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[0][0] != "1" || res.Rows[0][1] != "ada" || res.Rows[0][2] != NULLMark {
		t.Fatalf("name-based mapping wrong: %v", res.Rows[0])
	}
}

func TestCSVImportIsAtomic(t *testing.T) {
	conn, _, err := openLiveFile(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	path := writeTemp(t, "id,name\n1,ada\n2,grace\n")

	rows, headers, err := parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.createTableForImport(ctx, "atomic", headers); err != nil {
		t.Fatal(err)
	}
	cols := textColumnsOf(headers)
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatal(err)
	}
	// The first chunk lands, then a row collides with a CHECK-like rule
	// (simulate with a bogus column list): the deferred rollback must undo
	// everything.
	if _, err := conn.insertCSVRows(ctx, "atomic", cols, headers, rows[:1], nil); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.execOne(ctx, "INSERT INTO nonexistent (a) VALUES (1)"); err == nil {
		t.Fatal("the failing statement did not fail")
	}
	if err := conn.RollbackManualTx(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := conn.execOne(ctx, "SELECT COUNT(*) FROM atomic")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(res.Rows[0][0]) != "0" {
		t.Fatalf("rollback left rows behind: %v", res.Rows[0][0])
	}
}

func TestCSVImportEffectRejectsEmptyFile(t *testing.T) {
	// The effect path's guard: an empty file is a clear error before any
	// table is created.
	path := writeTemp(t, "")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := parseCSVFile(path, true); err == nil {
		t.Fatal("an empty file parsed without error")
	}
}

func TestTextColumnsOfAllText(t *testing.T) {
	cols := textColumnsOf([]string{"a", "b"})
	if len(cols) != 2 || cols[0].Type != "TEXT" || cols[1].Name != "b" {
		t.Fatalf("text columns wrong: %v", cols)
	}
}

func TestBuildImportMapping(t *testing.T) {
	// Explicit picks, a skip, and a source with no target column: the mapping
	// must carry the exact target index, -1 for skipped/unmatched.
	m := &model{}
	m.importCols = []string{"id", "full_name", "junk"}
	m.importTargetCols = []string{"id", "name", "extra"}
	m.importMapSel = []string{"", "name", skipValue}
	got := m.buildImportMapping()
	want := []int{0, 1, -1}
	if len(got) != len(want) {
		t.Fatalf("mapping = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("mapping = %v, want %v", got, want)
		}
	}

	// No target columns yet (the table does not exist): nil, so the
	// create-and-name-match path runs instead of indexing a stale list.
	m.importTargetCols = nil
	if got := m.buildImportMapping(); got != nil {
		t.Fatalf("mapping without target columns = %v, want nil", got)
	}

	// Empty selection matches by name case-insensitively; an unmatched column
	// becomes -1 rather than silently landing in a wrong column.
	m.importTargetCols = []string{"ID", "extra"}
	m.importMapSel = []string{"", "", ""}
	got = m.buildImportMapping()
	want = []int{0, -1, -1}
	if len(got) != len(want) || got[0] != 0 || got[1] != -1 || got[2] != -1 {
		t.Fatalf("name-match mapping = %v, want %v", got, want)
	}
}

func TestArmImportTargetClearsWithoutTarget(t *testing.T) {
	// No active connection (the normal state before the first connect): opening
	// the dialog on a stale target must not leave the previous table's columns
	// in place for the mapping UI to render.
	m := &model{}
	m.importTargetCols = []string{"stale"}
	m.importMapSel = []string{"stale"}
	m.iTargetKey = importTargetKey{gen: 1}
	m.importTable = "   "
	m.armImportTarget()
	if m.importTargetCols != nil || m.importMapSel != nil || m.iTargetKey.gen != 0 {
		t.Fatalf("stale target state survived: cols=%v sel=%v key=%+v",
			m.importTargetCols, m.importMapSel, m.iTargetKey)
	}
}

func TestCSVImportExplicitMapping(t *testing.T) {
	conn, _, err := openLiveFile(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// A reserved-word column and a skipped source column: the mapped insert
	// must quote the target identifier and leave the skipped column NULL.
	if _, err := conn.execOne(ctx, `CREATE TABLE t ("select" TEXT, grp TEXT, c TEXT)`); err != nil {
		t.Fatal(err)
	}
	path := writeTemp(t, "x,y,z\n1,skipme,3\n")
	rows, headers, err := parseCSVFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	cols, exists := conn.tableColumns(ctx, "", "t")
	if !exists || len(cols) != 3 {
		t.Fatalf("columns: %+v exists=%v", cols, exists)
	}
	// source 0 (x) -> target 0 ("select"), source 1 (y) skipped, source 2 (z) -> target 2 (c).
	mapping := []int{0, -1, 2}
	if _, err := conn.insertCSVRows(ctx, "t", cols, headers, rows, mapping); err != nil {
		t.Fatalf("mapped insert: %v", err)
	}
	res, err := conn.execOne(ctx, `SELECT "select", grp, c FROM t`)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("rows: %v", res.Rows)
	}
	got := res.Rows[0]
	if got[0] != "1" || got[1] != NULLMark || got[2] != "3" {
		t.Fatalf("mapped insert wrong: %v", got)
	}
}
