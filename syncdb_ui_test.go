package main

// syncdb_ui_test.go — the sync wizard's decisions. The copy itself has live
// tests; what matters here is which run the wizard is allowed to start:
// a connected non-read-only target, at least one ticked table, and a whole
// database write confirmed before it happens.

import (
	"strings"
	"testing"
)

func syncWizardModel(t *testing.T) *model {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{Schema: "public", Name: "users", Type: "TABLE"},
			{Schema: "public", Name: "orders", Type: "TABLE"},
			{Schema: "public", Name: "v_active", Type: "VIEW"},
		},
	}}
	return m
}

func TestSyncWizardSkipsViews(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	if m.syncRows != 2 {
		t.Fatalf("data objects = %d, want 2 (a view has no rows of its own)", m.syncRows)
	}
	plans := m.syncPlansForSelection()
	for _, p := range plans {
		if p.Table == "v_active" {
			t.Fatal("a view was queued for copy")
		}
	}
	// Tables are pre-ticked: syncing means "the whole database" by default.
	if m.syncSelectionCount() != 2 {
		t.Fatalf("selection = %d", m.syncSelectionCount())
	}
}

func TestSyncWizardToggleAll(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	m.toggleAllSyncTables(false)
	if m.syncSelectionCount() != 0 {
		t.Fatal("clearing the selection left tables ticked")
	}
	m.toggleAllSyncTables(true)
	if m.syncSelectionCount() != 2 {
		t.Fatal("select-all did not restore the selection")
	}
}

func TestSyncWizardRefusesWithoutTarget(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	m.syncDstConn = ""
	m.armSync()
	if m.syncRunning {
		t.Fatal("a run started with no target")
	}
	if m.syncErr == "" {
		t.Fatal("the refusal carried no reason")
	}
}

func TestSyncWizardRefusesSameConnection(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	m.syncDstConn = "nw"
	m.armSync()
	if m.syncRunning {
		t.Fatal("a self-sync started")
	}
}

func TestSyncWizardRefusesReadOnlyTarget(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	src, dst := openLiveConn(t), openLiveConn(t)
	m.conns["nw"], m.conns["dst"] = src, dst
	// A read-only target refuses writes at the connection layer; the wizard
	// must say so before starting a run that would fail halfway.
	dst.readOnly = true
	m.syncDstConn = "dst"
	m.syncConfirmed = true
	m.armSync()
	if m.syncRunning {
		t.Fatal("a run started against a read-only target")
	}
	if !strings.Contains(m.syncErr, "只读") {
		t.Fatalf("the refusal is not the read-only one: %q", m.syncErr)
	}
}

func TestSyncWizardNeedsTwoClicks(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	// Both connections must be live: the wizard reads them from the map, and
	// a missing source is refused before confirmation is ever reached.
	src := openLiveConn(t)
	dst := openLiveConn(t)
	m.conns["nw"] = src
	m.conns["dst"] = dst
	m.syncDstConn = "dst"

	// First press: confirm, do not write.
	m.armSync()
	if m.syncRunning {
		t.Fatal("a whole-database write started without confirmation")
	}
	if !m.syncConfirmed {
		t.Fatal("the first press did not arm the confirmation")
	}
	if m.syncErr == "" {
		t.Fatal("the confirmation carried no message")
	}
	// Second press: run.
	m.armSync()
	if !m.syncRunning {
		t.Fatal("the confirmed press did not start the run")
	}
	if m.syncKey.gen == 0 || m.syncKey.src == nil || m.syncKey.dst == nil {
		t.Fatalf("the key is incomplete: %+v", m.syncKey)
	}
}

func TestSyncWizardRefusesEmptySelection(t *testing.T) {
	m := syncWizardModel(t)
	m.openSyncWizard("nw")
	m.toggleAllSyncTables(false)
	src, dst := openLiveConn(t), openLiveConn(t)
	m.conns["nw"], m.conns["dst"] = src, dst
	m.syncDstConn = "dst"
	m.syncConfirmed = true
	m.armSync()
	if m.syncRunning {
		t.Fatal("a run started with no table selected")
	}
	if !strings.Contains(m.syncErr, "勾选") {
		t.Fatalf("the refusal is not the empty-selection one: %q", m.syncErr)
	}
}

func TestSyncKeyRoundTrip(t *testing.T) {
	key := syncTableKey("public", "users")
	if key != "public\x00users" {
		t.Fatalf("key = %q", key)
	}
	if !syncIsDataObject("BASE TABLE") || !syncIsDataObject("") {
		t.Fatal("an ordinary table was rejected")
	}
	if syncIsDataObject("VIEW") || syncIsDataObject("SYNONYM") {
		t.Fatal("a non-data object was accepted")
	}
}
