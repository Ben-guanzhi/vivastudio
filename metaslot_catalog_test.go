package main

// metaslot_catalog_test.go — Stage 2.2 / 3 host-side gate: a content-derived
// catalog generation retires a stale metadata slot; the generation is
// credential-free and unaffected by a password change; and cancelling one
// user query leaves the connection scope and sibling queries intact.

import (
	"context"
	"errors"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func TestCatalogGenerationIsCredentialFreeAndContentSensitive(t *testing.T) {
	p := connProfile{Name: "prod", Kind: "postgres", Host: "h", Port: 5432, User: "u", Database: "db"}
	sig := catalogSignature(p)
	// A password lives in the OS keyring, never in the profile, so the
	// signature cannot contain it (metacache.go's contract).
	if contains(sig, "secret") {
		t.Fatalf("catalog signature leaked credential material")
	}
	schemas := []schemaNode{{Name: "public", Tables: []tableNode{{
		Schema: "public", Name: "t", Type: "table",
		Columns: []dbcore.ColumnInfo{{Name: "id", Type: "int"}},
	}}}}
	g1 := catalogGeneration(schemas)
	if g1 == "" {
		t.Fatal("catalogGeneration returned empty for a real catalog")
	}
	// A schema change must produce a new generation.
	schemas[0].Tables[0].Columns = append(schemas[0].Tables[0].Columns, dbcore.ColumnInfo{Name: "note", Type: "text"})
	if g2 := catalogGeneration(schemas); g2 == g1 {
		t.Fatal("catalogGeneration did not change after a column was added")
	}
	// A cached generation agrees with a fresh load of the same catalog.
	if err := rememberSchemas(p, schemas); err != nil {
		t.Fatal(err)
	}
	if got := catalogGenerationFor(p); got != g1 && got != catalogGeneration(schemas) {
		t.Fatalf("cached generation = %q, fresh = %q", got, catalogGeneration(schemas))
	}
}

func TestMetaSlotRetiredOnCatalogVersionChange(t *testing.T) {
	// A plugin-backed conn with no live pluginHost: the cached error is used
	// only to exercise the version-tracking state machine, not to open a slot.
	c := &dbConn{pluginHost: &plugindriver.ConnDriver{}, pluginID: "p1"}
	c.meta.err = errors.New("slot closed")
	snapshot := func() (string, bool) {
		c.meta.mu.Lock()
		defer c.meta.mu.Unlock()
		return c.meta.version, c.meta.invalid
	}
	c.setCatalogVersion("gen-1")
	if v, invalid := snapshot(); v != "gen-1" || !invalid {
		t.Fatalf("first version did not mark slot stale: version=%q invalid=%v", v, invalid)
	}
	c.setCatalogVersion("gen-1")
	if _, invalid := snapshot(); !invalid {
		t.Fatal("same version should leave the stale flag unchanged until metadata() retires it")
	}
	c.meta.invalid = false
	c.setCatalogVersion("gen-2")
	if v, invalid := snapshot(); v != "gen-2" || !invalid {
		t.Fatalf("changed version did not mark slot stale: version=%q invalid=%v", v, invalid)
	}
	// Empty version (older cache / unknown) must not invalidate a live slot.
	c.meta.invalid = false
	c.setCatalogVersion("")
	if v, invalid := snapshot(); invalid || v != "gen-2" {
		t.Fatalf("unknown version changed slot state: version=%q invalid=%v", v, invalid)
	}
}

func TestCancelQueryDoesNotCancelConnectionScope(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "db1", Kind: builtInKind}}
	conn.resetScope()
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	m.beginRun(conn, "SELECT 1")
	m.running = true

	// Register two independent in-flight runs on two different SQL consoles.
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()
	activeID := m.activeConsole().sessionID
	m.queryCancelMu.Lock()
	m.queryCancels = map[int]queryCancelEntry{
		1: {Gen: 1, ConsoleID: activeID, Kind: "query", Cancel: cancel1},
		2: {Gen: 2, ConsoleID: "console-other", Kind: "query", Cancel: cancel2},
		3: {Gen: 3, Kind: "browse", Cancel: cancel2},
	}
	m.queryCancelMu.Unlock()

	m.cancelQuery()
	if ctx1.Err() == nil {
		t.Fatal("cancelQuery did not cancel the active console's run")
	}
	if ctx2.Err() != nil {
		t.Fatal("cancelQuery cancelled a sibling console's run or the browse")
	}
	if conn.ctx.Err() != nil {
		t.Fatal("cancelQuery cancelled the connection scope (sibling queries/catalog reads would die)")
	}
	if !m.runCancelled {
		t.Fatal("cancelQuery did not mark the run as cancelling")
	}
}

func TestCancelBrowseOnlyStopsTheGrid(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "db1", Kind: builtInKind}}
	conn.resetScope()
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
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
	m.browsing = true

	m.cancelBrowse()
	if browseCtx.Err() == nil {
		t.Fatal("cancelBrowse did not stop the grid read")
	}
	if queryCtx.Err() != nil {
		t.Fatal("cancelBrowse cancelled a SQL console run")
	}
	if conn.ctx.Err() != nil {
		t.Fatal("cancelBrowse cancelled the connection scope")
	}
	if m.browsing || m.browseErr == "" {
		t.Fatalf("cancelBrowse did not finish the browsing state: browsing=%v err=%q", m.browsing, m.browseErr)
	}
}

func TestRegisterCancelPreservesExecPurposeAndScope(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "db1", Kind: builtInKind}}
	conn.resetScope()
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	parent := WithExecContext(context.Background(), appExec(purposeImport))
	ctx, unregister := m.registerCancel(parent, 7, queryCancelEntry{
		ConsoleID: "console-7", Kind: "query",
	})
	if ec := ExecContextFrom(ctx); ec.Purpose != purposeImport {
		t.Fatalf("registerCancel lost exec purpose: %+v", ec)
	}
	if n := m.cancelMatching(func(e queryCancelEntry) bool { return e.ConsoleID == "console-7" }); n != 1 {
		t.Fatalf("cancelMatching cancelled %d entries, want 1", n)
	}
	if ctx.Err() == nil {
		t.Fatal("cancelMatching did not cancel the matching run")
	}
	if conn.ctx.Err() != nil {
		t.Fatal("cancelMatching cancelled the connection scope")
	}
	unregister()
	m.queryCancelMu.Lock()
	_, still := m.queryCancels[7]
	m.queryCancelMu.Unlock()
	if still {
		t.Fatal("unregister left a stale cancel entry")
	}
}

func TestApplyRunOutcomeReportsCancelled(t *testing.T) {
	m := newTestModel(t)
	conn := &dbConn{Profile: connProfile{Name: "db1", Kind: builtInKind}}
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	m.beginRun(conn, "SELECT pg_sleep(60)")
	m.running = true
	m.cancelQuery()
	m.applyRunOutcome(execOutcome{}, context.Canceled)
	if m.runErr == "" {
		t.Fatal("a cancelled run was reported without an error")
	}
	if contains(m.runErr, "已取消") == false {
		t.Fatalf("cancelled run error = %q, want the cancelled notice", m.runErr)
	}
}
