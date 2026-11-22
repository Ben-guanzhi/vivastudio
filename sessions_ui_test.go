package main

// sessions_ui_test.go — headless coverage for the session-manager pane: the
// empty/unsupported states a user can reach, and the two-step kill flow's
// model transitions (the kill SQL itself is engine-logic tested in
// sessions_test.go).

import (
	"path/filepath"
	"testing"
)

func TestSessionsPaneShowsStates(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)

	// Not connected: the pane names the gesture that fills it. (The tab is
	// set directly — the strip can overflow the window width, so tabs are
	// not click-addressable in headless tests.)
	m.tab = tabSessions
	m.requestRepaint()
	settle(t, driver, func() bool { return shows(driver, "连接后查看") })

	// Connect a real SQLite file: SQLite has no session model, so the pane
	// must say so instead of pretending to be empty.
	clickName(t, driver, "连接…")
	m.editing.Name = "sess"
	m.editing.File = filepath.Join(dir, "sess.db")
	clickName(t, driver, "保存并连接")
	settle(t, driver, func() bool { return m.activeConn() != nil })

	// Re-open the pane now that a connection exists; the list read runs and
	// answers the unsupported error for SQLite.
	m.tab = tabSessions
	m.startSessions()
	m.requestRepaint()
	settle(t, driver, func() bool { return !m.sessLoading && m.sessErr != "" })
	if !shows(driver, "不支持会话查看") {
		t.Fatalf("sqlite session read should report unsupported, got err=%q", m.sessErr)
	}
}

func TestSessionKillTwoStepFlow(t *testing.T) {
	m := newTestModel(t)
	// A synthetic MySQL connection: confirmKillSession only reads the
	// connection's engine kind and arms the key — it never executes here.
	conn := &dbConn{Profile: connProfile{Name: "fake-mysql", Kind: "mysql"}}
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name

	// A row must exist before a kill can be armed.
	m.confirmKillSession("nope")
	if m.sessKillKey.gen != 0 {
		t.Fatal("kill armed for a missing session")
	}

	m.sessRows = []sessionInfo{{ID: "42", User: "u", Kind: "mysql"}}
	m.sessKillPending = "42"
	m.confirmKillSession("42")
	if m.sessKillPending != "" || m.sessKillKey.gen == 0 {
		t.Fatalf("kill not armed: pending=%q gen=%d err=%q", m.sessKillPending, m.sessKillKey.gen, m.sessErr)
	}
	if m.sessKillKey.conn != conn || m.sessKillKey.sql != "KILL 42" {
		t.Fatalf("kill key = %+v", m.sessKillKey)
	}

	// An unsupported engine refuses to arm (SQLite): the pending state clears
	// and the pane carries a message instead of a silent no-op.
	sqliteConn := &dbConn{Profile: connProfile{Name: "fake-sqlite", Kind: builtInKind}}
	m.conns[sqliteConn.Profile.Name] = sqliteConn
	m.activeKey = sqliteConn.Profile.Name
	m.sessRows = []sessionInfo{{ID: "7", Kind: "mysql"}}
	m.sessKillPending = "7"
	m.confirmKillSession("7")
	if m.sessKillPending != "" || m.sessErr == "" {
		t.Fatalf("sqlite kill should refuse with a message: pending=%q err=%q", m.sessKillPending, m.sessErr)
	}
}

func TestLocksPaneFlow(t *testing.T) {
	m := newTestModel(t)
	// A synthetic MySQL connection: the arm path only reads the engine kind.
	conn := &dbConn{Profile: connProfile{Name: "fake-mysql", Kind: "mysql"}}
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name

	m.startLocks()
	if !m.lockLoading || m.sessMode != "locks" || m.tab != tabSessions {
		t.Fatalf("locks not started: loading=%v mode=%q tab=%v", m.lockLoading, m.sessMode, m.tab)
	}
	if m.lockKey.conn != conn || m.lockKey.gen == 0 {
		t.Fatalf("lock key = %+v", m.lockKey)
	}

	// The kill path in the locks view reuses the session kill statements.
	m.lockRows = []lockInfo{{ID: "88", User: "u", Granted: "no", Kind: "mysql"}}
	m.sessKillPending = "88"
	m.confirmKillSession("88")
	if m.sessKillPending != "" || m.sessKillKey.gen == 0 || m.sessKillKey.sql != "KILL 88" {
		t.Fatalf("lock kill not armed: pending=%q gen=%d sql=%q", m.sessKillPending, m.sessKillKey.gen, m.sessKillKey.sql)
	}

	// SQLite refuses the lock view with an explicit message.
	sqliteConn := &dbConn{Profile: connProfile{Name: "fake-sqlite", Kind: builtInKind}}
	m.conns[sqliteConn.Profile.Name] = sqliteConn
	m.activeKey = sqliteConn.Profile.Name
	m.lockLoading = false // the first read landed; the guard clears per run
	m.startLocks()
	if m.sessMode != "locks" || m.lockKey.conn != sqliteConn {
		t.Fatalf("locks not restarted: mode=%q key=%+v", m.sessMode, m.lockKey)
	}
	if _, ok := lockListSQL(builtInKind); ok {
		t.Fatal("sqlite should not offer a lock list")
	}
}
