package main

// comment_ui.go — the object-comment editor.
//
// A comment is metadata about an object, and each engine stores it in its own
// way. The dialog shows the statement it would send, and an engine that
// cannot store a comment says so instead of offering a statement that would
// fail.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// openCommentEditor opens the editor for the table's or a column's comment.
func (m *model) openCommentEditor(kind, current string) {
	if m.detailTable == "" {
		return
	}
	m.cmtOpen = true
	m.cmtText = current
	m.cmtErr = ""
	m.cmtTarget = commentTarget{
		Kind:   kind,
		Schema: m.browseSchema,
		Name:   m.detailTable,
	}
	if kind == "column" {
		m.cmtTarget.Column = m.pendingCommentColumn
		// MySQL's MODIFY needs the column's own type. Read it from the
		// expanded catalog instead of guessing — a wrong type would
		// silently change the column while "just setting a comment".
		if cols, ok := m.tableColumnsOf(m.browseSchema, m.detailTable); ok {
			for _, c := range cols {
				if strings.EqualFold(c.Name, m.cmtTarget.Column) {
					m.cmtTarget.ColumnType = c.Type
					break
				}
			}
		}
	}
	m.updateCommentDDL()
}

// updateCommentDDL re-renders the statement the editor would send.
func (m *model) updateCommentDDL() {
	conn := m.activeConn()
	if conn == nil {
		m.cmtDDL = ""
		m.cmtErr = tr("先连接一个数据库")
		return
	}
	if m.cmtTarget.Kind == "column" && strings.TrimSpace(m.cmtTarget.Column) == "" {
		m.cmtDDL = ""
		m.cmtErr = tr("先选择要编辑注释的列")
		return
	}
	stmt, err := setCommentDDL(m.cmtTarget, m.cmtText, conn.Profile.Kind)
	if err != nil {
		m.cmtDDL = ""
		m.cmtErr = err.Error()
		return
	}
	m.cmtDDL = stmt
	m.cmtErr = ""
}

// applyComment sends the previewed statement.
func (m *model) applyComment() {
	conn := m.activeConn()
	if conn == nil {
		m.cmtErr = tr("先连接一个数据库")
		return
	}
	if strings.TrimSpace(m.cmtDDL) == "" {
		m.cmtErr = tr("语句还不完整")
		return
	}
	m.gen++
	m.cmtKey = cmtKey{conn: conn, stmt: m.cmtDDL, gen: m.gen}
	m.requestRepaint()
}

// clearComment sends the statement that removes the comment.
func (m *model) clearComment() {
	conn := m.activeConn()
	if conn == nil {
		m.cmtErr = tr("先连接一个数据库")
		return
	}
	stmt, err := clearCommentDDL(m.cmtTarget, conn.Profile.Kind)
	if err != nil {
		m.cmtErr = err.Error()
		return
	}
	m.gen++
	m.cmtKey = cmtKey{conn: conn, stmt: stmt, gen: m.gen}
	m.requestRepaint()
}

// commentDialog is the editor: the text, the statement it would send, and the
// buttons that send it.
func (m *model) commentDialog(c ui.C) {
	if !m.cmtOpen {
		return
	}
	theme := c.Theme()
	title := tr("编辑表注释")
	if m.cmtTarget.Kind == "column" {
		title = tr("编辑列注释")
	}
	ui.Modal(c, &m.cmtOpen, title, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("对象：")+m.cmtTarget.Name).FontSize(11).Muted()
			if m.cmtTarget.Kind == "column" {
				ui.Text(c, tr("列：")+m.cmtTarget.Column).FontSize(11).Muted()
			}
			ui.TextField(c, &m.cmtText, tr("注释"), tr("对象的说明")).FillWidth()
			// The statement, recomputed from what was typed.
			m.updateCommentDDL()
			if m.cmtDDL != "" {
				ui.Text(c, tr("将要执行：")).FontSize(11).Muted()
				ui.Paragraph(c, m.cmtDDL, 400).FontSize(11).Mono()
			}
			if m.cmtErr != "" {
				ui.Text(c, m.cmtErr).FontSize(12).Color(theme.Danger)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if ui.Button(c, tr("清除注释")).Outline().Clicked() {
				c.After(func() { m.clearComment() })
			}
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.cmtOpen = false
			}
			if ui.Button(c, tr("执行")).Clicked() {
				c.After(func() { m.applyComment() })
			}
		})
	})
}
