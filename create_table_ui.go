package main

// create_table_ui.go — the standalone new-table wizard. Unlike the designer
// (which edits an existing table with ALTERs), this builds a CREATE TABLE
// from scratch: a name, a list of column drafts and a live DDL preview.

import (
	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

// openCreateTable seeds a fresh draft: a schema from the active connection
// and one empty column row so the dialog is immediately usable.
func (m *model) openCreateTable() {
	if m.activeConn() == nil {
		m.toast.Show(tr("没有连接"), tr("先连接一个引擎"), ui.ToastWarning)
		return
	}
	m.createTableName = ""
	m.createTableCols = []colDraft{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}}
	m.createTableDDL = ""
	m.createTableErr = ""
	m.pendingCreateTable = ""
	m.createTableOpen = true
	m.requestRepaint()
}

// createTableDialog renders the wizard.
func (m *model) createTableDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.createTableOpen, tr("新建表"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("定义列与类型，确认下方 DDL 后再执行。")).FontSize(11).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("表名")).FontSize(11).Muted().Width(60)
				ui.TextField(c, &m.createTableName, "", "users").Grow(1)
			})
			ui.Scroll(c).Height(260).FillWidth().Gap(6).Children(func() {
				for i := range m.createTableCols {
					i := i
					col := &m.createTableCols[i]
					ui.Row(c.KeyInt(i)).FillWidth().Gap(6).Items(ui.Center).PadY(2).Children(func() {
						ui.TextField(c, &col.Name, tr("列名"), "name").Width(150)
						ui.TextField(c, &col.Type, tr("类型"), "TEXT").Width(130)
						ui.TextField(c, &col.Default, tr("默认值"), "").Width(120)
						ui.Checkbox(c, &col.Nullable, tr("可空")).Clicked()
						// The key checkbox exists only where the engine can express
						// one: Trino's grammar has no PRIMARY KEY clause (a live 476
						// answers `Unknown type 'KEY("id")'`), so offering it would
						// collect input the generated statement cannot honour.
						if keyClauseSupported(m.activeEngineKind()) {
							if ui.Checkbox(c, &col.IsPrimaryKey, tr("主键")).Clicked() {
								col.Nullable = false // a key is never nullable
							}
						}
						if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("移除此列")).Clicked() {
							m.createTableCols = append(
								m.createTableCols[:i], m.createTableCols[i+1:]...)
						}
					})
				}
			})
			if ui.Button(c, tr("＋ 加列")).Outline().Small().Clicked() {
				m.createTableCols = append(m.createTableCols, colDraft{Type: "TEXT"})
			}
			// Recompute every paint: the fields bind into createTableCols
			// during this paint, so the preview reflects the latest edits.
			m.refreshCreateTableDDL()
			if m.createTableErr != "" {
				ui.Text(c, m.createTableErr).FontSize(11).Color(theme.Danger)
			}
			// A drafted key means something different here than everywhere else, and
			// the user cannot tell from the checkbox. Measured on ClickHouse 24.8.14.39
			// (docs/dialect-facts.md §6.1): the wizard writes the key columns into
			// MergeTree's ORDER BY, and a sorting key does NOT deduplicate — three rows
			// with the same id all landed (total=3, uniqExact(id)=1). Every other engine
			// with a key checkbox refuses the duplicates. So saying nothing would let
			// the user believe they got a uniqueness guarantee they did not get.
			if m.activeEngineKind() == string(dbcore.KindClickHouse) && m.createTableHasKey() {
				// Accent, not Danger: this is a semantic caveat, not a statement that
				// will fail. The DDL runs fine — it just does not mean what the checkbox
				// means on every other engine.
				// One literal, not a concatenation: TestTranslationCoverage scans source
				// literals, so a split string is two entries it cannot match.
				ui.Text(c, tr("ClickHouse：勾选的主键会写进 ORDER BY（排序键 + 前缀索引），它不保证唯一——重复值照写。ClickHouse 没有 UNIQUE 约束。")).
					FontSize(11).Color(theme.Accent)
			}
			ui.Text(c, tr("DDL 预览")).FontSize(12).Bold().Muted()
			ui.Column(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Children(func() {
				ui.Paragraph(c, m.createTablePreview(), 40).FontSize(11).Mono()
			})
			if m.pendingCreateTable != "" {
				ui.Row(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tr("确认执行以上 DDL？此操作会创建一张新表。")).FontSize(11).Color(theme.Danger).Grow(1)
					if ui.Button(c, tr("确认执行")).Destructive().Small().Clicked() {
						c.After(func() { m.executeCreateTable() })
					}
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.createTableOpen = false
				m.pendingCreateTable = ""
			}
			if ui.Button(c, tr("执行 DDL")).Clicked() {
				m.pendingCreateTable = m.createTableDDL
			}
		})
	})
}

// createTableHasKey reports whether any drafted column is marked as a key. The
// ClickHouse warning needs it: the checkbox is offered on that engine, so the
// question is whether the user actually ticked it.
func (m *model) createTableHasKey() bool {
	for _, col := range m.createTableCols {
		if col.IsPrimaryKey {
			return true
		}
	}
	return false
}

// refreshCreateTableDDL rebuilds the preview and the error from the draft.
func (m *model) refreshCreateTableDDL() {
	stmt, err := createTableDDL(m.browseSchema, m.createTableName, m.createTableCols,
		m.activeEngineKind())
	m.createTableErr = ""
	if err != nil {
		m.createTableErr = err.Error()
		m.createTableDDL = ""
		return
	}
	m.createTableDDL = stmt
}

// createTablePreview is the text shown in the preview box.
func (m *model) createTablePreview() string {
	if m.createTableDDL != "" {
		return m.createTableDDL
	}
	if m.createTableErr != "" {
		return "-- " + m.createTableErr
	}
	return ""
}

// executeCreateTable runs the reviewed DDL through the same path the
// designer uses, then refreshes the catalog.
func (m *model) executeCreateTable() {
	stmt := m.pendingCreateTable
	m.pendingCreateTable = ""
	if stmt == "" {
		return
	}
	m.createTableOpen = false
	m.executeNow(stmt)
	// The effect's adopt pass re-reads the catalog after the DDL lands; the
	// new table appears in the navigator on the next paint.
	m.startLoad()
}

// activeEngineKind is the connection's kind, or "" without one.
func (m *model) activeEngineKind() string {
	if conn := m.activeConn(); conn != nil {
		return conn.Profile.Kind
	}
	return ""
}
