package main

// page.go — the window's declaration. Everything here runs once per repaint;
// it reads the model and writes into it only where a click is delivered.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// tabValues backs the tab strip (Tabs binds a comparable value).
var tabValues = []tabKind{tabQuery, tabData, tabStructure, tabER, tabPlan, tabSearch, tabScripts, tabDiff, tabSessions, tabKV, tabHistory, tabAbout}

func tabLabel(t tabKind) string { return tr(tabNames[t]) }

// page declares the whole window: header, sidebar (connections + catalog +
// transaction bar), main pane (tabs), overlays.
func (m *model) page(c ui.C) {
	if m.importOpen {
		m.armImportTarget()
	}
	// Declare background work first; adopt finished results before the panes
	// read them. A key with gen == 0 is "no request yet".
	if m.connectKey.gen > 0 {
		ui.Effect(c, m.connect, m.connectKey)
	}
	if m.loadKey.gen > 0 && m.loadKey.conn != nil {
		ui.Effect(c, m.load, m.loadKey)
	}
	if m.qKey.gen > 0 && m.qKey.conn != nil {
		ui.Effect(c, m.exec, m.qKey)
	}
	// Each console declares its own execution effect: a running statement
	// in SQL 1 keeps running while SQL 2 executes on another session.
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.exec != nil && con.execKey.gen > 0 && con.execKey.conn != nil {
			ui.Effect(c, con.exec, con.execKey)
		}
	}
	if m.bKey.gen > 0 && m.bKey.conn != nil {
		ui.Effect(c, m.browse, m.bKey)
	}
	if m.dKey.gen > 0 && m.dKey.conn != nil {
		ui.Effect(c, m.struct_, m.dKey)
	}
	if m.cKey.gen > 0 && m.cKey.conn != nil {
		ui.Effect(c, m.cols, m.cKey)
	}
	if m.mKey.gen > 0 && m.mKey.conn != nil {
		ui.Effect(c, m.meta, m.mKey)
	}
	if m.iKey.gen > 0 && m.iKey.conn != nil {
		ui.Effect(c, m.imp, m.iKey)
	}
	if m.iTargetKey.gen > 0 && m.iTargetKey.conn != nil {
		ui.Effect(c, m.importTarget, m.iTargetKey)
	}
	if m.txKey.gen > 0 && m.txKey.conn != nil {
		ui.Effect(c, m.tx, m.txKey)
	}
	if m.multiKey.gen > 0 && m.multiKey.conn != nil {
		ui.Effect(c, m.multi, m.multiKey)
	}
	if m.aiGenKey.gen > 0 {
		ui.Effect(c, m.aiGen, m.aiGenKey)
	}
	if m.connDBsKey.gen > 0 {
		ui.Effect(c, m.connDBsState, m.connDBsKey)
	}

	if m.xferKey.gen > 0 && m.xferKey.src != nil && m.xferKey.dst != nil {
		ui.Effect(c, m.xfer, m.xferKey)
	}
	if m.syncKey.gen > 0 && m.syncKey.src != nil && m.syncKey.dst != nil {
		ui.Effect(c, m.syncState, m.syncKey)
	}
	if m.planKey.gen > 0 && m.planKey.conn != nil {
		ui.Effect(c, m.plan, m.planKey)
	}
	if m.designApplyKey.gen > 0 && m.designApplyKey.conn != nil {
		ui.Effect(c, m.designApply, m.designApplyKey)
	}
	if m.batchKey.gen > 0 && m.batchKey.conn != nil {
		ui.Effect(c, m.batch, m.batchKey)
	}
	if m.sessKey.gen > 0 && m.sessKey.conn != nil {
		ui.Effect(c, m.sessList, m.sessKey)
	}
	if m.sessKillKey.gen > 0 && m.sessKillKey.conn != nil {
		ui.Effect(c, m.sessKill, m.sessKillKey)
	}
	if m.lockKey.gen > 0 && m.lockKey.conn != nil {
		ui.Effect(c, m.lockList, m.lockKey)
	}
	if m.cmpKey.gen > 0 && m.cmpKey.left != nil && m.cmpKey.right != nil {
		ui.Effect(c, m.cmp, m.cmpKey)
	}
	if m.kvScanKey.gen > 0 && m.kvScanKey.conn != nil {
		ui.Effect(c, m.kvScan, m.kvScanKey)
	}
	if m.kvValueKey.gen > 0 && m.kvValueKey.conn != nil {
		ui.Effect(c, m.kvValueState, m.kvValueKey)
	}
	if m.kvAdminKey.gen > 0 && m.kvAdminKey.conn != nil {
		ui.Effect(c, m.kvAdminState, m.kvAdminKey)
	}
	if m.kvElemKey.gen > 0 && m.kvElemKey.conn != nil {
		ui.Effect(c, m.kvElem, m.kvElemKey)
	}
	if m.kvCmdKey.gen > 0 && m.kvCmdKey.conn != nil {
		ui.Effect(c, m.kvCmd, m.kvCmdKey)
	}
	if m.ddlKey.gen > 0 && m.ddlKey.conn != nil {
		ui.Effect(c, m.ddl, m.ddlKey)
	}
	if m.searchKey.gen > 0 && m.searchKey.conn != nil {
		ui.Effect(c, m.search, m.searchKey)
	}
	if m.testConnKey.gen > 0 && m.testConnKey.gen == m.testGen {
		ui.Effect(c, m.testConnState, m.testConnKey)
	}
	// The effects that were constructed but never declared: an EffectState
	// only runs when the page declares its key (ui.Effect → use → goroutine),
	// so every Take() below read ok=false and these features were dead paths
	// — armed keys, spinning dialogs, results that never land. Each guard
	// follows the established convention: gen > 0 means "a request exists",
	// a non-nil conn means "the request is still meaningful".
	if m.sKey.gen > 0 && m.sKey.conn != nil {
		ui.Effect(c, m.src, m.sKey)
	}
	if m.idxApplyKey.gen > 0 && m.idxApplyKey.conn != nil {
		ui.Effect(c, m.idxApply, m.idxApplyKey)
	}
	if m.chkKey.gen > 0 && m.chkKey.conn != nil {
		ui.Effect(c, m.chk, m.chkKey)
	}
	if m.cmtKey.gen > 0 && m.cmtKey.conn != nil {
		ui.Effect(c, m.cmt, m.cmtKey)
	}
	if m.monKey.gen > 0 && m.monKey.conn != nil {
		ui.Effect(c, m.mon, m.monKey)
	}
	if m.dbListKey.gen > 0 && m.dbListKey.conn != nil {
		ui.Effect(c, m.dbListState, m.dbListKey)
	}
	if m.planCmpKey.gen > 0 && m.planCmpKey.conn != nil {
		ui.Effect(c, m.planCmpEffect, m.planCmpKey)
	}
	if m.plugCatKey.gen > 0 && m.plugCatKey.url != "" {
		ui.Effect(c, m.plugCat, m.plugCatKey)
	}
	if m.plugDlKey.gen > 0 && m.plugDlKey.url != "" {
		ui.Effect(c, m.plugDl, m.plugDlKey)
	}
	m.adopt()

	// The tree's row content is declared outside the paint closure (Viva's
	// Tree asks for it per row), so the theme is captured here.
	theme := c.Theme()
	m.lastTheme = theme

	if m.hitShortcut(c, "run") {
		m.runEditor()
	}

	// The window: a toolbar on top, a navigator on the left, the workbench
	// (editor over results) on the right, and a status bar across the bottom
	// — dbstudio's arrangement, which is DBeaver's.
	ui.Column(c).Fill().Children(func() {
		m.toolbar(c)
		ui.Row(c).Fill().Grow(1).Children(func() {
			m.navigator(c).Width(m.splitSide.Pos)
			ui.Splitter(c, &m.splitSide).Mins(180, 320)
			m.workbench(c).Grow(1)
		})
		m.statusBar(c)
	})

	m.confirmDialog(c)
	m.paramDialog(c)
	m.prefsDialog(c)
	m.batchEditDialog(c)
	m.cellViewerDialog(c)
	m.kvRenameDialog(c)
	m.kvTTLDialog(c)
	m.kvElementDialog(c)
	m.migrationDialog(c)
	m.templateDialog(c)
	m.indexFKDialog(c)
	m.commentDialog(c)
	m.checkEditorDialog(c)
	m.insertRowDialog(c)
	m.mockDialog(c)
	m.planCmpDialog(c)
	m.vqbDialog(c)
	m.aiDialog(c)
	m.aiConsentDialog(c)
	m.aiAuditDialog(c)
	m.aiCompareDialog(c)
	m.importDialog(c)
	m.exportDialog(c)
	m.designerDialog(c)
	m.multiExportDialog(c)
	m.createTableDialog(c)
	m.databaseBrowserDialog(c)
	m.pluginManagerDialog(c)
	m.renameDialog(c)
	m.driverParamsDialog(c)
	m.tasksDialog(c)
	m.transferDialog(c)
	m.syncDialog(c)
	m.virtualFKDialog(c)
	m.connectionModal(c)
	ui.Toasts(c, &m.toast)
}

// connNames returns the sorted live-connection names (the cache the adopt
// pass maintains — a map's iteration order would reshuffle the picker).
func (m *model) connNames() []string { return m.connNamesCache }

// queryResults is the result grid with its filter row and the statement
// messages — the "结果" tab of the workbench.
func (m *model) queryResults(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		if m.runErr != "" {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).PadX(8).Children(func() {
				ui.Text(c, m.runErr).FontSize(12).Color(theme.Danger).Grow(1)
				if m.errLocSet {
					// The error's place in the editor: the line, and the
					// fragment the engine named.
					where := fmt.Sprintf(tr("第 %d 行"), m.errLoc.Line)
					if m.errLoc.Snippet != "" {
						where += fmt.Sprintf(tr("，%s 附近"), m.errLoc.Snippet)
					}
					ui.Text(c, where).FontSize(11).Color(theme.MutedForeground)
					if ui.Button(c, tr("定位")).Ghost().XSmall().Clicked() {
						c.After(func() { m.jumpToError() })
					}
				}
				// Explain / Fix with AI: the client already knows the
				// statement, the dialect and the server's own message, so the
				// model gets the real error instead of a description of it.
				if m.activeConn() != nil {
					if ui.Button(c, tr("解释错误")).Ghost().XSmall().Tooltip(tr("让 AI 解释为什么失败")).Clicked() {
						c.After(func() { m.aiFixRun(aiExplainError) })
					}
					if ui.Button(c, tr("修复")).Ghost().XSmall().Tooltip(tr("让 AI 给出修正后的语句")).Clicked() {
						c.After(func() { m.aiFixRun(aiFixStatement) })
					}
				}
			})
		}
		// The message panel: every statement of the script reports here, one
		// row per statement with its number, its timing and a hairline rule
		// between them — the script's shape, readable at a glance.
		if len(m.messages) > 0 {
			ui.Column(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Gap(0).Children(func() {
				for i, msg := range m.messages {
					if i > 0 {
						ui.Row(c).FillWidth().Height(1).Background(theme.Border).Children(func() {})
					}
					if msg.Kind == "error" {
						ui.Row(c).FillWidth().PadY(3).Gap(8).Items(ui.Center).Children(func() {
							ui.Text(c, "✗").FontSize(11).Color(theme.Danger)
							ui.Text(c, msg.Text).FontSize(11).Color(theme.Danger).Grow(1)
						})
					} else {
						ui.Row(c).FillWidth().PadY(3).Gap(8).Items(ui.Center).Children(func() {
							ui.Text(c, "✓").FontSize(11).Color(theme.Success)
							ui.Text(c, msg.Text).FontSize(11).Grow(1)
							ui.Text(c, msg.Elapsed.Round(time.Millisecond).String()).FontSize(10).Muted().Mono()
						})
					}
				}
			})
		}
		// Result tabs: a script that returns several result sets shows one tab
		// per set. A single set keeps the plain grid (no tab noise).
		if len(m.results) > 1 {
			ui.Row(c).FillWidth().Gap(4).PadX(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("结果集")).FontSize(10).Muted()
				for i := range m.results {
					i := i
					ui.Row(c.KeyInt(i)).Gap(2).Children(func() {
						label := fmt.Sprintf("%d", i+1)
						btn := ui.Button(c, label)
						if i == m.resultIdx {
							btn = btn.Small()
						} else {
							btn = btn.Ghost().XSmall()
						}
						if btn.Clicked() {
							c.After(func() { m.selectResult(i) })
						}
					})
				}
			})
		}
		if m.result != nil && len(m.result.Columns) > 0 {
			// The filter row: one field over the grid, substring semantics.
			// The bound write lands in this paint; applyFilter runs here so
			// the view follows on the same frame the text changed.
			ui.Row(c).FillWidth().Gap(8).PadX(8).Items(ui.Center).Children(func() {
				ui.TextField(c, &m.filter, tr("过滤"), tr("在结果里找子串…")).Grow(1)
				m.applyFilter()
				if m.filter != "" {
					n := len(m.filteredRows)
					ui.Text(c, fmt.Sprintf(tr("%d / %d 行"), n, len(m.result.Rows))).FontSize(11).Muted().Mono()
					if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("清除过滤")).Clicked() {
						m.filter = ""
						m.filteredRows = nil
					}
				}
			})
			m.resultGrid(c, &m.queryGrid, m.result, m.gridView(m.result, &m.queryGrid))
			// The grid's footer: what the grid holds and where the cell is.
			shown := len(m.result.Rows)
			if m.filter != "" {
				shown = len(m.filteredRows)
			}
			sel := m.queryGrid.Selected()
			m.gridFooter(c, shown, m.filter != "", m.cellCol, sel, sel >= 0 && m.cellCol >= 0)
			// A multi-row selection is reported above the single cell: Ctrl
			// adds, Shift extends a range (DBeaver's grid status).
			if len(m.multiRows) > 1 {
				ui.Row(c).FillWidth().PadX(8).Items(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf(tr("已选 %d 行（Ctrl/Shift 点击，Ctrl+C 复制）"), len(m.multiRows))).FontSize(10).Color(theme.Accent)
				})
			}
			// The cell's full value, opened from the grid's context menu:
			// long text and JSON are readable here instead of clipped in a
			// 170px column.
			if m.cellDetail {
				if name, value, ok := m.cellDetailText(); ok {
					ui.Column(c).FillWidth().Pad(8).Gap(4).Radius(6).Background(theme.Card).Children(func() {
						ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
							ui.Text(c, tr("单元格值 · ")+name).FontSize(11).Bold().Muted().Grow(1)
							// The column's type and comment: a value viewer
							// that shows only the text leaves "2026-01-02"
							// ambiguous between a date, a string and an
							// epoch.
							if detail, note := m.cellTypeHint(); detail != "" || note != "" {
								hint := detail
								if note != "" {
									if hint != "" {
										hint += "  ·  "
									}
									hint += note
								}
								ui.Text(c, hint).FontSize(10).Muted()
							}
							if ui.Button(c, tr("复制值")).Ghost().XSmall().Clicked() {
								c.After(func() { m.copyCell() })
							}
							if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("关闭")).Clicked() {
								m.cellDetail = false
							}
						})
						ui.Paragraph(c, value, 12).FontSize(11).Mono()
					})
				}
			}
		} else if m.result != nil {
			m.resultGrid(c, &m.queryGrid, m.result, m.gridView(m.result, &m.queryGrid))
		} else {
			// The empty state names the reason and the gestures that fill it.
			m.emptyState(c, tr("没有结果。运行一条语句（Ctrl+Enter），行会出现在这里。"))
		}
	})
}

// completePopup renders the completion candidates as a List inside a Popover
// anchored to the editor. Arrow keys move, Enter picks, Escape dismisses (the
// Popover/List handle all three). The list is the visible face of the pure
// candidate computation in complete.go.
func (m *model) completePopup(c ui.C, anchor ui.Box) {
	if !m.completeOpen {
		return
	}
	// The first row is the keyboard target: without taking the focus the
	// editor keeps the arrow keys and Enter, so the list can only be used
	// with the mouse. Side/Align put the panel at the caret edge of the
	// editor, the way DBeaver's inline list sits under what you are typing.
	ui.PopoverWith(c, anchor, ui.PopoverSpec{
		Width:  380,
		Side:   components.PopoverBottom,
		Align:  ui.Start,
		Offset: 2,
	}, &m.completeOpen, func() {
		ui.Text(c, tr("补全")+map[bool]string{true: " · " + m.completeWord, false: ""}[m.completeWord != ""]).
			FontSize(10).Muted()
		// The List needs an explicit height: inside a Popover the enclosing
		// column has no intrinsic height, so without this the rows are laid
		// out at zero height and the popup shows only its title. DBeaver's
		// popup shows several rows at once; cap at eight to keep it compact.
		listRows := len(m.completeOpts)
		if listRows > 8 {
			listRows = 8
		}
		if listRows < 1 {
			listRows = 1
		}
		list := ui.List(c, &m.completeList, len(m.completeOpts), func(row ui.ListRow) {
			choice := m.completeOpts[row.Index]
			// Paint the highlighted row ourselves: the list's default
			// selection tint is invisible on a light background, so the user
			// could not tell which Enter/arrow choice was active. A strong
			// accent background plus a caret marker makes it unmistakable.
			chosen := row.Index == m.completeSelected
			element := row.Element.PadX(6).PadY(3)
			if chosen {
				element = element.Background(c.Theme().Accent).Radius(4)
			}
			element.Children(func() {
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					marker := " "
					if chosen {
						marker = "▸"
					}
					ui.Text(c, marker).FontSize(11).Color(c.Theme().Primary).Width(10)
					// The glyph says WHAT the candidate is (table, column,
					// alias, function, keyword) — names alone cannot.
					glyph := "▤"
					if row.Index < len(m.completeKinds) {
						glyph = m.completeKinds[row.Index].Glyph()
					}
					ui.Text(c, glyph).FontSize(11).Color(c.Theme().MutedForeground).Width(14)
					ui.Text(c, choice).FontSize(12).Mono()
					ui.Spacer(c)
					if row.Index < len(m.completeHints) {
						if hint := m.completeHints[row.Index]; hint != "" {
							ui.Text(c, hint).FontSize(10).Muted()
						}
					}
				})
			})
		})
		list.Height(float32(listRows) * 26).FillWidth()
		// Bind the keys to the LIST itself: a page-level Shortcut loses to
		// the editor's own Enter handling, but a control-level one is routed
		// to the focused list first.
		if list.Shortcut(0, "enter") {
			if i := m.completeList.Selected(); i >= 0 && i < len(m.completeOpts) {
				choice := m.completeOpts[i]
				c.After(func() { m.completeChoose(choice) })
			}
		}
		if list.Shortcut(0, "up") {
			m.moveCompletion(-1)
		}
		if list.Shortcut(0, "down") {
			m.moveCompletion(1)
		}
		if list.Shortcut(0, "escape") {
			c.After(func() { m.completeOpen = false; m.requestRepaint() })
		}
		// Select(0) in openComplete is clamped away because the List has not
		// been declared yet (n == 0). Declare it FIRST, then take the first
		// row — this is what makes Enter apply a candidate with no arrow key.
		if m.completeList.Selected() < 0 {
			m.completeList.Select(0)
		}
		// The editor KEEPS the focus: taking it for the list would make the
		// popup modal and the user could no longer type or edit the prefix.
		// The first row is highlighted below, and arrows are routed from the
		// editor itself by m.completionKey.
		if i, ok := m.completeList.Submitted(); ok {
			c.After(func() {
				if i >= 0 && i < len(m.completeOpts) {
					m.completeChoose(m.completeOpts[i])
				}
			})
		}
		_ = list
	})
}

func guardShort(level int) string {
	switch level {
	case guardOff:
		return tr("关")
	case guardConfirmWrites:
		return tr("写确认")
	case guardConfirmNoWhere:
		return tr("无WHERE确认")
	default:
		return tr("无WHERE拒绝")
	}
}

func (m *model) cycleGuard() {
	m.setGuard((m.settings.GuardLevel + 1) % 4)
}

// resultGrid shows a text grid of a resultView. Zero columns = a statement
// result: render the OK line instead of an empty table.
func (m *model) resultGrid(c ui.C, state *ui.TableState, res *resultView, view *gridView) {
	if view == nil {
		theme := c.Theme()
		note := res.Note
		if note == "" {
			note = "OK"
		}
		ui.Text(c, note).FontSize(13).Color(theme.Success)
		return
	}
	// The grid paints a VIEW (transpose, column choice, filter, header sort)
	// through one lazy source: it reads only the rows on screen, and the
	// model's readers use the same view so the cell you select is the cell
	// you see.
	headers := view.columns
	if view.Len() == 0 {
		// A filter with no match and a transpose of an empty result both
		// leave the grid with no rows; each names its own reason.
		ui.Text(c, gridEmptyNote(m.filter != "")).FontSize(12).Muted()
		return
	}

	columns := make([]components.TableColumn, len(headers))
	sortable := make([]bool, len(headers))
	if m.fitColumns {
		// One shot: this paint sizes the columns by content, then clears.
		// Only here does the whole view get projected; the grid's own
		// painting reads a cell at a time.
		columns = fitColumnsFor(headers, view.materialize())
		m.fitColumns = false
	} else {
		for i := range columns {
			if i < len(columns)-1 {
				columns[i] = components.TableColumn{Width: 170}
			}
			sortable[i] = true
		}
	}
	// The first column pins to the table's left edge while the rest scroll
	// under it (DBeaver's frozen key column): the row's identity stays
	// readable in a wide result.
	frozen := 0
	if len(columns) > 1 {
		columns[0].Width = max(columns[0].Width, 90)
		frozen = 1
	}
	// The header click toggles the state's own sort; the rows re-order as a
	// VIEW of the in-memory result (DBeaver's result-grid sort): the statement
	// is not re-run, and the order resets when a new result replaces this one.
	tbl := ui.Table(c, state, ui.TableSpec{
		Headers: headers, Columns: columns, Source: view.src, Striped: true,
		Sortable: sortable, FrozenColumns: frozen,
		// The header says what the column HOLDS: its type and comment, when
		// the catalog has them.
		HeaderTooltips: m.headerTooltipsFor(headers),
	}).Fill().Hit(ui.ID(c), "result-grid")
	if col, ok := tbl.HeaderClicked(); ok {
		state.SortBy(col)
	}
	// A press on a row selects it; Ctrl adds to the selection, Shift extends
	// a range from the anchor (DBeaver's grid multi-select).
	if row, ok := tbl.RowClicked(); ok {
		m.selectRows(tbl.ClickModifiers(), row, state)
	}
	// Cell navigation: arrows move the cell cursor within the selected row
	// (DBeaver's cell semantics on a row grid).
	if ui.Shortcut(c, 0, "right") {
		m.moveCell(1)
	}
	if ui.Shortcut(c, 0, "left") {
		m.moveCell(-1)
	}
	// The grid's context menu acts on the selection: the picked cell, the
	// selected row, or the whole grid.
	ui.ContextMenu(c, tbl, func(menu *ui.MenuItems) {
		if menu.Item(tr("查看单元格全文")).Clicked() {
			c.After(func() { m.cellDetail = true; m.requestRepaint() })
		}
		if menu.Item(tr("复制单元格")).Clicked() {
			c.After(func() { m.copyCell() })
		}
		if menu.Item(tr("在过滤器中使用")).Clicked() {
			c.After(func() { m.useCellInFilter() })
		}
		if menu.Item(tr("复制行")).Clicked() {
			c.After(func() {
				m.cellCol = -1 // skip the cell, copy the row
				m.copyResult()
				m.cellCol = 0
			})
		}
		if menu.Item(tr("复制全部")).Clicked() {
			c.After(func() {
				m.queryGrid.Select(-1)
				m.cellCol = -1
				m.multiRows = nil
				m.copyResult()
				m.cellCol = 0
			})
		}
		if menu.Item(tr("调整列宽")).Clicked() {
			c.After(func() { m.fitColumns = true; m.requestRepaint() })
		}
		if menu.Item(tr("选择列…")).Clicked() {
			m.showColsMenu = true
		}
		transposeLabel := tr("转置（行↔列）")
		if m.transposed {
			transposeLabel = tr("恢复转置")
		}
		if menu.Item(transposeLabel).Clicked() {
			c.After(func() {
				m.transposed = !m.transposed
				state.ClearSort()
				state.SortBy(0) // re-sort by the new identity column
				m.requestRepaint()
			})
		}
	})
	// The column chooser popup: one checkable row per source column. The
	// frozen identity column (index 0) is always shown.
	if m.showColsMenu {
		ui.Popover(c, tbl, &m.showColsMenu, func() {
			ui.Text(c, tr("显示的列")).FontSize(11).Muted().PadX(6).PadY(4)
			ui.Column(c).Gap(2).Children(func() {
				for i, col := range view.allColumns {
					i, col := i, col
					shown := m.columnVisible(col, i)
					label := "☐ " + col
					if shown {
						label = "☑ " + col
					}
					if ui.Button(c, label).Ghost().Small().Clicked() {
						c.After(func() { m.toggleColumn(col, i) })
					}
				}
			})
		})
	}
}

// sortRows orders any rows view by the state's header sort (the shared
// comparator of the result grid and its filtered view). Sorting is
// numeric-aware — a column of numbers orders by value, not by text, NULL
// marks (␀) always last — and stable, so equal keys keep their original
// order. The rows come back unsorted when nothing is sorted.
func sortRows(rows [][]string, columns []string, state *ui.TableState) [][]string {
	col, desc, ok := state.Sort()
	if !ok || col < 0 || col >= len(columns) {
		return rows
	}
	out := make([][]string, len(rows))
	copy(out, rows)
	rank := func(s string) (f float64, isNum, isNull bool) {
		if s == NULLMark {
			return 0, false, true
		}
		v, err := strconv.ParseFloat(s, 64)
		return v, err == nil, false
	}
	less := func(i, j int) bool {
		af, aNum, aNull := rank(out[i][col])
		bf, bNum, bNull := rank(out[j][col])
		// NULLs last regardless of direction; numbers before text.
		switch {
		case aNull && bNull:
			return false
		case aNull:
			return false
		case bNull:
			return true
		case aNum && bNum:
			if af == bf {
				return false
			}
			if desc {
				return af > bf
			}
			return af < bf
		case aNum != bNum:
			return aNum // numbers before non-numbers
		}
		if desc {
			return out[i][col] > out[j][col]
		}
		return out[i][col] < out[j][col]
	}
	sort.SliceStable(out, less)
	return out
}

// dataPane shows the currently browsed table with paging, sort headers and a
// column filter (DBeaver's data grid: order by a column, filter by a value).
func (m *model) dataPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(8).Children(func() {
		if m.browseTable == "" {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("在目录里选一张表。")).FontSize(13).Muted().Grow(1)
				if ui.Button(c, tr("＋ 新建表")).Outline().Small().Clicked() {
					m.openCreateTable()
				}
			})
			return
		}
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, m.browseTitle()).FontSize(14).Bold()
			if m.browsing {
				ui.Spinner(c)
				if ui.Button(c, tr("停止")).Outline().Small().Clicked() {
					c.After(func() { m.cancelBrowse() })
				}
			}
			ui.Spacer(c)
			if ui.Button(c, tr("＋ 新建表")).Ghost().Small().Clicked() {
				m.openCreateTable()
			}
			if ui.Button(c, tr("可视化查询")).Ghost().Small().Tooltip(tr("选表、勾列、写条件，生成 SELECT 语句")).Clicked() {
				m.vqbOpen()
			}
			if ui.Button(c, tr("模拟数据")).Ghost().Small().Tooltip(tr("给这张表生成假数据（INSERT 脚本送入新控制台）")).Clicked() {
				c.After(func() { m.openMock() })
			}
			if ui.Button(c, tr("◂ 上一页")).Outline().Small().Disabled(m.browsePage <= 1 || m.browsing).Clicked() {
				c.After(func() { m.startBrowse(m.browseSchema, m.browseTable, m.browsePage-1) })
			}
			// The page line: "第 X 页"; with the server's count (the kernel's
			// TotalFound), also "共约 N 页" — an estimate because rows move.
			pageSize := m.pageSize()
			if m.browseData != nil && m.browseData.TotalEst > 0 {
				pages := (m.browseData.TotalEst + int64(pageSize) - 1) / int64(pageSize)
				ui.Text(c, fmt.Sprintf(tr("第 %d / 共约 %d 页"), m.browsePage, pages)).FontSize(12).Muted().Mono()
			} else {
				ui.Text(c, fmt.Sprintf(tr("第 %d 页"), m.browsePage)).FontSize(12).Muted().Mono()
			}
			hasNext := m.browseData != nil && len(m.browseData.Rows) >= pageSize
			if ui.Button(c, tr("下一页 ▸")).Outline().Small().Disabled(m.browsing || !hasNext).Clicked() {
				c.After(func() { m.startBrowse(m.browseSchema, m.browseTable, m.browsePage+1) })
			}
			// Rows per page (DBeaver's page-size control): changing it
			// reloads page 1.
			ui.Text(c, tr("每页")).FontSize(11).Muted()
			ui.Select(c, &m.pageSizeChoice, m.pageSizeOptions(), func(s string) string { return s }).Width(64)
			if m.pageSizeChoice != strconv.Itoa(pageSize) {
				if n, err := strconv.Atoi(m.pageSizeChoice); err == nil {
					m.setPageSize(n)
				}
			}
		})
		if m.browseErr != "" {
			ui.Text(c, m.browseErr).FontSize(12).Color(theme.Danger)
		}
		// The column filter row needs the columns (its Select offers them),
		// so it renders once the page has data.
		if m.browseData != nil {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("过滤列")).FontSize(11).Muted()
				ui.Select(c, &m.browseColFilter, m.browseData.Columns, func(s string) string { return s }).Width(150)
				ui.TextField(c, &m.browseColValue, tr("值"), tr("输入子串…")).Grow(1)
				submit := ui.Button(c, tr("应用")).Small()
				// Enter in the value field applies the filter (no modifier).
				enter := ui.Shortcut(c, 0, "enter")
				if submit.Clicked() || enter {
					c.After(func() { m.startBrowse(m.browseSchema, m.browseTable, 1) })
				}
				if m.browseColFilter != "" && m.browseColValue != "" {
					if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("清除过滤")).Clicked() {
						m.browseColFilter, m.browseColValue = "", ""
						c.After(func() { m.startBrowse(m.browseSchema, m.browseTable, 1) })
					}
				}
			})
		}
		if m.browseData != nil {
			columns := make([]components.TableColumn, len(m.browseData.Columns))
			sortable := make([]bool, len(m.browseData.Columns))
			if m.fitColumns {
				columns = fitColumnsFor(m.browseData.Columns, m.browseData.Rows)
			} else {
				for i := range columns {
					if i < len(m.browseData.Columns)-1 {
						columns[i] = components.TableColumn{Width: 170}
					}
					sortable[i] = true
				}
			}
			// The first column pins while the rest scroll (DBeaver's frozen
			// key column), same as the result grid.
			frozen := 0
			if len(columns) > 1 {
				columns[0].Width = max(columns[0].Width, 90)
				frozen = 1
			}
			source := &textGrid{rows: m.browseData.Rows, tints: m.rowTints}
			// The state's sort is the header indicator; the server's order is
			// m.browseSort. The header click is the one place both change:
			// toggle the state, read the direction back, send it to the
			// server. A sort set outside the grid (a new table resets it)
			// clears the indicator until the next click — an unknown-What
			// column cannot render an arrow.
			t := ui.Table(c, &m.browseGrid, ui.TableSpec{
				Headers: m.browseData.Columns, Columns: columns, Source: source,
				Striped: true, Sortable: sortable, FrozenColumns: frozen,
				HeaderTooltips: m.headerTooltipsFor(m.browseData.Columns),
			}).Fill().Hit(ui.ID(c), "browse-grid")
			if col, ok := t.HeaderClicked(); ok {
				m.browseGrid.SortBy(col)
				c.After(func() {
					name := m.browseData.Columns[col]
					_, desc, _ := m.browseGrid.Sort()
					m.browseSort = &dbSort{Col: name, Desc: desc}
					m.startBrowse(m.browseSchema, m.browseTable, 1)
				})
			}
			// A press selects the row and remembers the column under it, so
			// the cell actions know which cell they act on.
			if row, ok := t.RowClicked(); ok {
				m.browseGrid.Select(row)
			}
			// A paste from the clipboard lands at the picked cell. When no
			// column is picked yet, ask for the anchor column first — the
			// grid reports row clicks only, so the column cannot be inferred.
			if m.hitShortcut(c, "paste") {
				c.After(func() {
					if m.editCol < 0 || len(m.selectedRows(&m.browseGrid, len(m.browseData.Rows))) == 0 {
						m.pickColumnFor("paste")
					} else {
						m.pasteIntoGrid()
					}
				})
			}
			m.columnPickPopover(c, t)
			// The footer: page rows, the filter, the picked cell.
			sel := m.browseGrid.Selected()
			m.gridFooter(c, len(m.browseData.Rows), m.browseColValue != "", m.editCol, sel, sel >= 0)
			// The browse grid's context menu. Viva's Table reports row clicks
			// only, so every cell action first asks for its column via the
			// chooser popover, then dispatches on the picked column.
			ui.ContextMenu(c, t, func(menu *ui.MenuItems) {
				if menu.Item(tr("编辑单元格…")).Clicked() {
					c.After(func() { m.pickColumnFor("edit") })
				}
				if menu.Item(tr("查看单元格全文…")).Clicked() {
					c.After(func() { m.pickColumnFor("view") })
				}
				if menu.Item(tr("复制单元格…")).Clicked() {
					c.After(func() { m.pickColumnFor("copy") })
				}
				if menu.Item(tr("在过滤器中使用…")).Clicked() {
					c.After(func() { m.pickColumnFor("filter") })
				}
				if menu.Item(tr("批量编辑…")).Clicked() {
					c.After(func() { m.pickColumnFor("batch") })
				}
				if menu.Item(tr("调整列宽")).Clicked() {
					c.After(func() { m.fitColumns = true; m.requestRepaint() })
				}
				// Row colours: mark the selected row with a background tint,
				// the way DBeaver's data grid flags rows. This is a view
				// concern keyed by row position — it never touches the data.
				for _, mark := range rowMarks {
					mark := mark
					if menu.Item(mark.label).Clicked() {
						c.After(func() {
							row := m.browseGrid.Selected()
							if row < 0 || row >= len(m.browseData.Rows) {
								return
							}
							if m.rowTints == nil {
								m.rowTints = map[int]gfx.Color{}
							}
							m.rowTints[row] = mark.color
							m.requestRepaint()
						})
					}
				}
				if len(m.rowTints) > 0 && menu.Item(tr("清除行标记")).Clicked() {
					c.After(func() { m.rowTints = nil; m.requestRepaint() })
				}
			})
			m.columnPickPopover(c, t)
		}
		// The inline editor: a small popup over the open cell. Enter (or the
		// ✓) commits through the write guard; Esc discards.
		if m.editOpenCell && m.browseData != nil {
			if rect, ok := m.browseGrid.CellRect(m.editRow, m.editCol); ok {
				ui.Stack(c).Fill().Children(func() {
					ui.Row(c).At(rect.X, rect.Y+rect.Height).Width(280).Pad(6).Gap(4).
						Background(c.Theme().Card).Border(1, c.Theme().Ring).Radius(6).Children(func() {
						ui.TextField(c, &m.editValue, tr("编辑"), "").Grow(1)
						if ui.Button(c, "✓").Small().Tooltip(tr("提交 (Enter)")).Clicked() {
							c.After(func() { m.commitCellEdit() })
						}
						if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("放弃 (Esc)")).Clicked() {
							m.editOpenCell = false
						}
					})
				})
				if ui.Shortcut(c, 0, "enter") {
					c.After(func() { m.commitCellEdit() })
				}
				if ui.Shortcut(c, 0, "escape") {
					m.editOpenCell = false
				}
			}
		}
	})
}

// structurePane shows one table's detail split into sub-tabs: 属性 / 索引 /
// 外键 / 触发器 / DDL. Separating the sections keeps a wide index or FK list
// from burying the others — DBeaver's object-detail layout.
func (m *model) structurePane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(8).Children(func() {
		if m.detailTable == "" {
			ui.Text(c, tr("在目录里选一张表。")).FontSize(13).Muted()
			return
		}
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, m.detailTable+tr(" 结构")).FontSize(14).Bold()
			if m.detailLoading {
				ui.Spinner(c)
			}
			ui.Spacer(c)
			if ui.Button(c, tr("设计")).Outline().Small().Tooltip(tr("表设计器 MVP：改列/加列/DDL 预览")).Clicked() {
				c.After(func() { m.openDesigner(m.browseSchema, m.detailTable) })
			}
			if ui.Button(c, tr("↻ 刷新")).Ghost().Small().Clicked() {
				c.After(func() { m.startDetail(m.browseSchema, m.detailTable) })
			}
		})
		if m.detailErr != "" {
			ui.Text(c, m.detailErr).FontSize(12).Color(theme.Danger)
			return
		}
		if m.detail == nil {
			return
		}
		ui.Tabs(c, &m.detailSubTab, detailTabValues, detailTabLabel)
		ui.Scroll(c).Fill().Gap(10).Children(func() {
			switch m.detailSubTab {
			case detailColumns:
				m.detailColumnsTab(c)
			case detailIndexes:
				m.detailIndexesTab(c)
			case detailForeigns:
				m.detailForeignsTab(c)
			case detailTriggers:
				m.detailTriggersTab(c)
			case detailChecks:
				m.detailChecksTab(c)
			case detailGrants:
				m.detailGrantsTab(c)
			case detailDDL:
				m.detailDDLTab(c)
			}
		})
	})
}

// detailColumnsTab renders the table's columns (properties).
func (m *model) detailColumnsTab(c ui.C) {
	columns := []components.TableColumn{{Width: 150}, {Width: 110}, {Width: 110}, {}}
	rows := ui.TableRows{}
	for _, col := range m.detail.Columns {
		flags := ""
		if col.IsPrimaryKey {
			flags += "PK "
		}
		if col.IsAutoIncrement {
			flags += "AI "
		}
		if !col.Nullable {
			flags += "NOT NULL"
		}
		def := ""
		if col.Default != nil {
			def = *col.Default
		}
		rows = append(rows, []string{col.Name, col.Type, flags, def})
	}
	if len(rows) == 0 {
		ui.Text(c, tr("没有列信息。")).FontSize(12).Muted()
		return
	}
	ui.Table(c, &m.detailGrid1, ui.TableSpec{
		Headers: []string{tr("名称"), tr("类型"), tr("约束"), tr("默认值")}, Columns: columns,
		Source: &rows, Striped: true,
	}).Height(float32(minInt(400, 34*(len(rows)+1))))
	// The comments: the table's own, and each column's. They are metadata
	// about the objects, so they live beside the properties.
	m.detailComments(c)
}

// detailComments renders the table's comment and its columns' comments, each
// with the action that changes it.
func (m *model) detailComments(c ui.C) {
	theme := c.Theme()
	ui.Text(c, tr("注释")).FontSize(12).Bold().Muted()
	tableComment := ""
	for _, s := range m.schemas {
		for _, tb := range s.Tables {
			if tb.Name == m.detailTable && (m.browseSchema == "" || tb.Schema == m.browseSchema) {
				tableComment = tb.Comment
			}
		}
	}
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("表")).FontSize(11).Muted().Width(40)
		if tableComment == "" {
			ui.Text(c, tr("（无注释）")).FontSize(11).Muted().Grow(1)
		} else {
			ui.Text(c, tableComment).FontSize(11).Grow(1)
		}
		if ui.Button(c, tr("编辑")).Ghost().XSmall().Clicked() {
			c.After(func() {
				m.openCommentEditor("table", tableComment)
			})
		}
	})
	if m.detail == nil {
		return
	}
	for _, col := range m.detail.Columns {
		col := col
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, col.Name).FontSize(11).Mono().Width(150)
			if col.Comment == "" {
				ui.Text(c, tr("（无注释）")).FontSize(11).Muted().Grow(1)
			} else {
				ui.Text(c, col.Comment).FontSize(11).Grow(1)
			}
			if ui.Button(c, tr("编辑")).Ghost().XSmall().Clicked() {
				c.After(func() {
					m.pendingCommentColumn = col.Name
					m.openCommentEditor("column", col.Comment)
				})
			}
		})
	}
	_ = theme
}

// detailIndexesTab renders the table's indexes.
func (m *model) detailIndexesTab(c ui.C) {
	m.detailIndexesActions(c)
	if len(m.detail.Indexes) == 0 {
		ui.Text(c, tr("没有索引。")).FontSize(12).Muted()
		return
	}
	for _, idx := range m.detail.Indexes {
		parts := idx.Columns
		if len(parts) == 0 {
			for _, p := range idx.Parts {
				if p.Column != "" {
					parts = append(parts, p.Column)
				} else if p.Expression != "" {
					parts = append(parts, p.Expression)
				}
			}
		}
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, idx.Name).FontSize(12).Mono().Width(160)
			ui.Text(c, idx.Kind).FontSize(10).Muted().Width(70)
			ui.Text(c, strings.Join(parts, ", ")).FontSize(12).Muted().Grow(1)
			// A primary key cannot be dropped on its own.
			if !idx.Primary {
				m.indexDeleteButton(c, idx.Name)
			}
		})
	}
}

// detailForeignsTab renders the table's foreign keys.
func (m *model) detailForeignsTab(c ui.C) {
	m.detailForeignsActions(c)
	if len(m.detail.Foreigns) == 0 {
		ui.Text(c, tr("没有外键。")).FontSize(12).Muted()
		return
	}
	for _, fk := range m.detail.Foreigns {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, strings.Join(fk.Columns, ", ")).FontSize(12).Mono()
			ui.Text(c, "→").FontSize(12).Muted()
			ui.Text(c, fk.RefTable+"("+strings.Join(fk.RefColumns, ", ")+")").FontSize(12).Muted().Grow(1)
			if fk.OnDelete != "" {
				ui.Text(c, "ON DELETE "+fk.OnDelete).FontSize(10).Muted()
			}
			if fk.Name != "" {
				m.foreignKeyDeleteButton(c, fk.Name)
			}
		})
	}
}

// detailTriggersTab renders the table's triggers.
func (m *model) detailTriggersTab(c ui.C) {
	if len(m.detail.Triggers) == 0 {
		ui.Text(c, tr("没有触发器。")).FontSize(12).Muted()
		return
	}
	for _, tr := range m.detail.Triggers {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr.Name).FontSize(12).Mono().Width(160)
			ui.Text(c, tr.Timing+" "+tr.Event).FontSize(10).Muted().Grow(1)
		})
	}
}

// detailChecksTab renders the table's CHECK constraints, with the actions
// that change them.
func (m *model) detailChecksTab(c ui.C) {
	conn := m.activeConn()
	supported := conn != nil && checkSupported(conn.Profile.Kind)
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("约束")).FontSize(12).Bold().Muted()
		ui.Spacer(c)
		if supported {
			if ui.Button(c, tr("＋ 新建")).Outline().XSmall().Clicked() {
				c.After(func() { m.openCheckEditor() })
			}
		}
	})
	if conn == nil {
		return
	}
	if !supported {
		ui.Text(c, tr("此引擎把 CHECK 子句写在表定义里，没有约束目录：增删约束需要重建表（用表设计器）。")).FontSize(11).Muted()
		return
	}
	if len(m.detail.Checks) == 0 {
		ui.Text(c, tr("没有约束。")).FontSize(12).Muted()
		return
	}
	for _, ck := range m.detail.Checks {
		ck := ck
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, ck.Name).FontSize(12).Mono().Width(160)
			ui.Text(c, ck.Expression).FontSize(11).Muted().Grow(1)
			m.checkDeleteButton(c, ck.Name)
		})
	}
}

// detailDDLTab renders the table's CREATE statement.
func (m *model) detailDDLTab(c ui.C) {
	if m.detail.DDL == "" {
		ui.Text(c, tr("此引擎没有提供建表 DDL。")).FontSize(12).Muted()
		return
	}
	ui.Text(c, m.detail.DDL).FontSize(11).Mono()
}

// historyPane lists recent statements; click to refill the editor. The view
// is the cached snapshot the adopt pass refreshes on version movement, not a
// per-frame re-derivation.
func (m *model) historyPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("历史")).FontSize(14).Bold()
			ui.Text(c, fmt.Sprintf(tr("%d 条"), m.history.Count())).FontSize(11).Muted()
			ui.Spacer(c)
			// The connection filter: every connection the log mentions (the
			// entries' own Conn values, newest-last order) plus 全部.
			ui.Text(c, tr("连接")).FontSize(11).Muted()
			choices := []string{tr("全部")}
			seen := map[string]bool{}
			for _, e := range m.historyView {
				if e.Conn != "" && !seen[e.Conn] {
					seen[e.Conn] = true
					choices = append(choices, e.Conn)
				}
			}
			ui.Select(c, &m.historyConn, choices, func(s string) string { return s }).Width(150)
			// Changing the filter re-derives the view (the version gate
			// cannot see UI state; the view stamp handles it).
			m.refreshDerivedViews()
			if m.history.Count() > 0 {
				if ui.Button(c, tr("清空")).Ghost().XSmall().Tooltip(tr("清空历史记录")).Clicked() {
					m.history.clear()
					m.refreshDerivedViews()
					m.requestRepaint()
				}
			}
		})
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("搜索")).FontSize(11).Muted()
			ui.TextField(c, &m.historySearch, tr("搜索 SQL"), tr("按 SQL 文本过滤…")).Grow(1)
			if m.historySearch != "" {
				if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("清除搜索")).Clicked() {
					m.historySearch = ""
				}
			}
		})
		ui.Text(c, tr("点击一条送回编辑器")).FontSize(11).Muted()
		ui.Scroll(c).Fill().Gap(4).Children(func() {
			shown := searchEntries(m.historyView, m.historySearch)
			for i := range shown {
				e := &shown[i]
				row := ui.Row(c.KeyInt(i)).FillWidth().Pad(8).Gap(8).Radius(6).
					Hover(ui.Look{}.Background(theme.Hover)).
					Hit(ui.ID(c), e.SQL).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, firstLine(e.SQL)).FontSize(12).Mono()
						ui.Row(c).Gap(8).Items(ui.Center).Children(func() {
							ui.Text(c, e.Conn).FontSize(10).Muted()
							ui.Text(c, e.At.Format("01-02 15:04:05")).FontSize(10).Muted().Mono()
							if e.Err != "" {
								ui.Text(c, "✗ "+firstLine(e.Err)).FontSize(10).Color(theme.Danger)
							} else if e.Rows > 0 {
								ui.Text(c, fmt.Sprintf(tr("%d 行"), e.Rows)).FontSize(10).Muted()
							} else if e.Affected > 0 {
								ui.Text(c, fmt.Sprintf(tr("%d 行受影响"), e.Affected)).FontSize(10).Muted()
							}
						})
					})
				})
				if row.Clicked() {
					c.After(func() {
						m.tab = tabQuery
						m.setEditorText(e.SQL)
					})
				}
			}
			if len(shown) == 0 {
				if m.historySearch != "" {
					ui.Text(c, tr("没有匹配的 SQL。")).FontSize(12).Muted()
				} else {
					ui.Text(c, tr("还没有执行过语句。")).FontSize(12).Muted()
				}
			}
		})
	})
}

// aboutPane: what this app is.
func (m *model) aboutPane(c ui.C) {
	ui.Column(c).Fill().Pad(8).Gap(8).Children(func() {
		ui.Text(c, tr("关于")).FontSize(18).Bold()
		// The build this binary came from: a crash report that cannot be
		// tied to a commit cannot be fixed.
		ui.Text(c, versionLine()).FontSize(11).Muted().Mono()
		ui.Paragraph(c,
			tr("VivaStudio 是一个超轻量 Go 数据库查询客户端：窗口由 Viva 框架绘制（GPU，无 WebView），"+
				"数据库工作全部经过 dbcore 内核。SQLite 与 Redis 为内置引擎；PostgreSQL / MySQL / SQL Server / "+
				"Oracle / 达梦 通过进程插件接入（VIVASTUDIO_PLUGIN_<TYPE>=路径[;参数]），插件进程按引擎共享、引用计数回收。"), 7)
		ui.Text(c, tr("内置: SQLite · Redis；插件: PostgreSQL · MySQL · MariaDB · SQL Server · Oracle · DM8")).FontSize(12).Muted().Mono()
		ui.Text(c, tr("写防护: ")+guardLabel(m.settings.GuardLevel)).FontSize(12)
		ui.Text(c, tr("编辑器: 多控制台 · 别名补全 · 格式化 · 当前语句执行 · 原地语法着色 · 查找替换 · 模板 · 错误定位 · 撤销重做")).FontSize(11).Muted()
		ui.Text(c, tr("提示: 「着色」开关控制编辑时的原地高亮；「高亮视图」另开一块带行号的只读视图。")).FontSize(10).Muted()
		// Diagnostics: cache signature hash, protocol and declared capabilities.
		// Never SQL text, hosts, users or credentials (diagnostics.go).
		ui.Text(c, tr("诊断")).FontSize(12).Bold()
		for _, line := range diagnosticsLines(m) {
			ui.Text(c, line).FontSize(11).Muted().Mono()
		}
	})
}

// insertRowDialog is the data tab's add-row form: one input per browsed
// column (PK columns flagged), empty = default, ␀ = explicit NULL. The
// commit builds a guarded INSERT; the page refreshes when the write lands.
func (m *model) insertRowDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.insertOpen, tr("插入行 — ")+m.browseTable, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("空 = 用默认值，␀ = NULL。主键列必须提供。")).FontSize(11).Muted()
			if len(m.insertCols) > 8 {
				ui.Scroll(c).Height(320).Gap(6).Children(func() {
					for i, col := range m.insertCols {
						m.insertRowField(c, theme, i, col)
					}
				})
			} else {
				for i, col := range m.insertCols {
					m.insertRowField(c, theme, i, col)
				}
			}
			if m.insertErr != "" {
				ui.Text(c, m.insertErr).FontSize(12).Color(theme.Danger)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.insertOpen = false
			}
			if ui.Button(c, tr("插入")).Clicked() {
				c.After(func() { m.commitInsertRow() })
			}
		})
	})
}

// insertRowField is one labeled input of the insert dialog.
func (m *model) insertRowField(c ui.C, theme *ui.Theme, i int, col dbcore.ColumnInfo) {
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		label := col.Name
		if col.IsPrimaryKey {
			label += " 🔑"
		}
		ui.Text(c, label).FontSize(11).Width(140)
		if !col.Nullable && !col.IsAutoIncrement {
			ui.Text(c, "*").FontSize(11).Color(theme.Danger)
		}
		ui.TextField(c, &m.insertTexts[i], col.Type, "").Grow(1)
	})
}

// importDialog is the data import (CSV / XLSX / JSON / XML by extension): file
// picker, parsed preview (columns and row count), the target table name and
// the header switch. The run is one transaction — the preview states it, so
// the confirmation is informed.
func (m *model) importDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.importOpen, tr("导入数据"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, m.importPath).FontSize(12).Mono().Grow(1)
				if ui.Button(c, tr("选择文件…")).Outline().Small().Clicked() {
					m.pickImportFile()
				}
			})
			ui.Text(c, tr("支持 CSV / Excel(XLSX) / JSON / XML；按扩展名自动识别。")).FontSize(10).Muted()
			if m.importErr != "" {
				ui.Text(c, m.importErr).FontSize(12).Color(theme.Danger)
			}
			if len(m.importCols) > 0 {
				ui.Text(c, fmt.Sprintf(tr("%d 列 · %d 行数据"), len(m.importCols), m.importRows)).FontSize(11).Muted()
				ui.Text(c, strings.Join(m.importCols, " · ")).FontSize(11).Mono()
			}
			ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目标表")).FontSize(11).Muted()
				ui.TextField(c, &m.importTable, tr("表名"), "imported_data").Grow(1)
				if ui.Button(c, tr("读取目标列")).Outline().Small().Clicked() {
					m.armImportTarget()
				}
				if ui.Checkbox(c, &m.importHeader, tr("首行是列名")).Clicked() {
					c.After(func() {})
				}
			})
			if len(m.importTargetCols) > 0 {
				ui.Text(c, tr("逐列映射：源列 → 目标列；未选择时按名称匹配。")).FontSize(10).Muted()
				for i := range m.importCols {
					i := i
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(c, m.importCols[i]).FontSize(11).Mono().Width(200)
						options := append([]string{"", skipValue}, m.importTargetCols...)
						ui.Select(c, &m.importMapSel[i], options, func(v string) string {
							if v == "" {
								return tr("按名称匹配")
							}
							if v == skipValue {
								return tr("跳过")
							}
							return v
						}).Grow(1)
					})
				}
			}
			ui.Text(c, tr("导入在一个事务里完成：任何一行失败，整表回滚。空字段写 NULL。")).FontSize(11).Muted()
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.importOpen = false
			}
			if !m.importing && ui.Button(c, tr("导入")).Clicked() {
				c.After(func() { m.armImport() })
			}
			if m.importing {
				ui.Spinner(c)
			}
		})
	})
}

// confirmDialog is the write guard's confirmation.
func (m *model) confirmDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.confirmOpen, tr("确认执行"), func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, m.confirmQuestion).FontSize(13)
			ui.Column(c).FillWidth().Pad(8).Radius(6).Background(theme.Card).Children(func() {
				ui.Text(c, firstLine(m.confirmStmts)).FontSize(11).Mono()
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.confirmOpen = false
				m.confirmBound = ""
			}
			if ui.Button(c, tr("执行")).Destructive().Clicked() {
				m.confirmOpen = false
				c.After(func() {
					// A grid DML write runs its parameters (confirmBound); the
					// editor's text run has none and executes confirmStmts.
					// The display text is never what executes for a bound run.
					if m.confirmBound != "" {
						stmts := decodeBound(m.confirmBound)
						m.confirmBound = ""
						m.startBoundRun(stmts)
						return
					}
					m.executeNow(m.confirmStmts)
				})
			}
		})
	})
}

// exportDialog picks the target file and writes it.
func (m *model) exportDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.exportOpen, tr("导出结果"), func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, exportKindLabel(m.exportKind)).FontSize(13)
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, m.exportPath).FontSize(12).Mono().Grow(1)
				if ui.Button(c, tr("选择…")).Outline().Small().Clicked() {
					m.pickExportPath()
				}
			})
			if m.exportErr != "" {
				ui.Text(c, m.exportErr).FontSize(12).Color(theme.Danger)
			}
			// A capped grid exports capped: say it before the file is named.
			if m.exportNote != "" {
				ui.Text(c, m.exportNote).FontSize(11).Color(theme.Accent)
			}
			// Export only what the grid shows: the "选择列" hiding applies
			// to the file too, if the user asks for it.
			if len(m.hiddenCols) > 0 {
				ui.Checkbox(c, &m.exportVisibleOnly, tr("只导出可见列")).Clicked()
				if m.exportVisibleOnly {
					ui.Text(c, fmt.Sprintf(tr("将写出 %d / %d 列。"),
						len(m.visibleColumnIndices(m.result)), len(m.result.Columns))).FontSize(10).Muted()
				}
			}
			ui.Text(c, tr("NULL 导出为空字段（CSV）/ null（JSON）；结果与网格一致。")).FontSize(11).Muted()
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.exportOpen = false
			}
			if ui.Button(c, tr("写出")).Clicked() {
				c.After(func() { m.doExport() })
			}
		})
	})
}

func exportKindLabel(kind string) string {
	switch kind {
	case "json":
		return tr("导出为 JSON（对象数组）")
	case "sql":
		return tr("导出为 INSERT 语句")
	case "md":
		return tr("导出为 Markdown 表格")
	case "html":
		return tr("导出为 HTML 表格")
	case "xml":
		return tr("导出为 XML")
	case "xlsx":
		return tr("导出为 Excel（XLSX）")
	default:
		return tr("导出为 CSV")
	}
}

// connectionModal is the new/edit connection dialog.
func (m *model) connectionModal(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.editOpen, dialogTitle(m.editIndex), func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(10).Items(ui.End).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, tr("名称")).FontSize(11).Muted()
					ui.TextField(c, &m.editing.Name, tr("名称"), "local dev")
				})
				ui.Column(c).Width(180).Gap(4).Children(func() {
					ui.Text(c, tr("引擎")).FontSize(11).Muted()
					ui.Select(c, &m.editing.Kind, engineChoices(), engineLabel)
				})
			})
			if m.editing.Kind == builtInKind || m.editing.Kind == "duckdb" {
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("数据库文件")).FontSize(11).Muted()
						hint := tr("C:\\data\\app.db（空 = :memory:）")
						if m.editing.Kind == "duckdb" {
							hint = tr("C:\\data\\app.duckdb（空 = 内存数据库）")
						}
						ui.TextField(c, &m.editing.File, tr("文件"), hint)
					})
					if ui.Button(c, tr("浏览…")).Outline().Clicked() {
						m.pickDBFile()
					}
				})
			} else {
				declared, hasPlugin := pluginFor(m.editing.Kind)
				switch {
				case isBuiltInKind(m.editing.Kind):
					ui.Text(c, tr("内置引擎，无需插件。")).FontSize(11).Muted()
				case !hasPlugin:
					ui.Text(c, fmt.Sprintf(tr("此引擎需要插件：设置 %s 后重启"), engineEnvKey(m.editing.Kind))).
						FontSize(12).Color(theme.Danger)
				default:
					ui.Text(c, tr("插件: ")+declared.Path).FontSize(11).Muted().Mono()
				}
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Column(c).Grow(2).Gap(4).Children(func() {
						ui.Text(c, tr("主机")).FontSize(11).Muted()
						ui.TextField(c, &m.editing.Host, tr("主机"), "localhost")
					})
					ui.Column(c).Width(100).Gap(4).Children(func() {
						ui.Text(c, tr("端口")).FontSize(11).Muted()
						ui.TextField(c, &m.portText, tr("端口"), portDefault(m.editing.Kind))
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("数据库")).FontSize(11).Muted()
						ui.TextField(c, &m.editing.Database, tr("数据库"), "")
					})
				})
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("用户")).FontSize(11).Muted()
						ui.TextField(c, &m.editing.User, tr("用户"), "")
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("密码")).FontSize(11).Muted()
						ui.TextField(c, &m.password, tr("密码"), "").Secure()
					})
				})
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Text(c, "SSL").FontSize(11).Muted()
					ui.Select(c, &m.editing.SSLMode, sslModes(), sslModeLabel).Grow(1)
					// The driver-property editor (DBeaver's JDBC properties):
					// named options handed straight to the engine's Go driver.
					if ui.Button(c, tr("驱动属性…")).Ghost().Small().Clicked() {
						c.After(func() { m.openDriverParams() })
					}
				})
				// Client certificates make sense only when the server is
				// verified: require does not even look at a CA. The paths
				// are typed (or pasted) like the SSH key path — a PEM file
				// path the engine reads directly.
				if strings.HasPrefix(m.editing.SSLMode, "verify-") {
					ui.Text(c, tr("客户端证书（PEM 路径，引擎直接读取）")).FontSize(10).Muted()
					certRow := func(label string, target *string) {
						ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
							ui.Text(c, label).FontSize(11).Muted().Width(64)
							ui.TextField(c, target, "", `C:\certs\client.pem`).Grow(1)
						})
					}
					certRow(tr("证书"), &m.editing.SSLCert)
					certRow(tr("私钥"), &m.editing.SSLKey)
					certRow(tr("CA"), &m.editing.SSLRoot)
				}
				// The transaction isolation level: how strict the server is
				// when a transaction reads rows another one is changing. The
				// choice is offered only to the engines this client can set it
				// for — a control that does nothing is worse than no control.
				if isolationSupported(m.editing.Kind) {
					ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
						ui.Text(c, tr("隔离级别")).FontSize(11).Muted()
						ui.Select(c, &m.editing.Isolation, isolationIDs(), isolationLabel).Grow(1)
						ui.Text(c, isolationNote(m.editing.Isolation, m.editing.Kind)).FontSize(10).Muted()
					})
				}
				// Read-only connection: a single switch whose effect is
				// enforced on the connection itself, not just in the dialogs
				// that happen to ask first.
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Checkbox(c, &m.editing.ReadOnly, tr("只读连接（拒绝所有写语句）")).Clicked()
					ui.Text(c, tr("在连接层拦截写入：编辑器、设计器、导入、传输与维护动作都受此限。")).FontSize(10).Muted()
				})
				// The connection's color: the band that marks its rows and its
				// console (DBeaver's connection color). 无色 is a valid choice.
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(c, tr("颜色")).FontSize(11).Muted()
					band := func(color string) ui.Box {
						r := ui.Row(c).Width(20).Height(18).Radius(4).Children(func() {})
						if color == "" {
							r = r.Border(1, theme.Border)
						} else {
							switch color {
							case "chart1":
								r = r.Background(theme.Chart[0])
							case "chart2":
								r = r.Background(theme.Chart[1])
							case "chart3":
								r = r.Background(theme.Chart[2])
							case "chart4":
								r = r.Background(theme.Chart[3])
							case "chart5":
								r = r.Background(theme.Chart[4])
							}
						}
						return r
					}
					if band("").Clicked() {
						c.After(func() { m.editing.Color = "" })
					}
					for _, cc := range connectionColors {
						cc := cc
						if band(cc).Clicked() {
							c.After(func() { m.editing.Color = cc })
						}
					}
					ui.Spacer(c)
					ui.Text(c, func() string {
						if m.editing.Color == "" {
							return tr("无色")
						}
						return m.editing.Color
					}()).FontSize(10).Muted()
				})
				// The SSH tunnel section (DBeaver's SSH tab): off by default;
				// enabled shows the bastion fields. The database's host/port
				// stay as-is — they are the endpoint AS SEEN FROM the bastion.
				if m.editing.Kind != builtInKind {
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if ui.Checkbox(c, &m.editing.SSHEnabled, tr("SSH 隧道")).Clicked() {
							c.After(func() {})
						}
						ui.Spacer(c)
						ui.Text(c, tr("经跳板机转发数据库端口")).FontSize(10).Muted()
					})
					if m.editing.SSHEnabled {
						ui.Row(c).FillWidth().Gap(10).Children(func() {
							ui.Column(c).Grow(2).Gap(4).Children(func() {
								ui.Text(c, tr("SSH 主机")).FontSize(11).Muted()
								ui.TextField(c, &m.editing.SSHHost, tr("跳板机"), "bastion.example.com")
							})
							ui.Column(c).Width(100).Gap(4).Children(func() {
								ui.Text(c, tr("SSH 端口")).FontSize(11).Muted()
								ui.TextField(c, &m.sshPortText, "22", "22")
							})
							ui.Column(c).Grow(1).Gap(4).Children(func() {
								ui.Text(c, tr("SSH 用户")).FontSize(11).Muted()
								ui.TextField(c, &m.editing.SSHUser, tr("用户"), "")
							})
						})
						ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(c, tr("认证")).FontSize(11).Muted()
							ui.Select(c, &m.editing.SSHAuth, sshAuthChoices(), sshAuthLabel).Grow(1)
							ui.Column(c).Grow(2).Gap(4).Children(func() {
								switch m.editing.SSHAuth {
								case "key":
									ui.Text(c, tr("私钥文件")).FontSize(11).Muted()
									ui.TextField(c, &m.editing.SSHKeyPath, tr("OpenSSH 私钥"), `C:\Users\me\.ssh\id_ed25519`)
								case "agent":
									// The socket is optional: empty means the
									// platform default, which is what most
									// users want.
									ui.Text(c, tr("Agent 套接字（留空 = 系统默认）")).FontSize(11).Muted()
									ui.TextField(c, &m.editing.SSHAgentSocket, tr("SSH_AUTH_SOCK 或 tcp://host:port"), "")
								default:
									ui.Text(c, tr("SSH 密码")).FontSize(11).Muted()
									ui.TextField(c, &m.sshPassword, tr("SSH 密码"), "").Secure()
								}
							})
						})
					}
				}
				// The connection proxy section: route the database connection
				// through a SOCKS5 or HTTP proxy. Same shape as SSH — one
				// toggle, then the proxy's fields; the database's host/port
				// stay as the endpoint AS SEEN FROM the proxy.
				if m.editing.Kind != builtInKind {
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if ui.Checkbox(c, &m.editing.ProxyEnabled, tr("连接代理")).Clicked() {
							c.After(func() {})
						}
						ui.Spacer(c)
						ui.Text(c, tr("经 SOCKS5 / HTTP 代理转发数据库连接")).FontSize(10).Muted()
					})
					if m.editing.ProxyEnabled {
						ui.Row(c).FillWidth().Gap(10).Children(func() {
							ui.Text(c, tr("代理类型")).FontSize(11).Muted().Width(80)
							ui.Select(c, &m.editing.ProxyType, proxyTypeChoices(), proxyTypeLabel).Grow(1)
						})
						ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(c, tr("代理主机")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.editing.ProxyHost, tr("代理地址"), "proxy.example.com").Grow(1)
							ui.Text(c, tr("代理端口")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.proxyPortText, tr("端口"), "1080")
						})
						ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(c, tr("代理用户名")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.editing.ProxyUser, tr("用户名"), "").Grow(1)
							ui.Text(c, tr("代理密码")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.proxyPassword, tr("密码"), "").Secure().Grow(1)
						})
					}
				}
				// The navigator folder (DBeaver's connection folders): one
				// folder groups the profile under a collapsible branch.
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Text(c, tr("文件夹")).FontSize(11).Muted()
					ui.TextField(c, &m.editing.Folder, tr("文件夹"), tr("生产 / 本地")).Grow(1)
				})
			}
			if m.dialogErr != "" {
				ui.Text(c, m.dialogErr).FontSize(12).Color(theme.Danger)
			} else if hint := m.validateForm(); hint != "" {
				// The live hint: what is missing, before the user tries to
				// save. It replaces the error slot when nothing errored yet.
				ui.Text(c, tr("提示：")+hint).FontSize(11).Color(theme.MutedForeground)
			}
			if m.testOk != "" && m.dialogErr == "" && !m.testing {
				ui.Text(c, m.testOk).FontSize(12).Color(theme.Success)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if m.editIndex >= 0 {
				if ui.Button(c, tr("删除")).DestructiveOutline().Clicked() {
					c.After(func() { m.deleteProfile() })
				}
			}
			ui.Spacer(c)
			if ui.Button(c, tr("测试连接")).Outline().Small().Disabled(m.testing).Tooltip(tr("用当前表单的参数试连（不保存）")).Clicked() {
				c.After(func() { m.testConnection() })
			}
			if m.testing {
				ui.Spinner(c)
			}
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.editOpen = false
			}
			if ui.Button(c, tr("保存并连接")).Clicked() {
				c.After(func() { m.saveAndConnect() })
			}
		})
	})
}

// pickDBFile opens the native file picker for the SQLite path (synchronous,
// on the window thread — a modal picker, same trade as the export dialog).
func (m *model) pickDBFile() {
	files, err := app.OpenFiles(app.OpenFileOptions{
		Title:   tr("选择 SQLite 数据库"),
		Filters: []app.FileFilter{{Name: tr("SQLite 数据库"), Pattern: "*.db;*.sqlite;*.sqlite3"}, {Name: tr("所有文件"), Pattern: "*"}},
	})
	if err != nil || len(files) == 0 {
		return
	}
	m.editing.File = files[0]
	m.requestRepaint()
}

// rowMarks are the preset tints for flagging a data-grid row. They are
// deliberately low-alpha so the row's text stays readable over the tint.
var rowMarks = []struct {
	label string
	color gfx.Color
}{
	{tr("标记：红"), gfx.RGBA(220, 80, 80, 0.16)},
	{tr("标记：黄"), gfx.RGBA(220, 180, 60, 0.16)},
	{tr("标记：绿"), gfx.RGBA(80, 190, 110, 0.16)},
	{tr("标记：蓝"), gfx.RGBA(80, 140, 220, 0.16)},
}

// textGrid adapts [][]string to the table's row source; Cell is only called
// for rows on screen.
type textGrid struct {
	rows [][]string
	// tints is the optional per-row background the data grid uses to mark
	// rows; nil keeps the ordinary striped painting.
	tints map[int]gfx.Color
}

func (g *textGrid) Len() int { return len(g.rows) }

func (g *textGrid) RowTint(row int) (gfx.Color, bool) {
	if g.tints == nil {
		return gfx.Color{}, false
	}
	c, ok := g.tints[row]
	return c, ok
}

func (g *textGrid) Cell(row, column int) string {
	if cells := g.rows[row]; column < len(cells) {
		return cells[column]
	}
	return ""
}

// humanRows renders a row estimate for the catalog list. Called once per
// table at catalog load; the tree reads tableNode.RowsText.
func humanRows(n int64) string {
	switch {
	case n < 0:
		return ""
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// dialogTitle names the dialog (required: it is the screen-reader name).
func dialogTitle(index int) string {
	if index >= 0 {
		return tr("编辑连接")
	}
	return tr("新连接")
}

// sslModes and their labels (portability layer over every engine's TLS knob).
func sslModes() []string {
	return []string{"", "disable", "prefer", "require", "verify-ca", "verify-full"}
}

func sslModeLabel(mode string) string {
	if mode == "" {
		return tr("默认")
	}
	return mode
}
