package main

// virtualfk_ui.go — the virtual-foreign-key dialog. It lists persisted logical
// relationships and an add form; nothing here touches the database.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// openVirtualFKDialog opens the manager, resetting the add form.
func (m *model) openVirtualFKDialog() {
	m.vFKErr = ""
	m.vFKForm = virtualFK{}
	m.vFKCols, m.vFKRefCols = "", ""
	m.vFKOpen = true
}

// submitVirtualFK validates and persists the form, then refreshes the dialog.
func (m *model) submitVirtualFK() {
	vf := m.vFKForm
	vf.Schema = m.browseSchema
	vf.Columns = splitColumnList(m.vFKCols)
	vf.RefColumns = splitColumnList(m.vFKRefCols)
	list, err := addVirtualFK(m.vFks, vf)
	if err != nil {
		m.vFKErr = err.Error()
		return
	}
	m.vFks = list
	m.vFKErr = ""
	m.vFKForm = virtualFK{}
	m.vFKCols, m.vFKRefCols = "", ""
}

// deleteVirtualFK removes one persisted relationship.
func (m *model) deleteVirtualFK(i int) {
	list, err := removeVirtualFK(m.vFks, i)
	if err != nil {
		m.vFKErr = err.Error()
		return
	}
	m.vFks = list
	m.vFKErr = ""
}

// virtualFKDialog is the modal manager.
func (m *model) virtualFKDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.vFKOpen, tr("虚拟外键（逻辑关联）"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("虚拟外键保存在本地，只在 ER 图中作为关系线显示，不会修改数据库结构。")).FontSize(11).Muted()
			if len(m.vFks) > 0 {
				ui.Text(c, tr("已有的虚拟外键")).FontSize(12).Bold().Muted()
				ui.Scroll(c).Height(140).FillWidth().Gap(2).Children(func() {
					for i, vf := range m.vFks {
						i := i
						ui.Row(c.KeyInt(i)).FillWidth().Gap(6).Items(ui.Center).PadY(2).Children(func() {
							label := vf.Table + "(" + strings.Join(vf.Columns, ",") + ") → " +
								vf.RefTable + "(" + strings.Join(vf.RefColumns, ",") + ")"
							ui.Text(c, label).FontSize(11).Mono().Grow(1)
							if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("删除")).Clicked() {
								m.deleteVirtualFK(i)
							}
						})
					}
				})
			}
			ui.Text(c, tr("新增虚拟外键")).FontSize(12).Bold().Muted()
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, tr("本表")).FontSize(11).Width(40)
				ui.TextField(c, &m.vFKForm.Table, tr("本表"), "orders").Width(150)
				ui.Text(c, tr("列")).FontSize(11).Width(24)
				ui.TextField(c, &m.vFKCols, tr("列"), "user_id").Grow(1)
			})
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目标表")).FontSize(11).Width(40)
				ui.TextField(c, &m.vFKForm.RefTable, tr("目标表"), "users").Width(150)
				ui.Text(c, tr("目标列")).FontSize(11).Width(48)
				ui.TextField(c, &m.vFKRefCols, tr("目标列"), "id").Grow(1)
			})
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, tr("名称")).FontSize(11).Width(40)
				ui.TextField(c, &m.vFKForm.Name, tr("名称"), tr("可选")).Grow(1)
			})
			if m.vFKErr != "" {
				ui.Text(c, m.vFKErr).FontSize(12).Color(theme.Danger)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if ui.Button(c, tr("添加")).Clicked() {
				c.After(func() { m.submitVirtualFK() })
			}
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Outline().Clicked() {
				m.vFKOpen = false
			}
		})
	})
}
