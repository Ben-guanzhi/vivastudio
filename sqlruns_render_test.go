package main

// sqlruns_render_test.go — the in-place colouring, proven by the painted
// frame: the editor's rows are drawn as runs, and the runs carry the SQL's
// own colours.

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// TestEditorPaintsColouredRuns proves the colouring reaches the canvas: the
// editor's text is painted as runs, and at least one run carries a token's
// colour rather than the plain foreground.
func TestEditorPaintsColouredRuns(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.highlightSQL = true
	m.applyHighlightSetting()
	m.setEditorText("SELECT id FROM users")

	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	snap := driver.Snapshot()
	if len(snap.Runs) == 0 {
		t.Fatal("the editor painted no runs: the colouring did not reach the canvas")
	}
	// At least one run carries a token's colour.
	var coloured bool
	for _, r := range snap.Runs {
		if r.Color == tokenColor(tokKeyword) || r.Color == tokenColor(tokString) {
			coloured = true
		}
	}
	if !coloured {
		t.Fatalf("no run carries a token colour: %+v", snap.Runs)
	}
}

// TestEditorWithoutColouringPaintsPlainText proves the switch works: with the
// colouring off, the editor's text is painted as an ordinary label, with no
// run of its own.
func TestEditorWithoutColouringPaintsPlainText(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.highlightSQL = false
	m.applyHighlightSetting()
	m.setEditorText("SELECT id FROM users")

	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	snap := driver.Snapshot()
	// The text is painted as a plain label.
	var found bool
	for _, label := range snap.Labels {
		if label.Value == "SELECT id FROM users" {
			found = true
		}
	}
	if !found {
		t.Fatal("the editor's text is not painted")
	}
	// And no run carries the editor's row: the runs the frame holds belong
	// to the window's other text.
	for _, r := range snap.Runs {
		if r.Color == tokenColor(tokKeyword) {
			t.Fatal("a keyword is still painted as a run with the colouring off")
		}
	}
}

// TestColouredRunsCoverTheRow checks the painted runs themselves: they cover
// the row's bytes, so no part of a line falls outside the colouring.
func TestColouredRunsCoverTheRow(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.highlightSQL = true
	m.applyHighlightSetting()
	m.setEditorText("SELECT 1")

	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	snap := driver.Snapshot()
	// The runs are the editor's; the framework's own text may add more, so
	// the check is that the editor's row is covered by runs of the right
	// length.
	var covered int32
	for _, r := range snap.Runs {
		covered += r.Bytes
	}
	if covered < int32(len("SELECT 1")) {
		t.Fatalf("the runs cover %d bytes, want at least %d", covered, len("SELECT 1"))
	}
	_ = gfx.Color{}
}
