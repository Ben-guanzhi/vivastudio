package main

// effects_wired_test.go — the arm → declare → Take loop for the effects that
// were constructed but never declared in the page (src, idxApply, chk, cmt,
// mon, dbListState, planCmpEffect, plugCat, plugDl). An EffectState
// only runs when the page declares its key; a Take() on an undeclared state
// never lands, so every feature behind those states was a dead path:
// armed keys, spinning dialogs, results that never arrived.
//
// M13（2026-12-17）：plugExt 已并入 plugCat——一份目录一次请求带回两半，
// 所以这里不再有 plugExtKey 需要布防；相应的断言改成「两半同一次落地」+
// 「只发一次 GET」。
//
// Each test arms through the REAL user entry point, pumps the headless page,
// and asserts an outcome landed in the model — the wiring, not the pure
// logic (that has its own unit tests). The anti-case at the end pins the
// guards: an un-armed key must not run (no console opens, no state flips).

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/app"
)

// settleLong pumps the headless loop until the predicate holds. The effect
// workers here do real I/O (a child process is not involved, but a TCP
// connect to a dead port and a disk write are), so the 3s settle() used by
// the pure page tests is too tight on a loaded machine.
func settleLong(t *testing.T, driver *app.Driver, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if ready() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the effect to land")
}

// wiredConn returns a model with a live in-process SQLite connection, ready
// for the DDL-shaped effects.
func wiredConn(t *testing.T, name string) (*model, *app.Driver) {
	t.Helper()
	m := newTestModel(t)
	driver := open(t, m)
	dbFile := filepath.Join(t.TempDir(), name+".db")
	conn, err := openConnection(t.Context(), connProfile{Name: name, Kind: builtInKind, File: dbFile}, "", "", "")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	m.conns[name] = conn
	m.activeKey = name
	return m, driver
}

func TestWiredSourceEffectLands(t *testing.T) {
	// 查看源码: the fetch runs and the adopt pass opens a console with the
	// answer. SQLite answers ErrNotSupported for a missing view — that must
	// ALSO land, as an honest failure console rather than silence.
	m, driver := wiredConn(t, "src")
	before := len(m.consoles)
	m.viewObjectSource("view", "main", "nope")
	settleLong(t, driver, func() bool { return len(m.consoles) > before })
	txt := m.activeConsole().Text
	if !strings.Contains(txt, "CREATE") && !strings.Contains(txt, "源码读取失败") {
		t.Fatalf("console carries neither a definition nor an honest failure: %q", txt)
	}
}

func TestWiredChkCmtIdxEffectsLand(t *testing.T) {
	// The three DDL appliers: the statement runs on the worker and the adopt
	// pass reports. The dialogs stay CLOSED on purpose: a dialog repaint
	// regenerates the DDL preview and rewrites the *Err fields, so asserting
	// through a live dialog races the effect (caught by the full-suite run —
	// alone it passed). The wiring proof is that anything lands at all:
	// before the fix, nothing ever did.
	m, driver := wiredConn(t, "ddl")
	m.detailTable = "t1"
	m.browseSchema = "main"
	if _, err := m.conns["ddl"].execOne(t.Context(), "CREATE TABLE t1 (id INTEGER PRIMARY KEY, age INTEGER)"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// A statement the server rejects: the effect's error must reach the model.
	// (SQLite accepts ADD CONSTRAINT CHECK since 3.25, so that is NOT a
	// reliable failure — the earlier version of this test "passed" on the
	// dialog's preview error, not the effect's result.)
	m.chkDDL = "ALTER TABLE nope_table ADD CONSTRAINT chk_x CHECK (1=1)"
	m.applyCheckDDL()
	settleLong(t, driver, func() bool { return m.chkErr != "" })

	// Statements SQLite accepts: the worker runs them; the fact is checked
	// against the database, not against dialog state.
	m.cmtDDL = "CREATE TABLE t2 (id INTEGER)"
	m.applyComment()
	settleLong(t, driver, func() bool { return dbHasObject(t, m, "ddl", "t2") || m.cmtErr != "" })
	if m.cmtErr != "" {
		t.Fatalf("comment DDL reported an error: %s", m.cmtErr)
	}
	if !dbHasObject(t, m, "ddl", "t2") {
		t.Fatal("comment DDL never landed: t2 absent")
	}

	m.idxDDL = "CREATE INDEX idx_t1_id ON t1 (id)"
	m.applyIndexDDL()
	settleLong(t, driver, func() bool { return dbHasObject(t, m, "ddl", "idx_t1_id") })
	if m.idxErr != "" {
		t.Fatalf("index DDL reported an error: %s", m.idxErr)
	}
}

// dbHasObject reads one name back from sqlite_master — the effect's write
// proven visible on the server, which no stub could fake.
func dbHasObject(t *testing.T, m *model, connName, object string) bool {
	t.Helper()
	res, err := m.conns[connName].execOne(t.Context(),
		"SELECT name FROM sqlite_master WHERE name = '"+object+"'")
	if err != nil {
		t.Fatalf("read back %s: %v", object, err)
	}
	return len(res.Rows) > 0
}

func TestWiredMonitorEffectReportsUnsupported(t *testing.T) {
	// SQLite has no server variables: the kernel answers ErrNotSupported and
	// the panel must say so — monLoading must clear. Before the wiring the
	// spinner never stopped, because Take() never landed.
	m, driver := wiredConn(t, "mon")
	m.startMonitor()
	if !m.monLoading {
		t.Fatal("the monitor read was not armed")
	}
	settleLong(t, driver, func() bool { return !m.monLoading })
	if m.monErr == "" && len(m.monVars) == 0 {
		t.Fatal("the monitor read landed with neither data nor an explanation")
	}
}

func TestWiredPlanCompareEffectLands(t *testing.T) {
	m, driver := wiredConn(t, "plan")
	if _, err := m.conns["plan"].execOne(t.Context(), "CREATE TABLE p (id INTEGER PRIMARY KEY, v TEXT)"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m.planCmp.LeftSQL = "SELECT * FROM p"
	m.planCmp.RightSQL = "SELECT id FROM p"
	m.runPlanCompare()
	settleLong(t, driver, func() bool { return m.planCmp.Done })
}

func TestWiredDatabaseListEffectLands(t *testing.T) {
	// 浏览数据库: the read arms, the effect runs, the dialog's loading flag
	// clears with an answer (rows or a named failure). Before the wiring the
	// spinner never stopped. SQLite has no database list — startDatabases
	// refuses up front, so the probe uses a synthetic mysql profile like
	// sessions_ui_test does; the open then fails fast (no server on port 1),
	// and the point is that the FAILURE lands, not that it succeeds.
	m := newTestModel(t)
	driver := open(t, m)
	// A stub driver whose Execute fails: the read reaches execOneArgs, which
	// needs a kernel driver to ask. The wiring proof is that settleLong below
	// sees dbListLoading clear at all — before the fix the effect never ran,
	// so the spinner was stuck forever. The named error is the bonus.
	conn := &dbConn{Profile: connProfile{Name: "fake-pg", Kind: "postgresql", Host: "127.0.0.1", Port: 1}, Driver: &stubDriver{kind: dbcore.KindPostgres, execErr: fmt.Errorf("stub dial refused")}}
	conn.resetScope()
	m.conns["fake-pg"] = conn
	m.dbListSrc = "fake-pg"
	m.startDatabases()
	if !m.dbListLoading {
		t.Fatal("the database read was not armed")
	}
	settleLong(t, driver, func() bool { return !m.dbListLoading })
	if m.dbListErr == "" {
		t.Fatal("the failed database read landed without naming the reason")
	}
}

func TestWiredPluginCatalogEffectsLand(t *testing.T) {
	// The plugin manager: one catalog document feeds BOTH result channels.
	// M13（2026-12-17）起这两半由**同一次读取**带回（catalogLanding），
	// 不再是两个各发一次 GET 的 effect。下面的 hits 断言就是这条改动的
	// 意义所在：一份目录只允许取一次。
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		fmt.Fprint(w, `{"components":[
			{"kind":"plugin","engine":"mysql","version":"1.0.0","os":"windows","arch":"amd64",
			 "url":"http://example.invalid/mysql.exe","sha256":"`+strings.Repeat("a", 64)+`"},
			{"kind":"extension","metadata":{"id":"com.x.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
			 "manifest":{"apiVersion":"extension/v1alpha1","kind":"extension",
			   "metadata":{"id":"com.x.a","name":"A","version":"1.0.0","vendor":"v","license":"MIT"},
			   "spec":{"runtime":"inproc","entrypoints":[{"type":"sql-action","id":"x","impl":"inproc:p#F"}],
			     "uninstall":{"dataPolicy":"no-user-data","requiresNoActiveConnection":false}}}}
		]}`)
	}))
	defer srv.Close()

	m := newTestModel(t)
	driver := open(t, m)
	m.settings.PluginCatalogURL = srv.URL
	m.openPluginManager()
	if !m.plugLoading {
		t.Fatal("the catalog read was not armed")
	}
	settleLong(t, driver, func() bool { return !m.plugLoading && len(m.plugExts) > 0 })
	if m.plugErr != "" {
		t.Fatalf("catalog read failed: %s", m.plugErr)
	}
	if len(m.plugEntries) != 1 {
		t.Fatalf("plugin entries = %d, want 1", len(m.plugEntries))
	}
	if len(m.plugExts) != 1 {
		t.Fatalf("extension entries = %d, want 1", len(m.plugExts))
	}
	// M13 的核心断言：一份目录只取一次。此前 plugCat 与 plugExt 各发一次
	// GET，hits 会是 2；合并后必须是 1。
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("catalog was fetched %d times, want exactly 1 (the two halves must share one request)", got)
	}
}

func TestWiredPluginDownloadFailureLands(t *testing.T) {
	// A download against a dead endpoint must land as an honest error and
	// clear the installing marker — not hang the dialog forever.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // the port is dead now: the request cannot connect

	m := newTestModel(t)
	driver := open(t, m)
	m.startPluginDownload(catalogEntry{
		Engine: "mysql", Version: "9.9.9", OS: "windows", Arch: "amd64",
		URL: url, SHA256: strings.Repeat("b", 64),
	})
	if m.plugInstalling != "mysql" {
		t.Fatal("the download was not armed")
	}
	settleLong(t, driver, func() bool { return m.plugInstalling == "" })
	if m.plugErr == "" {
		t.Fatal("a failed download reported nothing")
	}
	if m.settings.PluginPaths["mysql"] != "" {
		t.Fatal("a failed download registered a plugin")
	}
}

func TestWiredGuardsDoNotRunUnarmed(t *testing.T) {
	// The anti-case: a fresh model paints with every new guard closed — no
	// effect starts, no console opens, no state flips. A backwards guard
	// shows up here.
	m := newTestModel(t)
	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	consoles := len(m.consoles)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint 2: %v", err)
	}
	if len(m.consoles) != consoles {
		t.Fatal("an un-armed source effect opened a console")
	}
	if m.plugLoading || m.monLoading || m.dbListLoading || m.planCmp.Done {
		t.Fatal("an un-armed effect flipped state")
	}
}
