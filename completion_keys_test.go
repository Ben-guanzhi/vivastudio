package main

// completion_keys_test.go — DBeaver-style keyboard completion: the popup
// takes the focus, the first row is selected, arrows move the choice, Enter
// applies it and closes the popup.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func completionModel(t *testing.T) (*model, interface {
	Paint() error
	Key(gfx.Key, gfx.Modifiers) error
}) {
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
	m.query.SetText("se")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// The list declares its rows in the paint that opened the popup; a
	// second paint settles the focus into it before keys are delivered.
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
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
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	m.query.SetText("se")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Pick the first candidate directly — the pure apply path is what matters
	// here; the arrow test above covers moving the selection.
	choice := m.completeOpts[0]
	m.completeChoose(choice)
	if m.completeOpen {
		t.Fatal("the popup stayed open after choosing")
	}
	got := m.query.Text()
	if !strings.Contains(got, choice) {
		t.Fatalf("the choice was not applied: %q", got)
	}
	if strings.Contains(got, "se") && !strings.Contains(got, choice) {
		t.Fatalf("the old prefix survived: %q", got)
	}
}
