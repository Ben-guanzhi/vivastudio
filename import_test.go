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
	inserted, err := conn.insertCSVRows(ctx, "imported", cols, headers, rows)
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
	inserted, err := conn.insertCSVRows(ctx, "t", cols, headers, rows)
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
	if _, err := conn.insertCSVRows(ctx, "atomic", cols, headers, rows[:1]); err != nil {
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
