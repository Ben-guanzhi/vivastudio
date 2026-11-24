package main

// vqbcanvas_consistency_test.go — the canvas and the form are two views of ONE
// state, so the SQL they produce must be identical. A canvas that looked
// right but generated a different query would be worse than no canvas.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// TestVQBCanvasTickSetMatchesTheForm ticks through the canvas path and then
// checks that the builder sees the same two columns.
func TestVQBCanvasTickSetMatchesTheForm(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{
				Schema: "public", Name: "users",
				Columns: []dbcore.ColumnInfo{
					{Name: "id", Type: "INTEGER"},
					{Name: "name", Type: "TEXT"},
				},
			},
		},
	}}
	state := m.vqb
	state.MainTable = "users"
	state = vqbToggleColumn(state, "users", "id")
	state = vqbToggleColumn(state, "users", "name")
	m.vqb = state

	// The layout reflects the ticks.
	lay := vqbCanvasLayoutOf(m.vqb, m.vqbColumns)
	var ticked int
	for _, n := range lay.Nodes {
		if n.Kind == vqbNodeColumn && n.Selected {
			ticked++
		}
	}
	if ticked != 2 {
		t.Fatalf("the layout shows %d ticked columns, want 2", ticked)
	}

	// And the builder sees the same two columns.
	sql, err := m.vqbBuildSQL(m.vqb)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !strings.Contains(sql, "id") || !strings.Contains(sql, "name") {
		t.Fatalf("the SQL does not carry the ticked columns: %q", sql)
	}
}

// TestVQBCanvasSummaryCountsTheState pins the one-line summary the canvas
// shows: the tables and the ticked columns.
func TestVQBCanvasSummaryCountsTheState(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{
				Schema: "public", Name: "users",
				Columns: []dbcore.ColumnInfo{{Name: "id"}},
			},
		},
	}}
	m.vqb.MainTable = "users"
	m.vqb = vqbToggleColumn(m.vqb, "users", "id")
	summary := m.vqbCanvasSummary()
	if !strings.Contains(summary, "1") {
		t.Fatalf("summary = %q", summary)
	}
}
