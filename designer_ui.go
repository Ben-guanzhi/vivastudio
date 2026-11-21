package main

// designer_ui.go — the table designer's dialog: edit column types, add columns,
// watch a live DDL preview, and execute it after an explicit confirmation. The
// execution runs all generated statements on the effect worker and refreshes
// the structure when it lands; a failed statement stops the batch and reports.

import (
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// openDesigner seeds the designer from the structure pane's current detail and
// opens the modal. The draft is a copy — the catalog detail is never mutated.
func (m *model) openDesigner(schema, table string) {
	if m.detail == nil {
		m.toast.Show(tr("无法设计"), tr("先加载表结构"), ui.ToastWarning)
		return
	}
	m.designSchema, m.designTable = schema, table
	m.designCols = draftFromColumns(m.detail.Columns)
	m.designErr = ""
	m.refreshDesignerDDL()
	m.designOpen = true
}

// refreshDesignerDDL recomputes the preview and the change summary from the
// current drafts. Called after every edit that can affect the DDL.
func (m *model) refreshDesignerDDL() {
	added, changed, removed := diffColumns(m.detail.Columns, m.designCols)
	m.designChanged = len(added)+len(changed)+len(removed) > 0
	ddl, err := designerDDL(m.designSchema, m.designTable, m.detail.Columns, m.designCols, m.dialectOfDetail())
	if err != nil {
		m.designErr = err.Error()
		m.designDDL = ""
		return
	}
	m.designErr = ""
	m.designDDL = ddl
}

// dialectOfDetail names the active connection's engine kind for the DDL
// renderer (SQLite rebuild vs MySQL MODIFY vs ANSI ALTER).
func (m *model) dialectOfDetail() string {
	if c := m.activeConn(); c != nil {
		return c.Profile.Kind
	}
	return ""
}

// designerAddColumn appends a blank column row and refreshes the preview.
func (m *model) designerAddColumn() {
	m.designCols = append(m.designCols, colDraft{Name: "new_col", Type: "TEXT", Nullable: true})
	m.refreshDesignerDDL()
}

// designerRemoveColumn drops a draft row. The DDL renderer treats the trailing
// missing columns as removals but never emits a destructive DROP.
func (m *model) designerRemoveColumn(i int) {
	if i < 0 || i >= len(m.designCols) {
		return
	}
	m.designCols = append(m.designCols[:i], m.designCols[i+1:]...)
	m.refreshDesignerDDL()
}

// designerDDLText is the preview's display text (an empty state is explicit).
func (m *model) designerDDLText() string {
	if m.designDDL == "" {
		return tr("-- 无预览")
	}
	return m.designDDL
}

// designerDialog is the modal: one editable row per column and the DDL preview.
func (m *model) designerDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.designOpen, tr("表设计 — ")+m.designTable, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("改列名/类型/默认值，或加列；下方是实时 DDL 预览，确认后执行。")).FontSize(11).Muted()
			ui.Scroll(c).Height(300).FillWidth().Gap(6).Children(func() {
				for i := range m.designCols {
					i := i
					col := &m.designCols[i]
					ui.Row(c.KeyInt(i)).FillWidth().Gap(6).Items(ui.Center).PadY(2).Children(func() {
						ui.TextField(c, &col.Name, tr("列名"), "name").Width(150)
						ui.TextField(c, &col.Type, tr("类型"), "TEXT").Width(130)
						ui.TextField(c, &col.Default, tr("默认值"), "").Width(130)
						ui.Checkbox(c, &col.Nullable, tr("可空")).Clicked()
						if col.IsPrimaryKey {
							ui.Text(c, "🔑").FontSize(11)
						}
						if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("移除此列")).Clicked() {
							m.designerRemoveColumn(i)
						}
					})
				}
			})
			// Field bindings deliver edits into designCols during this paint;
			// recompute the preview afterwards so it always reflects the latest
			// text (the DDL pass is a handful of columns — cheap per frame).
			m.refreshDesignerDDL()
			if ui.Button(c, tr("＋ 加列")).Outline().Small().Clicked() {
				m.designerAddColumn()
			}
			if m.designErr != "" {
				ui.Text(c, m.designErr).FontSize(12).Color(theme.Danger)
			}
			ui.Text(c, tr("DDL 预览")).FontSize(12).Bold().Muted()
			ui.Column(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Children(func() {
				ui.Paragraph(c, m.designerDDLText(), 40).FontSize(11).Mono()
			})
			// The inline confirmation sits under the preview: the run is a
			// schema change, so it takes two clicks and names the consequence.
			if m.designConfirm {
				ui.Row(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tr("确认执行以上 DDL？此操作会修改数据库结构。")).FontSize(11).Color(theme.Danger).Grow(1)
					if ui.Button(c, tr("确认执行")).Destructive().Small().Clicked() {
						c.After(func() { m.armDesignerApply() })
					}
					if ui.Button(c, tr("取消")).Outline().Small().Clicked() {
						m.designConfirm = false
					}
				})
			}
			if m.designApplying {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在执行 DDL…")).FontSize(11).Muted()
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if ui.Button(c, tr("复制 DDL")).Outline().Clicked() {
				c.After(func() {
					_ = app.SetClipboardText(m.designerDDLText())
					m.toast.Show(tr("已复制 DDL"), "", ui.ToastSuccess)
				})
			}
			if !m.designConfirm && !m.designApplying {
				if ui.Button(c, tr("执行 DDL")).DestructiveOutline().Small().Tooltip(tr("把以上 DDL 发送到当前连接")).Clicked() {
					m.designConfirm = true
				}
			}
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.designOpen = false
			}
		})
	})
}

// designerStatements turns the preview text into executable statements: comment
// lines (`-- ...`) and blank lines are dropped, and `;` splits statements while
// single-quoted literals (DEFAULT values) are respected.
func designerStatements(ddl string) []string {
	var out []string
	var cur strings.Builder
	inSingle := false
	for i := 0; i < len(ddl); i++ {
		ch := ddl[i]
		if !inSingle && ch == '-' && i+1 < len(ddl) && ddl[i+1] == '-' {
			for i < len(ddl) && ddl[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '\'' {
			if inSingle && i+1 < len(ddl) && ddl[i+1] == '\'' {
				cur.WriteString("''")
				i++
				continue
			}
			inSingle = !inSingle
		}
		if ch == ';' && !inSingle {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// armDesignerApply validates the generated statements and arms the execution
// effect. It requires a change: "no changes" and comment-only previews are
// rejected rather than sent.
func (m *model) armDesignerApply() {
	conn := m.activeConn()
	if conn == nil || m.designApplying {
		return
	}
	stmts := designerStatements(m.designDDL)
	if len(stmts) == 0 {
		m.designErr = tr("没有可执行的 DDL")
		m.designConfirm = false
		m.requestRepaint()
		return
	}
	m.gen++
	m.designApplyKey = designApplyKey{conn: conn, stmts: strings.Join(stmts, "\x01"), gen: m.gen}
	m.designApplying = true
	m.designErr = ""
	m.designConfirm = false
	m.requestRepaint()
}

// designerSummaryText is a one-line change summary for the structure pane.
func (m *model) designerSummaryText() string {
	if m.detail == nil {
		return ""
	}
	added, changed, removed := diffColumns(m.detail.Columns, m.designCols)
	parts := []string{}
	if len(added) > 0 {
		parts = append(parts, tr("加 ")+strings.Join(added, ","))
	}
	if len(changed) > 0 {
		parts = append(parts, tr("改 ")+strings.Join(changed, ","))
	}
	if len(removed) > 0 {
		parts = append(parts, tr("删 ")+strings.Join(removed, ","))
	}
	return strings.Join(parts, " · ")
}
