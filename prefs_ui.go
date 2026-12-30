package main

// prefs_ui.go — the preferences dialog. Every control applies and persists
// immediately (the same rule the data pane's page-size Select follows): there
// is no separate save step to forget.

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// openPrefs seeds the dialog's transient Select state from the live settings.
func (m *model) openPrefs() {
	m.prefLang = uiLang
	if m.prefLang == "" {
		m.prefLang = "zh"
	}
	m.prefPageSize = strconv.Itoa(m.pageSize())
	m.prefDensity = m.settings.Density
	if m.prefDensity == "" {
		m.prefDensity = "standard"
	}
	m.prefFont = m.editorFont()
	m.prefExportCap = strconv.Itoa(m.exportCap())
	m.prefGuard = strconv.Itoa(m.settings.GuardLevel)
	m.prefEngine = "postgresql"
	m.prefPluginPath = m.settings.PluginPaths[m.prefEngine]
	m.prefOpen = true
}

// densityCodes are the UI size choices. Empty maps to the framework's
// standard metrics; the other two derive from them.
var densityCodes = []string{"compact", "standard", "large"}

func densityLabel(code string) string {
	switch code {
	case "compact":
		return tr("紧凑")
	case "large":
		return tr("宽松")
	default:
		return tr("标准")
	}
}

// setDensityChoice applies and persists a size choice. "standard" clears the
// override so the framework's own metrics are used.
func (m *model) setDensityChoice(code string) {
	value := code
	if value == "standard" {
		value = ""
	}
	if value == m.settings.Density {
		return
	}
	m.settings.Density = value
	m.applyStoredTheme()
	saveSettings(m.settings)
	m.requestRepaint()
}

// engineStatusText is one engine's plugin registration status.
func (m *model) engineStatusText(kind string) string {
	info := pluginStateFor(kind)
	switch info.State {
	case enginePluginBuiltin:
		return tr("内置引擎，无需插件。")
	case enginePluginReady:
		return tr("插件已注册：") + info.Path
	default:
		return tr("未注册插件：选它将无法连接。")
	}
}

// saveEnginePlugin persists one engine's custom plugin path (an empty value
// clears it) and re-runs the registry so the dialog's status follows.
func (m *model) saveEnginePlugin() {
	kind := m.prefEngine
	if kind == "" || pluginStateFor(kind).State == enginePluginBuiltin {
		return
	}
	path := strings.TrimSpace(m.prefPluginPath)
	if m.settings.PluginPaths == nil {
		m.settings.PluginPaths = map[string]string{}
	}
	if m.settings.PluginArgs == nil {
		m.settings.PluginArgs = map[string]string{}
	}
	if path == "" {
		delete(m.settings.PluginPaths, kind)
		delete(m.settings.PluginArgs, kind)
	} else {
		m.settings.PluginPaths[kind] = path
		// A manually chosen binary carries no catalog argv; keeping a
		// previous download's args would pass them to a different program.
		delete(m.settings.PluginArgs, kind)
	}
	saveSettings(m.settings)
	plugins.loadWith(m.settings.PluginPaths)
	m.toast.Show(tr("插件路径已保存"), engineLabel(kind), ui.ToastSuccess)
	m.requestRepaint()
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
			if ui.Checkbox(c, &m.settings.HighlightDefault, tr("启动时启用 SQL 语法着色")).Clicked() {
				c.After(func() {
					m.highlightSQL = m.settings.HighlightDefault
					m.applyHighlightSetting()
					saveSettings(m.settings)
				})
			}
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("语言")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefLang, languageCodes(), languageLabel).Width(160)
				m.setLanguageChoice(m.prefLang)
			})
			// Density drives the framework's font sizes and control padding:
			// a size choice independent of the light/dark palette.
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("界面大小")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefDensity, densityCodes, densityLabel).Width(160)
				m.setDensityChoice(m.prefDensity)
			})
			// The SQL editor's own font: a developer's preference about their
			// code font must not resize the rest of the UI.
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("编辑器字体")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefFont, editorFontChoices, editorFontLabel).Width(200)
				m.setEditorFontChoice(m.prefFont)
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
			// The export bound is separate from the grid's page size and from
			// the grid's display cap: a file is not a screen.
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("导出行数上限")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefExportCap, exportRowCapChoices, exportCapLabel).Width(160)
				if n, err := strconv.Atoi(m.prefExportCap); err == nil {
					m.setExportCap(n)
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

			// Keyboard shortcuts: one row per action. "Record" focuses a
			// capture box; the next chord replaces the binding. Esc cancels.
			ui.Text(c, tr("快捷键")).FontSize(12).Bold().Muted()
			ui.Text(c, tr("点「录制」后按下新组合键；Esc 取消。")).FontSize(10).Muted()
			for _, action := range shortcutActions() {
				action := action
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, action.Label).FontSize(11).Width(150)
					if m.prefBindAction == action.Name {
						// The capture box takes the next key press. A chord
						// that belongs to another action is refused by
						// setShortcut, which keeps the old binding.
						ui.Text(c, tr("按下组合键…")).FontSize(11).Color(c.Theme().Accent).
							AutoFocus().
							OnKey(func(event gfx.KeyEvent) gfx.EventResult {
								if event.Key == gfx.KeyEscape {
									m.prefBindAction = ""
									return gfx.EventResult{Handled: true}
								}
								if chord, ok := keymap.FromEvent(event); ok {
									m.setShortcut(action.Name, shortcutChord{
										Mods: chord.Modifiers, Key: chord.Name(),
									})
									m.prefBindAction = ""
								}
								return gfx.EventResult{Handled: true, Repaint: true}
							})
					} else {
						ui.Text(c, shortcutText(m.shortcutOf(action.Name))).FontSize(11).Mono().Grow(1)
						if ui.Button(c, tr("录制")).Ghost().XSmall().Clicked() {
							m.prefBindAction = action.Name
						}
					}
				})
			}
			if ui.Button(c, tr("恢复默认快捷键")).Ghost().Small().Clicked() {
				c.After(func() { m.resetShortcuts() })
			}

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

			// Engines & plugins: one status line per engine plus a custom-path
			// editor (the driver-manager MVP; env declarations still win).
			ui.Text(c, tr("引擎与插件")).FontSize(12).Bold().Muted()
			// The plugin manager reads a catalog and installs verified
			// builds; the path editor below stays for a local build.
			if ui.Button(c, tr("插件管理…")).Outline().Small().Clicked() {
				c.After(func() { m.openPluginManager() })
			}
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("引擎")).FontSize(11).Muted().Width(150)
				ui.Select(c, &m.prefEngine, engineChoices(), engineLabel).Grow(1)
				// A different engine selected: show its own path.
				m.prefPluginPath = m.settings.PluginPaths[m.prefEngine]
			})
			ui.Text(c, m.engineStatusText(m.prefEngine)).FontSize(10).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("插件路径")).FontSize(11).Muted().Width(150)
				ui.TextField(c, &m.prefPluginPath, tr("插件路径"), "").Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, tr("保存该引擎的插件路径")).Outline().Small().Clicked() {
					c.After(func() { m.saveEnginePlugin() })
				}
			})
			ui.Text(c, tr("优先级：环境变量 VIVASTUDIO_PLUGIN_<TYPE> > 这里的设置 > 内置插件自动注册。")).FontSize(10).Muted()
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
