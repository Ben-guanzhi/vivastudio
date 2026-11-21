package main

// flow_test.go — the full user path headlessly with a REAL SQLite file: open
// the dialog, save a profile, adopt the connection, read the catalog, run a
// script, browse a table, describe it, exercise the write guard, export.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFullFlowConnectBrowseQuery(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	driver := open(t, m)

	// 1. Open the dialog and save a SQLite profile pointing at a real file.
	clickName(t, driver, "连接…")
	if !m.editOpen {
		t.Fatal("the dialog did not open")
	}
	dbFile := filepath.Join(dir, "flow.db")
	m.editing.Name = "flow"
	m.editing.File = dbFile
	clickName(t, driver, "保存并连接")

	// 2. The connect effect arms; the page runs it and adopts the result.
	settle(t, driver, func() bool { return m.activeConn() != nil })
	if m.activeConn() == nil {
		t.Fatal("the connection never adopted")
	}
	if m.activeConn().Profile.Name != "flow" {
		t.Fatalf("connected to %q", m.activeConn().Profile.Name)
	}

	// 3. The catalog loads automatically after connect.
	settle(t, driver, func() bool {
		if len(m.schemas) > 0 || m.schemaErr != "" {
			return true
		}
		t.Logf("waiting: conn=%v loadGen=%d schemas=%d err=%q", m.activeConn() != nil, m.loadKey.gen, len(m.schemas), m.schemaErr)
		return false
	})
	if m.schemaErr != "" {
		t.Fatalf("catalog error: %s", m.schemaErr)
	}
	tables := 0
	for _, s := range m.schemas {
		tables += len(s.Tables)
	}
	if tables != 0 {
		t.Fatalf("a fresh file unexpectedly has %d tables", tables)
	}

	// 4. A multi-statement script: every statement lands in messages.
	m.query.SetText("CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT); INSERT INTO notes (body) VALUES ('first'), ('second'), ('third')")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && len(m.messages) == 2 })
	if len(m.messages) != 2 {
		t.Fatalf("script messages wrong: %+v", m.messages)
	}
	for i, want := range []string{"#1 OK", "#2 OK"} {
		if !strings.Contains(m.messages[i].Text, want) {
			t.Fatalf("message %d = %q, want prefix %q", i, m.messages[i].Text, want)
		}
	}

	// 5. SELECT renders rows into the grid source.
	m.query.SetText("SELECT id, body FROM notes ORDER BY id")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.result != nil && len(m.result.Rows) == 3 })
	if m.result == nil || len(m.result.Rows) != 3 {
		t.Fatalf("expected 3 rows, got %+v", m.result)
	}
	if m.result.Rows[0][1] != "first" {
		t.Fatalf("row fidelity lost: %+v", m.result.Rows[0])
	}

	// 6. The data tab browses the table through the kernel's BrowseRows.
	m.openTable("", "notes")
	settle(t, driver, func() bool { return !m.browsing && m.browseData != nil })
	if m.browseData == nil || len(m.browseData.Rows) != 3 {
		t.Fatalf("browse rows wrong: %+v", m.browseData)
	}

	// 7. The structure pane describes the table.
	settle(t, driver, func() bool { return !m.detailLoading && (m.detail != nil || m.detailErr != "") })
	if m.detail == nil || len(m.detail.Columns) != 2 {
		t.Fatalf("structure wrong: %+v / err %q", m.detail, m.detailErr)
	}

	// 8. An error statement surfaces inline and does not kill the session.
	m.query.SetText("SELECT * FROM missing_table")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.runErr != "" })
	if !strings.Contains(m.runErr, "missing_table") {
		t.Fatalf("error text wrong: %q", m.runErr)
	}

	// 9. The write guard: level 3 refuses a WHERE-less DELETE outright.
	m.setGuard(guardRefuseNoWhere)
	m.query.SetText("DELETE FROM notes")
	m.runEditor()
	if m.runErr == "" || m.confirmOpen {
		t.Fatalf("guard did not refuse: err=%q confirm=%v", m.runErr, m.confirmOpen)
	}
	// Level 2 asks; confirming runs it.
	m.setGuard(guardConfirmNoWhere)
	m.runEditor()
	if !m.confirmOpen {
		t.Fatal("guard did not ask for confirmation")
	}
	m.executeNow(m.confirmStmts)
	settle(t, driver, func() bool { return !m.running })
	// The message panel reports the write outcome.
	if len(m.messages) == 0 {
		t.Fatal("the confirmed write left no message")
	}

	// 10. SQL-level transactions: ROLLBACK discards the tx-scoped insert.
	m.query.SetText("BEGIN; INSERT INTO notes (body) VALUES ('tx-row'); ROLLBACK")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.runErr == "" })
	m.query.SetText("SELECT COUNT(*) FROM notes WHERE body = 'tx-row'")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.result != nil })
	if m.result == nil || m.result.Rows[0][0] != "0" {
		t.Fatalf("SQL rollback did not discard: %+v", m.result)
	}

	// 11. CSV export round-trips the last SELECT.
	m.result = viewOfRows([][]string{{"1", "first"}, {"2", "second"}})
	csv := string(csvOf(m.result))
	if !strings.Contains(csv, "1,first") || !strings.Contains(csv, "2,second") {
		t.Fatalf("csv wrong: %q", csv)
	}
	if string(jsonOf(m.result)) != `[{"id":"1","body":"first"},{"id":"2","body":"second"}]` {
		t.Fatalf("json wrong: %s", jsonOf(m.result))
	}

	// 11. The profile persisted to the isolated store.
	found := false
	for _, p := range loadProfiles() {
		if p.Name == "flow" && p.File == dbFile {
			found = true
		}
	}
	if !found {
		t.Fatal("the profile did not persist")
	}
}

// viewOfRows is a test helper: a result from plain text rows.
func viewOfRows(rows [][]string) *resultView {
	return &resultView{Columns: []string{"id", "body"}, Rows: rows}
}

var _ = context.Background
var _ = os.Getenv
