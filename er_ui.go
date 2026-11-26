package main

// er_ui.go — GPU canvas renderer for the ER diagram. It reads the pure layout
// from er.go and paints entity boxes and FK edges into a ui.Slot's Draw hook.
// Panning is not needed for a catalog-sized diagram: a zoom control and the
// slot's own scroll keep every table reachable.

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// erAbs avoids shadowing Go's builtin min/max with a package-level abs.
func erAbs(a float32) float32 {
	if a < 0 {
		return -a
	}
	return a
}

// erPane is the ER tab. It builds the layout from the currently loaded catalog
// every paint (cheap: a few dozen tables), then draws it on the canvas.
func (m *model) erPane(c ui.C) {
	theme := c.Theme()
	entities, edges := buildERDWithVirtual(m.schemas, defaultERDOptions(), m.vFks)
	// Force-directed layout: compute once per catalog snapshot (deterministic
	// result), cache across paints, and drop the grid layout entirely.
	if m.erForce {
		id := struct{ n, e int }{len(entities), len(edges)}
		if m.erForceCacheID != id || m.erForceCache == nil {
			work := make([]erEntity, len(entities))
			copy(work, entities)
			for i := range work {
				work[i].X, work[i].Y = 0, 0
			}
			m.erForceCache = erforceLayout(work, edges, 300)
			m.erForceCacheID = id
		}
		entities = m.erForceCache
	}
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("ER 图")).FontSize(14).Bold()
			ui.Text(c, fmt.Sprintf(tr("%d 个实体 · %d 条关系"), len(entities), len(edges))).FontSize(11).Muted()
			ui.Spacer(c)
			if ui.Button(c, tr("虚拟外键")).Ghost().XSmall().Tooltip(tr("定义逻辑外键（不修改数据库）")).Clicked() {
				m.openVirtualFKDialog()
			}
			// Switch the whole diagram between the grid layout and a
			// force-directed one. A deterministic algorithm is used, so
			// re-enabling after a catalog change re-clusters the new shape.
			forceLabel := tr("力导向布局")
			if m.erForce {
				forceLabel = tr("网格布局")
			}
			if ui.Button(c, forceLabel).Ghost().XSmall().Tooltip(tr("按外键关系聚类。")).Clicked() {
				m.erForce = !m.erForce
				m.erForceCache = nil
			}
			if ui.Button(c, "−").Ghost().XSmall().Tooltip(tr("缩小")).Clicked() {
				if m.erZoom > 0.4 {
					m.erZoom -= 0.1
				}
			}
			ui.Text(c, fmt.Sprintf("%.0f%%", m.erZoom*100)).FontSize(10).Muted().Mono()
			if ui.Button(c, "+").Ghost().XSmall().Tooltip(tr("放大")).Clicked() {
				if m.erZoom < 2.5 {
					m.erZoom += 0.1
				}
			}
			if ui.Button(c, tr("适应")).Ghost().XSmall().Tooltip(tr("恢复 100%")).Clicked() {
				m.erZoom = 1
			}
			if ui.Button(c, tr("SVG")).Ghost().XSmall().Tooltip(tr("矢量文件")).Clicked() {
				m.erExportKind = "svg"
				c.After(func() { m.pickERExportPath() })
			}
			if ui.Button(c, tr("PNG")).Ghost().XSmall().Tooltip(tr("位图文件")).Clicked() {
				m.erExportKind = "png"
				c.After(func() { m.pickERExportPath() })
			}
		})
		if m.erExportErr != "" {
			ui.Text(c, m.erExportErr).FontSize(11).Color(theme.Danger)
		}
		if m.erExportPath != "" {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, m.erExportPath).FontSize(11).Mono().Muted().Grow(1)
				if ui.Button(c, tr("写出")).Outline().XSmall().Clicked() {
					c.After(func() {
						if m.erExportKind == "png" {
							m.exportERDiagramPNG()
						} else {
							m.exportERDiagram()
						}
					})
				}
			})
		}
		if len(entities) == 0 {
			ui.Text(c, tr("没有可显示的实体。连接并在对象树里展开表以加载其列与外键。")).FontSize(12).Muted()
			return
		}
		if len(edges) == 0 {
			ui.Text(c, tr("未发现外键关系：在对象树里展开各表的列分支会同时加载外键，关系连线随之出现。")).FontSize(10).Muted()
		}
		ui.Scroll(c).Fill().Children(func() {
			zoom := m.erZoom
			if zoom <= 0 {
				zoom = 1
			}
			// The slot's draw hook receives the final rect; compute the diagram's
			// bounding box and paint a canvas slot large enough to hold it.
			canvasW, canvasH := erdExtent(entities, zoom)
			ui.Slot(c).Width(canvasW).Height(canvasH).Draw(func(d *ui.DrawContext) {
				drawERD(d.Canvas, d.Rect, theme, entities, edges, zoom)
			})
		})
	})
}

// erdExtent is the diagram's scaled width/height, with a little padding.
func erdExtent(entities []erEntity, zoom float32) (float32, float32) {
	var maxX, maxY float32
	for _, e := range entities {
		if x := (e.X + e.W) * zoom; x > maxX {
			maxX = x
		}
		if y := (e.Y + e.H) * zoom; y > maxY {
			maxY = y
		}
	}
	return maxX + 24, maxY + 24
}

// drawERD paints edges first (below boxes), then each entity's header, columns
// and primary-key marker.
func drawERD(canvas *gfx.Canvas, bounds gfx.Rect, theme *gfx.Theme, entities []erEntity, edges []erEdge, zoom float32) {
	originX, originY := bounds.X+12, bounds.Y+12
	pos := func(e erEntity) gfx.Rect {
		return gfx.Rect{
			X: originX + e.X*zoom, Y: originY + e.Y*zoom,
			Width: e.W * zoom, Height: e.H * zoom,
		}
	}
	// Edges: orthogonal polyline from the FK columns' right edge to the
	// referenced table's left edge (or around for a self-reference).
	lineColor := theme.Border
	lineColor.Alpha = 1
	for _, edge := range edges {
		if edge.From < 0 || edge.From >= len(entities) || edge.To < 0 || edge.To >= len(entities) {
			continue
		}
		from, to := pos(entities[edge.From]), pos(entities[edge.To])
		fx, fy := from.X+from.Width, from.Y+from.Height*0.55
		tx, ty := to.X, to.Y+to.Height*0.55
		if edge.From == edge.To {
			// Self-reference: a small loop to the right of the box.
			fx, fy = from.X+from.Width, from.Y+from.Height*0.6
			tx, ty = from.X+from.Width, from.Y+from.Height*0.9
			drawERLine(canvas, fx, fy, fx+18*zoom, fy, lineColor, zoom)
			drawERLine(canvas, fx+18*zoom, fy, fx+18*zoom, ty, lineColor, zoom)
			drawERLine(canvas, fx+18*zoom, ty, tx, ty, lineColor, zoom)
			continue
		}
		midX := fx + (tx-fx)*0.5
		drawERLine(canvas, fx, fy, midX, fy, lineColor, zoom)
		drawERLine(canvas, midX, fy, midX, ty, lineColor, zoom)
		drawERLine(canvas, midX, ty, tx, ty, lineColor, zoom)
	}
	// Entities.
	titleStyle := gfx.TextStyle{Size: 12 * zoom, Weight: gfx.WeightBold, Color: theme.Foreground}
	colStyle := gfx.TextStyle{Size: 11 * zoom, Color: theme.Foreground}
	pkStyle := gfx.TextStyle{Size: 11 * zoom, Color: theme.Accent}
	headerH, rowH := erdEntityHeight(1, defaultERDOptions())-defaultERDOptions().RowH, defaultERDOptions().RowH
	for _, e := range entities {
		r := pos(e)
		canvas.RoundedBorder(r, 6*zoom, 1, theme.Border, theme.Card)
		head := gfx.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: headerH * zoom}
		canvas.Rounded(head, 6*zoom, theme.Muted)
		label := e.Name
		if e.Schema != "" {
			label = e.Schema + "." + e.Name
		}
		canvas.Label("  "+label, head, titleStyle)
		for i, col := range e.Columns {
			y := r.Y + headerH*zoom + float32(i)*rowH*zoom
			cell := gfx.Rect{X: r.X, Y: y, Width: r.Width, Height: rowH * zoom}
			style := colStyle
			mark := "  "
			if col.IsPrimaryKey {
				style = pkStyle
				mark = "🔑"
			}
			canvas.Label(mark+" "+col.Name+"  "+col.Type, cell, style)
		}
	}
}

// drawERLine paints one axis-aligned segment as a thin filled rectangle.
func drawERLine(canvas *gfx.Canvas, x1, y1, x2, y2 float32, color gfx.Color, zoom float32) {
	thick := max(float32(1), 1.2*zoom)
	if y1 == y2 {
		left := min(x1, x2)
		canvas.Fill(gfx.Rect{X: left, Y: y1 - thick/2, Width: erAbs(x2 - x1), Height: thick}, color)
	} else {
		top := min(y1, y2)
		canvas.Fill(gfx.Rect{X: x1 - thick/2, Y: top, Width: thick, Height: erAbs(y2 - y1)}, color)
	}
}
