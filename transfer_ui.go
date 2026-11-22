package main

// transfer_ui.go — the table-to-table transfer wizard: the browsed table is
// the source; the user picks a target connection and table name. The run is
// one transaction on the target (create-if-absent), like the file import.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// transferDialog is the transfer wizard modal.
func (m *model) transferDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.xferOpen, tr("数据传输"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("来源")).FontSize(11).Muted().Width(70)
				ui.Text(c, m.xferSrcName+" · "+m.browseTitle()).FontSize(12).Mono().Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目标连接")).FontSize(11).Muted().Width(70)
				ui.Select(c, &m.xferDstConn, m.connNames(), func(s string) string { return s }).Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目标表")).FontSize(11).Muted().Width(70)
				ui.TextField(c, &m.xferDstTable, tr("表名"), m.browseTable).Grow(1)
			})
			ui.Text(c, tr("目标表不存在时自动创建（全 TEXT 列，按列名匹配）；整个传输在目标库的一个事务里完成，失败即整体回滚。")).FontSize(10).Muted()
			ui.Text(c, fmt.Sprintf(tr("最多传输 %d 行"), 10000)).FontSize(10).Muted()
			if m.xferErr != "" {
				ui.Text(c, m.xferErr).FontSize(12).Color(theme.Danger)
			}
			if m.xferRunning {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在传输…")).FontSize(11).Muted()
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.xferOpen = false
			}
			if m.xferRunning {
				ui.Spinner(c)
			} else if ui.Button(c, tr("开始传输")).Clicked() {
				c.After(func() { m.armTransfer() })
			}
		})
	})
}
