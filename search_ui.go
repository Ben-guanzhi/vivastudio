package main

// search_ui.go — the full-text search pane. A term field plus a results grid
// showing which table/column each hit came from. Search runs as an effect; the
// pane only renders the last merged result.

import (
	"fmt"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

func (m *model) searchPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("搜索")).FontSize(11).Muted()
			ui.TextField(c, &m.searchTerm, tr("搜索文本"), tr("输入要查找的文本…")).Grow(1)
			if m.searchRunning {
				ui.Spinner(c)
			} else if ui.Button(c, tr("搜索")).Small().Clicked() {
				c.After(func() { m.startSearch() })
			}
			// Enter in the field submits, like DBeaver's find bar.
			if ui.Shortcut(c, 0, "enter") {
				c.After(func() { m.startSearch() })
			}
		})
		ui.Text(c, tr("在对象树里展开的表才会加载列并参与搜索；命中值按列一一列出。")).FontSize(10).Muted()
		if m.searchErr != "" {
			ui.Text(c, m.searchErr).FontSize(12).Color(theme.Danger)
		}
		for _, e := range m.searchResult.Errs {
			ui.Text(c, tr("✗ ")+e).FontSize(11).Color(theme.Danger)
		}
		summary := fmt.Sprintf(tr("扫描 %d 张表 · %d 条命中"), m.searchResult.Scanned, len(m.searchResult.Hits))
		if m.searchResult.Truncated {
			summary += tr("（已截断）")
		}
		ui.Text(c, summary).FontSize(11).Muted()
		if len(m.searchResult.Hits) == 0 {
			if !m.searchRunning {
				ui.Text(c, tr("没有命中。")).FontSize(12).Muted()
			}
			return
		}
		rows := ui.TableRows{}
		for _, h := range m.searchResult.Hits {
			src := h.Table
			if h.Schema != "" {
				src = h.Schema + "." + h.Table
			}
			rows = append(rows, []string{src, h.Column, h.Value})
		}
		ui.Table(c, &m.searchGrid, ui.TableSpec{
			Headers: []string{tr("表"), tr("列"), tr("值")},
			Columns: []components.TableColumn{{Width: 180}, {Width: 140}, {}},
			Source:  &rows, Striped: true,
		}).Fill()
		// Copy the results as TSV via the existing clipboard helper path.
		if ui.Button(c, tr("复制结果")).Ghost().XSmall().Clicked() {
			c.After(func() {
				var b []byte
				for _, h := range m.searchResult.Hits {
					b = append(b, []byte(h.Schema+"\t"+h.Table+"\t"+h.Column+"\t"+h.Value+"\n")...)
				}
				_ = app.SetClipboardText(string(b))
				m.toast.Show(tr("已复制搜索结果"), "", ui.ToastSuccess)
			})
		}
	})
}
