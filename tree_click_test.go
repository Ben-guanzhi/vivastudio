package main

// tree_click_test.go — a click on an object tree row must open that object.
//
// This test FAILED before the hit-shadowing fix: the row content declared its
// own hit (the context-menu target), and pointer resolution takes the last hit
// declared within a layer, so the content hit shadowed the Tree's row hit for
// the whole content area — no hover highlight, and a click resolved to the
// content's id, never to the row's. Every table and view row was dead to the
// pointer (schema and column rows, which declare no content hit, kept working);
// the data tab only ever showed a table because the app re-opens the last
// browsed table on connect. The framework now re-declares the row's hit after
// the content and hands the content the row's Box for its context menu, so one
// identity serves hover, click, selection and the right-click menu.
//
// Driven through the REAL page with the headless driver: click the row, then
// require the view's rows on the data tab.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestTreeClickOpensView(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	dbFile := filepath.Join(dir, "click.db")

	// A real file with a table and a view over it, so the click has something
	// to actually browse.
	ctx := context.Background()
	conn, err := openConnection(ctx, connProfile{
		Name: "v", Kind: builtInKind, File: dbFile}, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	m.conns["v"] = conn
	m.activeKey = "v"
	if _, _, err := conn.runScript(ctx,
		"CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT);"+
			" INSERT INTO notes (body) VALUES ('first'), ('second');"+
			" CREATE VIEW notes_v AS SELECT id, body FROM notes"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Load the catalog through the real effect and rebuild the tree from it.
	m.startLoad()
	settle(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	if m.schemaErr != "" {
		t.Fatalf("catalog: %s", m.schemaErr)
	}
	m.tree.expandAll()
	m.tree.rebuild(m.schemas, m.catalogVersion)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}

	// The row's accessible name is treeRowLabel's, which the row hit carries
	// now that the row Box owns the identity.
	clickName(t, driver, "notes_v (视图)")
	settle(t, driver, func() bool {
		return !m.browsing && m.browseData != nil && m.browseTable == "notes_v"
	})
	if m.tab != tabData {
		t.Fatalf("the click left tab %v, want the data tab", m.tab)
	}
	if m.browseTable != "notes_v" {
		t.Fatalf("clicked the view but browsing %q", m.browseTable)
	}
	if m.browseData == nil || len(m.browseData.Rows) != 2 {
		t.Fatalf("the view did not browse its rows: %+v / err %q", m.browseData, m.browseErr)
	}
}

// Clicking a TABLE row routes the same way — and the previously selected row
// gives up the selection highlight, which is the state the user reads.
func TestTreeClickMovesSelection(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	ctx := context.Background()
	conn, err := openConnection(ctx, connProfile{
		Name: "v", Kind: builtInKind, File: filepath.Join(dir, "sel.db")}, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	m.conns["v"] = conn
	m.activeKey = "v"
	if _, _, err := conn.runScript(ctx,
		"CREATE TABLE one (id INTEGER); CREATE TABLE two (id INTEGER)"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m.startLoad()
	settle(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	m.tree.expandAll()
	m.tree.rebuild(m.schemas, m.catalogVersion)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}

	// Open "one" by a direct click on its row; the tree must name it selected.
	clickName(t, driver, "one (表)")
	settle(t, driver, func() bool { return !m.browsing && m.browseTable == "one" })
	if m.treeNode(rowIndexOfTable(m, "one")).Selected != true {
		t.Fatal("the clicked row is not marked selected")
	}
	// A row that is not browsed must not claim the selection.
	if m.treeNode(rowIndexOfTable(m, "two")).Selected {
		t.Fatal("an unclicked row claims the selection")
	}
}

func rowIndexOfTable(m *model, table string) int {
	for i, r := range m.tree.rows {
		if r.Table == table && (r.Kind == treeTable || r.Kind == treeView) {
			return i
		}
	}
	return -1
}

// The right-click menu moved with the fix: it used to bind to a hit the row's
// content declared for it, and now binds to the row Box itself. A secondary
// press on the row must still open the menu, and its actions must still work.
func TestTreeRightClickOpensMenu(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)
	ctx := context.Background()
	conn, err := openConnection(ctx, connProfile{
		Name: "v", Kind: builtInKind, File: filepath.Join(dir, "menu.db")}, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	m.conns["v"] = conn
	m.activeKey = "v"
	if _, _, err := conn.runScript(ctx,
		"CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT);"+
			" INSERT INTO notes (body) VALUES ('first')"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m.startLoad()
	settle(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	m.tree.expandAll()
	m.tree.rebuild(m.schemas, m.catalogVersion)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}

	// Right-click the table's row: the menu must open and offer the actions.
	hit := namedHit(t, driver, "notes (表)")
	if err := driver.ClickButton(hit.X+hit.Width/2, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint after right click: %v", err)
	}
	if !shows(driver, "打开数据") {
		t.Fatal("the right-click menu did not open")
	}
	// Its action opens the table like a left click does.
	clickName(t, driver, "打开数据")
	settle(t, driver, func() bool { return !m.browsing && m.browseTable == "notes" })
	if m.browseData == nil || len(m.browseData.Rows) != 1 {
		t.Fatalf("the menu's action did not browse: %+v / err %q", m.browseData, m.browseErr)
	}
}

func namedHit(t *testing.T, driver *app.Driver, name string) gfx.Rect {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name {
			return hit.Bounds
		}
	}
	t.Fatalf("no control named %q on screen", name)
	return gfx.Rect{}
}
