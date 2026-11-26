package main

// vqbparse_test.go — loading a SELECT back into the builder. The parser is
// deliberately narrow: it round-trips what the builder emits and refuses
// shapes it cannot represent, rather than showing a silently changed query.

import (
	"strings"
	"testing"
)

func TestVQBParseRoundTrip(t *testing.T) {
	m := newTestModel(t)
	original := vqbState{
		MainTable: "users",
		Tick:      map[string]bool{"users.id": true, "users.name": true},
		Where:     "users.id > 10",
		Order:     "users.name",
	}
	original.setJoins([]vqbJoin{
		{Table: "orders", On: "users.id = orders.uid"},
		{Table: "profiles", On: "users.id = profiles.user_id"},
	})
	sql, err := m.vqbBuildSQL(original)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := vqbParseSelect(sql)
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	got, err := m.vqbBuildSQL(parsed.State)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if got != sql {
		t.Fatalf("round trip changed the SQL:\n%s\n---\n%s", sql, got)
	}
}

func TestVQBParseSelectStarAndSingleJoin(t *testing.T) {
	res, err := vqbParseSelect(`SELECT * FROM "public"."users" JOIN "orders" ON users.id = orders.uid;`)
	if err != nil {
		t.Fatal(err)
	}
	if res.State.MainTable != "public.users" {
		t.Fatalf("main = %q", res.State.MainTable)
	}
	joins := res.State.allJoins()
	if len(joins) != 1 || joins[0].Table != "orders" {
		t.Fatalf("joins = %v", joins)
	}
	if !strings.Contains(joins[0].On, "=") {
		t.Fatalf("ON = %q", joins[0].On)
	}
	if len(res.State.Tick) != 0 {
		t.Fatalf("SELECT * should tick no columns: %v", res.State.Tick)
	}
}

func TestVQBParseRefusesUnsupportedStatements(t *testing.T) {
	cases := []string{
		"",
		"UPDATE users SET x = 1",
		"SELECT * FROM users WHERE id IN (SELECT id FROM orders)",
		"SELECT COUNT(*) FROM users",
		"SELECT a + b FROM users",
		"SELECT * FROM users GROUP BY id",
		"SELECT * FROM users UNION SELECT * FROM orders",
		"SELECT * FROM users JOIN",     // missing table
		"SELECT * FROM users ON x = y", // ON without JOIN
	}
	for _, sql := range cases {
		if _, err := vqbParseSelect(sql); err == nil {
			t.Errorf("%q should be refused", sql)
		}
	}
}

func TestVQBParseKeepsWhereAndOrderVerbatim(t *testing.T) {
	res, err := vqbParseSelect("SELECT users.id FROM users JOIN orders ON users.id = orders.uid WHERE users.name <> '' ORDER BY users.id DESC")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.State.Where, "<> ''") {
		t.Fatalf("WHERE = %q", res.State.Where)
	}
	if !strings.Contains(res.State.Order, "DESC") {
		t.Fatalf("ORDER = %q", res.State.Order)
	}
	if len(res.State.Tick) != 1 || !res.State.Tick["users.id"] {
		t.Fatalf("ticks = %v", res.State.Tick)
	}
}

func TestVQBTokensKeepOperators(t *testing.T) {
	tokens := vqbTokens("users.id <> orders.uid AND x >= 2")
	joined := strings.Join(tokens, " ")
	if !strings.Contains(joined, "<>") || !strings.Contains(joined, ">=") {
		t.Fatalf("tokens = %v", tokens)
	}
}

func TestVQBLoadFromEditor(t *testing.T) {
	m := newTestModel(t)
	m.query.SetText("SELECT users.id FROM users JOIN orders ON users.id = orders.uid WHERE users.id > 1;")
	m.vqbLoadFromEditor()
	if m.vqb.MainTable != "users" {
		t.Fatalf("main = %q", m.vqb.MainTable)
	}
	joins := m.vqb.allJoins()
	if len(joins) != 1 || joins[0].Table != "orders" {
		t.Fatalf("joins = %v", joins)
	}
	if !strings.Contains(m.vqb.Where, "> 1") {
		t.Fatalf("where = %q", m.vqb.Where)
	}
}

func TestVQBLoadFromEditorKeepsStateOnFailure(t *testing.T) {
	m := newTestModel(t)
	m.vqb = vqbState{MainTable: "keep", Tick: map[string]bool{"keep.x": true}}
	m.query.SetText("UPDATE users SET x = 1")
	m.vqbLoadFromEditor()
	if m.vqb.MainTable != "keep" {
		t.Fatalf("a failed load destroyed the builder: %+v", m.vqb)
	}
}

func TestVQBUnquote(t *testing.T) {
	if got := vqbUnquote(`"public"."users"`); got != "public.users" {
		t.Fatalf("unquote = %q", got)
	}
	if got := vqbUnquote("users"); got != "users" {
		t.Fatalf("plain name changed: %q", got)
	}
}
