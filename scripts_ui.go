package main

// scripts_ui.go — the project/script manager pane. Saved SQL scripts live as
// files under the profile directory; this pane lists them, edits the selected
// one in a text area, and can send a script into a SQL console for execution.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// refreshScripts reloads the script list from disk.
func (m *model) refreshScripts() {
	m.scripts = listScripts()
	m.requestRepaint()
}

// openScript loads a saved script into the pane's editor buffer.
func (m *model) openScript(name string) {
	text, err := loadScript(name)
	if err != nil {
		m.scriptErr = err.Error()
		return
	}
	m.scriptActive = name
	m.scriptText = text
	m.scriptErr = ""
	m.requestRepaint()
}

// saveActiveScript persists the current buffer under its active name.
func (m *model) saveActiveScript() {
	if m.scriptActive == "" {
		m.scriptErr = tr("先用“另存为”给脚本起名")
		return
	}
	if err := saveScript(m.scriptActive, m.scriptText); err != nil {
		m.scriptErr = err.Error()
		return
	}
	m.scriptErr = ""
	m.refreshScripts()
	m.toast.Show(tr("已保存脚本"), m.scriptActive+".sql", ui.ToastSuccess)
}

// saveScriptAs persists the buffer under a new name and makes it active.
func (m *model) saveScriptAs() {
	name := m.scriptNewName
	if name == "" {
		m.scriptErr = tr("先输入脚本名")
		return
	}
	if err := saveScript(name, m.scriptText); err != nil {
		m.scriptErr = err.Error()
		return
	}
	m.scriptActive = name
	m.scriptNewName = ""
	m.scriptErr = ""
	m.refreshScripts()
	m.toast.Show(tr("已另存脚本"), name+".sql", ui.ToastSuccess)
}

// deleteActiveScript removes the active script and clears the buffer.
func (m *model) deleteActiveScript() {
	if m.scriptActive == "" {
		return
	}
	if err := deleteScript(m.scriptActive); err != nil {
		m.scriptErr = err.Error()
		return
	}
	m.scriptActive, m.scriptText, m.scriptErr = "", "", ""
	m.refreshScripts()
}

// runScriptInConsole opens a new SQL console with the current script text.
func (m *model) runScriptInConsole() {
	if m.scriptText == "" {
		return
	}
	m.newConsole()
	m.activeConsole().Text = m.scriptText
	m.query.SetText(m.scriptText)
	m.tab = tabQuery
	m.requestRepaint()
}

func (m *model) scriptsPane(c ui.C) {
	theme := c.Theme()
	ui.Row(c).Fill().Gap(10).Children(func() {
		// Left: the script library.
		ui.Column(c).Width(220).FillHeight().Gap(4).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(c, tr("脚本")).FontSize(12).Bold()
				ui.Spacer(c)
				if ui.Button(c, "＋").Ghost().XSmall().Tooltip(tr("新建脚本")).Clicked() {
					c.After(func() {
						m.scriptActive, m.scriptText, m.scriptErr = "", "", ""
						m.scriptNewName = fmt.Sprintf("script_%d", len(m.scripts)+1)
						m.requestRepaint()
					})
				}
				if ui.Button(c, "↻").Ghost().XSmall().Tooltip(tr("刷新列表")).Clicked() {
					m.refreshScripts()
				}
			})
			ui.Scroll(c).Fill().Gap(2).Children(func() {
				for _, s := range m.scripts {
					name := s.Name
					label := name
					if name == m.scriptActive {
						label = "● " + name
					}
					if ui.Button(c, label).Ghost().Small().Clicked() {
						c.After(func() { m.openScript(name) })
					}
				}
				if len(m.scripts) == 0 {
					ui.Text(c, tr("还没有保存的脚本。")).FontSize(11).Muted()
				}
			})
		})
		// Right: the editor and its actions.
		ui.Column(c).Grow(1).FillHeight().Gap(6).Children(func() {
			title := tr("未命名脚本")
			if m.scriptActive != "" {
				title = m.scriptActive + ".sql"
			}
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(13).Bold()
				ui.Spacer(c)
				if ui.Button(c, tr("保存")).Outline().Small().Clicked() {
					c.After(func() { m.saveActiveScript() })
				}
				if ui.Button(c, tr("在 SQL 控制台打开")).Outline().Small().Clicked() {
					c.After(func() { m.runScriptInConsole() })
				}
				if m.scriptActive != "" {
					if ui.Button(c, tr("删除")).Ghost().Small().Clicked() {
						c.After(func() { m.deleteActiveScript() })
					}
				}
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("另存为")).FontSize(11).Muted()
				ui.TextField(c, &m.scriptNewName, tr("脚本名"), "daily-report").Width(220)
				if ui.Button(c, tr("另存")).Small().Clicked() {
					c.After(func() { m.saveScriptAs() })
				}
			})
			if m.scriptErr != "" {
				ui.Text(c, m.scriptErr).FontSize(12).Color(theme.Danger)
			}
			ui.TextArea(c, &m.scriptText, tr("脚本内容"), "SELECT ...").Grow(1).FillWidth().Mono()
		})
	})
}
