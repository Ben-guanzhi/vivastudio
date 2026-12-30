package main

// sessions_ui_test.go — headless coverage for the session-manager pane: the
// empty/unsupported states a user can reach, and the two-step kill flow's
// model transitions (the kill SQL itself is engine-logic tested in
// sessions_test.go).

import (
	"context"
	"path/filepath"
	"strings"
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

	// SQLite has no session/lock/monitor capability (capabilities.go), so
	// "隐藏优于置灰" removes the 会话 tab from the strip — the user never
	// lands on a pane that only reports an error.
	conn := m.activeConn()
	if tabIn(visibleTabs(conn), tabSessions) {
		t.Fatal("sqlite should not expose the 会话 tab")
	}
	if tabIn(visibleTabs(conn), tabKV) {
		t.Fatal("sqlite should not expose the 键 tab")
	}
	// Programmatic entry still fails explicitly (iron rule 2: never masquerade
	// "not supported" as an empty list). The tab is hidden, so the error is
	// asserted on the result rather than through the tab strip.
	m.startSessions()
	settle(t, driver, func() bool { return !m.sessLoading && m.sessErr != "" })
	if !strings.Contains(m.sessErr, "不支持会话查看") {
		t.Fatalf("sqlite session read should report unsupported, got err=%q", m.sessErr)
	}
}

// The grid's stop button cancels only the in-flight browse, not the
// connection or the SQL console.
func TestBrowseStopButtonCancelsOnlyBrowse(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Name = "browse-stop"
	m.editing.File = filepath.Join(dir, "browse-stop.db")
	clickName(t, driver, "保存并连接")
	settle(t, driver, func() bool { return m.activeConn() != nil })

	// Seed a table so the browse toolbar renders (no server round trip).
	conn := m.activeConn()
	m.tab = tabData
	m.browseTable = "t"
	m.browseSchema = "main"
	m.browsing = true
	browseCtx, browseCancel := context.WithCancel(context.Background())
	queryCtx, queryCancel := context.WithCancel(context.Background())
	defer browseCancel()
	defer queryCancel()
	m.queryCancelMu.Lock()
	m.queryCancels = map[int]queryCancelEntry{
		1: {Gen: 1, ConsoleID: m.activeConsole().sessionID, Kind: "query", Cancel: queryCancel},
		2: {Gen: 2, Kind: "browse", Cancel: browseCancel},
	}
	m.queryCancelMu.Unlock()
	m.requestRepaint()
	settle(t, driver, func() bool { return shows(driver, "停止") })
	clickName(t, driver, "停止")
	settle(t, driver, func() bool { return !m.browsing })
	if browseCtx.Err() == nil {
		t.Fatal("clicking 停止 did not cancel the browse context")
	}
	if queryCtx.Err() != nil || conn.ctx.Err() != nil {
		t.Fatal("clicking 停止 cancelled a query or the connection scope")
	}
}

func TestVisibleTabsFollowCapabilityTable(t *testing.T) {
	cases := []struct {
		kind      string
		kv        bool
		wantSess  bool
		wantKV    bool
		wantViews int
	}{
		{"postgres", false, true, false, 3},
		{"clickhouse", false, true, false, 1},
		{"dm", false, true, false, 3},
		{"duckdb", false, false, false, 0},
		{"mongo", false, false, false, 0},
		{"sqlite", false, false, false, 0},
		{"redis", true, false, true, 0},
	}
	for _, c := range cases {
		conn := &dbConn{Profile: connProfile{Kind: c.kind}}
		tabs := visibleTabs(conn)
		if got := tabIn(tabs, tabSessions); got != c.wantSess {
			t.Errorf("%s 会话 tab = %v, want %v", c.kind, got, c.wantSess)
		}
		if got := tabIn(tabs, tabKV); got != c.wantKV {
			t.Errorf("%s 键 tab = %v, want %v", c.kind, got, c.wantKV)
		}
		views := 0
		for _, v := range sessionViewCapabilities {
			if visibleSessionView(c.kind, v.Mode) {
				views++
			}
		}
		if views != c.wantViews {
			t.Errorf("%s session views = %d, want %d", c.kind, views, c.wantViews)
		}
	}
	if tabs := visibleTabs(nil); len(tabs) != len(tabValues) {
		t.Errorf("no connection should show the full strip, got %d tabs", len(tabs))
	}
}

// TestTabGateTableCoversVisibleTabs pins the declarative tab gate: every tab
// in the strip must have a row (an unlisted tab fails closed), every gated
// capability must be in range, and visibleTabs must agree with the table's
// any-of semantics for every known engine.
func TestTabGateTableCoversVisibleTabs(t *testing.T) {
	for _, tk := range tabValues {
		if _, ok := tabGateTable[tk]; !ok {
			t.Errorf("tab %d has no row in tabGateTable", tk)
		}
	}
	for tk, caps := range tabGateTable {
		for _, c := range caps {
			if c >= capCount {
				t.Errorf("tab %d gates on out-of-range capability %d", tk, c)
			}
		}
	}
	for _, kind := range knownEngineKinds() {
		conn := &dbConn{Profile: connProfile{Kind: kind}}
		got := visibleTabs(conn)
		for _, tk := range tabValues {
			caps := tabGateTable[tk]
			want := len(caps) == 0
			for _, c := range caps {
				if engineSupports(kind, c) {
					want = true
				}
			}
			if tabIn(got, tk) != want {
				t.Errorf("%s tab %d visible=%v, want %v from tabGateTable", kind, tk, tabIn(got, tk), want)
			}
		}
	}
}

// TestKVTabRuntimeFallback keeps a third-party KV-only driver (engine spelling
// with no table row) on the keyspace browser tab.
func TestKVTabRuntimeFallback(t *testing.T) {
	conn := &dbConn{Profile: connProfile{Kind: "some-kv-plugin"}, Driver: &kvStubDriver{}}
	if !conn.isKVOnly() {
		t.Fatal("kvStubDriver must be KV-only")
	}
	if !tabIn(visibleTabs(conn), tabKV) {
		t.Fatal("a runtime KV-only driver must still expose the KV tab")
	}
	// The table still decides for known engines: an unknown SQL driver has no KV tab.
	sqlConn := &dbConn{Profile: connProfile{Kind: "some-sql-plugin"}, Driver: &stubDriver{}}
	if tabIn(visibleTabs(sqlConn), tabKV) {
		t.Fatal("a runtime SQL driver must not expose the KV tab")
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
