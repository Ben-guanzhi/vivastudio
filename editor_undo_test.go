package main

// editor_undo_test.go — the editor's undo and redo: a typed edit is
// undoable, a program's own replacement is not, and the console follows the
// editor.

import (
	"testing"

	"github.com/vivaui/viva/text"
)

func undoModel(t *testing.T) *model {
	t.Helper()
	m := newTestModel(t)
	m.queryEditor = text.NewEditor("")
	m.query.Bind(m.queryEditor)
	m.consoles = []sqlConsole{{Text: ""}}
	m.consoleIdx = 0
	return m
}

// typeInto inserts text at the caret, the way typing does.
func typeInto(m *model, value string) {
	m.queryEditor.Insert(value)
}

func TestUndoRestoresTheTypedText(t *testing.T) {
	m := undoModel(t)
	typeInto(m, "SELECT 1")
	if !m.canUndo() {
		t.Fatal("nothing to undo after typing")
	}
	m.undoEditor()
	if got := m.queryEditor.String(); got != "" {
		t.Fatalf("after undo: %q", got)
	}
	// The console followed the editor.
	if m.consoles[0].Text != "" {
		t.Fatalf("console = %q", m.consoles[0].Text)
	}
	// The undone edit can be redone.
	if !m.canRedo() {
		t.Fatal("nothing to redo after an undo")
	}
	m.redoEditor()
	if got := m.queryEditor.String(); got != "SELECT 1" {
		t.Fatalf("after redo: %q", got)
	}
}

func TestRedoIsBlockedWhenThereIsNothingToRedo(t *testing.T) {
	m := undoModel(t)
	typeInto(m, "SELECT 1")
	if m.canRedo() {
		t.Fatal("there was nothing to redo")
	}
	m.redoEditor()
	if got := m.queryEditor.String(); got != "SELECT 1" {
		t.Fatalf("after a stray redo: %q", got)
	}
}

func TestProgramReplacementIsNotUndoable(t *testing.T) {
	m := undoModel(t)
	typeInto(m, "SELECT 1")
	// The program replaces the text (loading a console, a history entry).
	m.setEditorText("SELECT 2")
	if m.canUndo() {
		t.Fatal("the program's own replacement is undoable")
	}
	m.undoEditor()
	if got := m.queryEditor.String(); got != "SELECT 2" {
		t.Fatalf("after undo: %q", got)
	}
}

func TestSetEditorTextSyncsTheConsole(t *testing.T) {
	m := undoModel(t)
	m.setEditorText("SELECT 3")
	if m.consoles[0].Text != "SELECT 3" {
		t.Fatalf("console = %q", m.consoles[0].Text)
	}
	if got := m.queryEditor.String(); got != "SELECT 3" {
		t.Fatalf("editor = %q", got)
	}
}

func TestUndoAfterTheProgramReplacementStartsANewHistory(t *testing.T) {
	m := undoModel(t)
	typeInto(m, "SELECT 1")
	m.setEditorText("SELECT 2")
	// The user's next edit is undoable on its own.
	typeInto(m, " more")
	m.undoEditor()
	if got := m.queryEditor.String(); got != "SELECT 2" {
		t.Fatalf("after undo: %q", got)
	}
}

func TestFormatKeepsTheEditUndoable(t *testing.T) {
	m := undoModel(t)
	m.setEditorText("select a,b from t where x=1")
	m.formatEditor()
	formatted := m.queryEditor.String()
	if formatted == "select a,b from t where x=1" {
		t.Fatalf("the text was not reformatted: %q", formatted)
	}
	// The reformat is the user's own edit: it can be undone.
	if !m.canUndo() {
		t.Fatal("the reformat is not undoable")
	}
	m.undoEditor()
	if got := m.queryEditor.String(); got != "select a,b from t where x=1" {
		t.Fatalf("after undo: %q", got)
	}
}
