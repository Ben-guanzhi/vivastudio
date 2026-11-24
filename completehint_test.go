package main

// completehint_test.go — the type hints beside the completion candidates. A
// hint must come from the catalog, never be invented: a column the
// navigator has not expanded has no type, and saying so (by saying nothing)
// is honest.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func hintFixture() []columnInfoLite {
	return []columnInfoLite{
		{Name: "id", Table: "users", Type: "INTEGER"},
		{Name: "created_at", Table: "users", Type: "TIMESTAMP", Comment: "记录创建时间"},
		{Name: "name", Table: "users"},
	}
}

func TestHintForColumnCarriesType(t *testing.T) {
	h := hintForCandidate("id", hintFixture(), nil)
	if h.Detail != "INTEGER" {
		t.Fatalf("detail = %q", h.Detail)
	}
	// No comment: the table is the next best thing to say.
	if h.Note != "users" {
		t.Fatalf("note = %q", h.Note)
	}
}

func TestHintForColumnCarriesComment(t *testing.T) {
	h := hintForCandidate("created_at", hintFixture(), nil)
	if h.Detail != "TIMESTAMP" || !strings.Contains(h.Note, "记录创建时间") {
		t.Fatalf("hint = %+v", h)
	}
}

func TestHintForQualifiedColumn(t *testing.T) {
	// The alias-qualified candidates ("u.id") must resolve to the same
	// column as the bare name.
	h := hintForCandidate("u.id", hintFixture(), nil)
	if h.Detail != "INTEGER" {
		t.Fatalf("qualified detail = %q", h.Detail)
	}
}

func TestHintForTable(t *testing.T) {
	h := hintForCandidate("orders", hintFixture(), []string{"orders", "users"})
	if h.Detail != "" {
		t.Fatalf("a table has no type: %+v", h)
	}
	if h.Note != "orders" {
		t.Fatalf("note = %q", h.Note)
	}
}

func TestHintForKeywordIsEmpty(t *testing.T) {
	h := hintForCandidate("SELECT", hintFixture(), []string{"users"})
	if h.Detail != "" || h.Note != "" {
		t.Fatalf("a keyword should say nothing: %+v", h)
	}
}

func TestHintForUnknownColumnIsEmpty(t *testing.T) {
	// A column the catalog does not know: the hint says nothing rather than
	// guessing a type.
	h := hintForCandidate("mystery", hintFixture(), nil)
	if h.Detail != "" {
		t.Fatalf("detail = %q", h.Detail)
	}
}

func TestHintText(t *testing.T) {
	if got := hintText(completionHint{}); got != "" {
		t.Fatalf("empty hint = %q", got)
	}
	if got := hintText(completionHint{Detail: "INTEGER"}); got != "INTEGER" {
		t.Fatalf("detail only = %q", got)
	}
	if got := hintText(completionHint{Detail: "INTEGER", Note: "users"}); !strings.Contains(got, "INTEGER") || !strings.Contains(got, "users") {
		t.Fatalf("both = %q", got)
	}
}

// TestHintsForCandidatesUsesTheCatalog is the wiring: the model's hints come
// from the loaded catalog, so a column's type really shows up.
func TestHintsForCandidatesUsesTheCatalog(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "users",
			Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "email", Type: "TEXT", Comment: "登录邮箱"},
			},
		}},
	}}
	hints := m.hintsFor([]string{"id", "email", "nothing"})
	if len(hints) != 3 {
		t.Fatalf("hints = %v", hints)
	}
	if !strings.Contains(hints[0], "INTEGER") {
		t.Fatalf("id hint = %q", hints[0])
	}
	if !strings.Contains(hints[1], "TEXT") || !strings.Contains(hints[1], "登录邮箱") {
		t.Fatalf("email hint = %q", hints[1])
	}
	if hints[2] != "" {
		t.Fatalf("an unknown candidate should have no hint: %q", hints[2])
	}
}
