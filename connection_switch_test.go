package main

// connection_switch_test.go — switching the active connection must clear the
// previous connection's catalog and data and load the new one's. The picker
// used to write m.activeKey directly with no side effect: the tree kept the
// old connection's tables, so a click on one browsed it on the NEW connection
// and silently found nothing — a click that appeared to do nothing.

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSwitchConnectionReloadsCatalog(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	ctx := context.Background()

	// Two real SQLite files, each with its own table.
	mk := func(name, table string) *dbConn {
		conn, err := openConnection(ctx, connProfile{
			Name: name, Kind: builtInKind, File: filepath.Join(dir, name+".db")}, "", "", "")
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		t.Cleanup(func() { conn.Close() })
		if _, _, err := conn.runScript(ctx, "CREATE TABLE "+table+" (id INTEGER)"); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
		return conn
	}
	a := mk("a", "alpha")
	b := mk("b", "beta")
	m.conns["a"], m.conns["b"] = a, b
	m.activeKey = "a"

	// Load a's catalog through the real effect, then browse one of its tables.
	m.startLoad()
	settle(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	if m.schemaErr != "" {
		t.Fatalf("a catalog: %s", m.schemaErr)
	}
	m.tree.expandAll()
	m.tree.rebuild(m.schemas, m.catalogVersion)
	if !treeHasTable(m, "alpha") {
		t.Fatalf("a's tree has no alpha: %v", treeTableNames(m))
	}
	m.openTable("", "alpha")
	settle(t, driver, func() bool { return !m.browsing })

	// The user picks connection b in the toolbar's picker. The picker writes
	// activeKey itself; the switch path is what the toolbar calls after it.
	m.activeKey = "b"
	m.switchConnection("b")

	if m.browseTable != "" || m.browseData != nil {
		t.Fatalf("a's browse survived the switch: %q / %v", m.browseTable, m.browseData != nil)
	}
	if treeHasTable(m, "alpha") {
		t.Fatalf("a's tree row survived the switch: %v", treeTableNames(m))
	}
	settle(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	if m.schemaErr != "" {
		t.Fatalf("b catalog: %s", m.schemaErr)
	}
	m.tree.expandAll()
	m.tree.rebuild(m.schemas, m.catalogVersion)
	if !treeHasTable(m, "beta") {
		t.Fatalf("b's tree has no beta: %v", treeTableNames(m))
	}
	if treeHasTable(m, "alpha") {
		t.Fatalf("a's table still in b's tree: %v", treeTableNames(m))
	}
	// A click on b's table now browses b, not a.
	idx := -1
	for i, r := range m.tree.rows {
		if r.Table == "beta" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("beta is not in the tree")
	}
	act := m.treeChoice(idx)
	if act == nil {
		t.Fatal("clicking beta produced no action")
	}
	act()
	settle(t, driver, func() bool { return !m.browsing && m.browseData != nil })
	if m.browseTable != "beta" {
		t.Fatalf("browsing %q, want beta", m.browseTable)
	}
}

// A switch to a connection that is no longer live must do nothing rather than
// load a nil connection.
func TestSwitchConnectionIgnoresUnknown(t *testing.T) {
	m := newTestModel(t)
	m.activeKey = "ghost"
	m.switchConnection("ghost")
	if len(m.schemas) != 0 || m.loadKey.gen != 0 {
		t.Fatal("an unknown connection armed a catalog load")
	}
}

func treeHasTable(m *model, table string) bool {
	for _, r := range m.tree.rows {
		if r.Table == table && (r.Kind == treeTable || r.Kind == treeView) {
			return true
		}
	}
	return false
}

func treeTableNames(m *model) []string {
	var out []string
	for _, r := range m.tree.rows {
		if r.Kind == treeTable || r.Kind == treeView {
			out = append(out, r.Table)
		}
	}
	return out
}
