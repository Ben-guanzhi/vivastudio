package main

// createtable_test.go — the new-table wizard's DDL: quoted names, defaults,
// nullability and a single table-level key clause even for composite keys.

import (
	"strings"
	"testing"
)

func TestCreateTableDDL(t *testing.T) {
	draft := []colDraft{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "name", Type: "VARCHAR(64)", Nullable: true},
		{Name: "active", Type: "BOOLEAN", Default: "true"},
	}
	stmt, err := createTableDDL("app", "users", draft, "postgresql")
	if err != nil {
		t.Fatalf("ddl: %v", err)
	}
	for _, want := range []string{
		`CREATE TABLE "app"."users" (`,
		`"id" INTEGER`,
		`"name" VARCHAR(64)`,
		`"active" BOOLEAN NOT NULL DEFAULT 'true'`,
		`PRIMARY KEY ("id")`,
	} {
		if !strings.Contains(stmt, want) {
			t.Errorf("DDL is missing %q:\n%s", want, stmt)
		}
	}
	if strings.Count(stmt, "PRIMARY KEY") != 1 {
		t.Fatalf("one table-level key expected:\n%s", stmt)
	}
}

func TestCreateTableCompositeKey(t *testing.T) {
	draft := []colDraft{
		{Name: "a", Type: "INT", IsPrimaryKey: true},
		{Name: "b", Type: "INT", IsPrimaryKey: true},
	}
	stmt, err := createTableDDL("", "pair", draft, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	// MySQL quotes identifiers with backticks; double quotes there are
	// string literals and a CREATE TABLE "pair" is a syntax error.
	if !strings.Contains(stmt, "PRIMARY KEY (`a`, `b`)") {
		t.Fatalf("composite key wrong:\n%s", stmt)
	}
	if strings.Count(stmt, "PRIMARY KEY") != 1 {
		t.Fatalf("a key per column would be rejected:\n%s", stmt)
	}
}

func TestCreateTableMySQLUsesBackticks(t *testing.T) {
	draft := []colDraft{{Name: "id", Type: "INT", IsPrimaryKey: true}, {Name: "note", Type: "TEXT", Nullable: true}}
	stmt, err := createTableDDL("", "t", draft, "mariadb")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CREATE TABLE `t` (", "`id` INT", "`note` TEXT", "PRIMARY KEY (`id`)"} {
		if !strings.Contains(stmt, want) {
			t.Errorf("MySQL DDL missing %q:\n%s", want, stmt)
		}
	}
	if strings.Contains(stmt, `"`) {
		t.Fatalf("MySQL DDL has a double quote:\n%s", stmt)
	}
}

func TestCreateTableRefusesBadDrafts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		table string
		cols  []colDraft
	}{
		{"empty table name", "", []colDraft{{Name: "id", Type: "INT"}}},
		{"no columns", "t", nil},
		{"empty column name", "t", []colDraft{{Name: "", Type: "INT"}}},
		{"empty type", "t", []colDraft{{Name: "id", Type: ""}}},
		{"duplicate column", "t", []colDraft{{Name: "id", Type: "INT"}, {Name: "ID", Type: "INT"}}},
	} {
		if _, err := createTableDDL("", tc.table, tc.cols, "sqlite"); err == nil {
			t.Errorf("%s was accepted", tc.name)
		}
	}
}

func TestCreateTableNullability(t *testing.T) {
	draft := []colDraft{
		{Name: "a", Type: "INT", Nullable: false},
		{Name: "b", Type: "INT", Nullable: true},
	}
	stmt, err := createTableDDL("", "t", draft, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	// A non-key NOT NULL is explicit; a nullable column says DEFAULT NULL
	// the way designerColumnDef renders it.
	if !strings.Contains(stmt, `"a" INT NOT NULL`) {
		t.Fatalf("NOT NULL missing:\n%s", stmt)
	}
	if strings.Contains(stmt, `"b" INT NOT NULL`) {
		t.Fatalf("nullable column marked NOT NULL:\n%s", stmt)
	}
}

// TestCreateTableClickHouseKeyIsSortingNotUniqueness pins the semantic gap the
// wizard has to disclose, measured on ClickHouse 24.8.14.39
// (docs/dialect-facts.md §6.1). Two halves, because the bug this guards against
// is a silent one:
//
//   - the statement shape: a drafted key becomes MergeTree's ORDER BY, so the
//     key columns land in a sorting key and never in a PRIMARY KEY clause;
//   - the disclosure predicate: the warning shows on ClickHouse when a key is
//     ticked, and nowhere else. Without it the user reads "主键" as a uniqueness
//     guarantee — three rows sharing an id all landed on the live server
//     (total=3, uniqExact(id)=1), where every other engine refuses the rest.
func TestCreateTableClickHouseKeyIsSortingNotUniqueness(t *testing.T) {
	draft := []colDraft{
		{Name: "id", Type: "INT", IsPrimaryKey: true},
		{Name: "note", Type: "TEXT"},
	}
	stmt, err := createTableDDL("", "t", draft, "clickhouse")
	if err != nil {
		t.Fatal(err)
	}
	// The key must reach ORDER BY — that is the only clause ClickHouse consumes
	// for it. A PRIMARY KEY clause here would be a second, redundant source of
	// truth (and CH requires it to be a prefix of the sorting key anyway).
	// ANSI double quotes, not backticks: ClickHouse is in the `"` column of
	// dialect-facts.md §1 (only MySQL/MariaDB use backticks). My first version
	// of this assertion expected backticks and failed — the test caught my
	// assumption, not the code.
	if !strings.Contains(stmt, `ORDER BY "id"`) {
		t.Fatalf("drafted key did not become ORDER BY:\n%s", stmt)
	}
	if strings.Contains(stmt, "PRIMARY KEY") {
		t.Fatalf("ClickHouse got a PRIMARY KEY clause:\n%s", stmt)
	}

	// The disclosure predicate. ClickHouse + a ticked key = warn.
	m := &model{createTableCols: draft}
	if !m.createTableHasKey() {
		t.Fatal("a ticked key was not seen by createTableHasKey")
	}
	// No key ticked = nothing to disclose.
	mNoKey := &model{createTableCols: []colDraft{{Name: "id", Type: "INT"}}}
	if mNoKey.createTableHasKey() {
		t.Fatal("createTableHasKey claims a key on a key-less draft")
	}
	// On every other engine the same draft yields a PRIMARY KEY clause and no
	// ORDER BY: those engines enforce uniqueness, so the disclosure would be
	// wrong there. This is what makes the warning ClickHouse-only rather than a
	// generic caveat — and it is checkable, not a constant.
	for _, kind := range []string{"postgresql", "mysql", "mssql", "sqlite"} {
		other, err := createTableDDL("", "t", draft, kind)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !strings.Contains(other, "PRIMARY KEY") {
			t.Fatalf("%s: expected a real key clause, got:\n%s", kind, other)
		}
		if strings.Contains(other, "ORDER BY") {
			t.Fatalf("%s: sorting key leaked onto an engine that enforces uniqueness:\n%s", kind, other)
		}
	}
}
