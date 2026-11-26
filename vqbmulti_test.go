package main

// vqbmulti_test.go — multiple joins in the visual query builder: every join
// gets its own ON clause, a condition-less join is refused, and the legacy
// single-join fields mirror the first row.

import (
	"strings"
	"testing"
)

func TestVQBMultipleJoinsBuildSQL(t *testing.T) {
	s := vqbState{
		MainTable: "users",
		Joins: []vqbJoin{
			{Table: "orders", On: "users.id = orders.uid"},
			{Table: "profiles", On: "users.id = profiles.user_id"},
		},
	}
	m := newTestModel(t)
	sql, err := m.vqbBuildSQL(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(sql, "JOIN ") != 2 {
		t.Fatalf("expected two JOIN clauses: %q", sql)
	}
	for _, want := range []string{
		`JOIN "orders" ON users.id = orders.uid`,
		`JOIN "profiles" ON users.id = profiles.user_id`,
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q in:\n%s", want, sql)
		}
	}
}

func TestVQBMultiJoinMirrorsFirstIntoLegacyFields(t *testing.T) {
	s := vqbState{MainTable: "users"}
	s.setJoins([]vqbJoin{
		{Table: "orders", On: "a = b"},
		{Table: "profiles", On: "c = d"},
	})
	if s.JoinTable != "orders" || s.JoinOn != "a = b" {
		t.Fatalf("legacy fields = %q / %q", s.JoinTable, s.JoinOn)
	}
	if len(s.allJoins()) != 2 {
		t.Fatalf("allJoins = %v", s.allJoins())
	}
}

func TestVQBMultiJoinMissingConditionRefused(t *testing.T) {
	s := vqbState{
		MainTable: "users",
		Joins: []vqbJoin{
			{Table: "orders", On: "users.id = orders.uid"},
			{Table: "profiles"}, // no ON
		},
	}
	if _, err := newTestModel(t).vqbBuildSQL(s); err == nil {
		t.Fatal("a join without a condition was emitted")
	}
}

func TestVQBAddRemoveJoins(t *testing.T) {
	s := vqbState{MainTable: "users"}
	if !s.addJoin("orders", "a = b") {
		t.Fatal("addJoin refused a valid table")
	}
	if !s.addJoin("profiles", "c = d") {
		t.Fatal("addJoin refused a second table")
	}
	if s.addJoin("ORDERS", "x = y") {
		t.Fatal("addJoin allowed the same table twice")
	}
	if s.addJoin("users", "x = y") {
		t.Fatal("addJoin allowed joining the main table")
	}
	if !s.removeJoin("orders") {
		t.Fatal("removeJoin did not find the table")
	}
	if len(s.allJoins()) != 1 || s.allJoins()[0].Table != "profiles" {
		t.Fatalf("joins after removal = %v", s.allJoins())
	}
	if s.JoinTable != "profiles" {
		t.Fatalf("legacy mirror after removal = %q", s.JoinTable)
	}
}

func TestVQBCanvasLayoutShowsEveryJoin(t *testing.T) {
	s := vqbState{
		MainTable: "users",
		Joins: []vqbJoin{
			{Table: "orders", On: "a = b"},
			{Table: "profiles", On: "c = d"},
		},
	}
	lay := vqbCanvasLayoutOf(s, func(string) []string { return nil })
	if len(lay.Tables) != 3 {
		t.Fatalf("canvas tables = %v, want three boxes", lay.Tables)
	}
	boxes := 0
	for _, n := range lay.Nodes {
		if n.Kind == vqbNodeMain || n.Kind == vqbNodeJoin {
			boxes++
		}
	}
	if boxes != 3 {
		t.Fatalf("canvas boxes = %d, want 3", boxes)
	}
}
