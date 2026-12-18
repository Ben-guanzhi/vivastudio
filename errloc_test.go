package main

// errloc_test.go — mapping a failed statement back to the editor: the
// statement's place in the script, the engine's line inside it, and the
// fragment the engine quoted.

import (
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestSplitStatementsLocatedTracksPositions(t *testing.T) {
	script := "SELECT 1;\nSELECT 2;\n\nSELECT 3;"
	stmts := splitStatementsLocated(script)
	if len(stmts) != 3 {
		t.Fatalf("statements = %d: %+v", len(stmts), stmts)
	}
	// Each statement knows the line it starts on.
	if stmts[0].Line != 1 || stmts[1].Line != 2 || stmts[2].Line != 4 {
		t.Fatalf("lines = %d, %d, %d", stmts[0].Line, stmts[1].Line, stmts[2].Line)
	}
	// The text matches what splitStatements produced (the two never disagree
	// about which statement is which).
	plain := splitStatements(script)
	for i := range plain {
		if plain[i] != stmts[i].Text {
			t.Fatalf("statement %d differs: %q vs %q", i, plain[i], stmts[i].Text)
		}
	}
}

func TestSplitStatementsLocatedIgnoresSemicolonsInStrings(t *testing.T) {
	script := "SELECT ';' AS a;\nSELECT 2;"
	stmts := splitStatementsLocated(script)
	if len(stmts) != 2 {
		t.Fatalf("statements = %d: %+v", len(stmts), stmts)
	}
	if stmts[1].Line != 2 {
		t.Fatalf("second statement on line %d", stmts[1].Line)
	}
}

func TestSplitStatementsLocatedIgnoresSemicolonsInComments(t *testing.T) {
	script := "-- a; comment\nSELECT 1; /* b; */ SELECT 2;"
	stmts := splitStatementsLocated(script)
	if len(stmts) != 2 {
		t.Fatalf("statements = %d: %+v", len(stmts), stmts)
	}
	if stmts[1].Line != 2 {
		t.Fatalf("second statement on line %d", stmts[1].Line)
	}
}

func TestLocateErrorFindsTheStatement(t *testing.T) {
	script := "SELECT 1;\nSELECT * FROM missing_table;\nSELECT 3;"
	loc := locateError(script, 1, "no such table: missing_table")
	if !loc.Found {
		t.Fatal("no location found")
	}
	if loc.Line != 2 {
		t.Fatalf("line = %d, want 2", loc.Line)
	}
}

func TestLocateErrorUsesTheEnginesLine(t *testing.T) {
	// The engine names a line inside the statement: it is an offset from the
	// statement's own start.
	script := "SELECT 1;\nSELECT a,\n       b\n  FROM missing;"
	loc := locateError(script, 1, "syntax error at or near \"b\" (Line 2)")
	if !loc.Found {
		t.Fatal("no location found")
	}
	// The statement starts on line 2; the engine's line 2 is the third line
	// of the editor.
	if loc.Line != 3 {
		t.Fatalf("line = %d, want 3", loc.Line)
	}
}

func TestLocateErrorPinsTheFragment(t *testing.T) {
	script := "SELECT 1;\nSELECT * FROM users WHERE name = 'x';"
	loc := locateError(script, 1, `no such column: "name"`)
	if !loc.Found {
		t.Fatal("no location found")
	}
	if loc.Snippet != "name" {
		t.Fatalf("snippet = %q", loc.Snippet)
	}
	// The fragment's line is the statement's line.
	if loc.Line != 2 {
		t.Fatalf("line = %d", loc.Line)
	}
}

func TestParseErrorLine(t *testing.T) {
	cases := map[string]int{
		"at line 3: syntax error": 3,
		"Line 12, column 4":       12,
		"line 7":                  7,
		"第 5 行":                   5,
		"no line here":            0,
	}
	for msg, want := range cases {
		if got := parseErrorLine(msg); got != want {
			t.Fatalf("parseErrorLine(%q) = %d, want %d", msg, got, want)
		}
	}
}

func TestParseErrorFragment(t *testing.T) {
	cases := map[string]string{
		`no such column: "name"`:      "name",
		"no such column: 'name'":      "name",
		`syntax error at or near "b"`: "b",
		"nothing quoted here":         "",
	}
	for msg, want := range cases {
		if got := parseErrorFragment(msg); got != want {
			t.Fatalf("parseErrorFragment(%q) = %q, want %q", msg, got, want)
		}
	}
}

func TestLocateErrorReportsNothingForAnUnknownStatement(t *testing.T) {
	loc := locateError("SELECT 1;", 5, "boom")
	if loc.Found {
		t.Fatal("a location was invented for an unknown statement")
	}
}

func TestLineStartOffset(t *testing.T) {
	text := "one\ntwo\nthree"
	if got := lineStartOffset(text, 1); got != 0 {
		t.Fatalf("line 1 offset = %d", got)
	}
	if got := lineStartOffset(text, 2); got != 4 {
		t.Fatalf("line 2 offset = %d", got)
	}
	if got := lineStartOffset(text, 3); got != 8 {
		t.Fatalf("line 3 offset = %d", got)
	}
	// The offset slices the line it names.
	if got := text[lineStartOffset(text, 3):]; !strings.HasPrefix(got, "three") {
		t.Fatalf("slice = %q", got)
	}
}

func TestLineText(t *testing.T) {
	text := "one\ntwo"
	if got := lineText(text, 2); got != "two" {
		t.Fatalf("line 2 = %q", got)
	}
	if got := lineText(text, 9); got != "" {
		t.Fatalf("a line past the end = %q", got)
	}
}

// The model side: a failed run records where the error sits, and the jump
// puts the caret on it.
func TestRunErrorIsLocatedAndJumpedTo(t *testing.T) {
	m := newTestModel(t)
	m.queryEditor = text.NewEditor("")
	m.query.Bind(m.queryEditor)
	m.lastExecutedSQL = "SELECT 1;\nSELECT * FROM missing_table;\nSELECT 3;"
	setEditorText(m.queryEditor, m.lastExecutedSQL)

	// The run failed on the second statement.
	m.locateRunError([]messageLine{
		{Kind: "ok", Text: "#1 1 行", StmtIndex: 0},
		{Kind: "error", Text: `#2 no such table: missing_table`, StmtIndex: 1},
	}, errors.New("no such table: missing_table"))

	if !m.errLocSet {
		t.Fatal("the error was not located")
	}
	if m.errLoc.Line != 2 {
		t.Fatalf("line = %d, want 2", m.errLoc.Line)
	}
	if m.errStmtIndex != 1 {
		t.Fatalf("statement index = %d", m.errStmtIndex)
	}

	// The jump selects the offending fragment.
	m.jumpToError()
	sel := m.queryEditor.Selection()
	if sel.Start >= sel.End {
		t.Fatalf("selection = %+v", sel)
	}
	selected := string([]rune(m.queryEditor.String())[sel.Start:sel.End])
	if selected != "missing_table" {
		t.Fatalf("selected %q", selected)
	}
}

// A run that failed without a statement (a cancelled one) reports no
// location: the message is shown, but no place is pointed at.
func TestRunErrorWithoutAStatementIsNotLocated(t *testing.T) {
	m := newTestModel(t)
	m.lastExecutedSQL = "SELECT 1;"
	m.locateRunError([]messageLine{
		{Kind: "error", Text: "已取消", StmtIndex: -1},
	}, errors.New("context canceled"))
	if m.errLocSet {
		t.Fatal("a location was invented")
	}
}
