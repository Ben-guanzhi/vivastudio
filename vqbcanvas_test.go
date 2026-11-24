package main

// vqbcanvas_test.go — the canvas layout and hit-testing. The builder's
// semantics are unchanged (vqbBuildSQL still decides what is valid); these
// tests pin the geometry the drawing and the clicks rely on.

import (
	"testing"
)

func canvasFixture() (vqbState, func(string) []string) {
	cols := map[string][]string{
		"users":  {"id", "name", "email"},
		"orders": {"id", "uid", "total"},
	}
	return vqbState{
		MainTable: "users",
		JoinTable: "orders",
		JoinOn:    "users.id = orders.uid",
		Tick:      map[string]bool{"users.id": true},
	}, func(t string) []string { return cols[t] }
}

func TestVQBCanvasLayoutPlacesBoxesAndColumns(t *testing.T) {
	s, colsOf := canvasFixture()
	lay := vqbCanvasLayoutOf(s, colsOf)
	if len(lay.Tables) != 2 {
		t.Fatalf("tables = %v", lay.Tables)
	}
	// Two boxes and their columns.
	var boxes, columnRows int
	for _, n := range lay.Nodes {
		switch n.Kind {
		case vqbNodeMain, vqbNodeJoin:
			boxes++
		case vqbNodeColumn:
			columnRows++
		}
	}
	if boxes != 2 {
		t.Fatalf("boxes = %d, want 2", boxes)
	}
	if columnRows != 6 {
		t.Fatalf("column rows = %d, want 6", columnRows)
	}
	// A column row sits inside its box: the hit test depends on it.
	var box *vqbNode
	for i := range lay.Nodes {
		if lay.Nodes[i].Kind == vqbNodeMain {
			box = &lay.Nodes[i]
		}
	}
	for _, n := range lay.Nodes {
		if n.Kind != vqbNodeColumn || n.Table != "users" {
			continue
		}
		if n.Y < box.Y || n.Y+n.H > box.Y+box.H {
			t.Fatalf("column %s is outside its box: %+v vs %+v", n.Column, n, *box)
		}
	}
	// The ticked column is marked.
	var ticked bool
	for _, n := range lay.Nodes {
		if n.Kind == vqbNodeColumn && n.Table == "users" && n.Column == "id" {
			ticked = n.Selected
		}
	}
	if !ticked {
		t.Fatal("the ticked column is not marked in the layout")
	}
}

func TestVQBCanvasHitTestPrefersColumns(t *testing.T) {
	s, colsOf := canvasFixture()
	lay := vqbCanvasLayoutOf(s, colsOf)
	// A point on the first column row of the main table.
	var col *vqbNode
	for i := range lay.Nodes {
		n := lay.Nodes[i]
		if n.Kind == vqbNodeColumn && n.Table == "users" {
			col = &n
			break
		}
	}
	got, ok := vqbHitNode(lay, col.X+10, col.Y+5)
	if !ok {
		t.Fatal("nothing was hit")
	}
	if got.Kind != vqbNodeColumn || got.Column != col.Column {
		t.Fatalf("hit = %+v, want the column %s", got, col.Column)
	}
	// A point in the box's header hits the BOX, not a column.
	var box *vqbNode
	for i := range lay.Nodes {
		if lay.Nodes[i].Kind == vqbNodeMain {
			box = &lay.Nodes[i]
		}
	}
	got, ok = vqbHitNode(lay, box.X+10, box.Y+5)
	if !ok || got.Kind == vqbNodeColumn {
		t.Fatalf("the header hit = %+v, want the box", got)
	}
	// A point outside every box hits nothing.
	if _, ok := vqbHitNode(lay, -100, -100); ok {
		t.Fatal("a point outside the canvas hit something")
	}
}

func TestVQBToggleColumn(t *testing.T) {
	s := vqbState{}
	s = vqbToggleColumn(s, "users", "id")
	if !s.Tick["users.id"] {
		t.Fatal("the column was not ticked")
	}
	s = vqbToggleColumn(s, "users", "id")
	if s.Tick["users.id"] {
		t.Fatal("the column was not unticked")
	}
	// The same column name in another table is a different tick.
	s = vqbToggleColumn(s, "orders", "id")
	if !s.Tick["orders.id"] || !s.Tick["users.id"] == false {
		t.Fatalf("the ticks are not per table: %+v", s.Tick)
	}
}

func TestVQBMoveBoxKeepsItsColumns(t *testing.T) {
	s, colsOf := canvasFixture()
	lay := vqbCanvasLayoutOf(s, colsOf)
	moved := vqbMoveBox(lay, "users", 40, 25)
	for i := range lay.Nodes {
		before := lay.Nodes[i]
		after := moved.Nodes[i]
		if before.Table != "users" {
			if before.X != after.X || before.Y != after.Y {
				t.Fatalf("another table moved: %+v -> %+v", before, after)
			}
			continue
		}
		if after.X != before.X+40 || after.Y != before.Y+25 {
			t.Fatalf("the box did not move by the delta: %+v -> %+v", before, after)
		}
	}
	// The canvas grows to hold the moved box when the move pushes past the
	// current extent (a vertical move does: the boxes are laid out in a row).
	moved2 := vqbMoveBox(lay, "users", 0, 300)
	if moved2.Height <= lay.Height {
		t.Fatalf("the extent did not grow: %v -> %v", lay.Height, moved2.Height)
	}
}

func TestVQBMoveBoxStaysInsideTheMargin(t *testing.T) {
	s, colsOf := canvasFixture()
	lay := vqbCanvasLayoutOf(s, colsOf)
	moved := vqbMoveBox(lay, "users", -1000, -1000)
	for _, n := range moved.Nodes {
		if n.Table == "users" && (n.X < vqbMargin || n.Y < vqbMargin) {
			t.Fatalf("a node left the margin: %+v", n)
		}
	}
}
