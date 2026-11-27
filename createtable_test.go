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
