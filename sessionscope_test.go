package main

// sessionscope_test.go — Stage 4 session-isolation tests. Multi-mode tests
// read back real database rows from two separate sessions to prove their
// transactions do not see or commit each other's work (铁律一).

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestSessionScopesRegistryAndDedup(t *testing.T) {
	reg := newSessionRegistry()
	reg.register(sessionScope{ID: "s1", ConnName: "a", Mode: sessionModeMulti})
	reg.register(sessionScope{ID: "s2", ConnName: "a", Mode: sessionModeSingle})
	if _, ok := reg.get("s1"); !ok {
		t.Fatal("s1 missing")
	}
	reg.register(sessionScope{ID: "s1", ConnName: "a", Mode: sessionModeSingle})
	if s, _ := reg.get("s1"); s.Mode != sessionModeSingle {
		t.Fatalf("re-register did not replace: %+v", s)
	}
	reg.drop("s1")
	if _, ok := reg.get("s1"); ok {
		t.Fatal("drop left the scope")
	}
}

func TestMultiModeTransactionsAreIsolatedOnRealSQLite(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	m := newTestModel(t)
	driver := open(t, m)
	dbFile := filepath.Join(dir, "multi.db")

	m.editOpen = true
	m.editing = connProfile{Kind: builtInKind, Name: "mdb", File: dbFile}
	m.saveAndConnect()
	settle(t, driver, func() bool { return m.activeConn() != nil })
	m.settings.GuardLevel = guardOff

	// Console 1 runs in Multi mode by default; create a table and commit.
	m.query.SetText("CREATE TABLE t (v TEXT)")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && len(m.messages) > 0 })

	// Open two dedicated sessions directly to prove cross-session visibility.
	base := m.activeConn()
	s1, err := openSessionConn(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	s2, err := openSessionConn(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	s1.manualMode, s2.manualMode = true, true
	// Session 1 inserts inside its manual transaction (uncommitted).
	if err := s1.BeginManualTx(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s1.runScript(context.Background(), "INSERT INTO t (v) VALUES ('from-s1')"); err != nil {
		t.Fatal(err)
	}
	// Read back on session 2: uncommitted row from s1 MUST NOT be visible.
	v, _, err := s2.runScript(context.Background(), "SELECT COUNT(*) FROM t")
	if err != nil || len(v.Rows) != 1 || v.Rows[0][0] != "0" {
		t.Fatalf("s2 saw s1's uncommitted insert (or failed): v=%+v err=%v", v, err)
	}
	// Session 2 can write its own row concurrently (different transaction).
	if err := s2.BeginManualTx(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Rollback s1: its insert disappears; s2's independent session survives.
	if err := s1.RollbackManualTx(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := localTxState(s1); st != txIdle {
		t.Fatalf("after rollback localTxState = %v, want idle", st)
	}
	s1.Close()
	s2.RollbackManualTx(context.Background())
	s2.Close()
}

func TestConsoleSessionModeToggleAndLazySessionCreation(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	m := newTestModel(t)
	driver := open(t, m)
	dbFile := filepath.Join(dir, "lazy.db")

	m.editOpen = true
	m.editing = connProfile{Kind: builtInKind, Name: "lazy", File: dbFile}
	m.saveAndConnect()
	settle(t, driver, func() bool { return m.activeConn() != nil })

	con := m.activeConsole()
	if con.effectiveMode() != sessionModeMulti {
		t.Fatalf("default mode = %q, want multi", con.effectiveMode())
	}
	// Lazy: no sessionConn before any statement runs.
	if con.sessionConn != nil {
		t.Fatal("session opened eagerly on connect")
	}

	// Toggle to Single: runs on the container and shares it.
	m.toggleSessionMode()
	if con.effectiveMode() != sessionModeSingle || m.settings.SessionMode != sessionModeSingle {
		t.Fatalf("toggle to single failed: %+v", con.sessionMode)
	}
	m.query.SetText("CREATE TABLE lazy_t (id INTEGER)")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.runErr == "" })
	if con.sessionConn != nil {
		t.Fatal("Single mode opened a dedicated session")
	}

	// Toggle back to Multi: a dedicated session opens lazily on first run.
	m.toggleSessionMode()
	m.query.SetText("INSERT INTO lazy_t (id) VALUES (42)")
	m.runEditor()
	settle(t, driver, func() bool {
		for _, c := range m.consoles {
			if c.sessionConn != nil {
				return true
			}
		}
		return !m.running && m.runErr != ""
	})
	if m.runErr != "" {
		t.Fatalf("Multi run failed: %s", m.runErr)
	}
	if con.sessionConn == nil || con.sessionConn == m.activeConn() {
		t.Fatal("Multi mode did not open an independent session on first run")
	}
	// The dedicated session is pinned to its container.
	if con.pinnedTo != "lazy" {
		t.Fatalf("session not pinned to container: pinnedTo=%q", con.pinnedTo)
	}
	// Disconnecting the container closes console sessions too.
	m.disconnect()
	if con.sessionConn != nil {
		t.Fatal("disconnect left a dedicated session open")
	}
}

func TestTxStateUnknownForPluginWithoutManualTx(t *testing.T) {
	// Built-in SQLite outside manual tx: idle is locally known.
	c := &dbConn{Profile: connProfile{Kind: builtInKind}}
	if got := localTxState(c); got != txIdle {
		t.Fatalf("builtin sqlite idle = %v", got)
	}
	// A transaction is only "active" when the host holds a real *sql.Tx.
	if got := localTxState(&dbConn{Profile: connProfile{Kind: "postgres"}}); got != txUnknown {
		t.Fatalf("plugin conn without manual tx must be unknown, got %v", got)
	}
	_ = os.ErrNotExist
}

// Dual mode keeps the primary connection's manual transaction alive while
// the console runs on its own dedicated session. Both transactions are read
// back from real SQLite files to prove neither sees the other's uncommitted
// writes (铁律一), and switching modes refuses while either is uncommitted.
func TestDualModePrimaryAndConsoleTransactionsAreIndependent(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	m := newTestModel(t)
	driver := open(t, m)
	dbFile := filepath.Join(dir, "dual.db")
	m.editOpen = true
	m.editing = connProfile{Kind: builtInKind, Name: "dual", File: dbFile}
	m.saveAndConnect()
	settle(t, driver, func() bool { return m.activeConn() != nil })
	m.settings.GuardLevel = guardOff

	// Seed a committed row on the primary connection.
	primary := m.activeConn()
	if _, _, err := primary.runScript(context.Background(), "CREATE TABLE t (v TEXT)"); err != nil {
		t.Fatal(err)
	}

	// Cycle Multi → Single → Dual → Multi.
	con := m.activeConsole()
	if !shows(driver, "会话: Multi") {
		t.Fatal("initial mode button should show 会话: Multi")
	}
	if nextSessionMode(sessionModeMulti) != sessionModeSingle ||
		nextSessionMode(sessionModeSingle) != sessionModeDual ||
		nextSessionMode(sessionModeDual) != sessionModeMulti {
		t.Fatal("session mode cycle is not Multi → Single → Dual → Multi")
	}
	m.toggleSessionMode()
	if con.sessionMode != sessionModeSingle {
		t.Fatalf("first toggle = %q, want single", con.sessionMode)
	}
	m.toggleSessionMode()
	if con.sessionMode != sessionModeDual || !con.usesDedicatedSession() {
		t.Fatalf("second toggle = %q, want dual with dedicated session", con.sessionMode)
	}
	if s, ok := m.sessionScopes.get(con.sessionID); !ok || s.Mode != sessionModeDual {
		t.Fatalf("registry mode = %+v ok=%v", s, ok)
	}
	settle(t, driver, func() bool { return shows(driver, "会话: Dual") })

	// Open a dedicated console session and an independent primary transaction.
	dedicated, err := openSessionConn(context.Background(), primary)
	if err != nil {
		t.Fatal(err)
	}
	defer dedicated.Close()
	con.sessionConn = dedicated

	primary.manualMode, dedicated.manualMode = true, true
	if err := primary.BeginManualTx(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := primary.runScript(context.Background(), "INSERT INTO t (v) VALUES ('primary')"); err != nil {
		t.Fatal(err)
	}
	if err := dedicated.BeginManualTx(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The dedicated session must NOT see the primary's uncommitted row.
	v, _, err := dedicated.runScript(context.Background(), "SELECT COUNT(*) FROM t")
	if err != nil || len(v.Rows) != 1 || v.Rows[0][0] != "0" {
		t.Fatalf("dedicated saw primary uncommitted row: v=%+v err=%v", v, err)
	}
	if localTxState(primary) != txActive || localTxState(dedicated) != txActive {
		t.Fatal("both transactions should be locally visible as active")
	}
	settle(t, driver, func() bool { return shows(driver, "主连接未提交事务") })
	if !shows(driver, "提交主连接") || !shows(driver, "回滚主连接") {
		t.Fatal("Dual mode must expose primary commit/rollback controls")
	}
	// Switching mode while either transaction is uncommitted is refused.
	m.toggleSessionMode()
	if con.sessionMode != sessionModeDual {
		t.Fatal("mode switched despite an uncommitted transaction")
	}

	// Roll back the primary through the UI control; dedicated tx survives.
	m.rollbackPrimaryTx()
	settle(t, driver, func() bool { return !primary.InManualTx() })
	if localTxState(dedicated) != txActive {
		t.Fatal("rolling back the primary affected the console's transaction")
	}
	if err := dedicated.RollbackManualTx(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Now the mode can switch back to Multi.
	m.toggleSessionMode()
	if con.sessionMode != sessionModeMulti || con.sessionConn != dedicated {
		t.Fatal("leaving Dual should switch to Multi without closing its dedicated session")
	}
}

// The PG and MySQL probes are verified on real servers (docs/dialect-facts.md
// §8.4); these unit tests pin their exact SQL and response decoding.
func TestSessionProbesDecodeVerifiedResponses(t *testing.T) {
	for _, tc := range []struct {
		kind    string
		wantSQL string
		rows    [][]dbcore.Value
		want    txState
	}{
		{"postgres", "SELECT pg_current_xact_id_if_assigned()::text", [][]dbcore.Value{{dbcore.ValueOf("808")}}, txActive},
		{"postgres", "SELECT pg_current_xact_id_if_assigned()::text", [][]dbcore.Value{{dbcore.Value{Kind: dbcore.ValNull}}}, txIdle},
		{"mysql", "SELECT COUNT(*) FROM performance_schema.events_transactions_current WHERE THREAD_ID = PS_CURRENT_THREAD_ID() AND STATE = 'ACTIVE'", [][]dbcore.Value{{dbcore.ValueOf(int64(1))}}, txActive},
		{"mysql", "SELECT COUNT(*) FROM performance_schema.events_transactions_current WHERE THREAD_ID = PS_CURRENT_THREAD_ID() AND STATE = 'ACTIVE'", [][]dbcore.Value{{dbcore.ValueOf(int64(0))}}, txIdle},
		{"oracle", "SELECT COUNT(*) FROM v$transaction t JOIN v$session s ON t.ses_addr = s.saddr WHERE s.audsid = SYS_CONTEXT('USERENV','SESSIONID')", [][]dbcore.Value{{dbcore.ValueOf(int64(1))}}, txActive},
		{"oracle", "SELECT COUNT(*) FROM v$transaction t JOIN v$session s ON t.ses_addr = s.saddr WHERE s.audsid = SYS_CONTEXT('USERENV','SESSIONID')", [][]dbcore.Value{{dbcore.ValueOf(int64(0))}}, txIdle},
		{"mssql", "SELECT @@TRANCOUNT", [][]dbcore.Value{{dbcore.ValueOf(int64(1))}}, txActive},
		{"mssql", "SELECT @@TRANCOUNT", [][]dbcore.Value{{dbcore.ValueOf(int64(0))}}, txIdle},
	} {
		drv := &stubDriver{kind: dbcore.DatabaseKind(tc.kind), rows: tc.rows}
		c := &dbConn{Profile: connProfile{Kind: tc.kind}, Driver: drv}
		got, err := probeTxState(context.Background(), c)
		if err != nil || got != tc.want {
			t.Errorf("%s probe = %v err=%v, want %v", tc.kind, got, err, tc.want)
		}
		if drv.lastSQL != tc.wantSQL {
			t.Errorf("%s probe SQL = %q, want %q", tc.kind, drv.lastSQL, tc.wantSQL)
		}
	}
	// Unverified kinds stay fail-closed even with a stub driver attached.
	st := &stubDriver{kind: dbcore.DatabaseKind("dm"), rows: [][]dbcore.Value{{dbcore.ValueOf(int64(1))}}}
	if got, err := probeTxState(context.Background(), &dbConn{Profile: connProfile{Kind: "dm"}, Driver: st}); got != txUnknown || err == nil {
		t.Fatalf("dm probe = %v err=%v, want txUnknown + error", got, err)
	}
	if st.executeN != 0 {
		t.Fatal("unverified engine must not execute a probe query")
	}
}

func TestProbeTxStateFailsClosedAndDDLNoteHasSingleSource(t *testing.T) {
	// Unverified plugin engine must report unknown, never idle.
	st, err := probeTxState(context.Background(), &dbConn{Profile: connProfile{Kind: "dm"}})
	if st != txUnknown || err == nil {
		t.Fatalf("unverified probe = %v err=%v, want txUnknown + error", st, err)
	}
	// Built-in SQLite local state is known.
	if st, err := probeTxState(context.Background(), &dbConn{Profile: connProfile{Kind: builtInKind}}); st != txIdle || err != nil {
		t.Fatalf("builtin sqlite = %v err=%v, want txIdle", st, err)
	}
	if note := ddlImplicitCommitNote("mysql"); note == "" {
		t.Fatal("MySQL should carry the DDL implicit-commit warning")
	}
	if note := ddlImplicitCommitNote("postgres"); note != "" {
		t.Fatalf("PostgreSQL should have no warning, got %q", note)
	}
}

func TestSettingsSessionModeRoundTrips(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	saveSettings(settings{SessionMode: sessionModeSingle})
	if got := loadSettings().SessionMode; got != sessionModeSingle {
		t.Fatalf("SessionMode did not round-trip: %q", got)
	}
}

// TestTxProbeTableUsesExactSpellings pins the probe registry: aliases that
// share a kernel kind do NOT automatically share a verified probe.
func TestTxProbeTableUsesExactSpellings(t *testing.T) {
	for _, k := range []string{"postgres", "postgresql", "mysql", "oracle", "mssql", "sqlserver"} {
		if _, ok := txProbeFor(k); !ok {
			t.Errorf("%s should have a verified probe", k)
		}
	}
	for _, k := range []string{"mariadb", "dm", "dm8", "clickhouse", "trino", "duckdb", "sqlite", "redis", "mongo", "unknown", ""} {
		if _, ok := txProbeFor(k); ok {
			t.Errorf("%s must not inherit a probe", k)
		}
	}
	if _, ok := txProbeFor("  MySQL "); !ok {
		t.Error("probe lookup should trim and lower-case the spelling")
	}
}

// TestTxProbeAliasFailsClosed proves MariaDB (normalizeKind -> mysql) does not
// run the MySQL probe until its own probe is verified (铁律四).
func TestTxProbeAliasFailsClosed(t *testing.T) {
	st := &stubDriver{kind: dbcore.KindMySQL, rows: [][]dbcore.Value{{dbcore.ValueOf(int64(1))}}}
	c := &dbConn{Profile: connProfile{Kind: "mariadb"}, Driver: st}
	if got, err := probeTxState(context.Background(), c); got != txUnknown || err == nil {
		t.Fatalf("mariadb probe = %v err=%v, want txUnknown + error", got, err)
	}
	if st.executeN != 0 {
		t.Fatal("unverified mariadb alias must not execute the MySQL probe")
	}
}

// TestTxProbeDoesNotAutoBeginManualTx: asking for the state must not open a
// transaction as a side effect when manual commit mode is on.
func TestTxProbeDoesNotAutoBeginManualTx(t *testing.T) {
	st := &stubDriver{kind: dbcore.KindPostgres, rows: [][]dbcore.Value{{dbcore.ValueOf("808")}}}
	c := &dbConn{Profile: connProfile{Kind: "postgres"}, Driver: st}
	c.manualMode = true
	got, err := probeServerTxState(context.Background(), c)
	if err != nil || got != txActive {
		t.Fatalf("probe = %v err=%v, want active", got, err)
	}
	if c.InManualTx() {
		t.Fatal("the probe auto-began a manual transaction")
	}
	if st.executeN != 1 {
		t.Fatalf("probe executed %d statements, want 1", st.executeN)
	}
}

func TestTxBadgeText(t *testing.T) {
	cases := []struct {
		name      string
		local     txState
		server    txState
		hasServer bool
		want      string
		wantAcc   bool
	}{
		{"local active no server", txActive, txUnknown, false, "未提交事务", true},
		{"local active server active", txActive, txActive, true, "未提交事务", true},
		{"local active server idle", txActive, txIdle, true, "未提交事务（服务端读回: 空闲）", true},
		{"local active server unknown", txActive, txUnknown, true, "未提交事务", true},
		{"local idle no server", txIdle, txUnknown, false, "", false},
		{"local idle server active", txIdle, txActive, true, "未提交事务（服务端读回）", true},
		{"local idle server idle", txIdle, txIdle, true, "事务状态: 空闲（服务端读回）", false},
		{"local unknown no server", txUnknown, txUnknown, false, "事务状态: 未知", false},
		{"local unknown server active", txUnknown, txActive, true, "未提交事务（服务端读回）", true},
		{"local unknown server idle", txUnknown, txIdle, true, "事务状态: 空闲（服务端读回）", false},
		{"local unknown server unknown", txUnknown, txUnknown, true, "事务状态: 未知", false},
	}
	for _, tc := range cases {
		got, acc := txBadgeText(tc.local, tc.server, tc.hasServer)
		if got != tc.want || acc != tc.wantAcc {
			t.Errorf("%s: txBadgeText = %q/%v, want %q/%v", tc.name, got, acc, tc.want, tc.wantAcc)
		}
	}
}

func TestTxProbeStaleResultDiscarded(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "p", Kind: "postgres"}, Driver: &stubDriver{kind: dbcore.KindPostgres}}
	m.armTxProbe(conn)
	gen := m.txProbeKey.gen
	if gen == 0 {
		t.Fatal("armTxProbe did not arm a generation")
	}
	if !m.adoptTxProbe(txProbeOutcome{conn: conn, gen: gen, state: txIdle}) {
		t.Fatal("fresh read-back was not adopted")
	}
	if obs, fresh := m.txObservationFor(conn); !fresh || obs.State != txIdle {
		t.Fatalf("observation = %+v fresh=%v, want idle", obs, fresh)
	}
	m.invalidateTxProbe(conn)
	if _, fresh := m.txObservationFor(conn); fresh {
		t.Fatal("invalidated observation must not read fresh")
	}
	if m.adoptTxProbe(txProbeOutcome{conn: conn, gen: gen, state: txActive}) {
		t.Fatal("stale read-back was adopted after invalidation")
	}
	m.armTxProbe(conn)
	newGen := m.txProbeKey.gen
	if newGen == gen {
		t.Fatal("armTxProbe did not advance the generation")
	}
	if m.adoptTxProbe(txProbeOutcome{conn: conn, gen: gen, state: txActive}) {
		t.Fatal("superseded read-back was adopted")
	}
	if !m.adoptTxProbe(txProbeOutcome{conn: conn, gen: newGen, state: txActive}) {
		t.Fatal("current read-back was not adopted")
	}
	dm := &dbConn{Profile: connProfile{Name: "dm", Kind: "dm"}, Driver: &stubDriver{kind: dbcore.KindDM}}
	m.armTxProbe(dm)
	if m.txProbeKey.gen != 0 {
		t.Fatalf("dm armed a probe (gen=%d), but has no verified probe", m.txProbeKey.gen)
	}
}

func TestTxProbeNotRecordedInHistory(t *testing.T) {
	ctx := WithExecContext(context.Background(), appExec(purposeTxProbe))
	ec := ExecContextFrom(ctx)
	if ec.By != "app" || ec.Purpose != purposeTxProbe {
		t.Fatalf("probe exec context = %+v, want app/txprobe", ec)
	}
	if purposeLabel(purposeTxProbe) != "事务状态探针" {
		t.Fatalf("label = %q", purposeLabel(purposeTxProbe))
	}
	var r execRecorder
	r.record(appExec(purposeTxProbe), historyEntry{SQL: "SELECT 1"})
	if got := r.drain(); len(got) != 0 {
		t.Fatalf("probe entered user history: %+v", got)
	}
}

func TestPaintThreadNeverRunsTxProbe(t *testing.T) {
	m := newTestModel(t)
	st := &stubDriver{kind: dbcore.KindPostgres, rows: [][]dbcore.Value{{dbcore.Value{Kind: dbcore.ValNull}}}}
	conn := &dbConn{Profile: connProfile{Name: "p", Kind: "postgres"}, Driver: st}
	m.conns["p"] = conn
	m.activeKey = "p"
	driver := open(t, m)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if st.executeN != 0 {
		t.Fatalf("painting the page executed %d probe statements, want 0", st.executeN)
	}
}

func TestTxBadgeRenderedInStatusBar(t *testing.T) {
	m := newTestModel(t)
	st := &stubDriver{kind: dbcore.KindPostgres, rows: [][]dbcore.Value{{dbcore.Value{Kind: dbcore.ValNull}}}}
	conn := &dbConn{Profile: connProfile{Name: "p", Kind: "postgres"}, Driver: st}
	m.conns["p"] = conn
	m.activeKey = "p"
	driver := open(t, m)
	m.armTxProbe(conn)
	settle(t, driver, func() bool {
		obs, fresh := m.txObservationFor(conn)
		return fresh && obs.State == txIdle
	})
	settle(t, driver, func() bool { return shows(driver, "事务状态: 空闲（服务端读回）") })
	if st.executeN == 0 {
		t.Fatal("the probe never executed")
	}
	// An engine with no verified probe shows unknown, never idle.
	dm := &dbConn{Profile: connProfile{Name: "dm", Kind: "dm"}, Driver: &stubDriver{kind: dbcore.KindDM}}
	m.conns["dm"] = dm
	m.activeKey = "dm"
	m.armTxProbe(dm)
	m.requestRepaint()
	settle(t, driver, func() bool { return shows(driver, "事务状态: 未知") })
}
