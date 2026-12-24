package main

// rows_test.go — the data tab's row-level DML: the INSERT built from the
// add-row dialog, the DELETE keyed off the selected rows' primary key, and
// the literal rendering both depend on. The statements ride the guarded
// editor path, so the assertions read the query key (or the confirm dialog)
// exactly as a user-triggered editor run would land.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestSQLLiteralRendering(t *testing.T) {
	cases := []struct {
		text, colType, want string
	}{
		{NULLMark, "text", "NULL"},
		{"42", "INTEGER", "42"},
		{"42", "text", "'42'"},            // a text column keeps its string
		{"3.14", "REAL", "3.14"},          // float stays bare
		{"1e9", "DOUBLE", "1e9"},          // scientific floats parse
		{"abc", "INTEGER", "'abc'"},       // non-numeric falls back to string
		{"o'brien", "text", "'o''brien'"}, // quote escaped
		{"", "text", "''"},                // empty string is a string
	}
	for _, c := range cases {
		if got := sqlLiteral(c.text, c.colType); got != c.want {
			t.Fatalf("sqlLiteral(%q, %q) = %q, want %q", c.text, c.colType, got, c.want)
		}
	}
}

func TestInsertRowBuildsGuardedInsert(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	m.conns["x"] = &dbConn{Profile: connProfile{Name: "x", Kind: builtInKind}}
	m.activeKey = "x"
	m.browseTable = "users"
	m.insertOpen = true
	m.insertCols = []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "name", Type: "text"},
		{Name: "note", Type: "text", Nullable: true},
	}
	m.insertTexts = []string{"7", "ada", ""} // note omitted → default
	m.commitInsertRow()
	if m.insertOpen {
		t.Fatal("a valid insert left the dialog open")
	}
	if m.qKey.gen == 0 {
		t.Fatalf("insert did not arm the run: guard level %d", m.settings.GuardLevel)
	}
	if !strings.Contains(m.qKey.sql, `INSERT INTO "users" ("id", "name") VALUES (7, 'ada')`) {
		t.Fatalf("insert wrong: %q", m.qKey.sql)
	}
	// Empty everything: refused inline, nothing armed.
	m.gen = 0
	m.qKey.gen = 0
	m.insertOpen = true
	m.insertTexts = []string{"", "", ""}
	m.commitInsertRow()
	if m.insertErr == "" || m.qKey.gen != 0 {
		t.Fatal("an all-empty insert was armed or not reported")
	}
	// The NULL glyph writes an explicit NULL.
	m.insertOpen = true
	m.insertTexts = []string{"8", NULLMark, NULLMark}
	m.commitInsertRow()
	if !strings.Contains(m.qKey.sql, "NULL, NULL") {
		t.Fatalf("NULL glyph not rendered: %q", m.qKey.sql)
	}
}

func TestDeleteSelectedRowsKeysOffThePK(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	m.conns["x"] = &dbConn{Profile: connProfile{Name: "x", Kind: builtInKind}}
	m.activeKey = "x"
	m.browseTable = "users"
	m.browseData = &resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "a"}, {"2", "b"}, {"3", "c"}},
	}
	// The tree's column cache provides the PK — WITH its declared type, so the
	// key binds as a number (the old builder forced "int" for every key; the
	// catalog type is the honest source, and a text PK must bind as text).
	m.schemas = []schemaNode{{
		Name: "",
		Tables: []tableNode{{
			Schema: "", Name: "users",
			Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}, {Name: "name"}},
		}},
	}}
	m.browseGrid.Select(1) // row "2"
	m.deleteSelectedRows()
	if m.qKey.gen == 0 {
		t.Fatal("delete did not arm the run")
	}
	if !strings.Contains(m.qKey.sql, `DELETE FROM "users" WHERE "id" = 2;`) {
		t.Fatalf("delete wrong: %q", m.qKey.sql)
	}
	// The executed payload is the parameterized form, not the review text.
	bound := decodeBound(m.qKey.bound)
	if len(bound) != 1 || bound[0].SQL != `DELETE FROM "users" WHERE "id" = ?` {
		t.Fatalf("delete not parameterized: %q", m.qKey.bound)
	}
	// A table without a PK refuses up front.
	m.schemas = []schemaNode{{
		Name: "",
		Tables: []tableNode{{
			Schema: "", Name: "users",
			Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "name"}},
		}},
	}}
	m.qKey.gen = 0
	m.deleteSelectedRows()
	if m.qKey.gen != 0 {
		t.Fatal("a keyless delete was armed")
	}
}

func TestDeleteMultipleRowsJoinsStatements(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	m.conns["x"] = &dbConn{Profile: connProfile{Name: "x", Kind: builtInKind}}
	m.activeKey = "x"
	m.browseTable = "users"
	m.browseData = &resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "a"}, {"2", "b"}, {"3", "c"}},
	}
	m.schemas = []schemaNode{{
		Name: "",
		Tables: []tableNode{{
			Schema: "", Name: "users",
			Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}, {Name: "name"}},
		}},
	}}
	m.multiRows = map[int]bool{0: true, 2: true}
	m.deleteSelectedRows()
	if !strings.Contains(m.qKey.sql, `"id" = 1;`) || !strings.Contains(m.qKey.sql, `"id" = 3;`) {
		t.Fatalf("multi-delete wrong: %q", m.qKey.sql)
	}
	if strings.Contains(m.qKey.sql, `"id" = 2;`) {
		t.Fatalf("unselected row was deleted: %q", m.qKey.sql)
	}
	// Each DELETE carries its own bound key — two statements, two parameters.
	bound := decodeBound(m.qKey.bound)
	if len(bound) != 2 || strings.Count(bound[0].SQL+`\n`+bound[1].SQL, `WHERE "id" = ?`) != 2 {
		t.Fatalf("multi-delete not parameterized per row: %q", m.qKey.bound)
	}
}
