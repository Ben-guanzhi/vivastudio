package main

// vqb_ui.go — the visual query builder's dialog: pick tables, tick columns,
// write the join and the filters, then send the built statement to a new
// console. The builder composes SQL; it never runs it.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// vqbOpen resets the dialog's state for a fresh build.
func (m *model) vqbOpen() {
	m.vqb = vqbState{Tick: map[string]bool{}}
	m.vqbOpenDlg = true
	m.requestRepaint()
}

// vqbFormPane renders the keyboard path: the same state as fields. It
// exists beside the canvas so the builder is usable without a pointer.
func (m *model) vqbFormPane(c ui.C) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("主表")).FontSize(11).Bold().Width(70)
			ui.Select(c, &m.vqb.MainTable, m.vqbTables(), func(s string) string { return s }).Grow(1)
			m.vqb.Tick = map[string]bool{}
			m.vqb.TickSource = m.vqb.MainTable
		})
		// The tick list: one checkable row per column of the main table.
		cols := m.vqbColumns(m.vqb.MainTable)
		if len(cols) == 0 {
			ui.Text(c, tr("目录里没有这张表的列——在导航树里展开它之后即可勾选列（当前生成 SELECT *）。")).FontSize(10).Muted()
		} else {
			ui.Text(c, tr("列")).FontSize(11).Bold().Muted()
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				for _, col := range cols {
					col := col
					// The checkbox binds a local: a map index cannot be
					// addressed, so the click writes the flipped value
					// back into the tick set.
					checked := m.vqb.Tick[col]
					if ui.Checkbox(c, &checked, col).Clicked() {
						m.vqb.Tick[col] = checked
					}
				}
			})
		}
		// Multiple joins: each row is a table plus its ON condition. The
		// first row mirrors the legacy JoinTable/JoinOn fields through
		// setJoins, so the form, the canvas and the SQL builder all agree.
		joins := m.vqb.allJoins()
		if len(joins) == 0 {
			joins = []vqbJoin{{}}
		}
		ui.Text(c, tr("JOIN 表与条件")).FontSize(11).Bold().Muted()
		for i := range joins {
			j := joins[i]
			index := i
			// Key the row by its index: several JOIN rows share the same
			// 自动建议/✕ buttons, so an unkeyed row would let a click on an
			// earlier row move to a different row after add/remove (viva vet
			// unkeyed-button).
			ui.Row(c.KeyInt(index)).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("%d", index+1)).FontSize(10).Muted().Width(16)
				table := j.Table
				ui.Select(c, &table, append([]string{""}, m.vqbTables()...), func(s string) string { return s }).Grow(1)
				if table != j.Table {
					joins[index].Table = table
					m.vqb.setJoins(joins)
				}
				on := j.On
				ui.TextField(c, &on, tr("a.id = b.uid"), "").Grow(1)
				if on != j.On {
					joins[index].On = on
					m.vqb.setJoins(joins)
				}
				// The catalog's foreign keys already know the condition.
				if ui.Button(c, tr("自动建议")).Ghost().XSmall().Tooltip(tr("从已加载的外键推导 JOIN 条件")).Clicked() {
					c.After(func() { m.applyJoinHintAt(index) })
				}
				if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("删除此 JOIN")).Clicked() {
					c.After(func() { m.removeJoinAt(index) })
				}
			})
		}
		if ui.Button(c, tr("+ 添加 JOIN")).Ghost().Small().Clicked() {
			c.After(func() {
				m.vqb.setJoins(append(m.vqb.allJoins(), vqbJoin{}))
			})
		}
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("WHERE")).FontSize(11).Bold().Width(70)
			ui.TextField(c, &m.vqb.Where, tr("name <> ''"), "").Grow(1)
		})
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("ORDER BY")).FontSize(11).Bold().Width(70)
			ui.TextField(c, &m.vqb.Order, tr("id DESC"), "").Grow(1)
		})
	})
}

// vqbDialog renders the builder. The main table's Select drives the tick
// list: changing it rebuilds the ticks, because a tick of the old table is
// meaningless over the new one.
func (m *model) vqbDialog(c ui.C) {
	ui.Modal(c, &m.vqbOpenDlg, tr("可视化查询"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			// The two views of one state: the canvas (boxes and columns you
			// click) and the form (the same state as fields). Switching does
			// not change the query — both edit m.vqb.
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				if ui.Button(c, tr("画布")).Ghost().Small().Clicked() {
					m.vqbCanvasMode = true
					m.requestRepaint()
				}
				if ui.Button(c, tr("表单")).Ghost().Small().Clicked() {
					m.vqbCanvasMode = false
					m.requestRepaint()
				}
				ui.Spacer(c)
				ui.Text(c, m.vqbCanvasSummary()).FontSize(10).Muted()
			})
			if m.vqbCanvasMode {
				ui.Text(c, m.vqbCanvasHint()).FontSize(10).Muted()
				ui.Scroll(c).Height(300).FillWidth().Children(func() {
					m.vqbCanvasPane(c)
				})
			} else {
				m.vqbFormPane(c)
			}
			if m.vqbPreview != "" {
				ui.Text(c, m.vqbPreview).FontSize(10).Mono()
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				// Load the editor's current SELECT back into the builder: the
				// reverse of Generate SQL. An unsupported statement is refused
				// with a reason, never silently simplified.
				if ui.Button(c, tr("从编辑器载入")).Ghost().Small().Clicked() {
					c.After(func() { m.vqbLoadFromEditor() })
				}
				if ui.Button(c, tr("生成 SQL")).Outline().Small().Clicked() {
					if sql, err := m.vqbBuildSQL(m.vqb); err == nil {
						m.vqbPreview = sql
					} else {
						m.vqbPreview = ""
						m.toast.Show(tr("无法生成"), err.Error(), ui.ToastError)
					}
				}
				if ui.Button(c, tr("送到控制台")).Small().Clicked() {
					sql, err := m.vqbBuildSQL(m.vqb)
					if err != nil {
						m.toast.Show(tr("无法生成"), err.Error(), ui.ToastError)
						return
					}
					m.vqbOpenDlg = false
					m.tab = tabQuery
					m.newConsole()
					m.activeConsole().Text = sql
					m.setEditorText(sql)
					m.requestRepaint()
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.vqbOpenDlg = false
			}
		})
	})
}
