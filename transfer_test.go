package main

// transfer_test.go — the transfer primitives: paged source reads and the
// transactional target write (create-if-absent, append, rollback on failure).

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestReadTableRowsPaginates(t *testing.T) {
	conn := openLiveConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, _, err := conn.runScript(ctx, "CREATE TABLE src (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Chunked inserts keep the script size sane; 2500 rows span three pages
	// at the reader's 1000-row page size.
	for start := 1; start <= 2500; start += 1000 {
		end := start + 999
		if end > 2500 {
			end = 2500
		}
		var chunk []string
		for i := start; i <= end; i++ {
			chunk = append(chunk, "("+itoa(i)+", 'n')")
		}
		if _, _, err := conn.runScript(ctx, "INSERT INTO src (id, name) VALUES "+strings.Join(chunk, ",")); err != nil {
			t.Fatalf("seed %d..%d: %v", start, end, err)
		}
	}

	rows, headers, err := conn.readTableRows(ctx, "", "src", 10000)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(headers) != 2 || headers[0] != "id" {
		t.Fatalf("headers = %v", headers)
	}
	if len(rows) != 2500 {
		t.Fatalf("rows = %d, want 2500 across three pages", len(rows))
	}

	// The limit caps the read even when more rows exist.
	rows, _, err = conn.readTableRows(ctx, "", "src", 1200)
	if err != nil {
		t.Fatalf("capped read: %v", err)
	}
	if len(rows) != 1200 {
		t.Fatalf("capped rows = %d, want 1200", len(rows))
	}
}

func TestTransferRowsCreatesAppendsRollsBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	src := openLiveConn(t)
	if _, _, err := src.runScript(ctx, "CREATE TABLE s (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO s (name) VALUES ('a'), ('b')"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rows, headers, err := src.readTableRows(ctx, "", "s", 100)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	dst := openLiveConn(t)
	inserted, created, err := dst.transferRows(ctx, "copy", headers, rows, nil)
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if !created || inserted != 2 {
		t.Fatalf("first run: inserted=%d created=%v, want 2/true", inserted, created)
	}

	// A second run appends (the table now exists).
	inserted, created, err = dst.transferRows(ctx, "copy", headers, rows, nil)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if created || inserted != 2 {
		t.Fatalf("second run: inserted=%d created=%v, want 2/false", inserted, created)
	}
	view, err := dst.execOne(ctx, "SELECT COUNT(*) AS n FROM copy")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if view.Rows[0][0] != "4" {
		t.Fatalf("copy rows = %v, want 4", view.Rows[0])
	}

	// A failing transfer rolls back: the pre-created target demands a NOT
	// NULL column the source does not carry, so every INSERT fails and the
	// transaction leaves the target empty.
	if _, err := dst.execOne(ctx, "CREATE TABLE strict (id INTEGER PRIMARY KEY, must TEXT NOT NULL)"); err != nil {
		t.Fatalf("strict: %v", err)
	}
	_, _, err = dst.transferRows(ctx, "strict", headers, rows, nil)
	if err == nil {
		t.Fatal("expected the strict table to reject the transfer")
	}
	view, err = dst.execOne(ctx, "SELECT COUNT(*) AS n FROM strict")
	if err != nil {
		t.Fatalf("strict count: %v", err)
	}
	if view.Rows[0][0] != "0" {
		t.Fatalf("rollback left %s rows, want 0", view.Rows[0][0])
	}
}

func TestTransferWizardArmsKey(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	m := newTestModel(t)
	// No table open: the wizard refuses with a toast.
	m.openTransfer()
	if m.xferOpen {
		t.Fatal("wizard opened without a browsed table")
	}

	// Seed a browsed table plus a second connection as the target.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	src := openLiveConn(t)
	if _, _, err := src.runScript(ctx, "CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items (name) VALUES ('one')"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m.conns[src.Profile.Name] = src
	m.activeKey = src.Profile.Name
	m.browseSchema, m.browseTable = "", "items"
	dst := openLiveConn(t)
	// openLiveConn names every connection "mr-sqlite"; give the target a
	// distinct name so wiring it does not overwrite the source in m.conns.
	dst.Profile.Name = "dst"
	m.conns[dst.Profile.Name] = dst

	m.openTransfer()
	if !m.xferOpen || m.xferDstTable != "items" || m.xferSrcName != src.Profile.Name {
		t.Fatalf("wizard state: open=%v table=%q src=%q", m.xferOpen, m.xferDstTable, m.xferSrcName)
	}

	// No target connection chosen: the wizard says so instead of arming.
	m.armTransfer()
	if m.xferRunning || m.xferErr == "" {
		t.Fatalf("arming without a target: running=%v err=%q", m.xferRunning, m.xferErr)
	}

	// Pick the target and arm: the key carries both connections and the cap.
	m.xferDstConn = dst.Profile.Name
	m.xferDstTable = "items_copy"
	m.armTransfer()
	if !m.xferRunning || m.xferKey.src != src || m.xferKey.dst != dst {
		t.Fatalf("transfer not armed: running=%v key=%+v", m.xferRunning, m.xferKey)
	}
	if m.xferKey.srcTable != "items" || m.xferKey.dstTable != "items_copy" || m.xferKey.limit != 10000 {
		t.Fatalf("key payload = %+v", m.xferKey)
	}

	// The transfer itself lands through the same primitives tested above.
	rows, headers, err := src.readTableRows(ctx, "", "items", 10000)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("source rows = %d, want 1", len(rows))
	}
	if _, created, err := dst.transferRows(ctx, "items_copy", headers, rows, nil); err != nil || !created {
		t.Fatalf("write: err=%v created=%v", err, created)
	}
	view, err := dst.execOne(ctx, "SELECT COUNT(*) AS n FROM items_copy")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if view.Rows[0][0] != "1" {
		t.Fatalf("copy count = %v, want 1", view.Rows[0])
	}
}
