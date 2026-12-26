package main

// app_sessions.go — the server-side panels: sessions (with kill), locks.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

// startSessions arms the session-list read and switches to its tab.
func (m *model) startSessions() {
	conn := m.activeConn()
	if conn == nil || m.sessLoading {
		return
	}
	m.gen++
	m.sessKey = sessKey{conn: conn, gen: m.gen}
	m.sessLoading = true
	m.sessErr = ""
	m.sessKillPending = ""
	m.sessMode = "sessions"
	m.tab = tabSessions
	m.requestRepaint()
}

// startLocks arms the lock-list read (the tab's 锁 view).
func (m *model) startLocks() {
	conn := m.activeConn()
	if conn == nil || m.lockLoading {
		return
	}
	m.gen++
	m.lockKey = lockKey{conn: conn, gen: m.gen}
	m.lockLoading = true
	m.sessErr = ""
	m.sessKillPending = ""
	m.sessMode = "locks"
	m.tab = tabSessions
	m.requestRepaint()
}

// confirmKillSession validates the pending kill and arms the effect. The
// pane's two-step confirmation has already happened by the time this runs.
// In the tab's 锁 view the same kill statements end a lock-holding session.
func (m *model) confirmKillSession(id string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	var sql string
	if m.sessMode == "locks" {
		var target *lockInfo
		for i := range m.lockRows {
			if m.lockRows[i].ID == id {
				target = &m.lockRows[i]
				break
			}
		}
		if target == nil {
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		s, ok := killSessionSQL(conn.Profile.Kind, sessionInfo{ID: target.ID, Kind: conn.Profile.Kind})
		if !ok {
			m.sessErr = tr("此引擎不支持结束会话")
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		sql = s
	} else {
		var target *sessionInfo
		for i := range m.sessRows {
			if m.sessRows[i].ID == id {
				target = &m.sessRows[i]
				break
			}
		}
		if target == nil {
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		s, ok := killSessionSQL(conn.Profile.Kind, *target)
		if !ok {
			m.sessErr = tr("此引擎不支持结束会话")
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		sql = s
	}
	m.gen++
	m.sessKillKey = sessKillKey{conn: conn, sql: sql, gen: m.gen}
	m.sessKillPending = ""
	m.requestRepaint()
}
