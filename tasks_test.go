package main

// tasks_test.go — the unified background task panel and its cancellation
// guarantees. The panel state tests are pure model tests; the cancellation
// tests run against live in-file SQLite connections and prove a cancelled
// long task rolls back and leaves sibling connections usable.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTaskPanelCancelClearsKeys pins the wiring bug this change fixes: after a
// cancel the effect key must be zeroed, or the next paint re-declares the key
// and starts the task again.
func TestTaskPanelCancelClearsKeys(t *testing.T) {
	m := newTestModel(t)
	m.importing = true
	m.iKey = importKey{table: "t", gen: 1}
	m.syncRunning = true
	m.syncKey = syncKey{tables: "a", gen: 1}
	m.xferRunning = true
	m.xferKey = xferKey{srcTable: "s", gen: 1}
	m.multiRunning = true
	m.multiKey = multiExportKey{tables: "a", gen: 1}

	m.cancelImport()
	if m.importing || m.iKey.gen != 0 || m.importErr != tr("已取消导入") {
		t.Fatalf("cancelImport left state: running=%v key=%+v err=%q", m.importing, m.iKey, m.importErr)
	}
	m.cancelSync()
	if m.syncRunning || m.syncKey.gen != 0 || m.syncErr != tr("已取消同步") {
		t.Fatalf("cancelSync left state: running=%v key=%+v err=%q", m.syncRunning, m.syncKey, m.syncErr)
	}
	m.cancelTransfer()
	if m.xferRunning || m.xferKey.gen != 0 || m.xferErr != tr("已取消传输") {
		t.Fatalf("cancelTransfer left state: running=%v key=%+v err=%q", m.xferRunning, m.xferKey, m.xferErr)
	}
	m.cancelMultiExport()
	if m.multiRunning || m.multiKey.gen != 0 || m.multiErr != tr("已取消导出") {
		t.Fatalf("cancelMultiExport left state: running=%v key=%+v err=%q", m.multiRunning, m.multiKey, m.multiErr)
	}
}

// TestTaskPanelRendersRunningTasksAndCancelsAll drives the real page: the
// panel names each in-flight worker, and "全部取消" clears all of them.
func TestTaskPanelRendersRunningTasksAndCancelsAll(t *testing.T) {
	m := newTestModel(t)
	// Keys stay zero (gen 0) so pumping the page does not start real work;
	// the running flags and progress counters are what the panel reads.
	m.importing = true
	m.iKey = importKey{table: "orders"}
	m.importProgress.setTotal(100)
	m.importProgress.add(40)
	m.syncRunning = true
	m.syncSrcName = "src"
	m.syncDstConn = "dst"
	m.syncProgress.add(25)
	m.xferRunning = true
	m.xferKey = xferKey{srcTable: "orders"}
	m.xferDstConn = "dst"
	m.xferDstTable = "orders_copy"
	m.xferProgress.setTotal(10)
	m.xferProgress.add(3)
	m.multiRunning = true
	m.multiDir = "C:\\out"
	m.multiProgress.setTotal(2)
	m.multiProgress.add(1)

	driver := open(t, m)
	m.tasksOpen = true
	m.requestRepaint()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"后台任务", "导入", "同步", "传输", "多表导出", "40/100", "25", "3/10", "1/2"} {
		if !shows(driver, want) {
			t.Fatalf("task panel does not show %q", want)
		}
	}
	clickName(t, driver, "全部取消")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.importing || m.syncRunning || m.xferRunning || m.multiRunning {
		t.Fatalf("全部取消 left tasks running: import=%v sync=%v xfer=%v multi=%v",
			m.importing, m.syncRunning, m.xferRunning, m.multiRunning)
	}
}

// TestTransferCancelMidwayRollsBackAndKeepsConnections cancels a live
// transfer after its first 200-row chunk: the target transaction must roll
// back to zero rows, and both connections must still answer queries (cancel
// must not kill a sibling connection or the driver).
func TestTransferCancelMidwayRollsBackAndKeepsConnections(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	src := openLiveConn(t)
	dstFile := filepath.Join(t.TempDir(), "dst.db")
	dst, err := openConnection(ctx, connProfile{Name: "dst", Kind: builtInKind, File: dstFile}, "", "", "")
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	t.Cleanup(dst.Close)
	sibling, err := openConnection(ctx, connProfile{Name: "sibling", Kind: builtInKind, File: dstFile}, "", "", "")
	if err != nil {
		t.Fatalf("open sibling: %v", err)
	}
	t.Cleanup(sibling.Close)

	// 500 rows span three 200-row insert chunks.
	if _, _, err := src.runScript(ctx, "CREATE TABLE s (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	for start := 1; start <= 500; start += 100 {
		var chunk []string
		for i := start; i < start+100; i++ {
			chunk = append(chunk, "("+itoa(i)+", 'n')")
		}
		if _, _, err := src.runScript(ctx, "INSERT INTO s (id, name) VALUES "+strings.Join(chunk, ",")); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	rows, headers, err := src.readTableRows(ctx, "", "s", 1000)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	// The progress callback cancels the run as soon as the first chunk lands.
	runCtx, stop := context.WithCancel(ctx)
	var progress taskProgress
	progress.reset(func() {
		if done, _ := progress.snapshot(); done >= importChunkRows {
			stop()
		}
	})
	runCtx = withTaskProgress(runCtx, &progress)
	progress.setTotal(len(rows))

	inserted, created, err := dst.transferRows(runCtx, "s_copy", headers, rows, nil)
	if err == nil {
		t.Fatalf("cancelled transfer succeeded (inserted=%d created=%v)", inserted, created)
	}
	if got := syncCount(t, dst, "s_copy"); got != 0 {
		t.Fatalf("cancelled transfer left %d rows in the target, want 0 (rollback)", got)
	}
	if done, _ := progress.snapshot(); done != importChunkRows {
		t.Fatalf("progress = %d, want %d (one chunk before cancel)", done, importChunkRows)
	}
	// Both the cancelled target and a sibling connection still answer.
	for name, conn := range map[string]*dbConn{"dst": dst, "sibling": sibling, "src": src} {
		if _, err := conn.execOne(ctx, "SELECT 1"); err != nil {
			t.Fatalf("%s connection is unusable after cancel: %v", name, err)
		}
	}
}

// TestSyncCancelMidwayKeepsConnections cancels a live sync on its first page
// and proves the target connection stays usable and the progress counter moved.
func TestSyncCancelMidwayKeepsConnections(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	src, dst := openSyncPair(t)
	syncSeed(t, src, `
		CREATE TABLE items (id INTEGER PRIMARY KEY, v TEXT);
		INSERT INTO items (id, v) VALUES (1,'a'),(2,'b'),(3,'c');`)

	runCtx, stop := context.WithCancel(ctx)
	var progress taskProgress
	progress.reset(func() {
		if done, _ := progress.snapshot(); done > 0 {
			stop()
		}
	})
	runCtx = withTaskProgress(runCtx, &progress)
	out := syncDatabase(runCtx, src, dst, []syncPlan{{Table: "items"}})
	if len(out.Tables) != 1 {
		t.Fatalf("results = %d", len(out.Tables))
	}
	if out.Tables[0].Err == "" {
		t.Fatal("cancelled sync reported no error for the table")
	}
	if done, _ := progress.snapshot(); done == 0 {
		t.Fatal("sync progress never moved")
	}
	for name, conn := range map[string]*dbConn{"src": src, "dst": dst} {
		if _, err := conn.execOne(ctx, "SELECT 1"); err != nil {
			t.Fatalf("%s connection is unusable after cancel: %v", name, err)
		}
	}
}

// TestMultiExportCancelsBetweenTables cancels the multi-table export after
// the first file: no later file is written, the error is reported, and the
// progress total is known.
func TestMultiExportCancelsBetweenTables(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn := openLiveConn(t)
	if _, _, err := conn.runScript(ctx, "CREATE TABLE a (id INTEGER PRIMARY KEY); INSERT INTO a VALUES (1); CREATE TABLE b (id INTEGER PRIMARY KEY); INSERT INTO b VALUES (2);"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	dir := t.TempDir()
	runCtx, stop := context.WithCancel(ctx)
	var progress taskProgress
	progress.reset(func() {
		if done, _ := progress.snapshot(); done >= 1 {
			stop()
		}
	})
	runCtx = withTaskProgress(runCtx, &progress)
	k := multiExportKey{
		conn:   conn,
		tables: multiTableKey("", "a") + "\x01" + multiTableKey("", "b"),
		kind:   "csv",
		dir:    dir,
		limit:  100,
		gen:    1,
	}
	out, fatal := runMultiExport(runCtx, k)
	if fatal != "" {
		t.Fatalf("fatal = %q", fatal)
	}
	if out.Err == "" {
		t.Fatal("cancelled multi export reported no error")
	}
	if out.Files != 1 {
		t.Fatalf("files = %d, want 1 (cancelled after the first table)", out.Files)
	}
	if done, total := progress.snapshot(); done != 1 || total != 2 {
		t.Fatalf("progress = %d/%d, want 1/2", done, total)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("dir has %d files, want 1", len(entries))
	}
}
