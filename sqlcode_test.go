package main

// sqlcode_test.go — the SQL editor's code mode: the editor keeps the code
// mode it was given, and the commands behind the shortcuts do what they say.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
)

func sqlCodeModel(t *testing.T) *model {
	t.Helper()
	m := newTestModel(t)
	m.queryEditor = text.NewEditor("")
	m.query.Bind(m.queryEditor)
	m.enableSQLCodeMode()
	return m
}

// setSQLCodeText replaces the editor's text the way the model does.
func setSQLCodeText(ed *text.Editor, value string) {
	ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	ed.Insert(value)
}

func TestSQLCodeModeIsSet(t *testing.T) {
	m := sqlCodeModel(t)
	options, ok := m.queryEditor.Code()
	if !ok {
		t.Fatal("the editor is not in its code mode")
	}
	if options.TabWidth != 4 || options.HardTabs {
		t.Fatalf("options = %+v", options)
	}
	if !options.AutoIndent || !options.AutoClose {
		t.Fatalf("options = %+v", options)
	}
	if options.LineComment != "--" {
		t.Fatalf("the line comment is %q", options.LineComment)
	}
}

func TestSQLCodeModeIndentsANewLine(t *testing.T) {
	m := sqlCodeModel(t)
	ed := m.queryEditor
	setSQLCodeText(ed, "SELECT id")
	// The caret is at the end; a new line keeps the indent of the line
	// above (the code mode's AutoIndent).
	ed.NewLine()
	if !strings.Contains(ed.String(), "\n") {
		t.Fatalf("no new line: %q", ed.String())
	}
}

func TestSQLCodeModePairsBrackets(t *testing.T) {
	m := sqlCodeModel(t)
	ed := m.queryEditor
	setSQLCodeText(ed, "")
	ed.Type("(")
	// The code mode's AutoClose pairs the bracket: typing "(" writes "()"
	// and leaves the caret between them.
	if !strings.Contains(ed.String(), "()") {
		t.Fatalf("the bracket was not paired: %q", ed.String())
	}
}

func TestSQLCodeCommandIndentsAndOutdents(t *testing.T) {
	m := sqlCodeModel(t)
	ed := m.queryEditor
	setSQLCodeText(ed, "SELECT id\nFROM users")
	// The caret is at the end of the second line.
	ed.SetSelection(text.Range{Start: ed.RuneCount(), End: ed.RuneCount()})
	if !m.applySQLCodeCommand(components.CodeEditorIndent) {
		t.Fatal("the indent command did nothing")
	}
	indented := ed.String()
	if !strings.Contains(indented, "    FROM users") {
		t.Fatalf("the line was not indented: %q", indented)
	}
	// Outdenting takes the indent away again.
	if !m.applySQLCodeCommand(components.CodeEditorOutdent) {
		t.Fatal("the outdent command did nothing")
	}
	if !strings.Contains(ed.String(), "\nFROM users") {
		t.Fatalf("the line was not outdented: %q", ed.String())
	}
}

func TestSQLCodeCommandTogglesTheComment(t *testing.T) {
	m := sqlCodeModel(t)
	ed := m.queryEditor
	setSQLCodeText(ed, "SELECT id")
	ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	if !m.applySQLCodeCommand(components.CodeEditorToggleComment) {
		t.Fatal("the comment command did nothing")
	}
	commented := ed.String()
	if !strings.HasPrefix(commented, "-- ") {
		t.Fatalf("the line was not commented: %q", commented)
	}
	// Toggling again takes the comment away.
	m.applySQLCodeCommand(components.CodeEditorToggleComment)
	if strings.HasPrefix(ed.String(), "-- ") {
		t.Fatalf("the comment was not removed: %q", ed.String())
	}
}

func TestSQLCodeCommandMovesTheLine(t *testing.T) {
	m := sqlCodeModel(t)
	ed := m.queryEditor
	setSQLCodeText(ed, "first\nsecond")
	ed.SetSelection(text.Range{Start: 0, End: 0})
	m.applySQLCodeCommand(components.CodeEditorMoveLinesDown)
	if !strings.HasPrefix(ed.String(), "second") {
		t.Fatalf("the line did not move: %q", ed.String())
	}
	m.applySQLCodeCommand(components.CodeEditorMoveLinesUp)
	if !strings.HasPrefix(ed.String(), "first") {
		t.Fatalf("the line did not move back: %q", ed.String())
	}
}

func TestApplySQLCodeCommandWithoutAnEditor(t *testing.T) {
	m := newTestModel(t)
	// A model without a bound editor must not panic and must report no
	// change.
	m.queryEditor = nil
	if m.applySQLCodeCommand(components.CodeEditorIndent) {
		t.Fatal("a command reported a change without an editor")
	}
}
