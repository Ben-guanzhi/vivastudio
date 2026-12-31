package main

// app_run.go — running statements and stopping them: arming a run, executing
// it, the per-run cancel table, the write guard, and the execution-purpose tag.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"context"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

func (m *model) runEditor() {
	m.runEditorText(m.query.Text(), false)
}

func (m *model) runCurrentStatement() {
	m.runEditorText(currentStatement(m.query.Text()), true)
}

func (m *model) runEditorText(sql string, single bool) {
	container := m.containerForConsole(m.activeConsole())
	if container == nil || m.activeConsole().running {
		return
	}
	if strings.TrimSpace(sql) == "" {
		m.runErr = "先输入一条语句"
		m.requestRepaint()
		return
	}
	guard := writeGuard{Level: m.settings.GuardLevel}
	stmts := splitStatements(sql)
	if single {
		stmts = []string{sql}
	}
	for _, stmt := range stmts {
		q := guard.check(stmt)
		if q != "" {
			if q == "REFUSE" {
				m.runErr = "已拒绝：写语句缺少 WHERE（防护档位：无 WHERE 拒绝）"
				m.requestRepaint()
				return
			}
			m.confirmQuestion = q
			m.confirmStmts = sql
			m.confirmBound = ""
			m.confirmConsole = m.activeConsole().sessionID
			m.confirmOpen = true
			return
		}
	}
	m.executeNow(sql)
}

func (m *model) executeNow(sql string) {
	if m.activeConn() == nil {
		return
	}
	// executeNow comes from the editor and its confirm/DDL paths: route
	// through the console session unless an explicit non-editor caller
	// armed m.confirmConsole/m.paramConsole.
	if names := sqlParamNames(sql); len(names) > 0 {
		m.paramPendingSQL = sql
		m.paramRows = m.paramRowsFor(names)
		m.paramOpen = true
		if m.paramConsole == "" {
			m.paramConsole = m.activeConsole().sessionID
		}
		m.requestRepaint()
		return
	}
	con := m.activeConsole()
	cid := m.confirmConsole
	if m.paramConsole != "" {
		cid = m.paramConsole
	}
	m.confirmConsole, m.paramConsole = "", ""
	if cid != "" {
		if target := m.sessionByID(cid); target != nil {
			m.armConsoleRun(target, sql, "", false)
			return
		}
	}
	m.armConsoleRun(con, sql, "", false)
}

func (m *model) paramRowsFor(names []string) []paramRow {
	rows := make([]paramRow, len(names))
	for i, name := range names {
		rows[i] = paramRow{Name: name, Value: m.paramValues[name]}
	}
	return rows
}

// retireSharedOwner clears the running flag of the console whose shared
// (model-wide) run is about to be replaced by a new key on m.exec, since the
// replaced effect is cancelled and its outcome never lands on that console.
func (m *model) retireSharedOwner() {
	if con := m.sessionByID(m.qKey.consoleID); con != nil {
		con.running = false
	}
}

// startRun arms a model-wide run (grid DML / non-console callers).
func (m *model) startRun(sql, params string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	// A new statement may change the session's transaction state: the old
	// read-back is stale until the run ends and re-arms the probe.
	m.invalidateTxProbe(conn)
	m.retireSharedOwner()
	m.gen++
	m.qKey = queryKey{conn: conn, sql: sql, params: params, ec: userExec(), gen: m.gen}
	m.running = true
	m.beginRun(conn, sql)
	m.runErr = ""
	m.lastExecutedSQL = sql
	m.execRecorder.record(userExec(), historyEntry{
		At: time.Now(), Conn: conn.Profile.Name, SQL: sql,
	})
	m.requestRepaint()
}

// armConsoleRun starts (or queues session opening for) one console run.
func (m *model) armConsoleRun(con *sqlConsole, sql, params string, explain bool) {
	container := m.containerForConsole(con)
	if container == nil || con.running {
		return
	}
	conn := container
	openSession := false
	if con.usesDedicatedSession() && supportsIndependentSessions(container) {
		if con.sessionConn != nil {
			conn = con.sessionConn
		} else {
			openSession = true
		}
	} else if con.usesDedicatedSession() && !supportsIndependentSessions(container) && container.Driver != nil && container.Profile.File != "" {
		// File-backed container that already has a sessionConn: reuse it.
		if con.sessionConn != nil {
			conn = con.sessionConn
		}
	}
	// The statement about to run can change the transaction state; the old
	// read-back is stale until the run ends and re-arms the probe.
	m.invalidateTxProbe(conn)
	// Containers that share the primary connection run through the
	// model-wide m.exec so m.qKey observes the armed run (grid/tests/pickers).
	if !openSession && con.sessionConn == nil {
		m.retireSharedOwner()
		m.gen++
		m.qKey = queryKey{conn: container, sql: sql, params: params, explain: explain, ec: userExec(), gen: m.gen, consoleID: con.sessionID}
		con.running = true
		m.running = true
		m.beginRun(conn, sql)
		m.runErr = ""
		m.lastExecutedSQL = sql
		m.execRecorder.record(userExec(), historyEntry{
			At: time.Now(), Conn: conn.Profile.Name, SQL: sql,
		})
		m.requestRepaint()
		return
	}
	m.gen++
	key := queryKey{conn: conn, sql: sql, params: params, explain: explain, ec: userExec(), gen: m.gen, consoleID: con.sessionID, openSession: openSession}
	con.execKey = key
	if con.exec == nil {
		con.exec = ui.NewEffectKeyed(m.consoleExecRun)
	}
	con.running = true
	m.running = true
	m.beginRun(conn, sql)
	m.runErr = ""
	m.lastExecutedSQL = sql
	m.execRecorder.record(userExec(), historyEntry{
		At: time.Now(), Conn: conn.Profile.Name, SQL: sql,
	})
	m.requestRepaint()
}

func (m *model) submitParams() {
	if len(m.paramRows) == 0 || m.paramPendingSQL == "" {
		m.paramOpen = false
		return
	}
	if m.paramValues == nil {
		m.paramValues = map[string]string{}
	}
	for _, r := range m.paramRows {
		m.paramValues[r.Name] = r.Value
	}
	sql := m.paramPendingSQL
	m.paramPendingSQL = ""
	m.paramOpen = false
	params := encodeParamValues(m.paramRows)
	cid := m.paramConsole
	m.paramConsole = ""
	if cid == "" {
		cid = m.activeConsole().sessionID
	}
	if con := m.sessionByID(cid); con != nil {
		m.armConsoleRun(con, sql, params, false)
		return
	}
	m.startRun(sql, params)
}

func (m *model) cancelParams() {
	m.paramOpen = false
	m.paramPendingSQL = ""
	m.paramConsole = ""
	m.requestRepaint()
}

// setRunPurpose / getRunPurpose bridge the effect worker and the UI thread
// without sharing an unsynchronized string field.
func (m *model) setRunPurpose(p execPurpose) {
	m.queryCancelMu.Lock()
	m.runPurpose = p
	m.queryCancelMu.Unlock()
}

func (m *model) getRunPurpose() execPurpose {
	m.queryCancelMu.Lock()
	defer m.queryCancelMu.Unlock()
	return m.runPurpose
}

// beginRun records what is running: the statement, the connection and the
// moment it started. The running-query panel reads them.
func (m *model) beginRun(conn *dbConn, sql string) {
	m.runSQL = sql
	m.runStarted = time.Now()
	m.runCancelled = false
	if conn != nil {
		m.runConn = conn.Profile.Name
	} else {
		m.runConn = ""
	}
}

// endRun clears the running statement when the run lands.
func (m *model) endRun() {
	m.runSQL = ""
	m.runStarted = time.Time{}
	m.runCancelled = false
	m.setRunPurpose("")
}

// queryCancelEntry is one in-flight run's cancel handle. ConsoleID ties a
// query run to the editor tab that started it; browse runs have no console and
// are stopped by the grid's own button.
type queryCancelEntry struct {
	Gen       int
	ConsoleID string
	Kind      string // "query" or "browse"
	Cancel    context.CancelFunc
}

// registerCancel wraps ctx with a cancel that is removed from the registry on
// completion. Called from the effect worker, never from the UI thread.
func (m *model) registerCancel(ctx context.Context, gen int, entry queryCancelEntry) (context.Context, func()) {
	runCtx, cancel := context.WithCancel(ctx)
	entry.Gen = gen
	entry.Cancel = cancel
	m.queryCancelMu.Lock()
	if m.queryCancels == nil {
		m.queryCancels = make(map[int]queryCancelEntry)
	}
	m.queryCancels[gen] = entry
	m.queryCancelMu.Unlock()
	return runCtx, func() {
		m.queryCancelMu.Lock()
		if _, ok := m.queryCancels[gen]; ok {
			delete(m.queryCancels, gen)
		}
		m.queryCancelMu.Unlock()
		cancel()
	}
}

// cancelMatching cancels only the registry entries matching pred, and returns
// how many were cancelled. It never touches the connection scope.
func (m *model) cancelMatching(pred func(queryCancelEntry) bool) int {
	m.queryCancelMu.Lock()
	var cancels []context.CancelFunc
	for _, e := range m.queryCancels {
		if pred(e) && e.Cancel != nil {
			cancels = append(cancels, e.Cancel)
			e.Cancel = nil
			m.queryCancels[e.Gen] = e
		}
	}
	m.queryCancelMu.Unlock()
	for _, cf := range cancels {
		cf()
	}
	return len(cancels)
}

// cancelQuery aborts the statement in flight for the active console only.
func (m *model) cancelQuery() {
	con := m.activeConsole()
	if m.containerForConsole(con) == nil {
		return
	}
	m.runCancelled = true
	if con != nil {
		con.cancelled = true
	}
	cid := ""
	if con != nil {
		cid = con.sessionID
	}
	m.cancelMatching(func(e queryCancelEntry) bool {
		return e.Kind == "query" && e.ConsoleID == cid
	})
	m.requestRepaint()
}

// cancelBrowse aborts the in-flight grid page read without touching any SQL
// console run or the connection scope.
func (m *model) cancelBrowse() {
	m.cancelMatching(func(e queryCancelEntry) bool {
		return e.Kind == "browse"
	})
	m.browsing = false
	m.browseErr = tr("已停止翻页")
	m.requestRepaint()
}

// explainSelection wraps the editor's first statement in the engine's plan
// statement and runs it. A script explains its first statement — the plan of
// a script is ambiguous — and the header note says which one.
func (m *model) explainEditor() {
	con := m.activeConsole()
	if m.containerForConsole(con) == nil || con.running {
		return
	}
	stmts := splitStatements(m.query.Text())
	if len(stmts) == 0 {
		m.runErr = "先输入一条语句"
		m.requestRepaint()
		return
	}
	m.armConsoleRun(con, stmts[0], "", true)
}

// planEditor arms the structured-plan effect for the editor's first statement.
// A script explains only its first statement — the plan of a script is ambiguous.
func (m *model) planEditor() {
	conn := m.activeConn()
	if conn == nil || m.running {
		return
	}
	stmts := splitStatements(m.query.Text())
	if len(stmts) == 0 {
		m.runErr = "先输入一条语句"
		m.requestRepaint()
		return
	}
	m.gen++
	m.planKey = planKey{conn: conn, sql: stmts[0], gen: m.gen}
	m.planOutcome = planOutcome{}
	m.requestRepaint()
}

// --- transaction actions ---

// The transaction bar is intentionally absent: the kernel's session
// transaction keeps statements on a dedicated connection the pool-path
// Execute cannot reach, so a UI that began one and then ran statements
// through the ordinary path would run them OUTSIDE it. Transactions in this
// client are SQL-level (BEGIN; … COMMIT; in the editor), which the write
// guard sees statement by statement. txActive only colours the status line
// when a driver reports one of its own.

// --- write guard level ---

func (m *model) setGuard(level int) {
	m.settings.GuardLevel = level
	saveSettings(m.settings)
	m.toast.Show(tr("写防护已调整"), guardLabel(level), ui.ToastInfo)
}

// guardChoices is the write-guard level list (ui.Select binds strings).
func guardChoices() []string {
	return []string{"0", "1", "2", "3"}
}

func guardLabel(level int) string {
	switch level {
	case guardOff:
		return tr("关闭（直接执行写语句）")
	case guardConfirmWrites:
		return tr("所有写语句确认")
	case guardConfirmNoWhere:
		return tr("无 WHERE 的写语句确认")
	default:
		return tr("无 WHERE 的写语句拒绝")
	}
}

// runGuardedBound is the row-level DML's path (铁律二): the statements are
// already built with their values as parameters, so the guard sees the
// STRUCTURE (table, columns, WHERE) and the run executes the parameters — a
// value never rides the executed text. The confirm dialog shows the filled
// display form so the user reviews what will actually change, and executes
// the bound payload. A REFUSE (missing WHERE) behaves exactly as before.
func (m *model) runGuardedBound(stmts []boundStmt) {
	if len(stmts) == 0 {
		return
	}
	guard := writeGuard{Level: m.settings.GuardLevel}
	for _, s := range stmts {
		if q := guard.check(s.SQL); q != "" {
			if q == "REFUSE" {
				m.runErr = "已拒绝：写语句缺少 WHERE（防护档位：无 WHERE 拒绝）"
				m.requestRepaint()
				return
			}
			m.confirmQuestion = q
			m.confirmStmts = boundDisplayScript(stmts)
			m.confirmBound = encodeBound(stmts)
			m.confirmOpen = true
			return
		}
	}
	m.startBoundRun(stmts)
}

// startBoundRun arms the exec effect with a bound script. sql is the display
// form (history, the running-query panel); the worker runs the parameters.
func (m *model) startBoundRun(stmts []boundStmt) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	display := boundDisplayScript(stmts)
	m.retireSharedOwner()
	m.gen++
	m.qKey = queryKey{conn: conn, sql: display, bound: encodeBound(stmts), ec: userExec(), gen: m.gen}
	m.running = true
	m.beginRun(conn, display)
	m.runErr = ""
	m.lastExecutedSQL = display
	m.execRecorder.record(userExec(), historyEntry{
		At: time.Now(), Conn: conn.Profile.Name, SQL: display,
	})
	m.requestRepaint()
}
