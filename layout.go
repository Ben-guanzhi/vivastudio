package main

// layout.go — the window's chrome, following dbstudio's arrangement: a toolbar
// of actions on top, a database navigator down the left, the workbench
// (editor over results) on the right, and one status bar across the bottom.
//
// Two rules keep the shapes honest (dbstudio states them, and they hold here):
//
//   - The toolbar only *changes* state and the status bar only *reads* it. A
//     fact shown while it is also being changed in the same row reads as two
//     different facts.
//   - A panel's title and its empty state are part of the panel's contract:
//     panelHeader and emptyState are the only ways either is drawn, so no
//     panel can silently have neither.
//
// The layout is DBeaver's (navigator left, workbench right) and DataGrip's
// in the details: the navigator is the object tree with its own scope, the
// workbench holds the editor over the results, and the status bar answers
// "where am I, what did it cost".

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// panelHeader draws a region's title row: the title, whatever actions belong
// to it, and its own bottom border. body draws the actions, right of the title.
func (m *model) panelHeader(c ui.C, title string, body func()) {
	theme := c.Theme()
	ui.Row(c).FillWidth().PadX(8).PadY(5).Gap(6).Items(ui.Center).
		Border(1, theme.Border).Children(func() {
		ui.Text(c, title).FontSize(11).Bold().Color(theme.MutedForeground)
		ui.Spacer(c)
		if body != nil {
			body()
		}
	})
}

// emptyState is what a panel says when it has nothing to show: one muted line
// that names the reason, so a blank region is never ambiguous.
func (m *model) emptyState(c ui.C, text string) {
	ui.Text(c, text).FontSize(11).Color(c.Theme().MutedForeground).PadX(10).PadY(8)
}

// toolbar is the action bar: it changes state and never reports it (the status
// bar does that). The groups read left to right as the work goes: connect,
// run, transact, look.
func (m *model) toolbar(c ui.C) {
	theme := c.Theme()
	ui.Row(c).FillWidth().PadX(8).PadY(5).Gap(6).Items(ui.Center).
		Border(1, theme.Border).Children(func() {
		// Connect group.
		if m.activeConn() != nil {
			if ui.Button(c, tr("断开")).Ghost().Small().Clicked() {
				c.After(func() { m.disconnect() })
			}
		} else {
			if ui.Button(c, tr("连接…")).Small().Clicked() {
				c.After(func() { m.openDialog() })
			}
		}
		if len(m.conns) > 1 {
			before := m.activeKey
			ui.Select(c, &m.activeKey, m.connNames(), func(s string) string { return s }).Width(160)
			if after := m.activeKey; after != before {
				// The panes now address a different connection. A stale tree
				// lists the old connection's tables, and a click on one would
				// browse it on the NEW connection — finding nothing, which
				// looks exactly like a click that does nothing. Clear the old
				// connection's data and load this connection's own catalog.
				c.After(func() { m.switchConnection(after) })
			}
		}
		// Bookmarked tables: one click to reopen a table from any connection.
		if len(m.settings.Favorites) > 0 {
			favBtn := ui.Button(c, tr("收藏")).Ghost().Small()
			if favBtn.Clicked() {
				m.favMenu = !m.favMenu
			}
			ui.Menu(c, favBtn, &m.favMenu, func(menu *ui.MenuItems) {
				for _, f := range m.settings.Favorites {
					f := f
					if menu.Item(m.favoriteLabel(f)).Clicked() {
						c.After(func() { m.openFavorite(f) })
					}
				}
			})
		}
		ui.Divider(c)

		// Run group: the primary action, with the narrower runs beside it.
		if m.running {
			ui.Spinner(c)
			if ui.Button(c, tr("停止")).Outline().Small().Clicked() {
				c.After(func() { m.cancelQuery() })
			}
		} else {
			if ui.Button(c, tr("运行")).Small().Clicked() {
				c.After(func() { m.runEditor() })
			}
			if ui.Button(c, tr("执行当前")).Ghost().Small().Tooltip(tr("只运行最后一条语句 (Ctrl+L)")).Clicked() {
				c.After(func() { m.runCurrentStatement() })
			}
			if ui.Button(c, tr("计划")).Ghost().Small().Tooltip(tr("图形化 EXPLAIN 第一条语句")).Clicked() {
				c.After(func() { m.planEditor() })
			}
		}
		ui.Divider(c)

		// Look group: what reads what is on screen.
		if ui.Button(c, tr("补全")).Ghost().Small().Tooltip(tr("Ctrl+Space 补全当前词")).Clicked() {
			c.After(func() { m.openComplete() })
		}
		if m.result != nil && len(m.result.Rows) > 0 {
			if ui.Button(c, tr("复制")).Ghost().Small().Clicked() {
				c.After(func() { m.copyResult() })
			}
			exportBtn := ui.Button(c, tr("导出")).Ghost().Small()
			if exportBtn.Clicked() {
				m.exportMenu = !m.exportMenu
			}
			ui.Menu(c, exportBtn, &m.exportMenu, func(menu *ui.MenuItems) {
				if menu.Item("CSV").Clicked() {
					c.After(func() { m.openExport("csv") })
				}
				if menu.Item("JSON").Clicked() {
					c.After(func() { m.openExport("json") })
				}
				if menu.Item(tr("INSERT 语句")).Clicked() {
					c.After(func() { m.openExport("sql") })
				}
				if menu.Item("Markdown").Clicked() {
					c.After(func() { m.openExport("md") })
				}
				if menu.Item("HTML").Clicked() {
					c.After(func() { m.openExport("html") })
				}
				if menu.Item("XML").Clicked() {
					c.After(func() { m.openExport("xml") })
				}
				if menu.Item("Excel (XLSX)").Clicked() {
					c.After(func() { m.openExport("xlsx") })
				}
				if menu.Item(tr("多表导出向导…")).Clicked() {
					c.After(func() { m.openMultiExport() })
				}
				// The background task panel: export queue + in-flight import,
				// sync, transfer and multi-table export, with cancel.
				if menu.Item(tr("后台任务…")).Clicked() {
					c.After(func() {
						m.tasksOpen = true
						m.requestRepaint()
					})
				}
				// Straight to the clipboard: no file, no dialog (DBeaver's
				// "copy as" half of the export menu). The serializers are
				// the export's own, so a copy matches what the file would
				// carry.
				if menu.Item(tr("复制为 CSV")).Clicked() {
					c.After(func() { m.copyResultAs("csv") })
				}
				if menu.Item(tr("复制为 Markdown")).Clicked() {
					c.After(func() { m.copyResultAs("md") })
				}
				if menu.Item(tr("复制为 TSV")).Clicked() {
					c.After(func() { m.copyResultAs("tsv") })
				}
				if menu.Item(tr("复制为 JSON")).Clicked() {
					c.After(func() { m.copyResultAs("json") })
				}
				if menu.Item(tr("复制为 HTML")).Clicked() {
					c.After(func() { m.copyResultAs("html") })
				}
				if menu.Item(tr("复制为 XML")).Clicked() {
					c.After(func() { m.copyResultAs("xml") })
				}
				if menu.Item(tr("复制为 SQL INSERT")).Clicked() {
					c.After(func() { m.copyResultAs("sql") })
				}
			})
		}
		ui.Spacer(c)

		// The transaction group (DBeaver's commit mode): a mode badge that
		// toggles auto/manual, and — while a manual transaction is open —
		// the commit/rollback pair. The badge's border marks the danger:
		// uncommitted writes live in it.
		if m.activeConn() != nil {
			// Session mode switch (PL/SQL Developer §19 Multi / Single):
			// Multi gives each console its own server session; Single
			// shares the connection container's session across consoles.
			con := m.activeConsole()
			if con != nil {
				mode := con.sessionMode
				if mode == "" {
					mode = sessionModeMulti
				}
				if ui.Button(c, sessionModeLabel(mode)).Outline().Small().Tooltip(tr("切换会话模式：Multi 独立会话 / Single 共享会话 / Dual 双会话")).Clicked() {
					c.After(func() { m.toggleSessionMode() })
				}
			}
			conn := m.activeTxConn()
			inTx := conn != nil && conn.InManualTx()
			manualOn := false
			if conn != nil {
				conn.txmu.Lock()
				manualOn = conn.manualMode
				conn.txmu.Unlock()
			}
			modeLabel := tr("自动提交")
			if manualOn {
				modeLabel = tr("手动提交")
			}
			modeBadge := ui.Row(c).PadX(8).PadY(3).Radius(6).Background(theme.Card).Items(ui.Center).
				Hit(ui.ID(c), "tx-mode").Gap(6).Children(func() {
				ui.Text(c, modeLabel).FontSize(10)
			})
			if manualOn {
				modeBadge = modeBadge.Border(1, theme.Accent)
			}
			if modeBadge.Clicked() {
				c.After(func() { m.toggleManualCommit() })
			}
			if inTx {
				txBadge := ui.Row(c).PadX(8).PadY(3).Radius(6).Background(theme.Card).Items(ui.Center).
					Hit(ui.ID(c), "tx-state").Gap(6).Children(func() {
					ui.Text(c, tr("● 未提交")).FontSize(10).Color(theme.Accent)
				})
				txBadge = txBadge.Border(1, theme.Accent)
				_ = txBadge // the badge reads state; the buttons act
				if ui.Button(c, tr("提交")).Outline().Small().Tooltip(tr("提交当前事务")).Clicked() {
					c.After(func() { m.commitTx() })
				}
				if ui.Button(c, tr("回滚")).Outline().Small().Tooltip(tr("回滚当前事务")).Clicked() {
					c.After(func() { m.rollbackTx() })
				}
			}
			ui.Divider(c)
		}

		// The write guard badge: what the next write will meet. Click cycles.
		level := m.settings.GuardLevel
		badge := ui.Row(c).PadX(8).PadY(3).Radius(6).Background(theme.Card).Items(ui.Center).
			Hit(ui.ID(c), "guard-badge").Gap(6).Children(func() {
			ui.Text(c, tr("防护: ")+guardShort(level)).FontSize(10)
		})
		if level != guardOff {
			badge = badge.Border(1, theme.Danger)
		}
		if badge.Clicked() {
			c.After(func() { m.cycleGuard() })
		}

		// The appearance toggle: ☾ dark, ☀ light (DBeaver's theme switcher).
		label := "☾"
		if m.settings.DarkTheme {
			label = "☀"
		}
		if ui.Button(c, label).Ghost().XSmall().Tooltip(tr("切换深/浅主题")).Clicked() {
			c.After(func() { m.toggleTheme() })
		}
		// Preferences: theme, page size, guard level, language, cache — all
		// applied and persisted as they change (no separate save step).
		if ui.Button(c, "⚙").Ghost().XSmall().Tooltip(tr("偏好设置")).Clicked() {
			c.After(func() { m.openPrefs() })
		}
		// The language switcher: toggles zh/en. Untranslated strings fall back
		// to the source language, so switching is always safe.
		langLabel := tr("语言") + ": " + languageLabel(uiLang)
		if ui.Button(c, langLabel).Ghost().XSmall().Tooltip(tr("切换界面语言 / Switch language")).Clicked() {
			c.After(func() { m.toggleLanguage() })
		}
	})
}

// connectionColors is the palette a connection's color tag indexes — the
// theme's five chart colors, which read on both light and dark themes by
// design. Empty tag = no band (the default).
var connectionColors = []string{"chart1", "chart2", "chart3", "chart4", "chart5"}

// colorBand is the 3px strip beside a connection row and under the editor
// tab: the connection identity, visible before any text is read. DBeaver's
// connection color, ported.
func (m *model) colorBand(c ui.C, color string) {
	if color == "" {
		return
	}
	theme := c.Theme()
	var col gfx.Color
	switch color {
	case "chart1":
		col = theme.Chart[0]
	case "chart2":
		col = theme.Chart[1]
	case "chart3":
		col = theme.Chart[2]
	case "chart4":
		col = theme.Chart[3]
	case "chart5":
		col = theme.Chart[4]
	default:
		return
	}
	ui.Row(c).Width(3).FillHeight().Background(col).Children(func() {})
}

// navigator is the left column: the saved connections and the live object
// tree, each under its own titled header.
func (m *model) navigator(c ui.C) ui.Box {
	return ui.Column(c).FillHeight().Gap(0).Children(func() {
		theme := c.Theme()
		// Connections panel.
		m.panelHeader(c, tr("连接"), func() {
			if ui.Button(c, "＋").Ghost().XSmall().Tooltip(tr("新建连接")).Clicked() {
				c.After(func() { m.openDialog() })
			}
		})
		// The list scrolls: a capped height without a scroll container clips
		// the profiles that do not fit, and an expanded database list makes
		// that happen with only a handful of connections.
		ui.Scroll(c).FillWidth().MaxHeight(200).Children(func() {
			ui.Column(c).FillWidth().PadX(8).PadY(4).Gap(4).Children(func() {
				if len(m.profiles) == 0 {
					m.emptyState(c, tr("还没有保存的连接。点 ＋ 新建一个。"))
					return
				}
				// Foldered connections render under their folder's branch
				// (DBeaver's connection folders); ungrouped ones stay at the top.
				drawn := map[string]bool{}
				for _, folder := range m.profileFolders() {
					folder := folder
					open := m.foldersOpen[folder]
					// The folder branch takes a dropped connection row: the
					// callbacks close over this folder's name, so they know the
					// target without decoding the route identity.
					head := ui.Row(c.Key("folder-"+folder)).FillWidth().PadX(6).PadY(4).Gap(6).Items(ui.Center).
						Radius(6).Hover(ui.Look{}.Background(theme.Hover)).
						Hit(ui.ID(c), "folder:"+folder).
						DropTarget(&m.drag,
							func(source, _ gfx.ID) bool { return m.canDropInto(nameOf(source), folder) },
							func(source, _ gfx.ID) { m.dropProfileIn(nameOf(source), folder) })
					head.Children(func() {
						chevron := "▸"
						if open {
							chevron = "▾"
						}
						ui.Text(c, chevron).FontSize(10).Color(theme.MutedForeground)
						ui.Text(c, folder).FontSize(12).Bold()
						ui.Text(c, fmt.Sprintf("%d", m.folderCount(folder))).FontSize(10).Color(theme.MutedForeground).Mono()
					})
					if head.Clicked() {
						c.After(func() { m.toggleFolder(folder) })
					}
					if !open {
						m.markFolderDrawn(drawn, folder)
						continue
					}
					for i := range m.profiles {
						if m.profiles[i].Folder != folder {
							continue
						}
						drawn[m.profiles[i].Name] = true
						m.connectionRow(c, theme, i)
					}
				}
				for i := range m.profiles {
					if m.profiles[i].Folder != "" || drawn[m.profiles[i].Name] {
						continue
					}
					m.connectionRow(c, theme, i)
				}
			})
		})

		ui.Divider(c)

		// Catalog panel: the object tree.
		m.panelHeader(c, tr("对象"), func() {
			if m.activeConn() != nil {
				if ui.Button(c, "↻").Ghost().XSmall().Tooltip(tr("刷新目录")).Clicked() {
					c.After(func() { m.startLoad() })
				}
				if ui.Button(c, tr("清缓存")).Ghost().XSmall().Tooltip(tr("清除目录缓存并重新加载")).Clicked() {
					c.After(func() { _ = clearCatalogCache(); m.catalogGeneration = ""; m.startLoad() })
				}
			}
		})
		switch {
		case m.activeConn() == nil:
			m.emptyState(c, tr("连接后可浏览表。"))
		case m.activeConn().isKVOnly():
			m.emptyState(c, tr("KV 引擎没有关系目录；键空间请在「键」页浏览。"))
		case m.schemas == nil && m.schemaErr == "":
			ui.Row(c).Gap(8).Items(ui.Center).PadX(10).PadY(8).Children(func() {
				ui.Spinner(c)
				ui.Text(c, tr("读取目录…")).FontSize(11).Color(c.Theme().MutedForeground)
			})
		case m.schemaErr != "":
			ui.Text(c, m.schemaErr).FontSize(11).Color(theme.Danger).PadX(10).PadY(8)
		default:
			if m.treeErr != "" {
				ui.Text(c, m.treeErr).FontSize(10).Color(theme.Danger).PadX(10)
			}
			m.renderCatalogTree(c)
		}
	})
}

// workbench is the right side: the editor over the results, split so the
// user can give either more room. The divider is declared between the two
// panes (Viva's splitter model: first pane sized by state.Pos, second grows);
// a Column gives the horizontal bar this arrangement needs.
func (m *model) workbench(c ui.C) ui.Box {
	return ui.Column(c).Fill().Grow(1).Children(func() {
		m.editorPane(c).Height(m.splitEditor.Pos)
		ui.Splitter(c, &m.splitEditor).Mins(120, 140)
		m.resultsPane(c).Grow(1)
	})
}

// editorPane is the SQL editor over its console tab strip — DBeaver's multi-
// console editor: Ctrl+T opens another console, Ctrl+Tab cycles, each console
// keeps its own text while the others are hidden.
func (m *model) editorPane(c ui.C) ui.Box {
	return ui.Column(c).FillWidth().Gap(0).Children(func() {
		// The console strip: one entry per console, the active one bold, an
		// × to close. The active connection's color band leads the strip, so
		// "which connection am I typing against" reads before the labels do.
		ui.Row(c).FillWidth().PadX(6).PadY(3).Gap(4).Items(ui.Center).Children(func() {
			if ac := m.activeConn(); ac != nil {
				m.colorBand(c, ac.Profile.Color)
			}
			for i := range m.consoles {
				i := i
				active := i == m.consoleIdx
				// Keyed per console: a click lands on the same console even
				// when another is added or removed beside it (viva vet).
				tabRow := ui.Row(c.Key(fmt.Sprintf("console-%d", i))).Gap(2).Items(ui.Center)
				tabRow.Children(func() {
					label := fmt.Sprintf("SQL %d", i+1)
					btn := ui.Button(c, label)
					if active {
						btn = btn.Small()
					} else {
						btn = btn.Ghost().XSmall()
					}
					if btn.Clicked() {
						c.After(func() { m.loadConsole(i) })
					}
					if len(m.consoles) > 1 && active {
						if ui.Button(c, "×").Ghost().XSmall().Tooltip(tr("关闭此控制台 (Ctrl+W)")).Clicked() {
							c.After(func() { m.closeConsole() })
						}
					}
				})
			}
			if ui.Button(c, "＋").Ghost().XSmall().Tooltip(tr("新建控制台 (Ctrl+T)")).Clicked() {
				c.After(func() { m.newConsole() })
			}
			ui.Spacer(c)
			hlLabel := tr("着色")
			if m.highlightSQL {
				hlLabel = tr("不着色")
			}
			if ui.Button(c, hlLabel).Ghost().XSmall().Tooltip(tr("SQL 语法着色（编辑时实时高亮）")).Clicked() {
				m.highlightSQL = !m.highlightSQL
				m.applyHighlightSetting()
			}
			mirrorLabel := tr("高亮视图")
			if m.sqlMirror {
				mirrorLabel = tr("隐藏高亮视图")
			}
			if ui.Button(c, mirrorLabel).Ghost().XSmall().Tooltip(tr("只读高亮视图（GPU 着色 + 行号）")).Clicked() {
				m.sqlMirror = !m.sqlMirror
				m.requestRepaint()
			}
			if ui.Button(c, tr("AI")).Ghost().XSmall().Tooltip(tr("AI 助手：自然语言生成 SQL（本地 ollama，不出本机）")).Clicked() {
				m.aiOpen()
			}
			// The @ai command: the same generator, used in place. DBeaver CE
			// ships this, and the point is not leaving the editor.
			if ui.Button(c, "@ai").Ghost().XSmall().Tooltip(tr("在编辑器里以 @ai 开头写请求，按此生成（Ctrl+Shift+A）")).Clicked() {
				c.After(func() { m.aiRunCommand() })
			}
			outlineLabel := tr("大纲")
			if m.outlineOpen {
				outlineLabel = tr("收起大纲")
			}
			if ui.Button(c, outlineLabel).Ghost().XSmall().Tooltip(tr("脚本大纲：语句列表，点击跳转")).Clicked() {
				m.outlineOpen = !m.outlineOpen
				m.requestRepaint()
			}
			if ui.Button(c, tr("格式化")).Ghost().XSmall().Tooltip(tr("美化 SQL (Ctrl+Shift+F)")).Clicked() {
				c.After(func() { m.formatEditor() })
			}
			if ui.Button(c, tr("模板")).Ghost().XSmall().Tooltip(tr("SQL 模板 (Ctrl+Shift+T)")).Clicked() {
				c.After(func() { m.openTemplates() })
			}
			if ui.Button(c, "⇥").Ghost().XSmall().Tooltip(tr("缩进 (Tab)")).Clicked() {
				c.After(func() { m.applySQLCodeCommand(components.CodeEditorIndent) })
			}
			if ui.Button(c, "/*").Ghost().XSmall().Tooltip(tr("切换行注释 (Ctrl+/)")).Clicked() {
				c.After(func() { m.applySQLCodeCommand(components.CodeEditorToggleComment) })
			}
			if ui.Button(c, "↶").Ghost().XSmall().Tooltip(tr("撤销 (Ctrl+Z)")).Disabled(!m.canUndo()).Clicked() {
				c.After(func() { m.undoEditor() })
			}
			if ui.Button(c, "↷").Ghost().XSmall().Tooltip(tr("重做 (Ctrl+Y)")).Disabled(!m.canRedo()).Clicked() {
				c.After(func() { m.redoEditor() })
			}
			ui.Text(c, fmt.Sprintf(tr("%d 行"), strings.Count(strings.TrimRight(m.query.Text(), "\n"), "\n")+1)).FontSize(10).Color(c.Theme().MutedForeground).Mono()
			ui.Text(c, fmt.Sprintf("%d/%d", m.consoleIdx+1, len(m.consoles))).FontSize(10).Color(c.Theme().MutedForeground).Mono()
		})
		editor := ui.TextArea(c, &m.query, "SQL", tr("SELECT 1   ·   Ctrl+Enter 运行   ·   Ctrl+Space 补全   ·   行首 @ai 让 AI 生成")).Grow(1).FillWidth().Mono().
			MonoFace(editorMonoFace(m.editorFont())).
			OnKeyArea(m.completionKey).
			EnterRouting(m.completeOpen)
		// Autocompletion as you type. The framework's Box.Changed settles
		// bindings at the END of a paint, so by the time this line runs the
		// flag is already consumed; the model keeps its own snapshot of the
		// text instead. A render test pins that a real keystroke fires this.
		//
		// The trigger is deliberately narrow — after a character that can be
		// part of a word — so a space, a newline or a click never opens it.
		m.autocompleteOnEdit()
		// LSP-style live hints under the editor. Signature help and syntax
		// diagnostics read the SAME text-before-caret, so they can never
		// disagree about what the scanner saw.
		beforeCaret := m.textBeforeCaret()
		if h, ok := signatureAt(beforeCaret); ok {
			if line := signatureText(h); line != "" {
				ui.Text(c, line).FontSize(11).Mono().Color(c.Theme().Accent)
			}
		}
		// The client-side diagnostics: an unclosed string, block comment or
		// parenthesis. The server's parse error for these lands far from the
		// cause, so say it here where the user is typing.
		if line := syntaxDiagnosticLine(beforeCaret); line != "" {
			ui.Text(c, line).FontSize(11).Color(c.Theme().Danger)
		}
		// The running-query panel: what is running, for how long, and the
		// stop button. It sits above the editor, so it shows whatever tab
		// the user is on.
		m.runPanel(c)
		// The find/replace strip sits above the editor (DBeaver's Ctrl+F).
		if m.findOpen {
			m.findBar(c)
		}
		// The outline strip: the script's statements as chips, a click
		// jumping to and selecting the statement (DBeaver's script outline).
		if m.outlineOpen {
			m.outlineBar(c)
		}
		// Console shortcuts are declared where the editor is: they act on it.
		if m.hitShortcut(c, "new_console") {
			m.newConsole()
		}
		// "@ai" in the editor: generate a statement without leaving it.
		if m.hitShortcut(c, "ai_command") {
			m.aiRunCommand()
		}
		if m.hitShortcut(c, "find") {
			m.openFind()
		}
		if m.hitShortcut(c, "templates") {
			m.openTemplates()
		}
		if m.hitShortcut(c, "replace") {
			m.replaceCurrent()
		}
		if m.hitShortcut(c, "multicaret") {
			m.selectNextOccurrence()
		}
		if m.hitShortcut(c, "undo") {
			m.undoEditor()
		}
		if m.hitShortcut(c, "redo") {
			m.redoEditor()
		}
		// The code commands: indent, outdent, toggle the line comment, move
		// the line. The kernel owns their behavior; the editor is in its code
		// mode, so the same commands work everywhere.
		if m.hitShortcut(c, "indent") {
			m.applySQLCodeCommand(components.CodeEditorIndent)
		}
		if m.hitShortcut(c, "outdent") {
			m.applySQLCodeCommand(components.CodeEditorOutdent)
		}
		if m.hitShortcut(c, "comment") {
			m.applySQLCodeCommand(components.CodeEditorToggleComment)
		}
		if m.hitShortcut(c, "move_up") {
			m.applySQLCodeCommand(components.CodeEditorMoveLinesUp)
		}
		if m.hitShortcut(c, "move_down") {
			m.applySQLCodeCommand(components.CodeEditorMoveLinesDown)
		}
		if m.hitShortcut(c, "next_console") {
			m.nextConsole()
		}
		if m.hitShortcut(c, "prev_console") {
			m.prevConsole()
		}
		if m.hitShortcut(c, "close_console") {
			m.closeConsole()
		}
		if m.hitShortcut(c, "format") {
			m.formatEditor()
		}
		if m.hitShortcut(c, "run_current") {
			m.runCurrentStatement()
		}
		if m.hitShortcut(c, "complete") {
			m.openComplete()
		}
		m.completePopup(c, editor)
		// The GPU-colored read-only mirror. It lives below the editable text and
		// follows it every paint; it is the side-by-side view, for a reader
		// who wants the whole script coloured at once.
		if m.sqlMirror {
			m.sqlHighlightView(c)
		}
	})
}

// resultsPane is the grid, with its own tab strip (结果 / 数据 / 结构 / 历史 /
// 关于). The strip names what is on screen; the panel below shows it.
// Ctrl+C copies the selected grid row (or the whole grid) as TSV.
func (m *model) resultsPane(c ui.C) ui.Box {
	if m.hitShortcut(c, "copy") && m.tab == tabQuery {
		m.copyResult()
	}
	tabs := visibleTabs(m.activeConn())
	// A connection switch or a hidden engine tab must never leave the strip
	// without a selection while the pane below still shows the old tab.
	if !tabIn(tabs, m.tab) {
		if conn := m.activeConn(); conn != nil && conn.isKVOnly() {
			m.tab = tabKV
		} else {
			m.tab = tabQuery
		}
	}
	return ui.Column(c).Fill().Gap(0).Children(func() {
		m.panelHeader(c, tr("结果"), func() {
			ui.Tabs(c, &m.tab, tabs, tabLabel)
		})
		ui.Column(c).Fill().Gap(0).Children(func() {
			switch m.tab {
			case tabData:
				m.dataPane(c)
			case tabStructure:
				m.structurePane(c)
			case tabER:
				m.erPane(c)
			case tabPlan:
				m.planPane(c)
			case tabSearch:
				m.searchPane(c)
			case tabScripts:
				m.scriptsPane(c)
			case tabDiff:
				m.diffPane(c)
			case tabSessions:
				m.sessionsPane(c)
			case tabKV:
				m.kvPane(c)
			case tabHistory:
				m.historyPane(c)
			case tabAbout:
				m.aboutPane(c)
			default:
				m.queryResults(c)
			}
		})
	})
}

// tabIn reports whether t is one of the visible tab strip entries.
func tabIn(tabs []tabKind, t tabKind) bool {
	for _, v := range tabs {
		if v == t {
			return true
		}
	}
	return false
}

// gridFooter is a grid's status line (DBeaver's grid status bar): the row
// count and, when a cell is picked, its coordinates; the filter state when a
// filter narrows the view. It reads; it never changes anything.
func (m *model) gridFooter(c ui.C, rows int, filtered bool, cellX, cellY int, hasCell bool) {
	theme := c.Theme()
	ui.Row(c).FillWidth().PadX(8).PadY(2).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(tr("%d 行"), rows)).FontSize(10).Color(theme.MutedForeground).Mono()
		if filtered {
			ui.Text(c, "·").FontSize(10).Color(theme.Border)
			ui.Text(c, tr("已过滤")).FontSize(10).Color(theme.Accent)
		}
		if hasCell {
			ui.Text(c, "·").FontSize(10).Color(theme.Border)
			ui.Text(c, fmt.Sprintf(tr("单元格: %d, %d"), cellY+1, cellX+1)).FontSize(10).Color(theme.MutedForeground).Mono()
		}
		ui.Spacer(c)
		// Row-level DML (DBeaver's grid buttons): add opens the per-column
		// insert dialog; delete keys off the selected rows' primary key.
		// Both ride the guarded write path and refresh the page on landing.
		if m.browseTable != "" {
			if ui.Button(c, tr("＋ 行")).Ghost().Small().Tooltip(tr("插入一行（按列填写）")).Clicked() {
				c.After(func() { m.openInsertRow() })
			}
			if ui.Button(c, tr("－ 行")).Ghost().Small().Tooltip(tr("删除选中的行")).Clicked() {
				c.After(func() { m.deleteSelectedRows() })
			}
			if ui.Button(c, tr("导入数据")).Ghost().Small().Tooltip(tr("把 CSV / Excel / JSON / XML 文件导入一张表")).Clicked() {
				c.After(func() { m.importOpen = true; m.requestRepaint() })
			}
			if ui.Button(c, tr("传输…")).Ghost().Small().Tooltip(tr("把这张表的数据传输到另一连接的表")).Clicked() {
				c.After(func() { m.openTransfer() })
			}
			ui.Text(c, "·").FontSize(10).Color(theme.Border)
		}
		ui.Text(c, tr("←→ 移动单元格 · Ctrl+C 复制 · 右键更多")).FontSize(10).Color(theme.Border)
	})
}

// statusBar is the window-wide state line: the one place that reports state —
// the connection's identity, the engine, the rows and time of the last run,
// and the last message. It reads; it never changes anything.
func (m *model) statusBar(c ui.C) {
	theme := c.Theme()
	ui.Row(c).FillWidth().PadX(8).PadY(3).Gap(8).Items(ui.Center).
		Border(1, theme.Border).Children(func() {
		if m.activeConn() != nil {
			// The connection's color band leads the status line too — the
			// identity color now reads in navigator, editor and status bar
			// (DBeaver's connection color, consistently applied).
			m.colorBand(c, m.activeConn().Profile.Color)
			// The health dot first: a red dot is the one thing worth seeing
			// before reading anything else.
			if m.activeConn().Dead() {
				ui.Text(c, "●").FontSize(10).Color(theme.Danger)
			} else {
				ui.Text(c, "●").FontSize(10).Color(theme.Success)
			}
			ui.Text(c, m.activeConn().Profile.Name).FontSize(10).Mono()
			ui.Text(c, "·").FontSize(10).Color(theme.Border)
			ui.Text(c, engineLabel(m.activeConn().Profile.Kind)).FontSize(10).Color(theme.MutedForeground)
			ui.Text(c, "·").FontSize(10).Color(theme.Border)
			ui.Text(c, "schema: "+m.browseSchemaOrDefault()).FontSize(10).Color(theme.MutedForeground)
			// The transaction state rides the status line too. Local manual
			// transactions and the cached server read-back are merged by
			// txBadgeText; an unknown or failed read-back never says idle
			// (铁律二).
			if conn := m.activeTxConn(); conn != nil {
				obs, fresh := m.txObservationFor(conn)
				if text, accent := txBadgeText(localTxState(conn), obs.State, fresh); text != "" {
					color := theme.MutedForeground
					if accent {
						color = theme.Accent
					}
					ui.Text(c, "·").FontSize(10).Color(theme.Border)
					ui.Text(c, tr(text)).FontSize(10).Color(color)
				}
			}
			// In Dual mode the primary connection's transaction stays alive
			// alongside the console's own session: surface it separately so
			// neither transaction is silently hidden or lost.
			if con := m.activeConsole(); con != nil && con.sessionMode == sessionModeDual {
				if primary := m.activeConn(); primary != nil {
					switch localTxState(primary) {
					case txActive:
						ui.Text(c, "·").FontSize(10).Color(theme.Border)
						ui.Text(c, tr("主连接未提交事务")).FontSize(10).Color(theme.Danger)
						if ui.Button(c, tr("提交主连接")).Ghost().Small().Clicked() {
							c.After(func() { m.commitPrimaryTx() })
						}
						if ui.Button(c, tr("回滚主连接")).Ghost().Small().Clicked() {
							c.After(func() { m.rollbackPrimaryTx() })
						}
					case txUnknown:
						ui.Text(c, "·").FontSize(10).Color(theme.Border)
						ui.Text(c, tr("主连接事务状态: 未知")).FontSize(10).Color(theme.MutedForeground)
					}
				}
			}
		} else {
			ui.Text(c, tr("未连接")).FontSize(10).Color(theme.MutedForeground)
		}
		ui.Spacer(c)
		// The last run's cost, when there was one.
		if m.result != nil {
			if n := len(m.result.Rows); n > 0 {
				ui.Text(c, "·").FontSize(10).Color(theme.Border)
				label := pluralRows(n)
				if m.result.Elapsed > 0 {
					label += " · " + m.result.Elapsed.Round(time.Millisecond).String()
				}
				ui.Text(c, label).FontSize(10).Color(theme.MutedForeground)
			}
		}
		if m.running {
			ui.Spinner(c)
		}
		// The message: short, on one line; the Messages tab has the whole of it.
		if msg := m.statusMessage(); msg != "" {
			ui.Text(c, "·").FontSize(10).Color(theme.Border)
			color := theme.MutedForeground
			if m.runErr != "" {
				color = theme.Danger
			}
			ui.Text(c, msg).FontSize(10).Color(color)
		}
	})
	m.sshHostKeyDialog(c)
}

// statusMessage is the line the status bar ends with: the app's own message,
// or the current pane's error when it has one.
func (m *model) statusMessage() string {
	if m.running {
		return tr("运行中…")
	}
	if m.runErr != "" {
		return firstLine(tr("错误: ") + m.runErr)
	}
	if m.browseErr != "" {
		return firstLine(tr("错误: ") + m.browseErr)
	}
	return ""
}

// browseSchemaOrDefault names the schema the panes are working in.
func (m *model) browseSchemaOrDefault() string {
	if m.browseSchema != "" {
		return m.browseSchema
	}
	if len(m.schemas) == 1 {
		return m.schemas[0].Name
	}
	return "-"
}

// pluralRows is the row count's correct spelling: "1 row" / "3 rows".
func pluralRows(n int) string {
	if n == 1 {
		return "1 row"
	}
	return fmt.Sprintf("%d rows", n)
}

// --- navigator connection rows and folders ---------------------------------

// connectionRow draws one saved connection's navigator row (shared by the
// top level and the folder branches). Its right-click menu carries the
// connection's lifecycle: open or close the live one, edit or duplicate the
// profile, delete it.
func (m *model) connectionRow(c ui.C, theme *ui.Theme, i int) {
	p := &m.profiles[i]
	row := ui.Row(c.Key("profile-" + p.Name)).FillWidth().PadX(6).PadY(5).Gap(8).Items(ui.Center).
		Radius(6).Hover(ui.Look{}.Background(theme.Hover))
	if m.activeConn() != nil && m.activeConn().Profile.Name == p.Name {
		row = row.Background(theme.Card)
	}
	row.Hit(ui.ID(c), "profile:"+p.Name).DragSource(&m.drag).Children(func() {
		// The connection's color band: identity at a glance.
		m.colorBand(c, p.Color)
		// The databases chevron: one profile reaches every database on the
		// server (DBeaver's shape). Engines with a single database report no
		// list, and the row then says why instead of showing an empty node.
		if databaseSupported(p.Kind) {
			expanded := m.connDBsOpen[p.Name]
			chevron := "▸"
			if expanded {
				chevron = "▾"
			}
			if ui.Button(c, chevron).Ghost().XSmall().Tooltip(tr("展开数据库")).Clicked() {
				c.After(func() { m.toggleConnDatabases(p.Name) })
			}
		}
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, p.Name).FontSize(12)
			ui.Text(c, engineLabel(p.Kind)).FontSize(10).Color(theme.MutedForeground)
		})
		if m.conns[p.Name] != nil {
			ui.Text(c, "●").Color(theme.Success).FontSize(10)
		}
		if ui.Button(c, "✎").Ghost().XSmall().Tooltip(tr("编辑 ") + p.Name).Clicked() {
			c.After(func() { m.startEdit(i) })
		}
	})
	if row.Clicked() {
		c.After(func() { m.connectSaved(p.Name) })
	}
	// The connection's context menu: the lifecycle in one place.
	ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
		live := m.conns[p.Name] != nil
		if live {
			if menu.Item(tr("断开")).Clicked() {
				c.After(func() {
					if m.activeKey == p.Name {
						m.disconnect()
					} else if conn := m.conns[p.Name]; conn != nil {
						conn.Close()
						delete(m.conns, p.Name)
						m.requestRepaint()
					}
				})
			}
			if menu.Item(tr("重连")).Clicked() {
				c.After(func() { m.reconnect(p.Name) })
			}
		} else if menu.Item(tr("连接")).Clicked() {
			c.After(func() { m.connectSaved(p.Name) })
		}
		// The server's databases: list them and open one as its own
		// connection (each database is pinned per connection).
		if menu.Item(tr("浏览数据库…")).Clicked() {
			c.After(func() { m.openDatabaseBrowser(p.Name) })
		}
		// Whole-database sync. It is offered only for the active connection
		// because the table list comes from the catalog in memory: showing
		// another connection's tables would silently plan the wrong run.
		if m.activeKey == p.Name && m.conns[p.Name] != nil {
			if menu.Item(tr("同步到其他连接…")).Clicked() {
				c.After(func() { m.openSyncWizard(p.Name) })
			}
		}
		// 打开数据: connect (if needed) and re-open the table this
		// connection last had browsed — two clicks instead of four.
		if last, ok := m.lastBrowse[p.Name]; ok && last.table != "" {
			if menu.Item(tr("打开上次浏览的表")).Clicked() {
				c.After(func() { m.reopenLastTable(p.Name) })
			}
		}
		if menu.Item(tr("编辑…")).Clicked() {
			c.After(func() { m.startEdit(i) })
		}
		if menu.Item(tr("创建副本…")).Clicked() {
			c.After(func() { m.duplicateProfile(i) })
		}
		if menu.Item(tr("删除")).Clicked() {
			c.After(func() { m.deleteProfileAt(i) })
		}
	})
	// The expanded database list: one profile, every database on the server.
	// Picking one reconnects the SAME profile to that database rather than
	// cloning it, so switching back and forth leaves no duplicate entries.
	if m.connDBsOpen[p.Name] {
		m.connDatabaseRows(c, theme, p.Name)
	}
}

// connDatabaseRows renders the list under an expanded connection.
func (m *model) connDatabaseRows(c ui.C, theme *ui.Theme, name string) {
	list := m.connDBs[name]
	indent := ui.Row(c).FillWidth().PadX(20).PadY(2).Gap(6).Items(ui.Center)
	if list == nil || !list.Loaded {
		indent.Children(func() {
			ui.Spinner(c)
			ui.Text(c, tr("读取数据库…")).FontSize(10).Color(theme.MutedForeground)
		})
		return
	}
	if list.Err != "" {
		indent.Children(func() {
			ui.Text(c, list.Err).FontSize(10).Color(theme.Danger)
		})
		return
	}
	if len(list.Names) == 0 {
		indent.Children(func() {
			ui.Text(c, tr("没有可列出的数据库")).FontSize(10).Color(theme.MutedForeground)
		})
		return
	}
	current := ""
	if conn := m.conns[name]; conn != nil {
		current = conn.Profile.Database
	}
	for _, db := range list.Names {
		db := db
		row := ui.Row(c.Key("db-" + name + "-" + db)).FillWidth().PadX(20).PadY(3).Gap(6).Items(ui.Center).
			Radius(6).Hover(ui.Look{}.Background(theme.Hover))
		if strings.EqualFold(db, current) {
			row = row.Background(theme.Card)
		}
		row.Hit(ui.ID(c), "db:"+name+":"+db).Children(func() {
			ui.Text(c, "▤").FontSize(10).Color(theme.MutedForeground)
			ui.Text(c, db).FontSize(11)
			if strings.EqualFold(db, current) {
				ui.Spacer(c)
				ui.Text(c, "●").FontSize(8).Color(theme.Success)
			}
		})
		if row.Clicked() {
			c.After(func() { m.useConnDatabase(name, db) })
		}
	}
}

// profileFolders is the folder names in first-seen order (a map's iteration
// order would reshuffle the navigator every paint).
func (m *model) profileFolders() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range m.profiles {
		if p.Folder == "" || seen[p.Folder] {
			continue
		}
		seen[p.Folder] = true
		out = append(out, p.Folder)
	}
	return out
}

// folderCount is how many connections the folder holds.
func (m *model) folderCount(folder string) int {
	n := 0
	for _, p := range m.profiles {
		if p.Folder == folder {
			n++
		}
	}
	return n
}

// markFolderDrawn records that a closed folder's rows were consumed (so the
// top-level pass skips them).
func (m *model) markFolderDrawn(drawn map[string]bool, folder string) {
	for _, p := range m.profiles {
		if p.Folder == folder {
			drawn[p.Name] = true
		}
	}
}

// toggleFolder opens or closes a navigator connection folder.
func (m *model) toggleFolder(folder string) {
	if m.foldersOpen == nil {
		m.foldersOpen = map[string]bool{}
	}
	m.foldersOpen[folder] = !m.foldersOpen[folder]
	m.requestRepaint()
}

// --- navigator drag-and-drop ------------------------------------------------

// nameOf is the profile name a dragged row's identity carries: the row's Hit
// was declared with "profile:<name>", and the id's text ends with that name.
// A folder or foreign id answers "".
func nameOf(id gfx.ID) string {
	s := idText(id)
	if i := strings.LastIndex(s, "profile:"); i >= 0 {
		return s[i+len("profile:"):]
	}
	return ""
}

// idText renders a drag identity through the model's identity tree (the same
// tree the page names its elements in, so the Hit's word comes back).
func idText(id gfx.ID) string {
	m := m_current
	if m == nil || m.idTree == nil || id.IsZero() {
		return ""
	}
	return m.idTree.Text(id)
}

// canDropInto says whether a profile may move into a folder: the source must
// be a connection row, and not already living in that folder.
func (m *model) canDropInto(name, folder string) bool {
	if name == "" {
		return false
	}
	for _, p := range m.profiles {
		if p.Name == name {
			return p.Folder != folder
		}
	}
	return false
}

// dropProfileIn re-folders the dragged profile and persists the move.
func (m *model) dropProfileIn(name, folder string) {
	if name == "" || folder == "" {
		return
	}
	for i := range m.profiles {
		if m.profiles[i].Name == name {
			m.profiles[i].Folder = folder
			saveProfiles(m.profiles, nil, nil, nil)
			if m.foldersOpen == nil {
				m.foldersOpen = map[string]bool{}
			}
			m.foldersOpen[folder] = true // show what moved in
			m.requestRepaint()
			return
		}
	}
}
