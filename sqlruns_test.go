package main

// sqlruns_test.go — the SQL editor's in-place colouring: the rows become runs
// that cover the text, and each token keeps its own colour.

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSQLLineRunsCoverTheWholeRow(t *testing.T) {
	line := "SELECT id FROM users"
	runs := sqlLineRuns(line, gfx.TextStyle{}, sqlRunStyles())
	if len(runs) == 0 {
		t.Fatal("no runs")
	}
	// The runs cover the row's bytes in order, with no gap.
	covered := 0
	for _, r := range runs {
		if int(r.Bytes) <= 0 {
			t.Fatalf("a run covers no bytes: %+v", r)
		}
		covered += int(r.Bytes)
	}
	if covered != len(line) {
		t.Fatalf("the runs cover %d of %d bytes", covered, len(line))
	}
	// The columns follow the runs' cells, so the row lines up on the grid.
	column := int32(0)
	for _, r := range runs {
		if r.Column != column {
			t.Fatalf("run at column %d, want %d", r.Column, column)
		}
		column += r.Cells
	}
}

func TestSQLLineRunsColourTheTokens(t *testing.T) {
	styles := sqlRunStyles()
	runs := sqlLineRuns("SELECT 'x' FROM t", gfx.TextStyle{}, styles)
	// The keyword and the string are two different colours among the runs.
	var keyword, str bool
	for _, r := range runs {
		if r.Color == tokenColor(tokKeyword) {
			keyword = true
		}
		if r.Color == tokenColor(tokString) {
			str = true
		}
	}
	if !keyword {
		t.Fatalf("the keyword was not coloured: %+v", runs)
	}
	if !str {
		t.Fatalf("the string was not coloured: %+v", runs)
	}
}

func TestSQLLineRunsColourTheComment(t *testing.T) {
	runs := sqlLineRuns("-- a note", gfx.TextStyle{}, sqlRunStyles())
	if len(runs) == 0 {
		t.Fatal("no runs")
	}
	// The comment is italic, the way the syntax view paints it.
	found := false
	for _, r := range runs {
		if r.Color == tokenColor(tokComment) && r.Italic {
			found = true
		}
	}
	if !found {
		t.Fatalf("the comment was not painted as a comment: %+v", runs)
	}
}

func TestSQLLineRunsOfAnEmptyRow(t *testing.T) {
	if runs := sqlLineRuns("", gfx.TextStyle{}, sqlRunStyles()); len(runs) != 0 {
		t.Fatalf("an empty row made %d runs", len(runs))
	}
}

func TestSQLCellCount(t *testing.T) {
	// An ASCII character takes one cell, a wide one two.
	if got := sqlCellCount("abc"); got != 3 {
		t.Fatalf("cells = %d", got)
	}
	if got := sqlCellCount("中"); got != 2 {
		t.Fatalf("cells = %d", got)
	}
	if got := sqlCellCount("a中"); got != 3 {
		t.Fatalf("cells = %d", got)
	}
}

func TestSQLRunStylesCoverEveryTokenKind(t *testing.T) {
	styles := sqlRunStyles()
	for _, kind := range []int{tokKeyword, tokString, tokNumber, tokComment, tokVariable} {
		if _, ok := styles[kind]; !ok {
			t.Fatalf("token kind %d has no style", kind)
		}
	}
}
