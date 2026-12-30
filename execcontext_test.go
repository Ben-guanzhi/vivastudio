package main

// execcontext_test.go — Stage 2.1 gate: user statements are recorded, internal
// statements are not, and the purpose rides the effect key rather than a model
// boolean that could be left armed by a cancelled run.

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestExecContextDefaultsToInternal(t *testing.T) {
	ec := ExecContextFrom(context.Background())
	if ec.By != "app" || ec.Purpose != purposeInternal {
		t.Fatalf("default exec context = %+v, want app/internal", ec)
	}
	want := appExec(purposeCatalog)
	got := ExecContextFrom(WithExecContext(context.Background(), want))
	if got != want {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	if userExec().Purpose != purposeUser || userExec().By != "user" {
		t.Fatal("userExec must be user/user")
	}
}

func TestExecRecorderFiltersByPurpose(t *testing.T) {
	var r execRecorder
	e := historyEntry{At: time.Now(), Conn: "c", SQL: "SELECT 1"}
	for _, ec := range []execContext{
		appExec(purposeCatalog), appExec(purposeSession), appExec(purposeMonitor),
		appExec(purposeSync), appExec(purposeExport), appExec(purposeInternal),
	} {
		r.record(ec, e)
	}
	if got := r.drain(); len(got) != 0 {
		t.Fatalf("internal purposes entered history: %+v", got)
	}
	r.record(userExec(), e)
	got := r.drain()
	if len(got) != 1 || got[0].SQL != "SELECT 1" {
		t.Fatalf("user statement not recorded: %+v", got)
	}
	if again := r.drain(); len(again) != 0 {
		t.Fatalf("drain did not clear: %+v", again)
	}
}

func TestUserQueryKeyCarriesUserPurpose(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "dev", Kind: "sqlite"}}
	m.activeKey, m.conns = "dev", map[string]*dbConn{"dev": conn}
	// Arming a user run must both record the statement and stamp the key so
	// the recorded entry belongs to that exact run.
	m.startRun("SELECT 1", "")
	if m.qKey.ec != userExec() {
		t.Fatalf("queryKey.ec = %+v, want user/user", m.qKey.ec)
	}
	ec := ExecContextFrom(WithExecContext(context.Background(), m.qKey.ec))
	if ec.By != "user" || ec.Purpose != purposeUser {
		t.Fatalf("effect context = %+v, want user/user", ec)
	}
	if got := m.execRecorder.drain(); len(got) != 1 || got[0].SQL != "SELECT 1" || got[0].Conn != "dev" {
		t.Fatalf("recorded = %+v, want one dev/SELECT 1 entry", got)
	}
	// Cancelling/superseding leaves no stale armed flag: the recorder is empty
	// until the next run, and internal work never enters history.
	m.execRecorder.record(appExec(purposeCatalog), historyEntry{Conn: "dev", SQL: "SELECT * FROM sqlite_master"})
	if got := m.execRecorder.drain(); len(got) != 0 {
		t.Fatalf("internal catalog statement entered recorder: %+v", got)
	}
}

// ExecContextFrom's first runtime consumer: the running-query panel shows the
// purpose read back from the effect worker's context, not a hardcoded flag.
func TestRunningQueryPanelShowsExecPurpose(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Name = "purpose"
	m.editing.File = filepath.Join(dir, "purpose.db")
	clickName(t, driver, "保存并连接")
	settle(t, driver, func() bool { return m.activeConn() != nil })

	m.running = true
	m.beginRun(m.activeConn(), "SELECT 1")
	m.setRunPurpose(ExecContextFrom(WithExecContext(context.Background(), userExec())).Purpose)
	m.requestRepaint()
	settle(t, driver, func() bool { return shows(driver, "用户查询") })

	// Browse reads declare their own purpose through the same channel.
	m.setRunPurpose(appExec(purposeBrowse).Purpose)
	m.requestRepaint()
	settle(t, driver, func() bool { return shows(driver, "目录浏览") })

	m.endRun()
	if m.getRunPurpose() != "" {
		t.Fatal("endRun left a stale run purpose")
	}
}

func TestPurposeLabelsCoverAllDeclaredPurposes(t *testing.T) {
	for _, p := range []execPurpose{
		purposeUser, purposeCatalog, purposeSession, purposeMonitor, purposeSync,
		purposeExport, purposeImport, purposeBrowse, purposePlan, purposeSearch,
		purposeDesign, purposeTx, purposeTxProbe, purposeInternal,
	} {
		if label := purposeLabel(p); label == "" {
			t.Errorf("purpose %q has no label", p)
		}
	}
	if purposeLabel("not-a-purpose") != "内部查询" {
		t.Fatal("unknown purpose must fail closed to a generic internal label")
	}
}

func TestHistoryOnlyReceivesUserStatements(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "dev", Kind: "sqlite"}}
	m.activeKey, m.conns = "dev", map[string]*dbConn{"dev": conn}
	m.history.append(historyEntry{At: time.Now(), Conn: "dev", SQL: "SELECT 0"})
	m.startRun("SELECT 1", "")
	m.execRecorder.record(appExec(purposeCatalog), historyEntry{Conn: "dev", SQL: "SELECT * FROM pg_class"})
	for _, e := range m.execRecorder.drain() {
		m.history.append(e)
	}
	got := m.history.recent(10)
	if len(got) != 2 {
		t.Fatalf("history has %d entries, want 2 (user only)", len(got))
	}
	if got[0].SQL != "SELECT 1" || got[1].SQL != "SELECT 0" {
		t.Fatalf("history = %+v", got)
	}
}
