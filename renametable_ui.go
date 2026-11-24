package main

// renametable_ui.go — the table-rename dialog. It is deliberately small: a
// new name, the dialect-correct statement, and the same guarded execution the
// designer uses. The catalog refresh afterwards is the part that makes the
// tree honest — a rename that succeeded but still shows the old name in the
// navigator is worse than one that visibly failed.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// openTableRename seeds the rename dialog from a tree row.
func (m *model) openTableRename(schema, table string) {
	conn := m.activeConn()
	if conn == nil {
		m.toast.Show(tr("没有连接"), tr("先连接一个引擎"), ui.ToastWarning)
		return
	}
	m.renSchema = schema
	m.renOld = table
	m.renNew = table
	m.renDDL = ""
	m.renErr = ""
	m.renConfirm = false
	m.renOpen = true
	m.refreshRenameDDL()
	m.requestRepaint()
}

// refreshRenameDDL rebuilds the preview from the current input.
func (m *model) refreshRenameDDL() {
	m.renErr = ""
	stmt, err := renameTableDDL(m.renSchema, m.renOld, strings.TrimSpace(m.renNew),
		m.activeEngineKind())
	if err != nil {
		m.renErr = err.Error()
		m.renDDL = ""
		return
	}
	m.renDDL = stmt
}

// renameDialog renders the dialog: one field, a live preview, and the
// two-step confirmation a schema change requires.
func (m *model) renameDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.renOpen, tr("重命名表"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
				ui.Text(c, tr("原名")).FontSize(11).Muted().Width(80)
				ui.Text(c, m.renOld).FontSize(12).Mono().Grow(1)
			})
			ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
				ui.Text(c, tr("新名")).FontSize(11).Muted().Width(80)
				ui.TextField(c, &m.renNew, "", "orders_new").Grow(1)
			})
			m.refreshRenameDDL()
			if m.renErr != "" {
				ui.Text(c, m.renErr).FontSize(11).Color(theme.Danger)
			}
			ui.Text(c, tr("DDL 预览")).FontSize(12).Bold().Muted()
			ui.Column(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Children(func() {
				ui.Paragraph(c, m.renDDL, 20).FontSize(11).Mono()
			})
			if m.renConfirm {
				ui.Row(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tr("确认重命名？依赖此表的视图/代码需要相应调整，权限通常跟随对象本身。")).FontSize(11).Color(theme.Danger).Grow(1)
					if ui.Button(c, tr("确认执行")).Destructive().Small().Clicked() {
						c.After(func() { m.executeTableRename() })
					}
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.renOpen = false
				m.renConfirm = false
			}
			if ui.Button(c, tr("执行")).Clicked() {
				if m.renDDL != "" {
					m.renConfirm = true
				}
			}
		})
	})
}

// executeTableRename runs the reviewed statement and refreshes the catalog so
// the navigator shows the new name.
func (m *model) executeTableRename() {
	stmt := m.renDDL
	m.renOpen = false
	m.renConfirm = false
	if stmt == "" {
		return
	}
	m.executeNow(stmt)
	m.startLoad()
}
