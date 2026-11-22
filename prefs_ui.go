package main

// prefs_ui.go — the preferences dialog. Every control applies and persists
// immediately (the same rule the data pane's page-size Select follows): there
// is no separate save step to forget.

import (
	"strconv"

	"github.com/vivaui/viva/ui"
)
// openPrefs seeds the dialog's transient Select state from the live settings.
func (m *model) openPrefs() {
	m.prefLang = uiLang
	if m.prefLang == "" {
		m.prefLang = "zh"
	}
	m.prefPageSize = strconv.Itoa(m.pageSize())
	m.prefGuard = strconv.Itoa(m.settings.GuardLevel)
	m.prefOpen = true
}

// setLanguageChoice applies and persists a language code.
func (m *model) setLanguageChoice(code string) {
	if code == uiLang {
		return
	}
	if setLanguage(code) {
		m.settings.Language = code
		saveSettings(m.settings)
		m.requestRepaint()
	}
}

// prefsDialog is the preferences modal. Controls write straight into
// m.settings and persist as they change.
func (m *model) prefsDialog(c ui.C) {
	ui.Modal(c, &m.prefOpen, tr("偏好设置"), func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			// Appearance.
			ui.Text(c, tr("外观")).FontSize(12).Bold().Muted()
			if ui.Checkbox(c, &m.settings.DarkTheme, tr("深色主题")).Clicked() {
				c.After(func() {
					m.applyStoredTheme()
					saveSettings(m.settings)
				})
			}
			if ui.Checkbox(c, &m.settings.HighlightDefault, tr("启动时显示 SQL 高亮视图")).Clicked() {
				c.After(func() {
					m.highlightSQL = m.settings.HighlightDefault
					saveSettings(m.settings)
				})
			}
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("语言")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefLang, languageCodes(), languageLabel).Width(160)
				m.setLanguageChoice(m.prefLang)
			})

			// Data grid.
			ui.Text(c, tr("数据")).FontSize(12).Bold().Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("每页行数")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefPageSize, m.pageSizeOptions(), func(s string) string { return s }).Width(160)
				if n, err := strconv.Atoi(m.prefPageSize); err == nil {
					m.setPageSize(n)
				}
			})

			// Safety.
			ui.Text(c, tr("安全")).FontSize(12).Bold().Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("写防护档位")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefGuard, guardChoices(), func(s string) string {
					if n, err := strconv.Atoi(s); err == nil {
						return guardLabel(n)
					}
					return s
				}).Width(160)
				if n, err := strconv.Atoi(m.prefGuard); err == nil {
					m.setGuard(n)
				}
			})
			ui.Text(c, tr("无 WHERE 拒绝：不带 WHERE 的写语句直接拒绝执行。")).FontSize(10).Muted()

			// Maintenance.
			ui.Text(c, tr("维护")).FontSize(12).Bold().Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目录缓存")).FontSize(11).Muted().Width(150)
				if ui.Button(c, tr("清除并刷新")).Outline().Small().Clicked() {
					c.After(func() {
						_ = clearCatalogCache()
						m.startLoad()
						m.toast.Show(tr("目录缓存已清除"), "", ui.ToastSuccess)
					})
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.prefOpen = false
			}
		})
	})
}
