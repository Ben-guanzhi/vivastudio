package main

// semanticcomplete_host_test.go — the host side of the caret-aware
// completion: the popup opens for a caret in the middle of a statement, and
// the candidates come from the catalog.
//
// The text is set on the FIELD (what the user sees) and the caret on the
// bound editor (where the user is); the insertion itself is covered by the
// pure-logic tests, which do not depend on the framework's binding.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// completionCatalog gives the model a small catalog, so the completion has
// real table and column names to offer.
func completionCatalog(m *model) {
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "users",
			Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "name", Type: "TEXT"},
			},
		}},
	}}
}

func TestCompleteAtMidStatementOffersColumns(t *testing.T) {
	m := newTestModel(t)
	completionCatalog(m)
	m.query.SetText("SELECT na FROM users WHERE id = 1")
	// The caret sits right after "na" in the SELECT list.
	m.queryEditor.MoveTo(len("SELECT na"), false)

	m.openComplete()
	if !m.completeOpen {
		t.Fatal("the popup did not open for a mid-statement caret")
	}
	found := false
	for _, c := range m.completeOpts {
		if c == "name" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the catalog column is missing from %v", m.completeOpts)
	}
}

func TestCompleteAtCaretAfterFromOffersTables(t *testing.T) {
	m := newTestModel(t)
	completionCatalog(m)
	m.query.SetText("SELECT * FROM us")
	m.queryEditor.MoveTo(m.queryEditor.RuneCount(), false)

	m.openComplete()
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	found := false
	for _, c := range m.completeOpts {
		if c == "users" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the catalog table is missing from %v", m.completeOpts)
	}
}

func TestSplitAtCaretUsesTheEditor(t *testing.T) {
	m := newTestModel(t)
	m.query.SetText("SELECT * FROM users")
	m.queryEditor.MoveTo(7, false)
	before, after := m.splitAtCaret(m.query.Text())
	if before != "SELECT " {
		t.Fatalf("before = %q", before)
	}
	if after != "* FROM users" {
		t.Fatalf("after = %q", after)
	}
	// A caret at the end leaves nothing after.
	m.queryEditor.MoveTo(m.queryEditor.RuneCount(), false)
	before, after = m.splitAtCaret(m.query.Text())
	if before != "SELECT * FROM users" || after != "" {
		t.Fatalf("end split = %q / %q", before, after)
	}
}

func TestCompleteChooseKeepsTextAfterCaret(t *testing.T) {
	m := newTestModel(t)
	completionCatalog(m)
	m.query.SetText("SELECT * FROM users WHERE na")
	m.queryEditor.MoveTo(m.queryEditor.RuneCount(), false)

	m.openComplete()
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	m.completeChoose("name")
	got := m.query.Text()
	if !strings.Contains(got, "WHERE name") {
		t.Fatalf("after choosing, the text is %q", got)
	}
}
