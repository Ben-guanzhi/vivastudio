package main

// checkfk_test.go — the CHECK-constraint editor's DDL: the statement each
// engine needs, and the engines that cannot have one at all.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestCreateCheckDDL(t *testing.T) {
	d := checkDraft{Name: "chk_age", Expression: "age > 0"}
	stmt, err := createCheckDDL("app", "users", d, "postgresql")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	want := `ALTER TABLE "app"."users" ADD CONSTRAINT "chk_age" CHECK (age > 0);`
	if stmt != want {
		t.Fatalf("stmt = %q", stmt)
	}
	// The other engines agree on the shape — each with its own identifier
	// quoting (MySQL backticks, SQL Server brackets, Oracle ANSI): the live
	// servers reject any other spelling (MySQL: ERROR 1064 on doubles).
	for _, c := range []struct{ kind, want string }{
		{"mysql", "ADD CONSTRAINT `chk_age` CHECK (age > 0)"},
		{"mssql", "ADD CONSTRAINT [chk_age] CHECK (age > 0)"},
		{"oracle", `ADD CONSTRAINT "chk_age" CHECK (age > 0)`},
	} {
		stmt, err = createCheckDDL("app", "users", d, c.kind)
		if err != nil {
			t.Fatalf("%s: %v", c.kind, err)
		}
		if !strings.Contains(stmt, c.want) {
			t.Fatalf("%s: %q, want %q", c.kind, stmt, c.want)
		}
	}
}

func TestCreateCheckDDLRefusesAnIncompleteConstraint(t *testing.T) {
	// No name.
	if _, err := createCheckDDL("app", "users", checkDraft{Expression: "a > 0"}, "postgresql"); err == nil {
		t.Fatal("a constraint without a name was accepted")
	}
	// No expression.
	if _, err := createCheckDDL("app", "users", checkDraft{Name: "c"}, "postgresql"); err == nil {
		t.Fatal("a constraint without an expression was accepted")
	}
	// An engine that cannot have one.
	if _, err := createCheckDDL("app", "users", checkDraft{Name: "c", Expression: "a > 0"}, "sqlite"); err == nil {
		t.Fatal("SQLite accepted a CHECK statement")
	}
}

func TestDropCheckDDLSpellsPerEngine(t *testing.T) {
	// MySQL drops it with DROP CHECK.
	got := dropCheckDDL("app", "users", "chk_age", "mysql")
	if !strings.Contains(got, "DROP CHECK") {
		t.Fatalf("mysql: %q", got)
	}
	// The others drop the constraint.
	got = dropCheckDDL("app", "users", "chk_age", "postgresql")
	if !strings.Contains(got, "DROP CONSTRAINT") {
		t.Fatalf("postgres: %q", got)
	}
	// An empty name yields nothing.
	if got := dropCheckDDL("app", "users", "  ", "postgresql"); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

func TestCheckSupported(t *testing.T) {
	for _, kind := range []string{"postgresql", "mysql", "mariadb", "mssql", "oracle"} {
		if !checkSupported(kind) {
			t.Fatalf("%s cannot have CHECK constraints", kind)
		}
	}
	// SQLite keeps its CHECK clauses inside the table definition.
	if checkSupported("sqlite") {
		t.Fatal("SQLite can have CHECK constraints")
	}
}

func TestCheckLabel(t *testing.T) {
	got := checkLabel(dbcore.CheckConstraintInfo{Name: "chk_age", Expression: "age > 0"})
	if got != "chk_age age > 0" {
		t.Fatalf("label = %q", got)
	}
	// A constraint without an expression shows only its name.
	got = checkLabel(dbcore.CheckConstraintInfo{Name: "chk_x"})
	if got != "chk_x" {
		t.Fatalf("label = %q", got)
	}
}
