package main

// findbar_test.go — the find/replace bar and the template picker against a
// real text editor: the caret moves to the match, the replacement lands in
// the text, and the template expands where the caret was.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func findBarModel(t *testing.T) *model {
	t.Helper()
	m := newTestModel(t)
	m.queryEditor = text.NewEditor("")
	m.query.Bind(m.queryEditor)
	return m
}

// setEditorText replaces the editor's whole content, the way the model does
// it (select all, then insert).
func setEditorText(ed *text.Editor, value string) {
	ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	ed.Insert(value)
}

func TestFindNextMovesTheCaretToTheMatch(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "alpha beta alpha")
	m.findText = "alpha"
	m.findIgnoreCase = false

	m.findNext()
	sel := m.queryEditor.Selection()
	if sel.Start != 0 || sel.End != 5 {
		t.Fatalf("selection = %+v", sel)
	}
	// The next match is further along.
	m.findNext()
	sel = m.queryEditor.Selection()
	if sel.Start != 11 || sel.End != 16 {
		t.Fatalf("selection = %+v", sel)
	}
	// The status names the current match.
	if !strings.Contains(m.findMsg, "2/2") {
		t.Fatalf("status = %q", m.findMsg)
	}
}

func TestFindPrevMovesTheCaretBack(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "alpha beta alpha")
	m.findText = "alpha"
	// Start at the second match and step back.
	m.queryEditor.SetSelection(text.Range{Start: 11, End: 16})
	m.findPrev()
	sel := m.queryEditor.Selection()
	if sel.Start != 0 || sel.End != 5 {
		t.Fatalf("selection = %+v", sel)
	}
}

func TestFindNextReportsAMissingNeedle(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "alpha")
	m.findText = "zzz"
	m.findNext()
	if m.findMsg != tr("未找到") {
		t.Fatalf("status = %q", m.findMsg)
	}
}

func TestReplaceCurrentReplacesTheMatchUnderTheCaret(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "alpha beta alpha")
	m.findText = "alpha"
	m.findReplace = "gamma"

	m.replaceCurrent()
	if got := m.queryEditor.String(); got != "gamma beta alpha" {
		t.Fatalf("text = %q", got)
	}
	// The caret sits after the replacement.
	if m.queryEditor.Caret() != 5 {
		t.Fatalf("caret = %d", m.queryEditor.Caret())
	}
}

func TestReplaceEveryReplacesAllMatches(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "alpha beta alpha")
	m.findText = "alpha"
	m.findReplace = "gamma"

	m.replaceEvery()
	if got := m.queryEditor.String(); got != "gamma beta gamma" {
		t.Fatalf("text = %q", got)
	}
	if !strings.Contains(m.findMsg, "2") {
		t.Fatalf("status = %q", m.findMsg)
	}
}

func TestReplaceCurrentIsCaseInsensitiveWhenAsked(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "Alpha alpha")
	m.findText = "alpha"
	m.findReplace = "x"
	m.findIgnoreCase = true

	m.replaceEvery()
	if got := m.queryEditor.String(); got != "x x" {
		t.Fatalf("text = %q", got)
	}
}

func TestOpenFindSeedsTheSelection(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "alpha beta")
	m.queryEditor.SetSelection(text.Range{Start: 6, End: 10})
	m.openFind()
	if !m.findOpen {
		t.Fatal("the find bar did not open")
	}
	if m.findText != "beta" {
		t.Fatalf("find text = %q", m.findText)
	}
}

func TestTemplateExpansionAtTheCaret(t *testing.T) {
	m := findBarModel(t)
	setEditorText(m.queryEditor, "sel ")
	m.tmplIndex = 0 // the SELECT template
	m.tmplValues = []tmplValue{{Name: "columns", Value: "id"}}
	m.applyTemplate()
	got := m.queryEditor.String()
	if !strings.Contains(got, "SELECT id") {
		t.Fatalf("text = %q", got)
	}
	// The prefix is gone: the template replaced it.
	if strings.HasPrefix(got, "sel") {
		t.Fatalf("the prefix survived: %q", got)
	}
}
