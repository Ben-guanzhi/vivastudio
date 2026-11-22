package main

// indexfk_ui.go — the index and foreign-key editor.
//
// Both are DDL, so both follow the table designer's shape: a draft, a live
// statement preview, and a confirmation before the statement is sent. The
// preview is the promise: what the dialog shows is what the server receives.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// openIndexEditor starts a new index on the table the structure pane shows.
func (m *model) openIndexEditor() {
	if m.detailTable == "" {
		return
	}
	m.idxOpen = true
	m.idxMode = "index"
	m.idxEdit = false
	m.idxTarget = ""
	m.idxDraft = indexDraft{Name: "idx_" + m.detailTable}
	m.idxErr = ""
	m.idxPending = ""
	m.updateIndexDDL()
}

// openForeignKeyEditor starts a new foreign key on the table.
func (m *model) openForeignKeyEditor() {
	if m.detailTable == "" {
		return
	}
	m.idxOpen = true
	m.idxMode = "fk"
	m.idxEdit = false
	m.idxTarget = ""
	m.fkDraft = foreignKeyDraft{Name: "fk_" + m.detailTable}
	m.idxErr = ""
	m.idxPending = ""
	m.updateIndexDDL()
}

// updateIndexDDL re-renders the statement the draft would send.
func (m *model) updateIndexDDL() {
	kind := m.activeDialect()
	switch m.idxMode {
	case "index":
		stmt, err := createIndexDDL(m.browseSchema, m.detailTable, m.idxDraft, kind)
		if err != nil {
			m.idxDDL = ""
			m.idxErr = err.Error()
			return
		}
		m.idxDDL = stmt
	default:
		stmt, err := createForeignKeyDDL(m.browseSchema, m.detailTable, m.fkDraft, kind)
		if err != nil {
			m.idxDDL = ""
			m.idxErr = err.Error()
			return
		}
		m.idxDDL = stmt
	}
	m.idxErr = ""
}

// activeDialect is the current connection's engine, as the kernel spells it.
func (m *model) activeDialect() string {
	conn := m.activeConn()
	if conn == nil {
		return ""
	}
	return conn.Profile.Kind
}

// applyIndexDDL sends the previewed statement.
func (m *model) applyIndexDDL() {
	conn := m.activeConn()
	if conn == nil {
		m.idxErr = tr("先连接一个数据库")
		return
	}
	if strings.TrimSpace(m.idxDDL) == "" {
		m.idxErr = tr("语句还不完整")
		return
	}
	m.gen++
	m.idxApplyKey = idxApplyKey{conn: conn, stmt: m.idxDDL, gen: m.gen}
	m.requestRepaint()
}

// indexFKDialog is the editor: the draft's fields, the statement it would
// send, and the button that sends it.
func (m *model) indexFKDialog(c ui.C) {
	if !m.idxOpen {
		return
	}
	theme := c.Theme()
	title := tr("新建索引")
	if m.idxMode == "fk" {
		title = tr("新建外键")
	}
	ui.Modal(c, &m.idxOpen, title, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("表：")+m.detailTable).FontSize(11).Muted()
			if m.idxMode == "index" {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("名称")).FontSize(11).Muted().Width(70)
					ui.TextField(c, &m.idxDraft.Name, tr("名称"), "idx_name").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("列")).FontSize(11).Muted().Width(70)
					ui.TextField(c, &m.idxColumnsText, tr("列"), tr("col1, col2")).Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Checkbox(c, &m.idxDraft.Unique, tr("唯一索引")).Clicked()
				})
			} else {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("名称")).FontSize(11).Muted().Width(70)
					ui.TextField(c, &m.fkDraft.Name, tr("名称"), "fk_name").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("本地列")).FontSize(11).Muted().Width(70)
					ui.TextField(c, &m.fkLocalText, tr("本地列"), tr("org_id")).Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("目标表")).FontSize(11).Muted().Width(70)
					ui.TextField(c, &m.fkDraft.RefTable, tr("目标表"), "orgs").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("目标列")).FontSize(11).Muted().Width(70)
					ui.TextField(c, &m.fkRefText, tr("目标列"), "id").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("ON DELETE")).FontSize(11).Muted().Width(70)
					ui.Select(c, &m.fkDraft.OnDelete, fkActions, func(s string) string { return s }).Width(140)
					ui.Text(c, tr("ON UPDATE")).FontSize(11).Muted().Width(70)
					ui.Select(c, &m.fkDraft.OnUpdate, fkActions, func(s string) string { return s }).Width(140)
				})
			}
			// The statement the draft would send. The fields above are read
			// back first: the preview must follow what the user typed.
			m.syncIndexDraftFromText()
			if m.idxDDL != "" {
				ui.Text(c, tr("将要执行：")).FontSize(11).Muted()
				ui.Paragraph(c, m.idxDDL, 400).FontSize(11).Mono()
			}
			if m.idxErr != "" {
				ui.Text(c, m.idxErr).FontSize(12).Color(theme.Danger)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.idxOpen = false
			}
			if ui.Button(c, tr("执行")).Clicked() {
				c.After(func() { m.applyIndexDDL() })
			}
		})
	})
}

// syncIndexDraftFromText copies the editor's text fields into the draft and
// re-renders the statement.
func (m *model) syncIndexDraftFromText() {
	m.idxDraft.Columns = splitIndexColumns(m.idxColumnsText)
	m.fkDraft.Columns = splitIndexColumns(m.fkLocalText)
	m.fkDraft.RefColumns = splitIndexColumns(m.fkRefText)
	m.updateIndexDDL()
}

// detailIndexesActions renders the index list's toolbar.
func (m *model) detailIndexesActions(c ui.C) {
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("索引")).FontSize(12).Bold().Muted()
		ui.Spacer(c)
		if ui.Button(c, tr("＋ 新建")).Outline().XSmall().Clicked() {
			c.After(func() { m.openIndexEditor() })
		}
	})
}

// detailForeignsActions renders the foreign-key list's toolbar.
func (m *model) detailForeignsActions(c ui.C) {
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("外键")).FontSize(12).Bold().Muted()
		ui.Spacer(c)
		if ui.Button(c, tr("＋ 新建")).Outline().XSmall().Clicked() {
			c.After(func() { m.openForeignKeyEditor() })
		}
	})
}

// indexDeleteButton is the two-step confirmed delete of one index.
func (m *model) indexDeleteButton(c ui.C, name string) {
	if m.idxPending == "index\x00"+name {
		if ui.Button(c, tr("确认删除")).Destructive().XSmall().Clicked() {
			c.After(func() { m.applyIndexDelete("index", name) })
		}
		return
	}
	if ui.Button(c, tr("删除")).Ghost().XSmall().Clicked() {
		m.idxPending = "index\x00" + name
	}
}

// foreignKeyDeleteButton is the two-step confirmed delete of one constraint.
func (m *model) foreignKeyDeleteButton(c ui.C, name string) {
	if m.idxPending == "fk\x00"+name {
		if ui.Button(c, tr("确认删除")).Destructive().XSmall().Clicked() {
			c.After(func() { m.applyIndexDelete("fk", name) })
		}
		return
	}
	if ui.Button(c, tr("删除")).Ghost().XSmall().Clicked() {
		m.idxPending = "fk\x00" + name
	}
}

// applyIndexDelete sends the drop statement for one index or constraint.
func (m *model) applyIndexDelete(kind, name string) {
	conn := m.activeConn()
	if conn == nil {
		m.idxErr = tr("先连接一个数据库")
		return
	}
	dialect := conn.Profile.Kind
	var stmt string
	if kind == "fk" {
		stmt = dropForeignKeyDDL(m.browseSchema, m.detailTable, name, dialect)
	} else {
		stmt = dropIndexDDL(m.browseSchema, m.detailTable, name, dialect)
	}
	if strings.TrimSpace(stmt) == "" {
		m.idxErr = tr("无法生成删除语句")
		return
	}
	m.idxPending = ""
	m.gen++
	m.idxApplyKey = idxApplyKey{conn: conn, stmt: stmt, gen: m.gen}
	m.requestRepaint()
}

// indexFKError renders the editor's error, when there is one.
func (m *model) indexFKError(c ui.C) {
	if m.idxErr == "" {
		return
	}
	ui.Text(c, m.idxErr).FontSize(12).Color(c.Theme().Danger)
}
