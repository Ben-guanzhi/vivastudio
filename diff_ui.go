package main

// diff_ui.go — the comparison pane with two modes: 结构 (schema diff against a
// cached catalog snapshot) and 数据 (row-level diff between two live
// connections' same-named tables, keyed by primary key).

import (
	"fmt"
	"strings"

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

// setDiffMode switches the pane and seeds the data mode's defaults.
func (m *model) setDiffMode(mode string) {
	m.diffMode = mode
	if mode == "data" {
		if m.cmpTable == "" && m.browseTable != "" {
			m.cmpTable = m.browseTable
		}
		if m.cmpTargetConn == "" {
			for _, name := range m.connNames() {
				if name != m.activeKey {
					m.cmpTargetConn = name
					break
				}
			}
		}
	}
	m.requestRepaint()
}

// diffModeButton draws one mode toggle; the active mode reads solid.
func (m *model) diffModeButton(c ui.C, mode, label string) {
	btn := ui.Button(c, label)
	if m.diffMode == mode {
		btn = btn.Small()
	} else {
		btn = btn.Ghost().XSmall()
	}
	if btn.Clicked() {
		m.setDiffMode(mode)
	}
}

func (m *model) diffPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("对比")).FontSize(14).Bold()
			m.diffModeButton(c, "struct", tr("结构"))
			m.diffModeButton(c, "data", tr("数据"))
			ui.Spacer(c)
		})
		if m.diffMode == "data" {
			m.dataDiffSection(c)
			return
		}
		m.structDiffSection(c, theme)
	})
}

// structDiffSection is the schema comparison against a cached snapshot.
func (m *model) structDiffSection(c ui.C, theme *ui.Theme) {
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
}

// dataDiffSection compares one table's rows between the live connection and a
// second live connection, keyed by the table's primary key.
func (m *model) dataDiffSection(c ui.C) {
	theme := c.Theme()
	left := tr("当前连接")
	if conn := m.activeConn(); conn != nil {
		left = conn.Profile.Name
	}
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("左")).FontSize(11).Muted().Width(20)
		ui.Text(c, left+" · "+m.browseTitle()).FontSize(12).Mono().Grow(1)
	})
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("右")).FontSize(11).Muted().Width(20)
		ui.Select(c, &m.cmpTargetConn, m.connNames(), func(s string) string { return s }).Width(160)
		ui.Text(c, tr("表")).FontSize(11).Muted().Width(24)
		ui.TextField(c, &m.cmpTable, tr("表名"), m.browseTable).Width(180)
		if m.cmpRunning {
			ui.Spinner(c)
		} else if ui.Button(c, tr("对比")).Small().Clicked() {
			c.After(func() { m.armDataCompare() })
		}
	})
	ui.Text(c, tr("按键列（主键；无主键退化为整行）逐行比对，两侧各取前 5000 行。")).FontSize(10).Muted()
	if m.cmpErr != "" {
		ui.Text(c, m.cmpErr).FontSize(12).Color(theme.Danger)
	}
	rep := m.rowDiffReport
	if rep.LeftRows == 0 && rep.RightRows == 0 && len(rep.Diffs) == 0 {
		ui.Text(c, tr("选好右侧连接后点“对比”。")).FontSize(11).Muted()
		return
	}
	summary := fmt.Sprintf(tr("左 %d 行 / 右 %d 行 · 仅左 %d · 仅右 %d · 变更 %d · 相同 %d"),
		rep.LeftRows, rep.RightRows, rep.OnlyLeft, rep.OnlyRight, rep.Changed, rep.Same)
	if rep.Truncated {
		summary += tr("（差异已截断）")
	}
	state := tr("两端数据一致。")
	if len(rep.Diffs) > 0 {
		state = summary
	}
	color := theme.Success
	if len(rep.Diffs) > 0 {
		color = theme.Accent
	}
	ui.Text(c, state).FontSize(12).Color(color)
	if len(rep.Diffs) == 0 {
		return
	}
	rows := ui.TableRows{}
	for _, d := range rep.Diffs {
		rows = append(rows, []string{d.Key, rowDiffKindLabel(d.Kind), strings.Join(d.Changed, ","), rowPreview(d.Left), rowPreview(d.Right)})
	}
	ui.Table(c, &m.cmpGrid, ui.TableSpec{
		Headers: []string{tr("键"), tr("差异"), tr("变更列"), tr("左侧行"), tr("右侧行")},
		Columns: []components.TableColumn{{Width: 140}, {Width: 90}, {Width: 160}, {}, {}},
		Source:  &rows, Striped: true,
	}).Fill()
	if len(rep.KeyMissing) > 0 {
		ui.Text(c, tr("键列缺失：")+strings.Join(rep.KeyMissing, ", ")).FontSize(10).Color(theme.Danger)
	}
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

// rowPreview renders a diff row's first cells for the summary columns; a nil
// side (row only exists on the other side) is an explicit dash.
func rowPreview(row []string) string {
	if row == nil {
		return "-"
	}
	n := 3
	if len(row) < n {
		n = len(row)
	}
	return strings.Join(row[:n], " · ")
}

func rowDiffKindLabel(kind string) string {
	switch kind {
	case "only-left":
		return tr("仅左侧")
	case "only-right":
		return tr("仅右侧")
	case "changed":
		return tr("值不同")
	default:
		return kind
	}
}
