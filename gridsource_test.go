package main

// gridsource_test.go — the result grid's view: a lazy source that agrees
// with the eager one, and the row a selected cell points at when a header
// sort has re-ordered the view.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

// TestGridSourceMatchesTheEagerProjection checks the lazy path against what
// the grid used to build by hand: same columns, same order, same cells.
func TestGridSourceMatchesTheEagerProjection(t *testing.T) {
	rows := [][]string{
		{"a", "1", "x"},
		{"b", "2", "y"},
		{"c", "3", "z"},
	}
	// Hide the middle column: the view is columns 0 and 2.
	indices := []int{0, 2}
	g := newGridSource(rows, indices, 0, false, false)
	if g.Len() != 3 {
		t.Fatalf("Len = %d", g.Len())
	}
	want := [][]string{{"a", "x"}, {"b", "y"}, {"c", "z"}}
	for r := range want {
		for c := range want[r] {
			if got := g.Cell(r, c); got != want[r][c] {
				t.Errorf("Cell(%d,%d) = %q, want %q", r, c, got, want[r][c])
			}
		}
	}
}

// TestGridSourceAppliesTheSortOrder checks the permutation: descending on
// column 1 orders the source rows 2,1,0 and the grid reads through it.
func TestGridSourceAppliesTheSortOrder(t *testing.T) {
	rows := [][]string{{"a", "1"}, {"b", "2"}, {"c", "3"}}
	g := newGridSource(rows, nil, 1, true, true)
	if g.Len() != 3 {
		t.Fatalf("Len = %d", g.Len())
	}
	if got := g.Cell(0, 0); got != "c" {
		t.Fatalf("first descending row = %q, want c", got)
	}
	if got := g.Cell(2, 1); got != "1" {
		t.Fatalf("last descending cell = %q, want 1", got)
	}
	// Ascending is the other end.
	g = newGridSource(rows, nil, 1, false, true)
	if got := g.Cell(0, 0); got != "a" {
		t.Fatalf("first ascending row = %q, want a", got)
	}
	// No sort: the source order.
	g = newGridSource(rows, nil, 1, false, false)
	if got := g.Cell(0, 0); got != "a" {
		t.Fatalf("unsorted first row = %q, want a", got)
	}
}

func TestGridSourceSortsNullsLast(t *testing.T) {
	rows := [][]string{{NULLMark}, {"5"}, {NULLMark}, {"1"}}
	g := newGridSource(rows, nil, 0, false, true)
	if got := g.Cell(0, 0); got != "1" {
		t.Fatalf("first = %q, want 1 (NULLs last)", got)
	}
	if got := g.Cell(3, 0); got != NULLMark {
		t.Fatalf("last = %q, want NULL", got)
	}
	// Descending keeps NULLs last too: only the non-NULL part flips.
	g = newGridSource(rows, nil, 0, true, true)
	if got := g.Cell(0, 0); got != "5" {
		t.Fatalf("descending first = %q, want 5", got)
	}
	if got := g.Cell(3, 0); got != NULLMark {
		t.Fatalf("descending last = %q, want NULL", got)
	}
}

func TestGridSourceSortsNumbersBeforeText(t *testing.T) {
	rows := [][]string{{"zebra"}, {"10"}, {"apple"}, {"2"}}
	g := newGridSource(rows, nil, 0, false, true)
	var got []string
	for i := 0; i < g.Len(); i++ {
		got = append(got, g.Cell(i, 0))
	}
	want := []string{"2", "10", "apple", "zebra"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestGridSourceSortIsStable(t *testing.T) {
	// Equal keys keep their source order, the way sortRows did.
	rows := [][]string{{"1", "a"}, {"1", "b"}, {"1", "c"}}
	g := newGridSource(rows, nil, 0, false, true)
	for i, want := range []string{"a", "b", "c"} {
		if got := g.Cell(i, 1); got != want {
			t.Fatalf("row %d = %q, want %q (stable)", i, got, want)
		}
	}
}

func TestGridSourceRanksThroughTheColumnView(t *testing.T) {
	// The sort column is the grid's column, so it must be read through the
	// same projection the grid shows: sorting visible column 1 here sorts by
	// the SOURCE column 1, which the view hides.
	rows := [][]string{{"a", "9", "1"}, {"b", "8", "2"}, {"c", "7", "3"}}
	indices := []int{0, 2} // show source columns 0 and 2
	g := newGridSource(rows, indices, 1, false, true)
	var got []string
	for i := 0; i < g.Len(); i++ {
		got = append(got, g.Cell(i, 0))
	}
	want := []string{"a", "b", "c"} // by source column 2: 1,2,3
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestGridSourceTolerantOfShortRows(t *testing.T) {
	rows := [][]string{{"a"}, {"b", "2"}}
	g := newGridSource(rows, nil, 0, false, false)
	if got := g.Cell(0, 1); got != "" {
		t.Fatalf("missing cell = %q, want empty", got)
	}
	if got := g.Cell(1, 1); got != "2" {
		t.Fatalf("present cell = %q", got)
	}
}

// TestCellValueFollowsTheSortedView is the correctness half: the grid shows
// a sorted VIEW, so a selected row is a position in that view, not in the
// source. Reading the source row at the view's index returns a different
// row's data — the cell viewer, the copy and the filter would all act on
// the wrong row.
func TestCellValueFollowsTheSortedView(t *testing.T) {
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"n"},
		Rows:    [][]string{{"30"}, {"10"}, {"20"}},
	}
	// Sort ascending on the only column: the view is 10, 20, 30.
	m.queryGrid.SortBy(0)
	m.queryGrid.Select(0) // the first VISIBLE row: "10"
	m.cellCol = 0

	got, ok := m.cellValue()
	if !ok {
		t.Fatal("no cell value")
	}
	if got != "10" {
		t.Fatalf("cellValue = %q, want %q (the first row of the sorted view)", got, "10")
	}

	// The last visible row is the other end of the sort.
	m.queryGrid.Select(2)
	if got, _ := m.cellValue(); got != "30" {
		t.Fatalf("last visible row = %q, want 30", got)
	}
}

// TestGridColumnNameFollowsTheView covers the other half of the same bug: a
// hidden column shifts the grid's columns, so the name at a grid column is
// the visible header, not the raw result's.
func TestGridColumnNameFollowsTheView(t *testing.T) {
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"id", "secret", "email"},
		Rows:    [][]string{{"1", "s", "a@b"}},
	}
	// Hide the middle column: the grid shows id, email.
	m.toggleColumn("secret", 1)

	m.cellCol = 0
	if got := m.gridColumnName(); got != "id" {
		t.Fatalf("column 0 = %q, want id", got)
	}
	m.cellCol = 1
	if got := m.gridColumnName(); got != "email" {
		t.Fatalf("column 1 = %q, want email (the visible partner of the hidden column)", got)
	}
}

// TestCopyResultCopiesTheVisibleRow checks the copy path through the view: a
// sorted grid's selected row is copied as the row on screen, not as the
// source row at that index.
func TestCopyResultCopiesTheVisibleRow(t *testing.T) {
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"n"},
		Rows:    [][]string{{"30"}, {"10"}, {"20"}},
	}
	m.queryGrid.SortBy(0)
	m.queryGrid.Select(0)
	m.cellCol = -1 // copy the whole row, not one cell

	m.copyResult()
	text, err := app.ClipboardText()
	if err != nil {
		t.Skipf("the clipboard is not readable here: %v", err)
	}
	if !strings.Contains(text, "10") {
		t.Fatalf("the copy holds %q, want the visible row 10", text)
	}
	if strings.Contains(text, "30") {
		t.Fatalf("the copy holds the wrong row: %q", text)
	}
}
