package main

// app_console.go — SQL consoles: their per-console state, the session mode
// (Multi / Single / Dual), manual transactions, and editor history recall.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore/sqlformat"
	"github.com/vivaui/viva/ui"
)

// --- SQL consoles -----------------------------------------------------------

// activeConsole returns the editor tab now showing. The consoles slice always
// holds at least one: closing the last falls back to a fresh one, as DBeaver
// does.
func (m *model) activeConsole() *sqlConsole {
	if len(m.consoles) == 0 {
		m.consoles = []sqlConsole{{Text: ""}}
		m.consoleIdx = 0
	}
	if m.consoleIdx < 0 || m.consoleIdx >= len(m.consoles) {
		m.consoleIdx = 0
	}
	return &m.consoles[m.consoleIdx]
}

// syncConsole writes the editor's live text back into the active console.
// Called on switch/new/close: the Field is the single bound control, the
// consoles are its saved states.
func (m *model) syncConsole() {
	if m.consoleIdx < 0 || m.consoleIdx >= len(m.consoles) {
		return
	}
	// The editor is the source of truth when it is bound: its text is what
	// the user sees and what the undo history tracks.
	if m.queryEditor != nil {
		m.consoles[m.consoleIdx].Text = m.queryEditor.String()
	} else {
		m.consoles[m.consoleIdx].Text = m.query.Text()
	}
	m.saveConsoleView(&m.consoles[m.consoleIdx])
}

// saveConsoleView snapshots the shared result/message pane onto a console
// before another console takes over the pane.
func (m *model) saveConsoleView(con *sqlConsole) {
	if con == nil {
		return
	}
	con.result, con.results, con.resultIdx = m.result, m.results, m.resultIdx
	con.messages, con.runErr = m.messages, m.runErr
}

func (m *model) restoreConsoleView(con *sqlConsole) {
	m.result, m.results, m.resultIdx = con.result, con.results, con.resultIdx
	m.messages, m.runErr = con.messages, con.runErr
	m.hiddenCols, m.multiRows = nil, nil
	m.transposed, m.cellDetail = false, false
	m.applyFilter()
}

func (m *model) newConsoleState(text string) sqlConsole {
	m.nextSessionSeq++
	id := fmt.Sprintf("console-%d", m.nextSessionSeq)
	mode := sessionModeMulti
	if m.sessionModeDefault() == sessionModeSingle {
		mode = sessionModeSingle
	}
	if m.sessionScopes != nil {
		m.sessionScopes.register(sessionScope{ID: id, ConnName: m.activeKey, Mode: mode})
	}
	return sqlConsole{Text: text, sessionID: id, sessionMode: mode}
}

func (m *model) sessionModeDefault() string {
	if m.settings.SessionMode == sessionModeSingle {
		return sessionModeSingle
	}
	return sessionModeMulti
}

func (m *model) sessionByID(id string) *sqlConsole {
	for i := range m.consoles {
		if m.consoles[i].sessionID == id {
			return &m.consoles[i]
		}
	}
	return nil
}

// containerForConsole returns the connection container this console is
// pinned to, or nil when unpinned with no active connection.
func (m *model) containerForConsole(con *sqlConsole) *dbConn {
	if con == nil {
		return m.activeConn()
	}
	if con.pinnedTo != "" {
		return m.conns[con.pinnedTo]
	}
	return m.activeConn()
}

// queryConn is the dbConn a user's editor statement on the active console
// executes against: the independent session in Multi mode, or the primary
// connection container in Single mode. It returns (nil, false) while a
// Multi-mode session is still being opened; in that case the caller arms an
// openSession run on the container so opening happens off the UI thread.
func (m *model) queryConn() (*dbConn, bool) {
	con := m.activeConsole()
	container := m.containerForConsole(con)
	if container == nil {
		return nil, false
	}
	if con.effectiveMode() == sessionModeSingle {
		return container, true
	}
	if con.sessionConn != nil {
		return con.sessionConn, true
	}
	return container, false // open an independent session in the worker
}

// sessionModeLabel is the button text for the three-state toggle.
func sessionModeLabel(mode string) string {
	switch mode {
	case sessionModeSingle:
		return tr("会话: Single")
	case sessionModeDual:
		return tr("会话: Dual")
	default:
		return tr("会话: Multi")
	}
}

// nextSessionMode cycles Multi → Single → Dual → Multi.
func nextSessionMode(mode string) string {
	switch mode {
	case sessionModeSingle:
		return sessionModeDual
	case sessionModeDual:
		return sessionModeMulti
	default:
		return sessionModeSingle
	}
}

// supportsIndependentSessions reports whether a container can open an
// additional real server session for Multi mode. SQLite ":memory:" gives
// each pool its own private empty database, so consoles on ":memory:" must
// share the container; synthetic test drivers (no File/pluginConn) likewise
// run on the container itself.
func supportsIndependentSessions(container *dbConn) bool {
	if container == nil {
		return false
	}
	if container.pluginConn != nil {
		return true
	}
	f := strings.TrimSpace(container.Profile.File)
	return f != "" && !strings.EqualFold(f, ":memory:") && container.Driver != nil
}

// adoptConsoleOutcome stores a background console's result in its own slot.
func (m *model) adoptConsoleOutcome(con *sqlConsole, out execOutcome, runErr error) {
	con.messages = out.Messages
	for _, e := range m.execRecorder.drain() {
		m.history.append(e)
	}
	if con.cancelled {
		con.cancelled = false
		if runErr != nil {
			con.runErr = tr("已取消") + ": " + runErr.Error()
		} else {
			con.runErr = tr("已取消")
		}
		return
	}
	if runErr != nil {
		con.runErr = runErr.Error()
		return
	}
	con.results, con.resultIdx, con.runErr = out.Views, 0, ""
	if len(out.Views) > 0 {
		con.result = out.Views[0]
	} else {
		con.result = nil
	}
}

// applyRunOutcome applies an execOutcome (active console or model-wide).
func (m *model) applyRunOutcome(out execOutcome, runErr error) {
	m.running = false
	cancelled := m.runCancelled
	m.endRun()
	m.messages = out.Messages
	m.locateRunError(out.Messages, runErr)
	if cancelled {
		if runErr != nil {
			m.runErr = tr("已取消") + ": " + runErr.Error()
		} else {
			m.runErr = tr("已取消")
		}
	} else if runErr != nil {
		m.runErr = runErr.Error()
	} else {
		m.results, m.resultIdx = out.Views, 0
		if len(out.Views) > 0 {
			m.result = out.Views[0]
		} else {
			m.result = nil
		}
		m.runErr = ""
		m.applyFilter()
		m.hiddenCols = nil
		m.cellCol = 0
		m.transposed = false
		m.cellDetail = false
		m.multiRows = nil
		m.selectAnchor = 0
	}
	for _, e := range m.execRecorder.drain() {
		m.history.append(e)
	}
	m.saveConsoleView(m.activeConsole())
	m.refreshDerivedViews()
	// A finished statement may have opened or ended a transaction (a manual
	// BEGIN, a DDL implicit commit…): read the session's state back.
	m.armTxProbe(m.activeTxConn())
}

// loadConsole puts a console's text and result pane into the editor.
func (m *model) loadConsole(i int) {
	if i < 0 || i >= len(m.consoles) {
		return
	}
	m.syncConsole()
	m.consoleIdx = i
	// Restore the pane before setEditorText: the editor's sync-back writes
	// the live pane into the (now active) console slot.
	m.restoreConsoleView(&m.consoles[i])
	m.setEditorText(m.consoles[i].Text)
	m.running = m.consoles[i].running
	// Switching consoles changes which session owns the transaction.
	m.armTxProbe(m.activeTxConn())
	m.requestRepaint()
}

// newConsole adds an editor tab and switches to it (Ctrl+T).
func (m *model) newConsole() {
	m.syncConsole()
	m.consoles = append(m.consoles, m.newConsoleState(""))
	m.consoleIdx = len(m.consoles) - 1
	m.result, m.results, m.resultIdx, m.messages, m.runErr = nil, nil, 0, nil, ""
	m.running = false
	m.setEditorText("")
	m.armTxProbe(m.activeTxConn())
	m.requestRepaint()
}

// closeConsole removes the active editor tab (Ctrl+W or the tab's ×). Closing
// the last one leaves one empty console, as DBeaver does. A dedicated
// session's transaction rolls back and its server session closes with the tab.
func (m *model) closeConsole() {
	m.syncConsole()
	i := m.consoleIdx
	removed := m.consoles[i]
	if removed.exec != nil {
		removed.exec.Cancel()
	}
	m.cancelMatching(func(e queryCancelEntry) bool {
		return e.Kind == "query" && e.ConsoleID == removed.sessionID
	})
	if removed.sessionConn != nil {
		removed.sessionConn.Close()
	}
	if m.sessionScopes != nil {
		m.sessionScopes.drop(removed.sessionID)
	}
	m.consoles = append(m.consoles[:i], m.consoles[i+1:]...)
	if len(m.consoles) == 0 {
		m.consoles = []sqlConsole{m.newConsoleState("")}
		m.consoleIdx = 0
	} else if m.consoleIdx >= len(m.consoles) {
		m.consoleIdx = len(m.consoles) - 1
	}
	m.restoreConsoleView(&m.consoles[m.consoleIdx])
	m.setEditorText(m.consoles[m.consoleIdx].Text)
	m.running = m.consoles[m.consoleIdx].running
	m.armTxProbe(m.activeTxConn())
	m.requestRepaint()
}

// nextConsole cycles the editor tabs (Ctrl+Tab forward).
func (m *model) nextConsole() {
	if len(m.consoles) < 2 {
		return
	}
	m.loadConsole((m.consoleIdx + 1) % len(m.consoles))
}

// prevConsole cycles backwards (Ctrl+Shift+Tab).
func (m *model) prevConsole() {
	if len(m.consoles) < 2 {
		return
	}
	m.loadConsole((m.consoleIdx - 1 + len(m.consoles)) % len(m.consoles))
}

// formatEditor reformats the active console's SQL (DBeaver's Ctrl+Shift+F):
// the kernel's sqlformat does the tokenizing, the console keeps the result.
func (m *model) formatEditor() {
	text := strings.TrimSpace(m.query.Text())
	if text == "" {
		return
	}
	formatted := sqlformat.Format(text)
	// The reformat is the user's own edit, so it stays undoable: the editor
	// is changed in place and the history is kept.
	if m.queryEditor != nil {
		m.queryEditor.SetSelection(text2Range(0, m.queryEditor.RuneCount()))
		m.queryEditor.Insert(formatted)
	} else {
		m.setEditorText(formatted)
	}
	m.syncConsole()
	m.requestRepaint()
}

// --- history recall ---

// recallPrev fills the editor with the previous history entry (↑ in the
// editor); recallNext goes back down (↓). Only entries without errors
// recall? No: errors recall too — re-editing a failed statement is the most
// common reason to reach for history.
//
// When the current console holds work that is not a recalled entry (the user
// typed something), the recall lands in a NEW console instead of overwriting
// it — DBeaver's "recall keeps your work". The check is "was this text
// produced by a recall"; a plain comparison to the history entries would
// misfire on a re-typed duplicate.
func (m *model) recallPrev() {
	entries := m.history.recent(historyCap)
	if len(entries) == 0 {
		return
	}
	m.recallGuard()
	if m.histUp < len(entries) {
		m.histUp++
	}
	m.setEditorText(entries[m.histUp-1].SQL)
	m.requestRepaint()
}

// recallGuard opens a fresh console when the editor holds un-recalled work,
// so the recalled text never destroys something the user typed.
func (m *model) recallGuard() {
	if m.histUp != 0 || strings.TrimSpace(m.query.Text()) == "" {
		return // already inside a recall, or nothing to lose
	}
	m.syncConsole()
	m.consoles = append(m.consoles, m.newConsoleState(""))
	m.consoleIdx = len(m.consoles) - 1
	m.setEditorText("")
}

func (m *model) recallNext() {
	if m.histUp == 0 {
		return
	}
	entries := m.history.recent(historyCap)
	m.histUp--
	if m.histUp == 0 {
		m.setEditorText(m.lastExecutedSQL)
	} else if m.histUp <= len(entries) {
		m.setEditorText(entries[m.histUp-1].SQL)
	}
	m.requestRepaint()
}

func (m *model) recallReset() { m.histUp = 0 }

// txOpLabel maps the tx effect's op to its Chinese past-participle for the
// toasts ("commit" → 提交).
func txOpLabel(op string) string {
	if op == "commit" {
		return tr("提交")
	}
	return tr("回滚")
}

// activeTxConn returns the session that owns the active console's manual
// transaction: the dedicated session in Multi mode, the container in Single.
func (m *model) activeTxConn() *dbConn {
	con := m.activeConsole()
	if con != nil && con.effectiveMode() == sessionModeMulti && con.sessionConn != nil {
		return con.sessionConn
	}
	return m.activeConn()
}

func (m *model) toggleManualCommit() {
	conn := m.activeTxConn()
	if conn == nil {
		m.toast.Show(tr("未连接"), tr("先连接一个数据库再切换提交模式"), ui.ToastWarning)
		return
	}
	conn.txmu.Lock()
	conn.manualMode = !conn.manualMode
	on := conn.manualMode
	conn.txmu.Unlock()
	if conn == m.activeConn() || conn == m.activeConsole().sessionConn {
		m.manualCommit = on
	}
	if !on {
		m.gen++
		m.txKey = txKey{conn: conn, op: "rollback", gen: m.gen}
		m.txMsg = ""
		m.toast.Show(tr("已切回自动提交"), tr("打开的事务已回滚"), ui.ToastInfo)
	} else {
		m.toast.Show(tr("手动提交模式"), tr("写语句将打开事务，手动提交或回滚"), ui.ToastInfo)
		m.armTxProbe(conn)
	}
	m.requestRepaint()
}

func (m *model) commitTx() {
	conn := m.activeTxConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "commit", gen: m.gen}
	m.requestRepaint()
}

func (m *model) rollbackTx() {
	conn := m.activeTxConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "rollback", gen: m.gen}
	m.requestRepaint()
}

// toggleSessionMode cycles the active console through Multi → Single → Dual.
// Multi gives each console an independent session; Single shares the primary
// container session; Dual keeps the console's own session AND the primary
// session's manual transaction live side by side. Switching away from a mode
// with a dedicated session closes it (an uncommitted transaction rolls back,
// never silently commits), so both the console and primary sessions must be
// clear before leaving Dual. The chosen mode persists as the default for new
// consoles.
func (m *model) toggleSessionMode() {
	con := m.activeConsole()
	if con == nil {
		return
	}
	primary := m.activeConn()
	if (m.activeTxConn() != nil && m.activeTxConn().InManualTx()) ||
		(primary != nil && primary.InManualTx()) {
		m.toast.Show(tr("存在未提交事务"), tr("请先提交或回滚当前会话的事务再切换会话模式"), ui.ToastWarning)
		return
	}
	oldMode := con.sessionMode
	if oldMode == "" {
		oldMode = sessionModeMulti
	}
	con.sessionMode = nextSessionMode(oldMode)
	// Leaving a dedicated-session mode closes the console's session; entering
	// Single does not close the primary connection (its tx must be clear).
	if !con.usesDedicatedSession() && con.sessionConn != nil {
		con.sessionConn.Close()
		con.sessionConn = nil
	}
	switch con.sessionMode {
	case sessionModeSingle:
		m.toast.Show(tr("已切换为 Single 共享会话"), tr("此控制台与其它 Single 控制台共用同一事务会话"), ui.ToastInfo)
	case sessionModeDual:
		m.toast.Show(tr("已切换为 Dual 双会话"), tr("此控制台使用独立会话，同时主连接事务保持独立"), ui.ToastInfo)
	default:
		m.toast.Show(tr("已切换为 Multi 独立会话"), tr("此控制台使用独立会话，事务与其它控制台互不干扰"), ui.ToastSuccess)
	}
	if m.sessionScopes != nil {
		m.sessionScopes.register(sessionScope{ID: con.sessionID, ConnName: m.activeKey, Mode: con.sessionMode})
	}
	m.settings.SessionMode = con.sessionMode
	saveSettings(m.settings)
	if con.sessionMode == sessionModeSingle {
		if primary != nil {
			if note := ddlImplicitCommitNote(primary.Profile.Kind); note != "" {
				m.toast.Show(tr("会话模式风险"), note, ui.ToastWarning)
			}
		}
	}
	m.armTxProbe(m.activeTxConn())
	m.requestRepaint()
}

// declareTxProbeEffect declares the transaction-state read-back effect. It is
// a helper so page.go stays at its legacy line ceiling (filebudget_test.go).
func (m *model) declareTxProbeEffect(c ui.C) {
	if m.txProbeKey.gen > 0 && m.txProbeKey.conn != nil && m.txProbeState != nil {
		ui.Effect(c, m.txProbeState, m.txProbeKey)
	}
}

// commitPrimaryTx / rollbackPrimaryTx act on the primary connection's manual
// transaction, which stays live alongside the console's own session in Dual
// mode. Without these, a primary transaction would be unreachable from the UI.
func (m *model) commitPrimaryTx() {
	conn := m.activeConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "commit", gen: m.gen}
	m.requestRepaint()
}

func (m *model) rollbackPrimaryTx() {
	conn := m.activeConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "rollback", gen: m.gen}
	m.requestRepaint()
}

// saveEditorSession snapshots the console editor into settings before it is
// persisted (window close): the active console's live text is synced first,
// then every console's text and the active index are stored.
func (m *model) saveEditorSession() {
	m.syncConsole()
	texts := make([]string, len(m.consoles))
	for i, con := range m.consoles {
		texts[i] = con.Text
	}
	m.settings.EditorSession = editorSession{Texts: texts, Active: m.consoleIdx}
}
