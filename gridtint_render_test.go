package main

// gridtint_render_test.go — a row mark must reach the canvas, not just sit in
// the model. The tint is painted as a filled primitive behind the row's text.

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRowTintPaintsTheMarkedRow(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.browseSchema, m.browseTable = "main", "users"
	m.browseData = &resultView{
		Columns: []string{"id", "email"},
		Rows:    [][]string{{"1", "a@x.io"}, {"2", "b@x.io"}},
	}
	m.tab = tabData

	tint := gfx.RGBA(220, 80, 80, 0.16)
	m.rowTints = map[int]gfx.Color{1: tint}
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	var found bool
	for _, p := range driver.Snapshot().Primitives {
		if p.Color == tint {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the marked row's tint never reached the canvas")
	}
}

func TestRowTintAbsentPaintsNoMark(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.browseSchema, m.browseTable = "main", "users"
	m.browseData = &resultView{Columns: []string{"id"}, Rows: [][]string{{"1"}}}
	m.tab = tabData
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	for _, p := range driver.Snapshot().Primitives {
		if p.Color == rowMarks[0].color {
			t.Fatal("an unmarked page painted a row mark")
		}
	}
}

func TestTextGridImplementsRowTinter(t *testing.T) {
	g := &textGrid{rows: [][]string{{"a"}}, tints: map[int]gfx.Color{0: rowMarks[2].color}}
	if c, ok := g.RowTint(0); !ok || c != rowMarks[2].color {
		t.Fatalf("RowTint(0) = %v, %v", c, ok)
	}
	if _, ok := g.RowTint(1); ok {
		t.Fatal("an unmarked row reported a tint")
	}
	plain := &textGrid{rows: [][]string{{"a"}}}
	if _, ok := plain.RowTint(0); ok {
		t.Fatal("a source without tints reported one")
	}
}
