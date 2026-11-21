package main

// diff_ui.go — the schema-comparison pane. It compares the live catalog (left)
// against a cached snapshot of another connection (right), using the pure
// diffSchemas logic. The cache is filled automatically as connections load.

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

// diffCachedNames lists the connection names that have a cached catalog.
func diffCachedNames() []string {
	cache := loadCatalogCache()
	var names []string
	for name := range cache {
		names = append(names, name)
	}
	return names
}

// runDiff compares the live catalog with the selected cached one.
func (m *model) runDiff() {
	if m.diffRightName == "" {
		m.diffErr = tr("先选择一个对比目标（已缓存的连接）")
		return
	}
	cache := loadCatalogCache()
	entry, ok := cache[m.diffRightName]
	if !ok {
		m.diffErr = tr("该连接还没有缓存目录，先连接并展开它")
		return
	}
	m.diffErr = ""
	m.diffResult = diffSchemas(m.schemas, entry.Schemas)
	m.requestRepaint()
}

func (m *model) diffPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("结构对比")).FontSize(14).Bold()
			ui.Spacer(c)
		})
		left := tr("当前连接")
		if conn := m.activeConn(); conn != nil {
			left = conn.Profile.Name
		}
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("左")).FontSize(11).Muted().Width(20)
			ui.Text(c, left).FontSize(12).Mono().Width(160)
			ui.Text(c, tr("右（缓存）")).FontSize(11).Muted().Width(70)
			ui.Select(c, &m.diffRightName, diffCachedNames(), func(s string) string { return s }).Width(180)
			if ui.Button(c, tr("对比")).Small().Clicked() {
				c.After(func() { m.runDiff() })
			}
		})
		if m.diffErr != "" {
			ui.Text(c, m.diffErr).FontSize(12).Color(theme.Danger)
		}
		r := m.diffResult
		if r.LeftCount == 0 && r.RightCount == 0 {
			ui.Text(c, tr("选择右侧连接并点“对比”。目录会在每次连接成功后自动缓存。")).FontSize(11).Muted()
			return
		}
		ui.Text(c, fmt.Sprintf(tr("表：左 %d / 右 %d · 表差异 %d · 列差异 %d"),
			r.LeftCount, r.RightCount, len(r.Tables), len(r.Columns))).FontSize(11).Muted()
		if len(r.Tables) == 0 && len(r.Columns) == 0 {
			ui.Text(c, tr("两端结构一致。")).FontSize(12).Color(theme.Success)
			return
		}
		// Table-level differences.
		ui.Text(c, tr("表差异")).FontSize(12).Bold().Muted()
		tableRows := ui.TableRows{}
		for _, t := range r.Tables {
			tableRows = append(tableRows, []string{t.Name, diffKindLabel(t.Kind)})
		}
		if len(tableRows) > 0 {
			ui.Table(c, &m.diffGrid, ui.TableSpec{
				Headers: []string{tr("表"), tr("差异")},
				Columns: []components.TableColumn{{Width: 220}, {Width: 140}},
				Source:  &tableRows, Striped: true,
			}).Height(float32(minInt(200, 34*(len(tableRows)+1))))
		}
		// Column-level differences.
		if len(r.Columns) > 0 {
			ui.Text(c, tr("列差异")).FontSize(12).Bold().Muted()
			ui.Scroll(c).Height(200).Gap(2).Children(func() {
				for _, col := range r.Columns {
					ui.Row(c).FillWidth().Gap(6).Items(ui.Center).PadY(2).Children(func() {
						ui.Text(c, col.Table+"."+col.Column).FontSize(11).Mono().Width(200)
						ui.Text(c, diffKindLabel(col.Kind)).FontSize(10).Color(theme.Accent).Width(100)
						if col.LeftType != "" {
							ui.Text(c, tr("左: ")+col.LeftType).FontSize(11).Muted()
						}
						if col.RightType != "" {
							ui.Text(c, tr("右: ")+col.RightType).FontSize(11).Muted()
						}
					})
				}
			})
		}
	})
}

func diffKindLabel(kind string) string {
	switch kind {
	case "only-left":
		return tr("仅左侧")
	case "only-right":
		return tr("仅右侧")
	case "type-changed":
		return tr("类型不同")
	default:
		return tr("共同")
	}
}
