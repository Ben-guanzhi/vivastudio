package main

// checkfk_ui.go — the CHECK-constraint editor.
//
// The shape follows the index and foreign-key editor: a draft, the statement
// it would send, and a confirmation. An engine that keeps its CHECK clauses
// inside the table definition (SQLite) cannot change one without a rebuild,
// so it is named as unsupported rather than offered a statement that fails.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// openCheckEditor starts a new CHECK constraint on the table the structure
// pane shows.
func (m *model) openCheckEditor() {
	if m.detailTable == "" {
		return
	}
	m.chkOpen = true
	m.chkDraft = checkDraft{Name: "chk_" + m.detailTable}
	m.chkErr = ""
	m.chkPending = ""
	m.updateCheckDDL()
}

// updateCheckDDL re-renders the statement the draft would send.
func (m *model) updateCheckDDL() {
	conn := m.activeConn()
	if conn == nil {
		m.chkDDL = ""
		m.chkErr = tr("先连接一个数据库")
		return
	}
	stmt, err := createCheckDDL(m.browseSchema, m.detailTable, m.chkDraft, conn.Profile.Kind)
	if err != nil {
		m.chkDDL = ""
		m.chkErr = err.Error()
		return
	}
	m.chkDDL = stmt
	m.chkErr = ""
}

// applyCheckDDL sends the previewed statement.
func (m *model) applyCheckDDL() {
	conn := m.activeConn()
	if conn == nil {
		m.chkErr = tr("先连接一个数据库")
		return
	}
	if strings.TrimSpace(m.chkDDL) == "" {
		m.chkErr = tr("语句还不完整")
		return
	}
	m.gen++
	m.chkKey = chkKey{conn: conn, stmt: m.chkDDL, gen: m.gen}
	m.requestRepaint()
}

// applyCheckDelete sends the drop statement for one constraint.
func (m *model) applyCheckDelete(name string) {
	conn := m.activeConn()
	if conn == nil {
		m.chkErr = tr("先连接一个数据库")
		return
	}
	stmt := dropCheckDDL(m.browseSchema, m.detailTable, name, conn.Profile.Kind)
	if strings.TrimSpace(stmt) == "" {
		m.chkErr = tr("无法生成删除语句")
		return
	}
	m.chkPending = ""
	m.gen++
	m.chkKey = chkKey{conn: conn, stmt: stmt, gen: m.gen}
	m.requestRepaint()
}

// checkDeleteButton is the two-step confirmed delete of one constraint.
func (m *model) checkDeleteButton(c ui.C, name string) {
	if m.chkPending == name {
		if ui.Button(c, tr("确认删除")).Destructive().XSmall().Clicked() {
			c.After(func() { m.applyCheckDelete(name) })
		}
		return
	}
	if ui.Button(c, tr("删除")).Ghost().XSmall().Clicked() {
		m.chkPending = name
	}
}

// checkEditorDialog is the editor: the constraint's name and expression, the
// statement it would send, and the button that sends it.
func (m *model) checkEditorDialog(c ui.C) {
	if !m.chkOpen {
		return
	}
	theme := c.Theme()
	ui.Modal(c, &m.chkOpen, tr("新建约束"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("表：")+m.detailTable).FontSize(11).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("名称")).FontSize(11).Muted().Width(70)
				ui.TextField(c, &m.chkDraft.Name, tr("名称"), "chk_name").Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("表达式")).FontSize(11).Muted().Width(70)
				ui.TextField(c, &m.chkDraft.Expression, tr("表达式"), tr("age > 0")).Grow(1)
			})
			ui.Text(c, tr("表达式按引擎方言解释；无效的表达式由服务器拒绝。")).FontSize(10).Muted()
			// The statement the draft would send.
			m.updateCheckDDL()
			if m.chkDDL != "" {
				ui.Text(c, tr("将要执行：")).FontSize(11).Muted()
				ui.Paragraph(c, m.chkDDL, 400).FontSize(11).Mono()
			}
			if m.chkErr != "" {
				ui.Text(c, m.chkErr).FontSize(12).Color(theme.Danger)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.chkOpen = false
			}
			if ui.Button(c, tr("执行")).Clicked() {
				c.After(func() { m.applyCheckDDL() })
			}
		})
	})
}
