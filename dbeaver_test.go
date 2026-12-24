package main

// dbeaver_test.go — the DBeaver-parity behaviors: the multi-console editor
// and the navigator's lazy column load.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestConsolesSwitchAndKeepText(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)

	// Console 1 holds text; opening a second leaves it intact.
	m.query.SetText("SELECT 1 FROM a")
	m.newConsole()
	if m.consoleIdx != 1 {
		t.Fatalf("after new: idx=%d", m.consoleIdx)
	}
	if got := m.query.Text(); got != "" {
		t.Fatalf("new console not empty: %q", got)
	}
	m.query.SetText("SELECT 2 FROM b")
	m.loadConsole(0)
	if got := m.query.Text(); got != "SELECT 1 FROM a" {
		t.Fatalf("console 1 lost its text: %q", got)
	}
	m.loadConsole(1)
	if got := m.query.Text(); got != "SELECT 2 FROM b" {
		t.Fatalf("console 2 lost its text: %q", got)
	}
	_ = driver
}

func TestConsolesNextPrevCycle(t *testing.T) {
	m := newTestModel(t)
	m.consoles = []sqlConsole{{Text: "a"}, {Text: "b"}, {Text: "c"}}
	m.consoleIdx = 0
	m.nextConsole()
	if m.consoleIdx != 1 {
		t.Fatalf("next: idx=%d", m.consoleIdx)
	}
	m.prevConsole()
	if m.consoleIdx != 0 {
		t.Fatalf("prev: idx=%d", m.consoleIdx)
	}
	// Wrapping.
	m.prevConsole()
	if m.consoleIdx != 2 {
		t.Fatalf("prev from 0 wraps: idx=%d", m.consoleIdx)
	}
	m.nextConsole()
	if m.consoleIdx != 0 {
		t.Fatalf("next from last wraps: idx=%d", m.consoleIdx)
	}
}

func TestConsolesCloseFallsBackToOne(t *testing.T) {
	m := newTestModel(t)
	m.consoles = []sqlConsole{{Text: "a"}, {Text: "b"}}
	m.consoleIdx = 1
	m.closeConsole()
	if len(m.consoles) != 1 || m.consoleIdx != 0 {
		t.Fatalf("after close: %d consoles idx=%d", len(m.consoles), m.consoleIdx)
	}
	if got := m.query.Text(); got != "a" {
		t.Fatalf("editor shows %q", got)
	}
	// Closing the last leaves one empty console — DBeaver's behavior.
	m.closeConsole()
	if len(m.consoles) != 1 {
		t.Fatalf("closing last: %d consoles", len(m.consoles))
	}
	if got := m.query.Text(); got != "" {
		t.Fatalf("fresh console not empty: %q", got)
	}
}

func TestConsolesRenderedInTabStrip(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.newConsole()
	m.newConsole()
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	for _, want := range []string{"SQL 1", "SQL 2", "SQL 3"} {
		if !shows(driver, want) {
			t.Fatalf("strip does not show %q", want)
		}
	}
}

func TestTreeColumnLazyLoadFlow(t *testing.T) {
	// Opening a table's branch (a) asks for columns when not loaded, (b)
	// remembers the open state across the fetch, (c) shows them once they
	// land in the catalog.
	m := newTestModel(t)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{
		{Name: "users", Type: "table"},
	}}}
	m.catalogVersion++
	m.tree.rebuild(m.schemas, m.catalogVersion)
	// The user opens the schema branch first, then the table's.
	m.tree.toggle("main")
	m.tree.rebuild(m.schemas, m.catalogVersion)

	m.toggleTableColumns("main", "users")
	// The branch is open and the fetch is armed.
	if !m.tree.tablesOpen["main\x00users"] {
		t.Fatal("branch not marked open")
	}
	if !m.colsLoading {
		t.Fatal("column fetch not armed")
	}

	// The result lands: the tree shows the columns.
	m.cols.Take() // nothing pending — the adopt path runs in paint; simulate:
	m.tree.setTableColumns(m.schemas, "main", "users", []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "email", Type: "TEXT"},
	}, m.catalogVersion)
	found := 0
	for _, r := range m.tree.rows {
		if r.Kind == treeColumn {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("columns shown = %d, want 2 (rows %+v)", found, m.tree.rows)
	}
	// Re-toggle closes; the second open must NOT re-arm the fetch (cached).
	m.toggleTableColumns("main", "users")
	if m.tree.tablesOpen["main\x00users"] {
		t.Fatal("branch still open after close")
	}
	m.colsLoading = false
	m.toggleTableColumns("main", "users")
	if m.colsLoading {
		t.Fatal("cached columns re-fetched")
	}
}

func TestTreeColumnRowContent(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{
		Name: "users", Type: "table",
		Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}},
	}}}}
	m.tree.tablesOpen = map[string]bool{"main\x00users": true}
	m.tree.open = map[string]bool{"main": true} // the schema branch is open too
	m.catalogVersion++
	m.tree.rebuild(m.schemas, m.catalogVersion)

	var colRow *treeRow
	for i := range m.tree.rows {
		if m.tree.rows[i].Kind == treeColumn {
			colRow = &m.tree.rows[i]
		}
	}
	if colRow == nil {
		t.Fatal("no column row")
	}
	label := treeRowLabel(*colRow)
	if !strings.Contains(label, "id") || !strings.Contains(label, "INTEGER") {
		t.Fatalf("column label = %q", label)
	}
}

func TestResultGridSort(t *testing.T) {
	// The result grid's header sort is a client-side view of the in-memory
	// rows: numeric columns order by value (not text), NULLs land last, and
	// the sort is stable.
	var st ui.TableState
	rows := [][]string{
		{"3", "banana"},
		{"10", "apple"},
		{NULLMark, "cherry"},
		{"2", "date"},
	}
	cols := []string{"n", "word"}

	// Ascending by the numeric column: 2, 3, 10, NULL last — "10" sorts by
	// value, not by text ("10" < "2" as text).
	st.SortBy(0)
	got := sortRows(rows, cols, &st)
	if got[0][0] != "2" || got[1][0] != "3" || got[2][0] != "10" {
		t.Fatalf("numeric asc = %v %v %v", got[0][0], got[1][0], got[2][0])
	}
	if got[3][0] != NULLMark {
		t.Fatalf("null not last: %v", got[3][0])
	}

	// Descending flips the numbers, keeps NULL last.
	st.SortBy(0) // second click: descending
	got = sortRows(rows, cols, &st)
	if got[0][0] != "10" || got[1][0] != "3" || got[2][0] != "2" {
		t.Fatalf("numeric desc = %v %v %v", got[0][0], got[1][0], got[2][0])
	}
	if got[3][0] != NULLMark {
		t.Fatalf("null not last in desc: %v", got[3][0])
	}

	// Text column sorts lexicographically.
	st.SortBy(1)
	got = sortRows(rows, cols, &st)
	if got[0][1] != "apple" || got[3][1] != "date" {
		t.Fatalf("text sort = %v .. %v", got[0][1], got[3][1])
	}

	// The input rows are not mutated: sorting is a view.
	if rows[0][0] != "3" {
		t.Fatalf("input rows reordered in place: %v", rows[0][0])
	}
}

func TestResultGridSortResetsWithNewResult(t *testing.T) {
	// A fresh TableState (what a new result gets when the model re-creates
	// it) starts unsorted: the sort belongs to one result's view.
	var st ui.TableState
	if _, _, ok := st.Sort(); ok {
		t.Fatal("fresh state already sorted")
	}
}

func TestMarkdownExportEscapesAndRendersNull(t *testing.T) {
	res := &resultView{
		Columns: []string{"name", "note"},
		Rows: [][]string{
			{"alice", "multi\nline"},
			{NULLMark, "pipe|value"},
		},
	}
	got := string(markdownOf(res))
	// Header + separator + two rows.
	if !strings.Contains(got, "| name | note |") {
		t.Fatalf("header wrong: %q", got)
	}
	if !strings.Contains(got, "| --- | --- |") {
		t.Fatalf("separator wrong: %q", got)
	}
	if !strings.Contains(got, "multi line") {
		t.Fatalf("newline not flattened: %q", got)
	}
	if !strings.Contains(got, "pipe\\|value") {
		t.Fatalf("pipe not escaped: %q", got)
	}
	if !strings.Contains(got, "`NULL`") {
		t.Fatalf("null not marked: %q", got)
	}
}

func TestGenerateSQLWithColumns(t *testing.T) {
	// Generate SQL writes statement skeletons into a NEW console, using the
	// navigator's columns when they are loaded.
	m := newTestModel(t)
	driver := open(t, m)
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{
		Name: "users", Type: "table",
		Columns: []dbcore.ColumnInfo{
			{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
			{Name: "email", Type: "TEXT"},
		},
	}}}}

	m.generateSQL(genSelect, "main", "users")
	got := m.query.Text()
	for _, want := range []string{"SELECT id, email", "FROM users", "LIMIT 100"} {
		if !strings.Contains(got, want) {
			t.Fatalf("select skeleton missing %q: %q", want, got)
		}
	}
	if m.consoleIdx != 1 || len(m.consoles) != 2 {
		t.Fatalf("generate did not open a new console: idx=%d n=%d", m.consoleIdx, len(m.consoles))
	}

	m.generateSQL(genInsert, "main", "users")
	got = m.query.Text()
	if !strings.Contains(got, "INSERT INTO users (id, email)") || !strings.Contains(got, "VALUES (?, ?)") {
		t.Fatalf("insert skeleton: %q", got)
	}

	m.generateSQL(genUpdate, "main", "users")
	got = m.query.Text()
	if !strings.Contains(got, "SET id = ?, email = ?") || !strings.Contains(got, "WHERE id = ?") {
		t.Fatalf("update skeleton (PK as the WHERE): %q", got)
	}

	m.generateSQL(genDelete, "main", "users")
	got = m.query.Text()
	if !strings.Contains(got, "DELETE FROM users") || !strings.Contains(got, "WHERE id = ?") {
		t.Fatalf("delete skeleton: %q", got)
	}
	_ = driver
}

func TestGenerateSQLWithoutColumns(t *testing.T) {
	// Columns not loaded (the catalog pass is lazy): the skeleton still
	// lands, with placeholders instead of names.
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{Name: "big", Type: "table"}}}}
	m.generateSQL(genInsert, "main", "big")
	got := m.query.Text()
	if !strings.Contains(got, "INSERT INTO big (column, ...)") {
		t.Fatalf("lazy insert skeleton: %q", got)
	}
}

func TestBrowseColumnFilterArmsServerSideFilter(t *testing.T) {
	// The data tab's column filter rides the browseKey: page 1 restarts with
	// the filter columns, so the server pages the filtered set.
	m := newTestModel(t)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.browseColFilter = "email"
	m.browseColValue = "alice"
	m.startBrowse("", "users", 1)
	if m.bKey.filterCol != "email" || m.bKey.filterValue != "alice" {
		t.Fatalf("key lost the filter: %+v", m.bKey)
	}
	// Clearing both empties the filter (browsing resets first, as one paint
	// cycle would have adopted the previous request).
	m.browsing = false
	m.browseColFilter, m.browseColValue = "", ""
	m.startBrowse("", "users", 1)
	if m.bKey.filterCol != "" || m.bKey.filterValue != "" {
		t.Fatalf("cleared filter still set: %+v", m.bKey)
	}
}

func TestBrowseColumnFilterRendersWithColumns(t *testing.T) {
	// The filter row renders once data is present (its Select offers the
	// columns); with no data yet it is skipped — a nil deref there killed the
	// whole flow test once, so this is the regression for it.
	m := newTestModel(t)
	driver := open(t, m)
	m.browseSchema, m.browseTable = "main", "users"
	m.browseData = &resultView{Columns: []string{"id", "email"}, Rows: [][]string{{"1", "a@x.io"}}}
	m.tab = tabData
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint with filter row: %v", err)
	}
	if !shows(driver, "过滤列") {
		t.Fatal("the filter row is missing")
	}
	if !shows(driver, "应用") {
		t.Fatal("the apply button is missing")
	}
	// No data: the pane still paints (the filter row is skipped).
	m.browseData = nil
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint without data: %v", err)
	}
}

func TestInlineCellEditBuildsGuardedUpdate(t *testing.T) {
	// The inline editor commits one UPDATE keyed by the primary key, through
	// the editor's own path (executeNow: the guard sees it, history records).
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.browseSchema, m.browseTable = "main", "users"
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{
		Name: "users", Type: "table",
		Columns: []dbcore.ColumnInfo{
			{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
			{Name: "email", Type: "TEXT"},
		},
	}}}}
	m.catalogVersion++
	m.browseData = &resultView{
		Columns: []string{"id", "email"},
		Rows:    [][]string{{"7", "old@x.io"}},
	}

	// Open the editor on row 0, column email, change the value, commit.
	m.editCol = 1
	m.browseGrid.Select(0)
	m.editCell()
	if !m.editOpenCell {
		t.Fatal("the editor did not open")
	}
	m.editValue = "new@x.io"
	m.commitCellEdit()
	if m.editOpenCell {
		t.Fatal("the editor did not close")
	}
	// The statement went through the bound path: the run carries the review
	// text in sql (what the guard, history and the panel show) and the
	// parameterized payload in bound (what executes). The key now renders by
	// its DECLARED type — INTEGER binds a number, which is what PostgreSQL
	// requires (the old code quoted every key as text, and `integer = text`
	// is an error there).
	if m.lastExecutedSQL == "" {
		t.Fatal("no statement armed")
	}
	for _, want := range []string{`UPDATE "users"`, `SET "email" = 'new@x.io'`, `WHERE "id" = 7`} {
		if !strings.Contains(m.lastExecutedSQL, want) {
			t.Fatalf("UPDATE missing %q: %q", want, m.lastExecutedSQL)
		}
	}
	runStmts := decodeBound(m.qKey.bound)
	if len(runStmts) != 1 || !strings.Contains(runStmts[0].SQL, `SET "email" = ? WHERE "id" = ?`) {
		t.Fatalf("the executed payload is not parameterized: %q", m.qKey.bound)
	}
	// The executed STATEMENT carries no user bytes; the value lives only in
	// the args list beside it (which is what binding means).
	if len(runStmts) != 1 || len(runStmts[0].Args) != 2 {
		t.Fatalf("bound payload shape wrong: %+v", runStmts)
	}
	if strings.Contains(runStmts[0].SQL, "new@x.io") {
		t.Fatalf("the executed statement carries a value, not a parameter: %q", runStmts[0].SQL)
	}
	if runStmts[0].Args[0].S != "new@x.io" || runStmts[0].Args[1].I != 7 {
		t.Fatalf("values not bound verbatim: %+v", runStmts[0].Args)
	}
	_ = driver
}

func TestInlineCellEditRefusesWithoutKey(t *testing.T) {
	// A table whose columns the navigator has not loaded (no PK known) or
	// whose browsed columns lack the key: the edit is refused with a clear
	// message, not a blind UPDATE.
	m := newTestModel(t)
	m.browseSchema, m.browseTable = "main", "wide"
	m.browseData = &resultView{
		Columns: []string{"email"},
		Rows:    [][]string{{"a@x.io"}},
	}
	m.editCol = 0
	m.browseGrid.Select(0)
	m.editCell()
	m.editValue = "changed"
	m.commitCellEdit()
	// No write was armed: the run stays idle and an error toast explains.
	if m.running {
		t.Fatal("an UPDATE ran without a key")
	}
	if m.runErr != "" {
		t.Fatalf("unexpected error: %q", m.runErr)
	}
}

func TestEditCellGuardRefusesNoWhere(t *testing.T) {
	// The cell UPDATE carries a WHERE, so even the strictest guard (refuse
	// WHERE-less writes) lets it through untouched.
	stmt := "UPDATE users SET email = 'x@y.io'\nWHERE id = 1;"
	g := writeGuard{Level: guardRefuseNoWhere}
	if q := g.check(stmt); q != "" {
		t.Fatalf("guard blocked a keyed UPDATE: %q", q)
	}
}

func TestFoldersGroupAndCollapse(t *testing.T) {
	// Foldered profiles render under their folder's branch; the branch
	// collapses (its rows are then skipped by the top-level pass); ungrouped
	// profiles stay at the top level.
	m := newTestModel(t)
	driver := open(t, m)
	m.profiles = []connProfile{
		{Name: "loose", Kind: builtInKind},
		{Name: "prod-a", Kind: "mysql", Folder: "生产"},
		{Name: "prod-b", Kind: "mysql", Folder: "生产"},
		{Name: "dev", Kind: "sqlite", Folder: "开发"},
	}

	// The folder branch shows with its count; a collapsed folder hides its
	// members, and the loose profile is still there.
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	for _, want := range []string{"生产", "开发", "loose"} {
		if !shows(driver, want) {
			t.Fatalf("navigator missing %q", want)
		}
	}
	if shows(driver, "prod-a") {
		t.Fatal("a collapsed folder showed its member before expansion")
	}

	// Opening the folder reveals its members.
	m.toggleFolder("生产")
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint after open: %v", err)
	}
	if !shows(driver, "prod-a") || !shows(driver, "prod-b") {
		t.Fatal("an open folder did not show its members")
	}
}

func TestFoldersPersistInProfile(t *testing.T) {
	// The folder rides the profile's JSON and survives a round-trip.
	m := newTestModel(t)
	m.editing = connProfile{Name: "grouped", Kind: builtInKind, File: filepath.Join(t.TempDir(), "x.db"), Folder: "本地"}
	m.editIndex = -1
	m.saveAndConnect()
	defer func() { m.editOpen = false }()
	var saved *connProfile
	for i := range m.profiles {
		if m.profiles[i].Name == "grouped" {
			saved = &m.profiles[i]
		}
	}
	if saved == nil || saved.Folder != "本地" {
		t.Fatalf("folder not persisted: %+v", saved)
	}
}

func TestCopyResultAsClipboard(t *testing.T) {
	// 复制为 CSV/Markdown: the whole result lands on the clipboard through
	// the file serializers, no dialog, no file.
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"id", "note"},
		Rows:    [][]string{{"1", "a|b"}, {NULLMark, "x"}},
	}
	m.copyResultAs("md")
	text, err := app.ClipboardText()
	if err != nil {
		t.Fatalf("clipboard: %v", err)
	}
	if !strings.Contains(text, "| name not used") && !strings.HasPrefix(text, "| id | note |") {
		t.Fatalf("markdown shape wrong: %q", text)
	}
	if !strings.Contains(text, "a\\|b") || !strings.Contains(text, "`NULL`") {
		t.Fatalf("markdown escapes wrong: %q", text)
	}
	m.copyResultAs("csv")
	text, _ = app.ClipboardText()
	// NULL renders as the empty field (csvOf's documented semantics).
	if text != "id,note\n1,a|b\n,x\n" && text != "id,note\n1,a|b\n,x" {
		t.Fatalf("csv copy = %q", text)
	}
	// An empty result warns and writes nothing.
	m.result = &resultView{Columns: []string{"id"}, Rows: nil}
	m.copyResultAs("csv")
	text, _ = app.ClipboardText()
	if !strings.HasPrefix(text, "id,note") {
		t.Fatal("an empty result overwrote the clipboard")
	}
}

func TestGenerateInsertsFromBrowse(t *testing.T) {
	// 生成全部 INSERT: the browsed page's rows become a full INSERT script in
	// a NEW console; nothing is written to any database.
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.browseSchema, m.browseTable = "main", "users"
	m.browseData = &resultView{
		Columns: []string{"id", "email"},
		Rows:    [][]string{{"1", "a@x.io"}, {NULLMark, ""}},
	}
	m.generateInsertsFromBrowse("main", "users")
	got := m.query.Text()
	for _, want := range []string{
		// Identifiers are quoted with the catalog's own spelling (sqlexport.go):
		// no reserved-word list in the app is complete enough to quote only what
		// needs it, and quoting a name that needs none is harmless. This view was
		// hand-made without a connection, so it reads as the ANSI default.
		`INSERT INTO "users" ("id", "email")`,
		"VALUES ('1', 'a@x.io');",
		"VALUES (NULL, '');",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("script missing %q: %q", want, got)
		}
	}
	// It landed in a new console and switched to the editor.
	if m.tab != tabQuery || m.consoleIdx != 1 {
		t.Fatalf("tab=%v consoles=%d idx=%d", m.tab, len(m.consoles), m.consoleIdx)
	}
	// A table without loaded data warns and opens nothing.
	m2 := newTestModel(t)
	m2.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m2.activeKey = "c"
	m2.generateInsertsFromBrowse("main", "other")
	if m2.tab == tabQuery && m2.consoleIdx != 0 {
		t.Fatal("a data-less generate opened a console")
	}
	_ = driver
}

func TestReopenLastTableAfterConnect(t *testing.T) {
	// 打开上次浏览的表: noteBrowse records the table; reopenLastTable arms
	// the connect, and the deferred open rides the catalog landing.
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.noteBrowse("main", "users")
	if m.lastBrowse["c"].table != "users" {
		t.Fatalf("noteBrowse missed: %+v", m.lastBrowse)
	}
	m.activeKey = "" // simulate a fresh selection
	m.reopenLastTable("c")
	if m.pendingOpen.table != "users" {
		t.Fatalf("pendingOpen = %+v", m.pendingOpen)
	}
	// The connect adopt consumes it into deferredOpen, the catalog adopt
	// opens the table. Drive both adopts the way the paint does.
	m.conns["c"] = &dbConn{Profile: connProfile{Name: "c", Kind: builtInKind}}
	m.activeKey = "c"
	m.pendingOpen = lastTable{schema: "main", table: "users"}
	m.adopt()
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{Name: "users", Type: "table"}}}}
	m.catalogVersion++
	// The load effect is not armed in this hand-driven test; simulate its
	// landing path directly.
	m.deferredOpen = lastTable{schema: "main", table: "users"}
	m.openTable("main", "users")
	if m.tab != tabData || m.browseTable != "users" {
		t.Fatalf("open did not land: tab=%v table=%q", m.tab, m.browseTable)
	}
	_ = driver
}

func TestPagerShowsTotalPages(t *testing.T) {
	// With the server's count (TotalEst), the pager shows "第 X / 共约 N 页";
	// the page count rounds up, and a count-less browse keeps the plain form.
	m := newTestModel(t)
	driver := open(t, m)
	m.browseSchema, m.browseTable = "main", "users"
	m.tab = tabData
	// 250 rows over the 200-row page size: two pages.
	m.browsePage = 2
	m.browseData = &resultView{
		Columns:  []string{"id"},
		Rows:     [][]string{{"1"}},
		TotalEst: 250,
	}
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	if !shows(driver, "第 2 / 共约 2 页") {
		t.Fatal("the pager does not show the total-pages estimate")
	}
	// No count (the kernel refused or skipped it): the plain form.
	m.browseData.TotalEst = 0
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint 2: %v", err)
	}
	if shows(driver, "共约") {
		t.Fatal("a count-less browse shows a total estimate")
	}
}

func TestTestConnectionReportsWithoutSaving(t *testing.T) {
	// 测试连接 arms the probe with the form's parameters; the probe's outcome
	// lands as the dialog message and nothing is saved either way.
	m := newTestModel(t)
	driver := open(t, m)
	m.editOpen = true
	// The probe runs the real openConnection. A mysql profile cold-starts the
	// 109MB bundled plugin child before dialing — under full-suite load that
	// took past even a 15s settle (measured). Redis is built-in (in-process),
	// so the same "dead endpoint fails fast, dialog reports" claim is tested
	// without the child process: the assertion is about the probe's
	// reporting, not about which engine dials.
	m.editing = connProfile{Name: "probe-me", Kind: builtInKVKind, Host: "127.0.0.1", Port: 1, User: "x", Database: "d"}
	m.testConnection()
	if !m.testing {
		t.Fatal("the probe is not armed")
	}
	if m.testConnKey.profile.Name != "probe-me" {
		t.Fatalf("the probe carries the wrong profile: %+v", m.testConnKey.profile)
	}
	settleLong(t, driver, func() bool { return !m.testing })
	// Port 1 on localhost: refused fast in-process, and the dialog says so.
	if m.dialogErr == "" || !strings.Contains(m.dialogErr, "测试失败") {
		t.Fatalf("the failure did not land in the dialog: %q", m.dialogErr)
	}
	// Nothing was saved: the profile list is unchanged (isolated store).
	for _, p := range loadProfiles() {
		if p.Name == "probe-me" {
			t.Fatal("the probe saved a profile")
		}
	}
}

func TestSortThenCopyMatchesDisplayOrder(t *testing.T) {
	// The clipboard is process-wide: clear it so a stale value from an
	// earlier test cannot masquerade as this copy's result.
	_ = app.SetClipboardText("")
	// The integration the grid implies: sort the rows, then copy — the
	// clipboard order is the display order (sortRows is what both read).
	var st ui.TableState
	rows := [][]string{
		{"3", "c"},
		{"1", "a"},
		{"2", "b"},
	}
	st.SortBy(0)
	sorted := sortRows(rows, []string{"id", "w"}, &st)
	m := newTestModel(t)
	m.result = &resultView{Columns: []string{"id", "w"}, Rows: sorted}
	// No row selected: copyResult then takes the whole-grid branch, which
	// writes the header and every visible row in display order — exactly the
	// integration this test is about.
	m.queryGrid.Select(-1)
	m.cellCol = -1
	m.copyResult()
	text, err := app.ClipboardText()
	if err != nil {
		t.Fatalf("clipboard: %v", err)
	}
	want := "id\tw\n1\ta\n2\tb\n3\tc\n"
	if text != want {
		t.Fatalf("copy order = %q, want %q", text, want)
	}
}

func TestDragProfileIntoFolder(t *testing.T) {
	// The drop path: a connection dragged onto a folder moves it there and
	// persists; a second drop of the same profile on its own folder is a
	// no-op the accept callback already refuses.
	m := newTestModel(t)
	m_current = m
	m.idTree = &gfx.Tree{}
	m.profiles = []connProfile{
		{Name: "loose", Kind: builtInKind},
		{Name: "in", Kind: builtInKind, Folder: "生产"},
	}
	if found := func() bool {
		m.dropProfileIn("loose", "生产")
		for _, p := range m.profiles {
			if p.Name == "loose" && p.Folder == "生产" {
				return true
			}
		}
		return false
	}(); !found {
		t.Fatalf("the drop did not move the profile: %+v", m.profiles)
	}
	if !m.foldersOpen["生产"] {
		t.Fatal("the folder did not open to show what moved in")
	}
	// Persisted.
	for _, p := range loadProfiles() {
		if p.Name == "loose" && p.Folder != "生产" {
			t.Fatal("the move did not persist")
		}
	}
	// accept: the same folder refuses, another accepts.
	if m.canDropInto("loose", "生产") {
		t.Fatal("accept took a profile already in the folder")
	}
	if !m.canDropInto("loose", "开发") {
		t.Fatal("accept refused a legal move")
	}
	if m.canDropInto("", "生产") {
		t.Fatal("accept took an unknown source")
	}
	// The unknown profile does not move anything.
	m.dropProfileIn("ghost", "开发")
	if len(m.profiles) != 2 {
		t.Fatalf("a ghost drop mutated profiles: %+v", m.profiles)
	}
}

func TestThemeToggleFlipsAndPersists(t *testing.T) {
	// The toggle flips the theme the page paints through (in place — the
	// same pointer), flips the persisted flag, and the saved settings carry
	// the choice to the next launch.
	m := newTestModel(t)
	driver := open(t, m)
	before := *m.themePtr
	m.toggleTheme()
	if m.settings.DarkTheme != true {
		t.Fatal("dark flag not set")
	}
	if *m.themePtr == before {
		t.Fatal("the theme pointer did not change")
	}
	// The tree's theme cache follows (its row content reads it).
	if m.lastTheme == nil || *m.lastTheme != *m.themePtr {
		t.Fatal("the tree's theme cache did not follow")
	}
	// Toggle back: light again, flag cleared.
	m.toggleTheme()
	if m.settings.DarkTheme != false {
		t.Fatal("dark flag not cleared")
	}
	if *m.themePtr != before {
		t.Fatal("the theme did not return to light")
	}
	// The persisted choice survives a round-trip through the store.
	m.settings.DarkTheme = true
	saveSettings(m.settings)
	if !loadSettings().DarkTheme {
		t.Fatal("dark theme did not persist")
	}
	m.settings.DarkTheme = false
	saveSettings(m.settings)
	_ = driver
}

func TestDuplicateProfileOpensPrefilledDialog(t *testing.T) {
	// 创建副本：the dialog opens with the profile's fields and a suffixed
	// name, as a NEW profile (saving it must not overwrite the original).
	m := newTestModel(t)
	driver := open(t, m)
	m.profiles = []connProfile{
		{Name: "origin", Kind: builtInKind, Host: "h", Port: 1, Database: "d", Folder: "组"},
	}
	m.duplicateProfile(0)
	if !m.editOpen {
		t.Fatal("the dialog did not open")
	}
	if m.editIndex != -1 {
		t.Fatalf("editIndex = %d, want -1 (a new profile)", m.editIndex)
	}
	if m.editing.Name != "origin副本" {
		t.Fatalf("name = %q", m.editing.Name)
	}
	if m.editing.Kind != builtInKind || m.editing.Host != "h" || m.editing.Folder != "组" {
		t.Fatalf("fields not copied: %+v", m.editing)
	}
	_ = driver
}

func TestDeleteProfileAtRemovesAndPersists(t *testing.T) {
	m := newTestModel(t)
	m.profiles = []connProfile{
		{Name: "keep", Kind: builtInKind},
		{Name: "gone", Kind: builtInKind},
	}
	m.deleteProfileAt(1)
	if len(m.profiles) != 1 || m.profiles[0].Name != "keep" {
		t.Fatalf("profiles after delete: %+v", m.profiles)
	}
	for _, p := range loadProfiles() {
		if p.Name == "gone" {
			t.Fatal("the deleted profile still persists")
		}
	}
}

func TestFitColumnsMeasuresByContent(t *testing.T) {
	// One-shot fit: the flag clears after the paint that applies it (the
	// size sticks until asked again).
	m := newTestModel(t)
	driver := open(t, m)
	m.result = &resultView{
		Columns: []string{"short", "long_column_with_content"},
		Rows: [][]string{
			{"a", strings.Repeat("x", 70)},
			{"b", "tiny"},
		},
	}
	m.fitColumns = true
	// The comparator itself is the testable half: widths clamp and account
	// for the header.
	got := fitColumnsFor(m.result.Columns, m.result.Rows)
	if got[1].Width <= got[0].Width {
		t.Fatalf("the long column did not measure wider: %v vs %v", got[1].Width, got[0].Width)
	}
	if m.fitColumns {
		// The page's paint consumes the flag; the headless paint runs the
		// same declaration path.
		if err := driver.Paint(); err != nil {
			t.Fatalf("paint: %v", err)
		}
		if m.fitColumns {
			t.Fatal("the fit flag did not clear after the paint")
		}
	}
}

func TestFitColumnsClamps(t *testing.T) {
	cols := []string{"id", "wide"}
	rows := [][]string{
		{"1", strings.Repeat("长", 100)},
		{"2", "s"},
	}
	got := fitColumnsFor(cols, rows)
	if got[0].Width <= 0 || got[0].Width > float32(8*12) {
		t.Fatalf("narrow column width = %v", got[0].Width)
	}
	if got[1].Width > float32(8*60) {
		t.Fatalf("wide column not clamped: %v", got[1].Width)
	}
}

func TestPageSizeConfigurable(t *testing.T) {
	// The data page size is persisted and bounded; an invalid value falls
	// back to the default.
	m := newTestModel(t)
	if got := m.pageSize(); got != 200 {
		t.Fatalf("default page size = %d", got)
	}
	m.setPageSize(100)
	if got := m.pageSize(); got != 100 {
		t.Fatalf("page size after set = %d", got)
	}
	if !containsStr(m.pageSizeOptions(), "100") {
		t.Fatal("the choice is not offered")
	}
	// Out-of-range values are refused.
	m.setPageSize(0)
	m.setPageSize(99999)
	if got := m.pageSize(); got != 100 {
		t.Fatalf("page size after invalid sets = %d", got)
	}
	// Persisted and restored.
	oldDir := profileDirOverride
	dir := t.TempDir()
	profileDirOverride = dir
	defer func() { profileDirOverride = oldDir }()
	saveSettings(m.settings)
	if got := loadSettings().PageSize; got != 100 {
		t.Fatalf("persisted page size = %d", got)
	}
	m2 := newModel()
	if got := m2.pageSize(); got != 100 || m2.pageSizeChoice != "100" {
		t.Fatalf("restored page size = %d / %q", got, m2.pageSizeChoice)
	}
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestRecallKeepsTypedWork(t *testing.T) {
	// Recalling history into a console that holds typed work opens a NEW
	// console: the work is never overwritten (DBeaver's recall behavior).
	m := newTestModel(t)
	driver := open(t, m)
	m.history.append(historyEntry{At: time.Now(), Conn: "c", SQL: "SELECT 1"})
	m.query.SetText("SELECT 2 -- work in progress")
	m.recallPrev()
	// A new console now holds the recalled entry; the typed one is kept.
	if len(m.consoles) != 2 {
		t.Fatalf("consoles = %d, want 2", len(m.consoles))
	}
	if got := m.query.Text(); got != "SELECT 1" {
		t.Fatalf("recall text = %q", got)
	}
	m.loadConsole(0)
	if got := m.query.Text(); got != "SELECT 2 -- work in progress" {
		t.Fatalf("typed work lost: %q", got)
	}
	_ = driver
}

func TestValidateFormHints(t *testing.T) {
	// The live hint names what the form is missing, before save.
	m := newTestModel(t)
	m.editing = connProfile{Kind: "mysql"}
	if hint := m.validateForm(); hint == "" {
		t.Fatal("an empty name passed")
	}
	m.editing.Name = "conn"
	m.editing.Host = "db.example.com"
	m.editing.Port = 3306
	m.editing.User = "root"
	if hint := m.validateForm(); hint != "" {
		t.Fatalf("a complete form hinted: %q", hint)
	}
	// Bad port.
	m.editing.Port = 70000
	if hint := m.validateForm(); !strings.Contains(hint, "端口") {
		t.Fatalf("bad port hint = %q", hint)
	}
	// SQLite: :memory: and an existing directory pass; a missing dir hints.
	m.editing = connProfile{Kind: builtInKind, Name: "lite"}
	m.editing.File = ":memory:"
	if hint := m.validateForm(); hint != "" {
		t.Fatalf(":memory: hinted: %q", hint)
	}
	m.editing.File = "/nonexistent-dir-xyz/app.db"
	if hint := m.validateForm(); !strings.Contains(hint, "目录") {
		t.Fatalf("missing dir hint = %q", hint)
	}
	dir := t.TempDir()
	m.editing.File = filepath.Join(dir, "app.db")
	if hint := m.validateForm(); hint != "" {
		t.Fatalf("a valid path hinted: %q", hint)
	}
}

func TestMultiRowSelection(t *testing.T) {
	// Ctrl+click accumulates rows, Shift+click extends a range from the
	// anchor, and a plain click resets to a single selection. The copied TSV
	// follows the selected rows in grid order.
	newRows := func() *resultView {
		return &resultView{
			Columns: []string{"id", "name"},
			Rows: [][]string{
				{"1", "a"}, {"2", "b"}, {"3", "c"}, {"4", "d"},
			},
		}
	}

	// Plain click: one row is the whole selection.
	{
		m := newTestModel(t)
		m.result = newRows()
		var st ui.TableState
		m.selectRows(0, 1, &st)
		rows := m.selectedRows(&st, len(m.result.Rows))
		if len(rows) != 1 || rows[0] != 1 {
			t.Fatalf("plain click = %v", rows)
		}
	}

	// Ctrl+click adds a second row to the plain selection.
	{
		m := newTestModel(t)
		m.result = newRows()
		var st ui.TableState
		m.selectRows(0, 0, &st)
		m.selectRows(gfx.ModifierControl, 2, &st)
		rows := m.selectedRows(&st, len(m.result.Rows))
		if len(rows) != 2 || rows[0] != 0 || rows[1] != 2 {
			t.Fatalf("ctrl accumulate = %v", rows)
		}
	}

	// Ctrl+click on a selected row removes it.
	{
		m := newTestModel(t)
		m.result = newRows()
		var st ui.TableState
		m.selectRows(0, 0, &st)
		m.selectRows(gfx.ModifierControl, 2, &st)
		m.selectRows(gfx.ModifierControl, 2, &st)
		rows := m.selectedRows(&st, len(m.result.Rows))
		if len(rows) != 1 || rows[0] != 0 {
			t.Fatalf("ctrl toggle off = %v", rows)
		}
	}

	// Shift+click extends from the anchor (0) to the clicked row (3).
	{
		m := newTestModel(t)
		m.result = newRows()
		var st ui.TableState
		m.selectRows(0, 0, &st)
		m.selectRows(gfx.ModifierShift, 3, &st)
		rows := m.selectedRows(&st, len(m.result.Rows))
		if len(rows) != 4 || rows[0] != 0 || rows[3] != 3 {
			t.Fatalf("shift range = %v", rows)
		}
	}

	// The multi-selection copies as TSV in grid order, no header.
	{
		m := newTestModel(t)
		m.result = newRows()
		var st ui.TableState
		m.selectRows(0, 0, &st)
		m.selectRows(gfx.ModifierControl, 2, &st)
		m.queryGrid.Select(-1)
		m.cellCol = -1
		m.copyResult()
		text, err := app.ClipboardText()
		if err != nil {
			t.Fatalf("clipboard: %v", err)
		}
		if text != "1\ta\n3\tc\n" {
			t.Fatalf("multi copy = %q", text)
		}
	}

	// A plain click after a multi-selection resets to one row.
	{
		m := newTestModel(t)
		m.result = newRows()
		var st ui.TableState
		m.selectRows(0, 0, &st)
		m.selectRows(gfx.ModifierControl, 2, &st)
		m.selectRows(0, 1, &st)
		rows := m.selectedRows(&st, len(m.result.Rows))
		if len(rows) != 1 || rows[0] != 1 {
			t.Fatalf("reset after multi = %v", rows)
		}
	}
}

func TestCopyTableName(t *testing.T) {
	// Copy a table's bare name in a single-schema catalog; qualified in a
	// multi-schema one (DBeaver's copy name).
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{Name: "users", Type: "table"}}}}
	m.copyTableName("users")
	text, err := app.ClipboardText()
	if err != nil {
		t.Fatalf("clipboard: %v", err)
	}
	if text != "users" {
		t.Fatalf("bare name = %q", text)
	}

	m.schemas = []schemaNode{
		{Name: "main", Tables: []tableNode{{Name: "users", Type: "table"}}},
		{Name: "other", Tables: []tableNode{{Name: "orders", Type: "table"}}},
	}
	m.copyTableName("orders")
	text, _ = app.ClipboardText()
	if text != "other.orders" {
		t.Fatalf("qualified name = %q", text)
	}
}

func TestNewConsoleSelectFromTable(t *testing.T) {
	// 在新控制台打开 SELECT: a table's SELECT skeleton lands in a new
	// console, leaving the one being typed intact.
	m := newTestModel(t)
	driver := open(t, m)
	m.query.SetText("SELECT 1")
	m.newConsole() // console 2, currently the typed one
	m.query.SetText("SELECT 2 -- in progress")
	// Simulate the menu action's effect by writing a fresh console.
	m.tab = tabQuery
	m.newConsole()
	stmt := "SELECT *\nFROM users\nLIMIT 100;"
	m.activeConsole().Text = stmt
	m.query.SetText(stmt)
	if m.consoleIdx != 2 || len(m.consoles) != 3 {
		t.Fatalf("consoles = %d idx = %d", len(m.consoles), m.consoleIdx)
	}
	// The earlier console kept its work.
	m.loadConsole(1)
	if got := m.query.Text(); got != "SELECT 2 -- in progress" {
		t.Fatalf("earlier console lost its text: %q", got)
	}
	_ = driver
}

func TestResultTransposeIsViewOnly(t *testing.T) {
	// Transpose swaps rows and columns as a view transform; the original
	// result is unchanged (copy/export still see it). The view reads the
	// result column-major instead of materializing the transpose.
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "alice"}, {"2", "bob"}},
	}
	m.transposed = true
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		t.Fatal("no view")
	}
	// The headers: the corner, then one per source row.
	if len(view.columns) != 3 || view.columns[0] != "列" ||
		view.columns[1] != "行 1" || view.columns[2] != "行 2" {
		t.Fatalf("transposed headers = %v", view.columns)
	}
	// The rows: one per source column, holding that column's values.
	if view.Len() != 2 {
		t.Fatalf("transposed rows = %d, want 2", view.Len())
	}
	if got := view.Cell(0, 0); got != "id" {
		t.Fatalf("the corner cell of the id row = %q, want id", got)
	}
	if got := view.Cell(0, 1); got != "1" {
		t.Fatalf("the id row's first value = %q, want 1", got)
	}
	if got := view.Cell(1, 2); got != "bob" {
		t.Fatalf("the name row's second value = %q, want bob", got)
	}
	// Ragged rows get empty cells, no panic: source row 0 holds only "a",
	// source row 1 holds both. In the transposed view each source COLUMN is
	// a row, so the "b" row has no value for source row 0 (which has no "b")
	// and does have one for source row 1.
	m.result = &resultView{
		Columns: []string{"a", "b"},
		Rows:    [][]string{{"1"}, {"2", "3"}},
	}
	view = m.gridView(m.result, &m.queryGrid)
	if got := view.Cell(0, 1); got != "1" {
		t.Fatalf("the a row's first value = %q, want 1", got)
	}
	if got := view.Cell(0, 2); got != "2" {
		t.Fatalf("the a row's second value = %q, want 2", got)
	}
	if got := view.Cell(1, 1); got != "" {
		t.Fatalf("the b row's first value = %q, want empty", got)
	}
	if got := view.Cell(1, 2); got != "3" {
		t.Fatalf("the b row's second value = %q, want 3", got)
	}
	// An empty result: no rows to show.
	m.result = &resultView{}
	if view := m.gridView(m.result, &m.queryGrid); view != nil && view.Len() > 0 {
		t.Fatal("an empty result has rows")
	}
}

func TestEditorSessionRoundTrip(t *testing.T) {
	// The console editor survives a restart: saveEditorSession syncs the
	// active field and stores all tabs; a restored newModel shows them.
	m := newTestModel(t)
	driver := open(t, m)
	m.newConsole()
	m.newConsole()
	m.consoles[0].Text = "SELECT 1"
	m.consoles[1].Text = "SELECT 2"
	m.consoles[2].Text = "SELECT 3"
	m.consoleIdx = 1
	m.query.SetText("SELECT 2 edited")
	m.saveEditorSession()
	got := m.settings.EditorSession
	if len(got.Texts) != 3 || got.Active != 1 {
		t.Fatalf("saved session = %+v", got)
	}
	if got.Texts[1] != "SELECT 2 edited" {
		t.Fatalf("active text not synced: %+v", got.Texts)
	}
	// A fresh model built from the same settings restores them.
	oldDir := profileDirOverride
	dir := t.TempDir()
	profileDirOverride = dir
	defer func() { profileDirOverride = oldDir }()
	saveSettings(m.settings)
	m2 := newModel()
	if len(m2.consoles) != 3 || m2.consoleIdx != 1 {
		t.Fatalf("restored consoles = %d idx=%d", len(m2.consoles), m2.consoleIdx)
	}
	if got := m2.query.Text(); got != "SELECT 2 edited" {
		t.Fatalf("restored editor text = %q", got)
	}
	_ = driver
}

func TestCellDetailText(t *testing.T) {
	// The value viewer reads the selected cell's full text (NULL rendered
	// clearly), with the column name for context.
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"id", "payload"},
		Rows:    [][]string{{"1", `{"a":1}`}, {"2", NULLMark}},
	}
	m.queryGrid.Select(0)
	m.cellCol = 1
	name, value, ok := m.cellDetailText()
	if !ok || name != "payload" || value != `{"a":1}` {
		t.Fatalf("detail = %q / %q / %v", name, value, ok)
	}
	m.queryGrid.Select(1)
	_, value, _ = m.cellDetailText()
	if value != "NULL" {
		t.Fatalf("NULL detail = %q", value)
	}
	// No selection: no detail.
	m.queryGrid.Select(-1)
	if _, _, ok := m.cellDetailText(); ok {
		t.Fatal("no selection still offered a detail")
	}
}

func TestColumnChooserHidesAndRestores(t *testing.T) {
	// The column chooser hides non-identity columns; the first is pinned and
	// cannot hide. The projection drives both headers and rows.
	m := newTestModel(t)
	res := &resultView{
		Columns: []string{"id", "name", "note"},
		Rows:    [][]string{{"1", "alice", "hello"}, {"2", "bob", "world"}},
	}
	idx := m.visibleIndices(res)
	if len(idx) != 3 {
		t.Fatalf("all visible = %v", idx)
	}
	// Hiding the frozen column is refused.
	m.toggleColumn("id", 0)
	if len(m.visibleIndices(res)) != 3 {
		t.Fatal("the frozen column was hidden")
	}
	// Hide "note" (index 2).
	m.toggleColumn("note", 2)
	idx = m.visibleIndices(res)
	// The projection: only the visible columns are shown, in order.
	g := newGridSource(res.Rows, idx, 0, false, false)
	if len(idx) != 2 || idx[0] != 0 || idx[1] != 1 {
		t.Fatalf("visible after hide = %v", idx)
	}
	if got := g.Cell(0, 0); got != "1" {
		t.Fatalf("projected first cell = %q, want 1", got)
	}
	if got := g.Cell(0, 1); got != "alice" {
		t.Fatalf("projected second cell = %q, want alice", got)
	}
	if m.columnVisible("note", 2) {
		t.Fatal("a hidden column reports visible")
	}
	// Restore.
	m.toggleColumn("note", 2)
	if len(m.visibleIndices(res)) != 3 {
		t.Fatal("the column did not restore")
	}
}

func TestFormatEditorReformatsActiveConsole(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.query.SetText("select a,b from t where x=1")
	m.formatEditor()
	got := m.query.Text()
	if !strings.Contains(got, "SELECT") || !strings.Contains(got, "FROM") || !strings.Contains(got, "WHERE") {
		t.Fatalf("formatted text lacks keywords: %q", got)
	}
	if got == "select a,b from t where x=1" {
		t.Fatal("text was not reformatted")
	}
	// The console's saved copy matches.
	if m.consoles[m.consoleIdx].Text != got {
		t.Fatalf("console text %q != editor %q", m.consoles[m.consoleIdx].Text, got)
	}
	// An empty editor formats to nothing (no crash, no change).
	m.query.SetText("  ")
	m.formatEditor()
	_ = driver
}

func TestCopySelectedRowOnly(t *testing.T) {
	// A picked cell copies its value; a row with no cell copies the row;
	// no selection copies the whole grid with its header.
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"id", "word"},
		Rows:    [][]string{{"1", "alpha"}, {"2", "beta"}, {"3", "gamma"}},
	}
	// Cell (row 1, col 0): just the value.
	m.queryGrid.Select(1)
	m.cellCol = 0
	m.copyResult()
	text, err := app.ClipboardText()
	if err != nil {
		t.Fatalf("clipboard: %v", err)
	}
	if text != "2" {
		t.Fatalf("cell copy = %q, want %q", text, "2")
	}
	// The cell cursor moved one right copies the other column.
	m.moveCell(1)
	m.copyResult()
	text, _ = app.ClipboardText()
	if text != "beta" {
		t.Fatalf("cell after move = %q, want %q", text, "beta")
	}
	// The cell cursor is not picked (col -1): the whole row.
	m.cellCol = -1
	m.copyResult()
	text, _ = app.ClipboardText()
	if text != "2\tbeta\n" {
		t.Fatalf("row copy = %q, want %q", text, "2\tbeta\n")
	}
	// No selection: the whole grid with its header.
	m.queryGrid.Select(-1)
	m.cellCol = -1
	m.copyResult()
	text, _ = app.ClipboardText()
	if !strings.HasPrefix(text, "id\tword\n1\talpha\n") {
		t.Fatalf("full-grid copy = %q", text)
	}
	// "Use in filter" carries the cell's column and value to the data tab.
	m.queryGrid.Select(2)
	m.cellCol = 1
	m.useCellInFilter()
	if m.browseColFilter != "word" || m.browseColValue != "gamma" {
		t.Fatalf("filter = %q / %q", m.browseColFilter, m.browseColValue)
	}
	if m.tab != tabData {
		t.Fatalf("tab = %v, want the data tab", m.tab)
	}
}
