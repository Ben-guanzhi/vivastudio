package main

// semanticcomplete_test.go — completion at an arbitrary caret, with the
// semantic context deciding the candidate pool and the text after the caret
// preserved (the difference from trailing-word completion).

import (
	"strings"
	"testing"
)

func testCompletionCatalog() ([]string, []columnInfoLite, map[string]string) {
	return []string{"users", "orders", "products"},
		[]columnInfoLite{
			{Name: "id", Table: "users"},
			{Name: "name", Table: "users"},
			{Name: "email", Table: "users"},
			{Name: "total", Table: "orders"},
		},
		map[string]string{"u": "users", "o": "orders"}
}

func TestCompleteAtContexts(t *testing.T) {
	tables, cols, aliases := testCompletionCatalog()
	cases := []struct {
		before string
		ctx    completionContext
		want   string
	}{
		{"SELECT * FROM ", ctxFrom, "users"},
		{"SELECT * FROM users u JOIN ", ctxFrom, "orders"},
		{"SELECT na FROM users u WHERE u.", ctxAfterDot, "u.name"},
		{"SELECT * FROM users u WHERE ", ctxWhere, "id"},
		{"UPDATE users SET ", ctxAfterSet, "name"},
		// Mid-statement caret: the word AFTER the caret must not be lost.
		{"SELECT id FROM users WHERE na", ctxWhere, "name"},
	}
	for _, tc := range cases {
		got := completeAt(tc.before, "", tables, cols, aliases, 30)
		if got.Context != tc.ctx {
			t.Errorf("%q: context = %v, want %v", tc.before, got.Context, tc.ctx)
		}
		found := false
		for _, c := range got.Candidates {
			if c == tc.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: %q missing from %v", tc.before, tc.want, got.Candidates)
		}
	}
}

func TestCompleteAtPrefixFilters(t *testing.T) {
	tables, cols, aliases := testCompletionCatalog()
	got := completeAt("SELECT * FROM us", "", tables, cols, aliases, 30)
	if got.Prefix != "us" {
		t.Fatalf("prefix = %q", got.Prefix)
	}
	if len(got.Candidates) != 1 || got.Candidates[0] != "users" {
		t.Fatalf("candidates = %v, want only users", got.Candidates)
	}
}

func TestApplyCompletionPreservesTextAfterCaret(t *testing.T) {
	// The caret sits between "na" and "me": completing must replace only the
	// word before it and keep "me" — the LSP-style mid-word case.
	before, after := "SELECT * FROM users WHERE na", "me AND id = 1"
	got, caret := applyCompletion(before, after, "na", "name")
	if !strings.HasPrefix(got, "SELECT * FROM users WHERE name") {
		t.Fatalf("result = %q", got)
	}
	if !strings.HasSuffix(got, "me AND id = 1") {
		t.Fatalf("text after the caret was lost: %q", got)
	}
	if caret != len("SELECT * FROM users WHERE name") {
		t.Fatalf("caret = %d, want %d", caret, len("SELECT * FROM users WHERE name"))
	}
}

func TestApplyCompletionEndOfText(t *testing.T) {
	got, caret := applyCompletion("SELECT * FROM us", "", "us", "users")
	// A trailing space keeps the next word from fusing with the insertion.
	if got != "SELECT * FROM users " || caret != len(got) {
		t.Fatalf("result = %q caret = %d", got, caret)
	}
}

func TestContextAtGeneral(t *testing.T) {
	_, _, aliases := testCompletionCatalog()
	ctx, _ := contextAt("SELECT ", aliases)
	if ctx != ctxSelectList {
		t.Fatalf("SELECT with no table gave %v", ctx)
	}
	ctx, _ = contextAt("", aliases)
	if ctx != ctxGeneral {
		t.Fatalf("empty text gave %v", ctx)
	}
}

func TestDedupeAndCap(t *testing.T) {
	got := dedupe([]string{"b", "a", "B", "a", "c"})
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("dedupe = %v", got)
	}
	tables, cols, aliases := testCompletionCatalog()
	got2 := completeAt("SELECT ", "", tables, cols, aliases, 3)
	if len(got2.Candidates) > 3 {
		t.Fatalf("cap ignored: %v", got2.Candidates)
	}
}
