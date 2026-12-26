package main

// main_test.go -?headless tests: the real page runs with no window (the real
// painter, input and focus rules) against a stub kernel driver, and the tests
// drive it the way a user would. Behaviour a user sees is what is asserted.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/app"
)

// stubDriver is a dbcore.SQLDriver double: instant, offline, inspectable.
type stubDriver struct {
	kind    dbcore.DatabaseKind
	schemas []dbcore.SchemaInfo
	tables  map[string][]dbcore.TableInfo

	execErr  error
	executeN int
	lastSQL  string
	rows     [][]dbcore.Value
	closeN   int
}

func (s *stubDriver) Kind() dbcore.DatabaseKind       { return s.kind }
func (s *stubDriver) Ping(context.Context) error      { return nil }
func (s *stubDriver) Close() error                    { s.closeN++; return nil }
func (s *stubDriver) AsSQL() (dbcore.SQLDriver, bool) { return s, true }
func (s *stubDriver) AsKV() (dbcore.KVDriver, bool)   { return nil, false }

func (s *stubDriver) Execute(_ context.Context, query string, _ ...dbcore.Value) (*dbcore.QueryResult, error) {
	s.executeN++
	s.lastSQL = query
	if s.execErr != nil {
		return nil, s.execErr
	}
	var cols []dbcore.ColumnInfo
	for _, name := range []string{"id", "name"} {
		cols = append(cols, dbcore.ColumnInfo{Name: name, Type: "text"})
	}
	return &dbcore.QueryResult{Columns: cols, Rows: s.rows}, nil
}

func (s *stubDriver) ListSchemas(context.Context) ([]dbcore.SchemaInfo, error) {
	return s.schemas, nil
}

func (s *stubDriver) ListTables(_ context.Context, schema string) ([]dbcore.TableInfo, error) {
	return s.tables[schema], nil
}

func (s *stubDriver) ListColumns(context.Context, string, string) ([]dbcore.ColumnInfo, error) {
	return nil, nil
}

func (s *stubDriver) ListIndexes(context.Context, string, string) ([]dbcore.IndexInfo, error) {
	return nil, nil
}

func (s *stubDriver) ListForeignKeys(context.Context, string, string) ([]dbcore.ForeignKeyInfo, error) {
	return nil, nil
}

func (s *stubDriver) CreateTableSQL(context.Context, string, string) (string, error) {
	return "", dbcore.ErrNotSupported
}

func (s *stubDriver) BrowseRows(context.Context, string, string, *dbcore.TableRowsRequest) (*dbcore.TableRowsResult, error) {
	var cols []dbcore.ColumnInfo
	for _, name := range []string{"id", "name"} {
		cols = append(cols, dbcore.ColumnInfo{Name: name, Type: "text"})
	}
	return &dbcore.TableRowsResult{Columns: cols, Rows: s.rows, Total: uint64(len(s.rows)), TotalFound: true}, nil
}

func (s *stubDriver) BrowseRowsCount(context.Context, string, string, *dbcore.TableRowsRequest) (uint64, error) {
	return uint64(len(s.rows)), nil
}

// open runs the page with no window; the model's connection is pre-set.
func open(t *testing.T, m *model) *app.Driver {
	t.Helper()
	m_current = m
	page := newTestPage(m)
	driver, err := app.NewDriver(page.Config(config()), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		driver.Close()
		m.closeAllSessions()
		for _, conn := range m.conns {
			conn.Close() // release database files for TempDir cleanup
		}
	})
	return driver
}

func shows(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func clickName(t *testing.T, driver *app.Driver, name string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name {
			b := hit.Bounds
			if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no control named %q on screen", name)
}

// settle pumps the headless loop until the predicate holds, bounded for failure.
func settle(t *testing.T, driver *app.Driver, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if ready() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the page to settle")
}

func newTestModel(t *testing.T) *model {
	// Isolate the store for any model whose page saves profiles.
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	return newModel()
}

func TestWindowShowsItsRegions(t *testing.T) {
	// The window is dbstudio's arrangement: a toolbar of actions, a navigator
	// down the left, the workbench on the right, and a status bar across the
	// bottom. Each region names itself, so a blank region is never ambiguous.
	m := newTestModel(t)
	driver := open(t, m)
	for _, want := range []string{"连接", "对象", "结果", "未连接"} {
		if !shows(driver, want) {
			t.Fatalf("the window does not show %q", want)
		}
	}
	// The navigator's empty state names the reason and the way out.
	if !shows(driver, "还没有保存的连接") {
		t.Fatal("the navigator does not explain the empty state")
	}
	// The results pane's empty state names the gesture that fills it.
	if !shows(driver, "没有结果") {
		t.Fatal("the results pane does not explain the empty state")
	}
}

func TestConnectDialogValidation(t *testing.T) {
	// Isolate the store: saveAndConnect persists, and must never touch the
	// user's real connections.
	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	if !m.editOpen {
		t.Fatal("\"连接…\" did not open the dialog")
	}
	// Save with no name: the dialog must refuse inline.
	clickName(t, driver, "保存并连接")
	if m.dialogErr == "" {
		t.Fatal("an unnamed profile was accepted")
	}
	if m.connectKey.gen != 0 {
		t.Fatal("a failed save must not arm the connect effect")
	}
	// Fill the name; a SQLite profile with no file means :memory: and is legal,
	// so the dialog closes and the connect key is armed.
	m.editing.Name = "test-" + strings.ReplaceAll(t.Name(), "/", "-")
	clickName(t, driver, "保存并连接")
	if m.editOpen {
		t.Fatal("a valid save did not close the dialog")
	}
	if m.connectKey.profile.Name != m.editing.Name || m.connectKey.gen == 0 {
		t.Fatal("a valid save did not arm the connect effect")
	}
}

func TestProfileRoundTripPersistsAndLoads(t *testing.T) {
	// Isolate the store: saveProfiles replaces connections.json wholesale, so
	// running this test against the real profile dir would delete every
	// connection the user saved. The 42 other store-touching tests already
	// override profileDirOverride; this one was the leak.
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	name := "rt-" + strings.ReplaceAll(t.Name(), "/", "-")
	p := connProfile{Name: name, Kind: builtInKind, File: ""}
	profiles := []connProfile{p}
	if warned := saveProfiles(profiles, map[string]string{name: "pw"}, nil, nil); len(warned) != 0 {
		t.Fatalf("the secret store refused the password: %v", warned)
	}
	t.Cleanup(func() { deleteStoredSecret(name) })

	loaded := loadProfiles()
	found := false
	for _, got := range loaded {
		if got.Name == name && got.Kind == builtInKind {
			found = true
		}
	}
	if !found {
		t.Fatalf("the saved profile did not round-trip; got %d profiles", len(loaded))
	}
	if pw := loadStoredSecret(name); pw != "pw" {
		t.Fatalf("the stored password did not round-trip: %q", pw)
	}
}

func TestWriteGuardLevels(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	// No connection: the run must not arm.
	m.runEditor()
	if m.qKey.gen != 0 {
		t.Fatal("a run without a connection was armed")
	}
	// With a connection and empty text: inline error, nothing armed.
	m.conns["x"] = &dbConn{Profile: connProfile{Name: "x", Kind: builtInKind}}
	m.activeKey = "x"
	m.runEditor()
	if m.runErr == "" || m.qKey.gen != 0 {
		t.Fatal("an empty statement was armed or not reported")
	}
	// Guard levels classify.
	g := writeGuard{Level: guardOff}
	if q := g.check("DELETE FROM t"); q != "" {
		t.Fatalf("guard off asked: %q", q)
	}
	g = writeGuard{Level: guardConfirmWrites}
	if q := g.check("DELETE FROM t WHERE id = 1"); q == "" {
		t.Fatal("guard 写确认?did not ask for a WHERE'd write")
	}
	g = writeGuard{Level: guardConfirmNoWhere}
	if q := g.check("DELETE FROM t WHERE id = 1"); q != "" {
		t.Fatalf("guard 无WHERE确认 asked about a WHERE'd write: %q", q)
	}
	if q := g.check("DELETE FROM t"); q == "" {
		t.Fatal("guard 无WHERE确认 did not ask")
	}
	// WHERE inside a literal must not count.
	g = writeGuard{Level: guardConfirmNoWhere}
	if q := g.check("UPDATE t SET a = 'WHERE x' "); q == "" {
		t.Fatal("a WHERE inside a string literal fooled the classifier")
	}
	// Reads never ask.
	g = writeGuard{Level: guardRefuseNoWhere}
	if q := g.check("SELECT * FROM t"); q != "" {
		t.Fatalf("a SELECT tripped the guard: %q", q)
	}
	// Refuse level produces REFUSE.
	g = writeGuard{Level: guardRefuseNoWhere}
	if q := g.check("DROP TABLE t"); q != "REFUSE" {
		t.Fatalf("refuse level returned %q", q)
	}
	// Real statement: the key is armed and the run flag set.
	m.query.SetText("SELECT 1")
	m.runEditor()
	if m.qKey.gen == 0 || !m.running {
		t.Fatal("a valid statement was not armed")
	}
	m.cancelQuery()
}

func TestSplitStatementsProtectsLiterals(t *testing.T) {
	got := splitStatements("SELECT 'a;b' AS x;\n-- a comment; with semicolon\nSELECT \"q;q\", `b;b` FROM [t;x];")
	if len(got) != 2 {
		t.Fatalf("split wrong: %q", got)
	}
	if !strings.Contains(got[0], "'a;b'") {
		t.Fatalf("single-quote literal broken: %q", got[0])
	}
	if !strings.Contains(got[1], `"q;q"`) || !strings.Contains(got[1], "[t;x]") {
		t.Fatalf("double-quote/bracket broken: %q", got[1])
	}
	if got := splitStatements(""); len(got) != 0 {
		t.Fatalf("empty input produced %q", got)
	}
}

func TestViewOfCapsRowsAndMarksNULL(t *testing.T) {
	var rows [][]dbcore.Value
	for i := 0; i < rowCap+10; i++ {
		rows = append(rows, []dbcore.Value{dbcore.ValueOf(int64(i)), dbcore.ValueOf("x")})
	}
	res := &dbcore.QueryResult{
		Columns: []dbcore.ColumnInfo{{Name: "n"}, {Name: ""}},
		Rows:    rows,
	}
	v := viewOf(res)
	if len(v.Rows) != rowCap || !v.Trunc {
		t.Fatalf("row cap failed: %d rows, trunc %v", len(v.Rows), v.Trunc)
	}
	if v.Columns[0] != "n" || v.Columns[1] != "?" {
		t.Fatalf("column naming failed: %v", v.Columns)
	}
	// Value fidelity: a decimal survives as its exact text (impedance lens).
	res2 := &dbcore.QueryResult{
		Columns: []dbcore.ColumnInfo{{Name: "d"}, {Name: "n"}},
		Rows:    [][]dbcore.Value{{dbcore.DecimalValue("123456789012345678.5"), dbcore.Value{Kind: dbcore.ValNull}}},
	}
	v2 := viewOf(res2)
	if v2.Rows[0][0] != "123456789012345678.5" {
		t.Fatalf("decimal fidelity lost: %q", v2.Rows[0][0])
	}
	if v2.Rows[0][1] != NULLMark {
		t.Fatalf("NULL not marked: %q", v2.Rows[0][1])
	}
}

func TestExportFormatsRoundTrip(t *testing.T) {
	res := &resultView{
		Columns: []string{"id", "name", "note"},
		Rows:    [][]string{{"1", "a,b", NULLMark}, {"2", `say "hi"`, "x"}},
	}
	csv := string(csvOf(res))
	want := "id,name,note\n1,\"a,b\",\n2,\"say \"\"hi\"\"\",x\n"
	if csv != want {
		t.Fatalf("csv:\n got %q\nwant %q", csv, want)
	}
	js := string(jsonOf(res))
	if !strings.Contains(js, `"note":null`) || !strings.Contains(js, `"name":"say \"hi\""`) {
		t.Fatalf("json: %s", js)
	}
	sql := string(sqlOf(res, "t"))
	// Identifiers are quoted with the catalog's own spelling: the app's keyword
	// list is not complete enough to quote only reserved names, and a name that
	// needs no quote is unaffected by getting one (sqlexport.go).
	if !strings.Contains(sql, `INSERT INTO "t" ("id", "name", "note") VALUES ('1', 'a,b', NULL)`) {
		t.Fatalf("sql: %s", sql)
	}
}

func TestHistoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	h := newHistory(dir)
	h.append(historyEntry{Conn: "x", SQL: "SELECT 1", Rows: 1})
	h.append(historyEntry{Conn: "x", SQL: "SELECT 2", Err: "boom"})
	h2 := newHistory(dir)
	h2.load()
	got := h2.recent(10)
	if len(got) != 2 || got[0].SQL != "SELECT 2" || got[0].Err != "boom" {
		t.Fatalf("history round trip wrong: %+v", got)
	}
}

func TestHistoryVersionGatesTheCache(t *testing.T) {
	// The history pane's view is re-derived only when the log's version moved:
	// the cache must stay put while nothing appended, and move exactly once
	// per append. This pins the incremental-maintenance contract.
	m := newTestModel(t)
	_ = open(t, m)
	m.refreshDerivedViews()
	v0 := m.historyVersion
	snapshot := append([]historyEntry(nil), m.historyView...)
	m.refreshDerivedViews()
	if m.historyVersion != v0 || len(m.historyView) != len(snapshot) {
		t.Fatal("a quiet refresh re-derived the history view")
	}
	m.history.append(historyEntry{Conn: "x", SQL: "SELECT 3", Rows: 0})
	m.refreshDerivedViews()
	if m.historyVersion == v0 {
		t.Fatal("an append did not move the version")
	}
	if len(m.historyView) == 0 || m.historyView[0].SQL != "SELECT 3" {
		t.Fatalf("the refreshed view missed the new entry: %+v", m.historyView)
	}
}

func TestConnNamesAreSortedDeterministically(t *testing.T) {
	// A Go map's iteration order is random; the connection picker must not
	// reshuffle between paints. The cache is sorted, so two refreshes agree.
	m := newTestModel(t)
	_ = open(t, m)
	m.conns["beta"] = &dbConn{Profile: connProfile{Name: "beta", Kind: builtInKind}}
	m.conns["alpha"] = &dbConn{Profile: connProfile{Name: "alpha", Kind: builtInKind}}
	m.conns["gamma"] = &dbConn{Profile: connProfile{Name: "gamma", Kind: builtInKind}}
	m.refreshDerivedViews()
	first := append([]string(nil), m.connNamesCache...)
	want := []string{"alpha", "beta", "gamma"}
	if strings.Join(first, ",") != strings.Join(want, ",") {
		t.Fatalf("names not sorted: %v", first)
	}
	for i := 0; i < 20; i++ {
		m.refreshDerivedViews()
		if strings.Join(m.connNamesCache, ",") != strings.Join(want, ",") {
			t.Fatalf("iteration %d reshuffled: %v", i, m.connNamesCache)
		}
	}
}

func TestStatusCacheFollowsTheActiveConnection(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	m.refreshDerivedViews()
	if m.statusCache != "" {
		t.Fatalf("no connection: status %q", m.statusCache)
	}
	m.conns["s"] = &dbConn{Profile: connProfile{Name: "s", Kind: builtInKind}}
	m.activeKey = "s"
	m.refreshDerivedViews()
	if m.statusCache != "SQLite · s" {
		t.Fatalf("status wrong: %q", m.statusCache)
	}
	m.disconnect()
	m.refreshDerivedViews()
	if m.statusCache != "" {
		t.Fatalf("after disconnect: status %q", m.statusCache)
	}
}

func TestTableSwitchInvalidatesTheKeysetCursor(t *testing.T) {
	// The After cursor belongs to the table+sort it was captured from; feeding
	// it to another table's WHERE would silently filter phantom rows.
	m := newTestModel(t)
	_ = open(t, m)
	m.conns["k"] = &dbConn{Profile: connProfile{Name: "k", Kind: builtInKind}}
	m.activeKey = "k"
	m.browseSort = &dbSort{Col: "id", Desc: false}
	m.browseAfter = []afterValue{{Kind: 1, I: 42}}
	m.openTable("", "other")
	if m.browseAfter != nil || m.browseSort != nil {
		t.Fatalf("openTable kept the old cursor: after=%v sort=%v", m.browseAfter, m.browseSort)
	}
	if m.bKey.page != 1 || m.bKey.sortCol != "" || m.bKey.gen == 0 {
		t.Fatalf("openTable armed a wrong browse key: %+v", m.bKey)
	}
	// Page 1 also resets the cursor (sort change path). browsing must be
	// clear for the request to arm (the first one is still "in flight"
	// because this headless run has no effect loop to settle it).
	m.browsing = false
	m.browseAfter = []afterValue{{Kind: 1, I: 7}}
	m.browseSort = &dbSort{Col: "name"}
	m.startBrowse("", "other", 1)
	if m.browseAfter != nil {
		t.Fatal("page 1 kept the cursor")
	}
	if m.bKey.sortCol != "name" {
		t.Fatalf("sort not carried into the key: %+v", m.bKey)
	}
}

func TestHumanRowsFormatting(t *testing.T) {
	cases := map[int64]string{
		-1:        "",
		0:         "0",
		999:       "999",
		1500:      "1.5k",
		2_500_000: "2.5M",
	}
	for in, want := range cases {
		if got := humanRows(in); got != want {
			t.Fatalf("humanRows(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestDeadConnectionMarksAndReconnects(t *testing.T) {
	// A broken-connection error marks the connection dead: the status line
	// says so, and reconnect re-arms the same profile through the store.
	m := newTestModel(t)
	driver := open(t, m)

	broken := &stubDriver{kind: dbcore.DatabaseKind(builtInKind)}
	m.conns["d"] = &dbConn{Profile: connProfile{Name: "d", Kind: builtInKind}, Driver: broken}
	m.activeKey = "d"
	m.refreshDerivedViews()
	if m.statusCache != "SQLite · d" {
		t.Fatalf("pre-failure status: %q", m.statusCache)
	}
	if m.activeConn().Dead() {
		t.Fatal("marked dead before any failure")
	}

	// Run a statement; the stub fails it, but a context deadline is a cancel,
	// not a broken pipe -?the classifier must NOT mark it dead.
	broken.execErr = context.DeadlineExceeded
	m.query.SetText("SELECT 1")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running })
	if m.activeConn().Dead() {
		t.Fatal("a timeout was misclassified as a broken connection")
	}

	// A genuine broken-pipe shape is classified.
	broken.execErr = errBrokenPipe{}
	m.runEditor()
	settle(t, driver, func() bool { return !m.running })
	if !m.activeConn().Dead() {
		t.Fatal("a broken pipe was not marked dead")
	}
	m.refreshDerivedViews()
	if m.statusCache != "SQLite · d · 已断线" {
		t.Fatalf("dead status wrong: %q", m.statusCache)
	}

	// Reconnect re-arms the profile -?the real path reads it from the store,
	// so the profile must exist there first (the passwordless SQLite shape).
	m.profiles = []connProfile{{Name: "d", Kind: builtInKind, File: ""}}
	m.reconnect("d")
	if m.connectKey.profile.Name != "d" || m.connectKey.gen == 0 {
		t.Fatalf("reconnect did not arm the profile: %+v", m.connectKey)
	}
	if _, live := m.conns["d"]; live {
		t.Fatal("reconnect kept the dead connection")
	}
}

// errBrokenPipe is the wire-level failure shape isDeadConn looks for.
type errBrokenPipe struct{}

func (errBrokenPipe) Error() string { return "write tcp: broken pipe" }

func TestFilterRowsSemantics(t *testing.T) {
	rows := [][]string{{"1", "Alpha"}, {"2", "beta"}, {NULLMark, "gamma"}}
	// Empty query = the whole set (the call-site nil-safety contract).
	if got := filterRows(rows, 3, ""); len(got) != 3 {
		t.Fatalf("empty filter dropped rows: %d", len(got))
	}
	// Case-insensitive substring.
	if got := filterRows(rows, 3, "ALPH"); len(got) != 1 || got[0][1] != "Alpha" {
		t.Fatalf("alpha missed: %+v", got)
	}
	// NULL matches its glyph ("show me the NULLs").
	if got := filterRows(rows, 3, NULLMark); len(got) != 1 || got[0][0] != NULLMark {
		t.Fatalf("NULL glyph missed: %+v", got)
	}
	// Column-boundary respected (columns=1 searches the first column only).
	if got := filterRows(rows, 1, "gamma"); len(got) != 0 {
		t.Fatalf("column bound ignored: %+v", got)
	}
	// Rows shorter than columns do not panic.
	_ = filterRows([][]string{{"x"}}, 3, "x")
}
