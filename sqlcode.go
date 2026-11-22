package main

// sqlcode.go — the SQL editor's code mode.
//
// The kernel's text.Editor has a code mode: with it set, a typed character
// pairs its bracket, a new line keeps the indent of the line above, and
// Tab indents. The editor declares that mode once, and every edit the user
// makes then follows it.
//
// The commands behind the shortcuts (indent, outdent, toggle the comment,
// move a line) come from the kernel's code commands, so they behave the way
// every other code editor on the platform behaves.

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

// sqlCodeOptions is the SQL editor's code mode: four spaces of indent, a new
// line that keeps the indent of the line above, brackets that pair
// themselves, and "--" as the line comment.
//
// IndentAfter lists the characters that open a block. SQL has none of its
// own (a statement ends with a semicolon), so the list is empty: a new line
// keeps the indent but never adds a level.
func sqlCodeOptions() text.CodeOptions {
	return text.CodeOptions{
		TabWidth:    4,
		HardTabs:    false,
		AutoIndent:  true,
		AutoClose:   true,
		IndentAfter: "",
		LineComment: "--",
	}
}

// enableSQLCodeMode puts the editor into its code mode. It is called once
// the editor exists: the mode is a property of the editor, not of a
// particular edit.
func (m *model) enableSQLCodeMode() {
	if m.queryEditor == nil {
		return
	}
	m.queryEditor.SetCode(sqlCodeOptions())
}

// applyHighlightSetting turns the editor's in-place colouring on or off.
//
// The colouring is the editor's own row painter: with it off, the rows are
// drawn as plain text, exactly as before.
func (m *model) applyHighlightSetting() {
	if m.queryEditor == nil {
		return
	}
	if m.highlightSQL {
		m.query.PaintLine = m.sqlEditorPaintLine
	} else {
		m.query.PaintLine = nil
	}
	m.requestRepaint()
}

// sqlCodeCommand maps a key event to one of the kernel's code commands.
//
// The mapping follows the conventions every code editor uses: Tab indents,
// Shift+Tab outdents, Ctrl+/ (or Cmd+/) toggles the line comment, and
// Alt+Up/Down moves the line. The second result says whether the event was
// a code command at all: an ordinary key must reach the editor untouched.
func sqlCodeCommand(event gfx.KeyEvent) (components.CodeEditorCommand, bool) {
	return components.CodeEditorCommandForKey(event)
}

// applySQLCodeCommand runs a code command on the editor and reports whether
// it changed anything.
func (m *model) applySQLCodeCommand(command components.CodeEditorCommand) bool {
	if m.queryEditor == nil {
		return false
	}
	return command.Apply(m.queryEditor)
}
