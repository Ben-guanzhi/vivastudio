package main

// sqoutline_test.go — the outline splits with the same rules as the runner
// and the error locator, names each statement by its first keyword, and
// selects exactly the statement's text when jumped to.

import (
	"strings"
	"testing"
)

func TestOutlineSplitsAndKinds(t *testing.T) {
	script := "-- header comment\nSELECT * FROM users;\nINSERT INTO log VALUES (1);\n\nSELECT count(*) FROM t WHERE s = 'not; a; split';"
	out := buildOutline(script)
	if len(out) != 3 {
		t.Fatalf("entries = %d, want 3 (a semicolon inside a string does not split)", len(out))
	}
	wantKinds := []string{"SELECT", "INSERT", "SELECT"}
	for i, e := range out {
		if e.Kind != wantKinds[i] {
			t.Errorf("entry %d kind = %q, want %q", i, e.Kind, wantKinds[i])
		}
		if e.Index != i+1 {
			t.Errorf("entry %d index = %d", i, e.Index)
		}
	}
	// The header comment belongs to no statement: entry 1 starts on line 2.
	if out[0].Line != 2 {
		t.Fatalf("first statement line = %d, want 2", out[0].Line)
	}
}

func TestOutlineSummaryIsTheFirstLine(t *testing.T) {
	script := "SELECT\n  a,\n  b\nFROM t;"
	out := buildOutline(script)
	if out[0].Summary != "SELECT" {
		t.Fatalf("summary = %q, want the first line only", out[0].Summary)
	}
	long := strings.Repeat("x", 100) + ";"
	out = buildOutline(long)
	if !strings.HasSuffix(out[0].Summary, "…") || len([]rune(out[0].Summary)) > 42 {
		t.Fatalf("a long summary was not capped: %q", out[0].Summary)
	}
}

func TestOutlineEmptyScript(t *testing.T) {
	for _, script := range []string{"", "   \n\n  ", "-- only a comment\n"} {
		if out := buildOutline(script); len(out) != 0 {
			t.Fatalf("script %q produced %d entries", script, len(out))
		}
	}
}

func TestJumpToStatementSelectsTheWholeStatement(t *testing.T) {
	m := newTestModel(t)
	script := "SELECT 1;\nINSERT INTO t VALUES (2);\nSELECT 3;"
	m.setEditorText(script)
	out := buildOutline(script)

	m.jumpToStatement(out[1]) // the INSERT
	sel := m.queryEditor.Selection()
	got := string([]rune(script)[sel.Start:sel.End])
	if got != "INSERT INTO t VALUES (2);" {
		t.Fatalf("selection = %q, want the whole INSERT statement", got)
	}

	m.jumpToStatement(out[2])
	sel = m.queryEditor.Selection()
	got = string([]rune(script)[sel.Start:sel.End])
	// The last statement runs to the text's end (no trailing newline).
	if got != "SELECT 3;" {
		t.Fatalf("last selection = %q", got)
	}
}

func TestOutlineChipLabel(t *testing.T) {
	e := outlineEntry{Index: 3, Kind: "INSERT", Line: 7}
	if got := outlineChipLabel(e); got != "3 INSERT · L7" {
		t.Fatalf("chip label = %q", got)
	}
}
