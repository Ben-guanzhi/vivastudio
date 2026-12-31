package main

import (
	"path/filepath"
	"testing"
)

// TestSharedRunLandsOnOriginatingConsole pins the cross-console result slot
// for the shared-connection path (Single mode): a run started in console A
// lands in A's slot even if the user switched to console B before it
// finished, and never paints over B's pane.
func TestSharedRunLandsOnOriginatingConsole(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	m.editOpen = true
	m.editing = connProfile{Kind: builtInKind, Name: "slot", File: filepath.Join(dir, "slot.db")}
	m.saveAndConnect()
	settle(t, driver, func() bool { return m.activeConn() != nil })
	m.toggleSessionMode() // Multi -> Single: shared container path
	con0 := m.activeConsole()
	if con0.effectiveMode() != sessionModeSingle {
		t.Fatalf("mode = %q", con0.effectiveMode())
	}
	id0 := con0.sessionID

	m.query.SetText("SELECT 42 AS answer")
	m.runEditor()
	if m.qKey.consoleID != id0 || !con0.running || !m.running {
		t.Fatalf("shared run not keyed/running on its console: key=%+v running=%v/%v", m.qKey, con0.running, m.running)
	}
	m.newConsole()
	settle(t, driver, func() bool { return !m.consoles[0].running && m.consoles[0].result != nil })
	c0 := m.consoles[0]
	if c0.result == nil || len(c0.result.Rows) != 1 {
		t.Fatalf("originating console lost its result: %+v", c0.result)
	}
	if m.consoles[1].result != nil || m.result != nil || m.runErr != "" {
		t.Fatalf("shared run leaked into the active console: pane=%+v other=%+v err=%q", m.result, m.consoles[1].result, m.runErr)
	}
	m.loadConsole(0)
	if m.result == nil || len(m.result.Rows) != 1 || m.result.Rows[0][0] != "42" {
		t.Fatalf("switching back did not show the result: %+v", m.result)
	}
}
