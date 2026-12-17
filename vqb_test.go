package main

// vqb_test.go — the builder writes SQL: a one-table SELECT, a join that
// carries its condition, quoting per identifier, and the refusals that keep
// a bad build from reaching the console.

import (
	"strings"
	"testing"
)

func TestVQBSingleTableAllColumns(t *testing.T) {
	m := newTestModel(t)
	sql, err := m.vqbBuildSQL(vqbState{MainTable: "users"})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if sql != "SELECT *\nFROM \"users\";" {
		t.Fatalf("sql = %q", sql)
	}
}

func TestVQBQuotedIdentifiersAndColumns(t *testing.T) {
	m := newTestModel(t)
	s := vqbState{
		MainTable:  "public.users",
		Tick:       map[string]bool{"id": true, "name": true},
		TickSource: "public.users",
		Where:      "name <> ''",
		Order:      "id DESC",
	}
	sql, err := m.vqbBuildSQL(s)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	for _, want := range []string{`"public"."users"`, `"id"`, `"name"`, "WHERE name <> ''", "ORDER BY id DESC"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("sql is missing %q:\n%s", want, sql)
		}
	}
}

func TestVQBJoinRequiresItsCondition(t *testing.T) {
	m := newTestModel(t)
	if _, err := m.vqbBuildSQL(vqbState{MainTable: "users", JoinTable: "orders"}); err == nil {
		t.Fatal("a join without a condition built a cross join")
	}
	if _, err := m.vqbBuildSQL(vqbState{MainTable: "users", JoinTable: "orders", JoinOn: "users.id = orders.uid"}); err != nil {
		t.Fatalf("a joined build failed: %v", err)
	}
}

func TestVQBRefusesNoTable(t *testing.T) {
	m := newTestModel(t)
	if _, err := m.vqbBuildSQL(vqbState{}); err == nil {
		t.Fatal("a build without a main table succeeded")
	}
}

func TestVQBQualifiedQuoting(t *testing.T) {
	// The ANSI spelling for the quoting-neutral engines…
	if got := vqbQualified("public.users", "postgres"); got != `"public"."users"` {
		t.Fatalf("qualified = %q", got)
	}
	if got := vqbQualified("order", ""); got != `"order"` {
		t.Fatalf("reserved word = %q", got)
	}
	if got := vqbQualified("order", "mysql"); got != "`order`" {
		t.Fatalf("mysql quoting = %q", got)
	}
	if got := vqbQualified("dbo.orders", "mssql"); got != "[dbo].[orders]" {
		t.Fatalf("mssql quoting = %q", got)
	}
}
