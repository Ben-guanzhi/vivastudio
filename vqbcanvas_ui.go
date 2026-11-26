package main

// vqbcanvas_ui.go — the visual query builder's canvas pane.
//
// The canvas is a Stack of absolutely positioned boxes: one per table, each
// listing its columns, each column row a button that ticks or unticks it.
// Absolute positioning is what makes it a canvas rather than a form, and
// keeping the boxes declarative (rather than a painted GPU surface) is what
// keeps the columns clickable and the rows accessible.
//
// The builder's SEMANTICS are untouched: vqbBuildSQL still decides what a
// valid query is, and the form pane beside it still edits the same state.
// The canvas is another view of that state, not a second implementation.

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// vqbCanvasPane renders the boxes. It is shown beside the form when the
// dialog is in canvas mode.
func (m *model) vqbCanvasPane(c ui.C) {
	theme := c.Theme()
	lay := vqbCanvasLayoutOf(m.vqb, m.vqbColumns)
	if len(lay.Tables) == 0 {
		ui.Text(c, tr("先选主表，画布会在这里显示它与关联表。")).FontSize(12).Muted()
		return
	}
	ui.Stack(c).Width(lay.Width).Height(lay.Height).Children(func() {
		for i := range lay.Nodes {
			n := lay.Nodes[i]
			switch n.Kind {
			case vqbNodeMain, vqbNodeJoin:
				m.vqbBox(c, n, theme, n.Kind == vqbNodeMain)
			case vqbNodeColumn:
				m.vqbColumnRow(c, n, theme)
			}
		}
	})
}

// vqbBox renders one table box: a header with the table's name and the
// columns under it. The main box is a drag source; the joined box is a drop
// target. Dragging one onto the other fills the JOIN condition from the
// catalog's foreign keys — the same derivation the "自动建议" button uses.
//
// There is exactly one main and one joined table in the form, so the drop
// needs no identity decoding: it connects the pair already in m.vqb.
func (m *model) vqbBox(c ui.C, n vqbNode, theme *ui.Theme, isMain bool) {
	title := n.Table
	if isMain {
		title = tr("主表") + "：" + n.Table
	} else {
		title = tr("关联表") + "：" + n.Table
	}
	box := ui.Column(c).
		Absolute().Left(n.X).Top(n.Y).Width(n.W).Height(n.H).
		Radius(6).Background(theme.Card).Border(1, theme.Border)
	if isMain {
		box = box.Hit(ui.ID(c), title).DragSource(&m.drag)
	} else {
		box = box.Hit(ui.ID(c), title).DropTarget(&m.drag,
			func(source, target gfx.ID) bool {
				return source != target
			},
			func(_, _ gfx.ID) {
				m.vqbDragConnect()
			})
	}
	box.Children(func() {
		ui.Text(c, title).FontSize(11).Bold().Grow(1)
	})
}

// vqbCanvasHint describes the canvas for the user: what a click does, and
// that the SQL follows from the boxes.
func (m *model) vqbCanvasHint() string {
	return tr("点击列勾选/取消；从主表拖到关联表可生成 JOIN 条件。")
}

// vqbCanvasSummary describes the canvas state in one line (the status bar
// under the canvas).
func (m *model) vqbCanvasSummary() string {
	lay := vqbCanvasLayoutOf(m.vqb, m.vqbColumns)
	ticked := 0
	for _, n := range lay.Nodes {
		if n.Kind == vqbNodeColumn && n.Selected {
			ticked++
		}
	}
	return fmt.Sprintf(tr("%d 个表 · %d 个已选列"), len(lay.Tables), ticked)
}

// vqbColumnRow renders one column of a box as a clickable row: a ticked
// column is marked, an unticked one is not.
func (m *model) vqbColumnRow(c ui.C, n vqbNode, theme *ui.Theme) {
	label := n.Column
	if n.Selected {
		label = "✓ " + label
	}
	btn := ui.Button(c, label).Ghost().XSmall().Width(n.W - 8).Height(n.H - 2)
	if n.Selected {
		btn = btn.Background(theme.Accent)
	}
	if btn.Clicked() {
		m.vqb = vqbToggleColumn(m.vqb, n.Table, n.Column)
		m.requestRepaint()
	}
}
