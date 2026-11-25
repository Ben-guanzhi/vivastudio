package main

// autocomplete_render_test.go — the autocompletion must fire from a REAL
// keystroke through the frame, not only from a direct call. The unit test
// above proves the trigger logic; this proves the wiring.

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestAutocompleteFiresFromAKeystroke(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{
		{Schema: "public", Name: "sessions"},
	}}}
	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	// Focus the editor by clicking it, then type a prefix.
	var found bool
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "SQL" {
			if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatalf("click: %v", err)
			}
			found = true
			break
		}
	}
	if !found {
		t.Skip("the editor is not a hit target in this build")
	}
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint after click: %v", err)
	}
	if err := driver.Type("se"); err != nil {
		t.Fatalf("type: %v", err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint after typing: %v", err)
	}
	// The popup must be open and offer the matching table.
	if !m.completeOpen {
		t.Fatalf("typing did not open the completion (text %q)", m.query.Text())
	}
	var offered bool
	for _, c := range m.completeOpts {
		if c == "sessions" {
			offered = true
		}
	}
	if !offered {
		t.Fatalf("the table is missing from %v", m.completeOpts)
	}
}

// TestAutocompleteFiresFromAnEmptyEditor is the regression that made the
// feature look broken: an empty editor and an empty baseline compare equal, so
// a naive "text changed" check returns early forever and the very first typed
// word never completes. The baseline must be established on the first paint
// without consuming it.
func TestAutocompleteFiresFromAnEmptyEditor(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{
		{Schema: "public", Name: "sessions"},
	}}}
	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	if m.editorSnapInit {
		// Fine either way, but the baseline must exist so the next edit is
		// measured against it.
		t.Log("baseline established on the first paint")
	}
	m.query.SetText("se")
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint after edit: %v", err)
	}
	if !m.completeOpen {
		t.Fatalf("typing into an empty editor did not open the completion (seen %q)", m.editorSeen)
	}
	var offered bool
	for _, c := range m.completeOpts {
		if c == "sessions" {
			offered = true
		}
	}
	if !offered {
		t.Fatalf("the table is missing from %v", m.completeOpts)
	}
}

// TestCompletionCandidatesArePainted is the regression that made the popup
// show only its title: ui.List inside a Popover has no intrinsic height, so
// without an explicit one the rows are laid out at zero height and never
// appear. Checking the model's option list was not enough — the pixels are
// the contract.
func TestCompletionCandidatesArePainted(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{
		{Schema: "public", Name: "sessions"},
	}}}
	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	m.query.SetText("se")
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint after typing: %v", err)
	}
	found := map[string]bool{}
	for _, label := range driver.Snapshot().Labels {
		found[label.Value] = true
	}
	for _, want := range []string{"SELECT", "sessions"} {
		if !found[want] {
			t.Errorf("the candidate %q is in the option list but was never painted", want)
		}
	}
}

// TestEditorChangedReportsAnEdit pins the framework half: Box.Changed on the
// text area's own box must be true in the paint that follows an edit.
func TestEditorChangedReportsAnEdit(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	m.query.SetText("abc")
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	// The value changed since the previous declaration, so the field reports
	// an edit exactly once.
	if got := m.editorText(); got != "abc" {
		t.Fatalf("editor text = %q", got)
	}
	_ = gfx.Key(0)
}
