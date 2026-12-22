package main

// completion_keys_test.go — DBeaver-style keyboard completion: the popup
// takes the focus, the first row is selected, arrows move the choice, Enter
// applies it and closes the popup.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func completionModel(t *testing.T) (*model, *app.Driver) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{
		{Schema: "public", Name: "sessions"},
		{Schema: "public", Name: "settings"},
	}}}
	return m, open(t, m)
}

func TestCompletionSelectsFirstRowByDefault(t *testing.T) {
	m, driver := completionModel(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	m.query.SetText("se")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	if got := m.completeList.Selected(); got != 0 {
		t.Fatalf("the first row is not selected: %d", got)
	}
}

func TestCompletionArrowKeysMoveTheChoice(t *testing.T) {
	m, driver := completionModel(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Focus the editor with a real click: a programmatic SetText does not
	// move the platform focus, and the key route only reaches a focused field.
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "SQL" {
			if err := driver.Click(hit.Bounds.X+5, hit.Bounds.Y+5); err != nil {
				t.Fatalf("click: %v", err)
			}
			break
		}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("se"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := m.completeList.Selected(); got <= 0 {
		t.Fatalf("Down did not move the selection: %d", got)
	}
}

func TestCompletionEnterAppliesAndCloses(t *testing.T) {
	m, driver := completionModel(t)
	// Focus the editor with a real click so the platform key route reaches
	// the field, then type a prefix with the real input path.
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "SQL" {
			if err := driver.Click(hit.Bounds.X+5, hit.Bounds.Y+5); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("se"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	// While the popup is open the field routes Return to the application
	// (EnterRouting), so Enter chooses a candidate instead of inserting a
	// newline; the field itself stays multi-line.
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.completeOpen {
		t.Fatal("the popup stayed open after Enter")
	}
	got := m.query.Text()
	if !strings.Contains(got, "sessions") {
		t.Fatalf("Enter did not apply the choice: %q", got)
	}
	// With the popup closed Return goes back to the text system: Enter is a
	// newline, not a completion.
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(m.query.Text(), "\n") {
		t.Fatalf("Enter after closing did not insert a newline: %q", m.query.Text())
	}
}

// TestCompletionOpenPasteKeepsLineBreaks pins the reason the flag is EnterRouting
// and not a single-line switch: while the popup is open the editor stays
// multi-line, so a multi-line paste keeps its line breaks. Declaring the field
// single-line folded the paste into one line and silently dropped the newlines.
func TestCompletionOpenPasteKeepsLineBreaks(t *testing.T) {
	m, driver := completionModel(t)
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "SQL" {
			if err := driver.Click(hit.Bounds.X+5, hit.Bounds.Y+5); err != nil {
				t.Fatalf("click: %v", err)
			}
			break
		}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("se"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	driver.SetClipboard("SELECT 1;\nSELECT 2;")
	if _, err := driver.ShortcutChord(gfx.ModifierControl, 'v'); err != nil {
		t.Fatalf("paste: %v", err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.query.Text(), "SELECT 1;\nSELECT 2;") {
		t.Fatalf("pasting with the popup open lost the line break: %q", m.query.Text())
	}
}

// TestCompletionOpenEnterKeepsTheInputMethod pins the second half of the same
// decision: an input method that is composing owns Return even while the popup
// is open, so Enter commits the composition instead of choosing a candidate and
// no newline is inserted.
func TestCompletionOpenEnterKeepsTheInputMethod(t *testing.T) {
	m, driver := completionModel(t)
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "SQL" {
			if err := driver.Click(hit.Bounds.X+5, hit.Bounds.Y+5); err != nil {
				t.Fatalf("click: %v", err)
			}
			break
		}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("se"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	if err := driver.Compose("s"); err != nil {
		t.Fatalf("compose: %v", err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("Return during composition reached the popup and closed it")
	}
	if got := m.query.Text(); !strings.Contains(got, "ses") || strings.Contains(got, "\n") {
		t.Fatalf("Return during composition did not commit the text and only it: %q", got)
	}
}

// TestCompletionOpenShiftEnterInsertsALineBreak pins the other side of the
// routing: only a plain Return belongs to the popup. Shift+Enter is the user
// asking for a line break, so it must reach the editor and leave the popup open
// on its candidates rather than choosing one.
func TestCompletionOpenShiftEnterInsertsALineBreak(t *testing.T) {
	m, driver := completionModel(t)
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "SQL" {
			if err := driver.Click(hit.Bounds.X+5, hit.Bounds.Y+5); err != nil {
				t.Fatalf("click: %v", err)
			}
			break
		}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("se"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.completeOpen {
		t.Fatal("the popup did not open")
	}
	if err := driver.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatalf("shift+enter: %v", err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	got := m.query.Text()
	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("Shift+Enter with the popup open did not insert a line break: %q", got)
	}
	if strings.Contains(got, "sessions") {
		t.Fatalf("Shift+Enter applied a candidate instead of breaking the line: %q", got)
	}
	if !m.completeOpen {
		t.Fatal("Shift+Enter closed the popup instead of leaving the candidates")
	}
}
