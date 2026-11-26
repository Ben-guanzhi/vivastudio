package main

// vqbcanvas.go — the visual query builder's canvas: the pure layout and
// hit-testing for a drag-and-drop query builder.
//
// The builder's SEMANTICS are unchanged — vqbBuildSQL still decides what a
// valid query is, and the dialog's form still exists for the keyboard path.
// This file only adds a way to SEE the query as boxes and columns: a main
// table, the tables joined to it, and the columns ticked in each.
//
// The layout is deliberately simple and deterministic: boxes in a row, the
// joined tables fanned out to the right. A force layout would look nicer and
// mean less: the user is placing tables deliberately, and a layout that
// moves under the cursor is worse than one that stays put.

import (
	"fmt"
	"sort"
	"strings"
)

// vqbNodeKind is what a canvas box represents.
type vqbNodeKind int

const (
	vqbNodeMain   vqbNodeKind = iota // the FROM table
	vqbNodeJoin                      // a joined table
	vqbNodeColumn                    // a column inside a box
)

// vqbNode is one box (or column) on the canvas.
type vqbNode struct {
	Kind  vqbNodeKind
	Table string
	// Column is set for a column node.
	Column string
	// ID is the stable identity the canvas uses for drag and click, the
	// schema-qualified table name.
	ID string
	// X/Y is the box's top-left in canvas coordinates.
	X, Y float32
	// W/H is the box's size.
	W, H float32
	// Selected marks a ticked column.
	Selected bool
}

// vqbCanvasLayout describes the geometry of the whole canvas.
type vqbCanvasLayout struct {
	Nodes []vqbNode
	// Width/Height is the canvas's extent.
	Width, Height float32
	// Tables lists the tables the canvas shows, in order.
	Tables []string
}

// vqbCanvasMetrics are the box sizes.
const (
	vqbBoxW    = float32(190)
	vqbBoxPadY = float32(26) // the header above a box's columns
	vqbRowH    = float32(20) // one column row
	vqbGapX    = float32(60) // between boxes
	vqbGapY    = float32(40) // between rows of boxes
	vqbMargin  = float32(24) // canvas padding
)

// vqbCanvasLayoutOf lays out the builder's boxes: the main table on the left,
// the joined tables in a column to its right, columns listed inside each box.
//
// The joined tables come from the state's single JOIN slot, so the canvas
// shows what the current form can express; widening the form to N joins is
// a separate change and would not make the canvas more honest.
func vqbCanvasLayoutOf(s vqbState, columnsOf func(table string) []string) vqbCanvasLayout {
	var tables []string
	if m := strings.TrimSpace(s.MainTable); m != "" {
		tables = append(tables, m)
	}
	for _, j := range s.allJoins() {
		if t := strings.TrimSpace(j.Table); t != "" {
			tables = append(tables, t)
		}
	}
	lay := vqbCanvasLayout{Tables: tables}
	if len(tables) == 0 {
		return lay
	}
	x := vqbMargin
	y := vqbMargin
	for i, t := range tables {
		cols := columnsOf(t)
		h := vqbBoxPadY + float32(len(cols))*vqbRowH + vqbMargin
		lay.Nodes = append(lay.Nodes, vqbNode{
			Kind: vqbNodeMain, Table: t, ID: t, X: x, Y: y, W: vqbBoxW, H: h,
		})
		for ci, c := range cols {
			lay.Nodes = append(lay.Nodes, vqbNode{
				Kind:     vqbNodeColumn,
				Table:    t,
				Column:   c,
				ID:       t + "." + c,
				X:        x,
				Y:        y + vqbBoxPadY + float32(ci)*vqbRowH,
				W:        vqbBoxW,
				H:        vqbRowH,
				Selected: s.Tick[t+"."+c],
			})
		}
		// The next box goes to the right of this one; the row grows until
		// the canvas is wide enough, then a new row starts.
		x += vqbBoxW + vqbGapX
		if x+vqbBoxW+vqbMargin > vqbCanvasWidth {
			x = vqbMargin
			y += vqbBoxHOf(columnsOf(tables[i])) + vqbGapY
		}
	}
	lay.Width = x + vqbBoxW + vqbMargin
	lay.Height = y + vqbBoxHOf(columnsOf(tables[len(tables)-1])) + vqbMargin
	return lay
}

// vqbBoxHOf is a box's height for a column list.
func vqbBoxHOf(cols []string) float32 {
	return vqbBoxPadY + float32(len(cols))*vqbRowH + vqbMargin
}

// vqbCanvasWidth is the width the layout wraps at.
const vqbCanvasWidth = float32(760)

// vqbHitNode returns the node at a canvas point, topmost first: a column row
// inside a box wins over the box itself, because a column row is where the
// ticking happens.
//
// The hit test is the canvas's own coordinates; the caller maps the pointer
// position into them (the canvas scrolls and zooms).
func vqbHitNode(lay vqbCanvasLayout, x, y float32) (vqbNode, bool) {
	// Columns first: they are drawn on top of their box.
	for i := len(lay.Nodes) - 1; i >= 0; i-- {
		n := lay.Nodes[i]
		if n.Kind != vqbNodeColumn {
			continue
		}
		if x >= n.X && x <= n.X+n.W && y >= n.Y && y <= n.Y+n.H {
			return n, true
		}
	}
	for i := len(lay.Nodes) - 1; i >= 0; i-- {
		n := lay.Nodes[i]
		if n.Kind == vqbNodeColumn {
			continue
		}
		if x >= n.X && x <= n.X+n.W && y >= n.Y && y <= n.Y+n.H {
			return n, true
		}
	}
	return vqbNode{}, false
}

// vqbToggleColumn flips a column's tick in the state and returns the new
// state. The key is "table.column" so the same column name in two tables
// stays distinct.
func vqbToggleColumn(s vqbState, table, column string) vqbState {
	if s.Tick == nil {
		s.Tick = map[string]bool{}
	}
	key := table + "." + column
	s.Tick[key] = !s.Tick[key]
	return s
}

// vqbMoveBox moves a box (and its columns) by a delta, keeping every node of
// the table together. A box may not leave the canvas margin.
func vqbMoveBox(lay vqbCanvasLayout, table string, dx, dy float32) vqbCanvasLayout {
	out := vqbCanvasLayout{Width: lay.Width, Height: lay.Height, Tables: lay.Tables}
	for _, n := range lay.Nodes {
		moved := n
		if n.Table == table {
			moved.X = clampCoord(moved.X + dx)
			moved.Y = clampCoord(moved.Y + dy)
			if moved.X+moved.W+vqbMargin > out.Width {
				out.Width = moved.X + moved.W + vqbMargin
			}
			if moved.Y+moved.H+vqbMargin > out.Height {
				out.Height = moved.Y + moved.H + vqbMargin
			}
		}
		out.Nodes = append(out.Nodes, moved)
	}
	return out
}

// clampCoord keeps a coordinate inside the canvas margin.
func clampCoord(v float32) float32 {
	if v < vqbMargin {
		return vqbMargin
	}
	return v
}

// vqbDescribeNode names a node for the status line: what a click did.
func vqbDescribeNode(n vqbNode) string {
	switch n.Kind {
	case vqbNodeMain:
		return fmt.Sprintf("%s（主表）", n.Table)
	case vqbNodeJoin:
		return fmt.Sprintf("%s（关联表）", n.Table)
	case vqbNodeColumn:
		if n.Selected {
			return fmt.Sprintf("%s.%s（已选）", n.Table, n.Column)
		}
		return fmt.Sprintf("%s.%s", n.Table, n.Column)
	}
	return ""
}

// vqbSortColumnNames keeps a box's column list in a stable order (the
// catalog's order is already stable, but a map-backed tick set is not).
func vqbSortColumnNames(cols []string) []string {
	out := append([]string(nil), cols...)
	sort.SliceStable(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
