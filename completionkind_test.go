package main

// completionkind_test.go — each candidate carries its category, so the popup
// can show a glyph: a table, a column, an alias, a function and a keyword are
// different things even when they share a name.

import (
	"testing"
)

func TestCompletionKindsColumnAndKeyword(t *testing.T) {
	cols := []columnInfoLite{{Name: "id", Table: "users"}}
	tables := []string{"users"}
	// At a WHERE caret the candidates are columns first, then keywords.
	got := completeAt("SELECT * FROM users WHERE ", "", tables, cols, map[string]string{}, 30)
	if len(got.Kinds) != len(got.Candidates) {
		t.Fatalf("kinds %d != candidates %d", len(got.Kinds), len(got.Candidates))
	}
	// "id" is a column.
	found := false
	for i, c := range got.Candidates {
		if c == "id" {
			found = true
			if got.Kinds[i] != kindColumn {
				t.Fatalf("id kind = %v", got.Kinds[i])
			}
		}
	}
	if !found {
		t.Fatal("id is missing from the candidates")
	}
	// "AND" is a keyword.
	for i, c := range got.Candidates {
		if c == "AND" && got.Kinds[i] != kindKeyword {
			t.Fatalf("AND kind = %v", got.Kinds[i])
		}
	}
}

func TestCompletionKindsFromTablesAndAliases(t *testing.T) {
	tables := []string{"users", "orders"}
	aliases := map[string]string{"u": "users"}
	// After FROM, catalog tables and statement aliases are both offered,
	// distinguished by their glyph.
	got := completeAt("SELECT * FROM ", "", tables, nil, aliases, 30)
	if len(got.Kinds) != len(got.Candidates) {
		t.Fatalf("kinds %d != candidates %d", len(got.Kinds), len(got.Candidates))
	}
	for i, c := range got.Candidates {
		switch c {
		case "users", "orders":
			if got.Kinds[i] != kindTable {
				t.Fatalf("%s kind = %v, want table", c, got.Kinds[i])
			}
		case "u":
			if got.Kinds[i] != kindAlias {
				t.Fatalf("u kind = %v, want alias", got.Kinds[i])
			}
		}
	}
}

func TestCompletionKindsFunction(t *testing.T) {
	// A function name in the keyword list is a function, not a keyword.
	got := completeAt("SELECT ", "", nil, nil, map[string]string{}, 30)
	for i, c := range got.Candidates {
		if c == "COUNT" {
			if got.Kinds[i] != kindFunction {
				t.Fatalf("COUNT kind = %v, want function", got.Kinds[i])
			}
			return
		}
	}
	t.Fatal("COUNT is missing from the candidates")
}

func TestCompletionKindGlyphsAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range []completionKind{kindColumn, kindTable, kindAlias, kindFunction, kindKeyword} {
		g := k.Glyph()
		if g == "" {
			t.Fatalf("kind %v has no glyph", k)
		}
		if seen[g] {
			t.Fatalf("kind %v reuses glyph %q", k, g)
		}
		seen[g] = true
		if k.Label() == "" {
			t.Fatalf("kind %v has no label", k)
		}
	}
}

func TestCompletionKindsStringRefusal(t *testing.T) {
	// A refusal (inside a string) carries no candidates and no kinds.
	got := completeAt("SELECT 'abc", "", nil, nil, map[string]string{}, 30)
	if len(got.Candidates) != 0 || len(got.Kinds) != 0 {
		t.Fatalf("candidates = %v kinds = %v", got.Candidates, got.Kinds)
	}
}
