package main

// params_ui.go — the named-parameter prompt. A statement carrying `:name`
// parameters opens this dialog on run: one editable row per parameter, values
// pre-filled with the session's last run, bound (never spliced) on confirm.

import (
	"github.com/vivaui/viva/ui"
)

// paramDialog is the named-parameter prompt modal.
func (m *model) paramDialog(c ui.C) {
	ui.Modal(c, &m.paramOpen, tr("查询参数"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("这条语句包含命名参数（:name），填写后执行；值按文本绑定，不会拼进 SQL。")).FontSize(11).Muted()
			ui.Text(c, tr("支持 :name 形式；@var / $var / ? 与 PostgreSQL 的 :: 保持原样。")).FontSize(10).Muted()
			for i := range m.paramRows {
				i := i
				row := &m.paramRows[i]
				ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, ":"+row.Name).FontSize(12).Mono().Width(150)
					ui.TextField(c, &row.Value, tr("值"), tr("参数值")).Grow(1)
				})
			}
			if len(m.paramRows) == 0 {
				ui.Text(c, tr("没有识别到参数。")).FontSize(12).Muted()
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				c.After(func() { m.cancelParams() })
			}
			if ui.Button(c, tr("执行")).Clicked() {
				c.After(func() { m.submitParams() })
			}
		})
	})
}
