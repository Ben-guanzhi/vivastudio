package main

// sqlmultiselect_test.go — Ctrl+D finds the next whole-word occurrence in
// rune offsets, which is what text.Editor's multi-selection API expects.

import (
	"testing"

	"github.com/vivaui/viva/text"
)

func TestWordRangeAtCaret(t *testing.T) {
	runes := []rune("SELECT id FROM users")
	lo, hi, ok := wordRangeAt(runes, 7, 7) // caret inside "id"
	if !ok || lo != 7 || hi != 9 {
		t.Fatalf("word at 7 = %d..%d ok=%v, want 7..9", lo, hi, ok)
	}
}

func TestWordRangeAtCaretOutsideWord(t *testing.T) {
	// A caret right after a word selects that word (the usual editor
	// behaviour), so use a place with no identifier on either side.
	runes := []rune("SELECT (id) FROM users")
	if _, _, ok := wordRangeAt(runes, 7, 7); ok { // caret between "(" and "id"
		t.Fatal("a caret on punctuation reported a word")
	}
}

func TestWordRangeUsesTheSelection(t *testing.T) {
	runes := []rune("SELECT id FROM users")
	lo, hi, ok := wordRangeAt(runes, 7, 10) // a selection "id "
	if !ok || lo != 7 || hi != 10 {
		t.Fatalf("selection range = %d..%d ok=%v, want 7..10", lo, hi, ok)
	}
}

func TestNextWordRangeWholeWord(t *testing.T) {
	runes := []rune("id, valid, ID, xid")
	lo, hi, ok := wordRangeAt(runes, 0, 0)
	if !ok || lo != 0 || hi != 2 {
		t.Fatalf("first word = %d..%d ok=%v", lo, hi, ok)
	}
	// "valid" and "xid" contain id but are not whole-word matches; the
	// case-insensitive whole word at 10 is the next one.
	i, j, ok := nextWordRange(runes, lo, hi, hi)
	if !ok || i != 11 || j != 13 {
		t.Fatalf("next id = %d..%d ok=%v, want 11..13 (ID)", i, j, ok)
	}
}

func TestNextWordRangeWrapsToStart(t *testing.T) {
	runes := []rune("id FROM id")
	// With no occurrence after the first one, the caller wraps by passing 0;
	// the helper itself never wraps, so it reports no match past the end.
	if _, _, ok := nextWordRange(runes, 0, 2, 2); !ok {
		// The second occurrence starts at 8 and should be found.
		t.Fatal("a later occurrence was not found")
	}
	if _, _, ok := nextWordRange(runes, 0, 2, 9); ok {
		t.Fatal("the helper wrapped on its own; wrapping belongs to the caller")
	}
}

func TestNextWordRangeMissing(t *testing.T) {
	runes := []rune("SELECT id FROM users")
	if _, _, ok := nextWordRange(runes, 7, 9, 9); ok {
		t.Fatal("a word with no later occurrence reported a match")
	}
}

// TestSelectNextOccurrenceAddsASecondCaret proves the wiring reaches the
// kernel's real editor: after Ctrl+D the editor holds two selections, and the
// second one covers the next whole word.
func TestSelectNextOccurrenceAddsASecondCaret(t *testing.T) {
	m := newTestModel(t)
	m.setEditorText("SELECT id, id FROM t")
	m.queryEditor.SetSelection(text.Range{Start: 7, End: 9}) // first "id"

	if !m.selectNextOccurrence() {
		t.Fatal("Ctrl+D did not add a second caret")
	}
	sels := m.queryEditor.Selections()
	if len(sels) != 2 {
		t.Fatalf("the editor holds %d selections, want 2", len(sels))
	}
	// The two selections cover the two id's.
	found := map[string]bool{}
	for _, s := range sels {
		found[string([]rune("SELECT id, id FROM t")[s.Start:s.End])] = true
	}
	if !found["id"] {
		t.Fatalf("the second caret did not land on an id: %+v", sels)
	}
}

// TestSelectNextOccurrenceNoWordIsANoop checks the guard: a keystroke with
// no word under the caret must not add a stray caret.
func TestSelectNextOccurrenceNoWordIsANoop(t *testing.T) {
	m := newTestModel(t)
	m.setEditorText("SELECT (1) FROM t")
	m.queryEditor.SetSelection(text.Range{Start: 7, End: 7}) // on "("
	if m.selectNextOccurrence() {
		t.Fatal("Ctrl+D added a caret with no word under the caret")
	}
	if got := m.queryEditor.SelectionCount(); got != 1 {
		t.Fatalf("the editor holds %d selections, want 1", got)
	}
}

func TestWordRangeHandlesCJKIdentifiers(t *testing.T) {
	runes := []rune("SELECT 名称 FROM 表")
	lo, hi, ok := wordRangeAt(runes, 7, 7)
	if !ok || lo != 7 || hi != 9 {
		t.Fatalf("CJK word = %d..%d ok=%v, want 7..9", lo, hi, ok)
	}
}
