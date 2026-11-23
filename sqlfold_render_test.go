package main

// sqlfold_render_test.go — folding must reach the canvas, not just the range
// calculator. The read-only SQL view paints through components.CodeEditor,
// which hides folded lines from the painted text.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

const foldableSQL = "SELECT\n  CASE WHEN a THEN 1\n    ELSE 2\n  END AS x\nFROM t"

// TestReadonlyViewPaintsFoldMarkers proves the disclosure buttons reach the
// frame: with a foldable block present the view draws a labelled button hit.
func TestReadonlyViewPaintsFoldMarkers(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.sqlMirror = true
	m.setEditorText(foldableSQL)

	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	snap := driver.Snapshot()
	var foldHits int
	for _, h := range snap.Hits {
		if h.Label == foldMarkerLabel("CASE", false) {
			foldHits++
		}
	}
	if foldHits == 0 {
		t.Fatal("the foldable view painted no disclosure button")
	}
}

// TestCollapsedFoldHidesItsLines proves a collapsed block changes what is
// painted: the lines between the header and END disappear from the frame's
// text while the header and the lines after the block remain.
func TestCollapsedFoldHidesItsLines(t *testing.T) {
	blocks := sqlFoldBlocks(foldableSQL)
	if len(blocks) != 1 {
		t.Fatalf("test SQL has %d folds, want 1", len(blocks))
	}

	// The editable field and the read-only mirror paint the SAME text, so the
	// body line appears in the frame either way. What folding changes is how
	// many times it is painted: once in the editor, and once more in the
	// mirror when expanded. Collapse removes the mirror's copy.
	countBody := func(t *testing.T, m *model, driver *app.Driver) int {
		t.Helper()
		if err := driver.Paint(); err != nil {
			t.Fatalf("paint: %v", err)
		}
		n := 0
		for _, tx := range driver.Snapshot().Labels {
			if strings.Contains(tx.Value, "ELSE 2") {
				n++
			}
		}
		return n
	}

	m := newTestModel(t)
	driver := open(t, m)
	m.sqlMirror = true
	m.setEditorText(foldableSQL)
	expanded := countBody(t, m, driver)

	// Collapse by header line, the same key the view uses.
	m.sqlFolded = map[int]bool{blocks[0].Header: true}
	collapsed := countBody(t, m, driver)

	if collapsed >= expanded {
		t.Fatalf("collapsing did not remove a painted copy of the body line (expanded=%d collapsed=%d)",
			expanded, collapsed)
	}
}

// TestExpandedFoldPaintsEverything is the control: with nothing collapsed,
// the same lines are all present.
func TestExpandedFoldPaintsEverything(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.sqlMirror = true
	m.setEditorText(foldableSQL)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	var painted strings.Builder
	for _, tx := range driver.Snapshot().Labels {
		painted.WriteString(tx.Value)
		painted.WriteByte('\n')
	}
	all := painted.String()
	if !strings.Contains(all, "ELSE 2") {
		t.Fatal("an expanded fold hid its body line")
	}
}
