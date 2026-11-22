package main

// editor_undo.go — the editor's undo and redo.
//
// The query field is bound to its own text.Editor, so the undo history lives
// there: undo restores the text AND the selection, and a program's own
// change (loading a console, a history entry, a generated script) must not
// be undoable — the user undoes their typing, not the app's work.

import (
	"github.com/vivaui/viva/text"
)

// text2Range builds a text range from two rune offsets.
func text2Range(start, end int) text.Range {
	return text.Range{Start: start, End: end}
}

// canUndo reports whether the editor has an edit to undo.
func (m *model) canUndo() bool {
	return m.queryEditor != nil && m.queryEditor.CanUndo()
}

// canRedo reports whether the editor has an undone edit to redo.
func (m *model) canRedo() bool {
	return m.queryEditor != nil && m.queryEditor.CanRedo()
}

// undoEditor undoes the last edit in the editor.
func (m *model) undoEditor() {
	if m.queryEditor == nil || !m.queryEditor.CanUndo() {
		return
	}
	m.queryEditor.Undo()
	m.syncConsoleFromEditor()
	m.requestRepaint()
}

// redoEditor redoes the last undone edit.
func (m *model) redoEditor() {
	if m.queryEditor == nil || !m.queryEditor.CanRedo() {
		return
	}
	m.queryEditor.Redo()
	m.syncConsoleFromEditor()
	m.requestRepaint()
}

// clearEditorHistory drops the undo history. The program calls it after it
// replaces the editor's text: the replacement is not the user's edit, so
// undoing must not bring it back.
func (m *model) clearEditorHistory() {
	if m.queryEditor == nil {
		return
	}
	m.queryEditor.ClearHistory()
}

// syncConsoleFromEditor copies the editor's text into the active console, so
// the console model and the editor never disagree (the console is what gets
// saved to the session and sent to the server).
func (m *model) syncConsoleFromEditor() {
	m.syncConsole()
}

// setEditorText replaces the editor's text the way the app does everywhere:
// select all, insert. The undo history is cleared afterwards, so the
// replacement is not something the user can undo.
func (m *model) setEditorText(value string) {
	if m.queryEditor == nil {
		m.query.SetText(value)
		return
	}
	m.queryEditor.SetSelection(text.Range{Start: 0, End: m.queryEditor.RuneCount()})
	m.queryEditor.Insert(value)
	m.clearEditorHistory()
	m.syncConsoleFromEditor()
}
