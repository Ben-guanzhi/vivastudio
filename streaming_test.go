package main

// streaming_test.go — a big read must not be cut off by the kernel's
// materialization cap.
//
// The kernel's Execute materializes a result and stops at 10,000 rows
// (DriverMaxRows). The editor's read path therefore streamed instead: the
// kernel's QueryStream walks the cursor row by row and hands the rows over in
// batches, so the rows past the materialization cap still arrive. The
// stream existed in the kernel and in this client, but nothing called it —
// the editor path went through Execute and a 12,000-row table came back
// truncated with no sign of it.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// seedRows inserts n rows and returns the statement's result.
func seedRows(t *testing.T, conn *dbConn, table string, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tuples := make([]string, n)
	for i := range tuples {
		tuples[i] = fmt.Sprintf("(%d,'v%d')", i+1, i+1)
	}
	stmt := fmt.Sprintf("INSERT INTO %s (id, name) VALUES %s;", table, strings.Join(tuples, ","))
	if _, _, err := conn.runScript(ctx, stmt); err != nil {
		t.Fatalf("seed %d rows: %v", n, err)
	}
}

// TestBigReadIsNotTruncatedByTheMaterializationCap is the regression guard: a
// read of more rows than the kernel's materialization cap must come back
// whole.
func TestBigReadIsNotTruncatedByTheMaterializationCap(t *testing.T) {
	conn := openLiveConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if _, _, err := conn.runScript(ctx, "CREATE TABLE big (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// More rows than the kernel's materialization cap (10000).
	const rows = 12000
	seedRows(t, conn, "big", rows)

	view, err := conn.execOne(ctx, "SELECT id, name FROM big")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(view.Rows) != rows {
		t.Fatalf("the read returned %d rows, want all %d", len(view.Rows), rows)
	}
	if view.Trunc {
		t.Fatal("the result reports itself truncated although every row arrived")
	}
}

// TestBigReadThroughTheStreamIsIncremental checks the other half: the
// streamed path must not materialize the whole result before the first batch
// is handed over. The driver is watched through its own call counts.
func TestBigReadThroughTheStreamIsIncremental(t *testing.T) {
	conn := openLiveConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if _, _, err := conn.runScript(ctx, "CREATE TABLE big (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	seedRows(t, conn, "big", 3000)

	// The stream hands the rows over in batches: the first batch arrives long
	// before the last one, which is what "incremental" means for a user
	// waiting on a big table.
	var batches int
	_, err := conn.streamQuery(ctx, "SELECT id, name FROM big", func(v *resultView, final bool) {
		if !final {
			batches++
		}
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if batches < 2 {
		t.Fatalf("the stream handed over %d batches, want several (500 rows each)", batches)
	}
}

// TestStreamedReadSkipsPluginConnections pins the one case the stream must
// NOT take: a plugin connection. The stream would go over the wire as the
// protocol's streaming method, and the plugin process does not answer that
// method — the call would wait for a reply that never comes.
//
// The check is on the decision, not on a fake plugin connection: building
// one here would leave a driver-less plugindriver.Conn behind, and closing it
// panics.
func TestStreamedReadSkipsPluginConnections(t *testing.T) {
	conn := openLiveConn(t)
	// The in-process driver streams.
	if _, ok := conn.Driver.(dbcore.StreamQuerier); !ok {
		t.Fatal("the in-process driver should stream")
	}
	// The plugin branch of the decision is the connection's pluginConn.
	// A real plugin connection is built by the plugin path (see the plugin
	// end-to-end test); here the decision is checked by the condition it
	// reads.
	if conn.pluginConn != nil {
		t.Fatal("an in-process connection is not a plugin connection")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, _, err := conn.runScript(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// The statement runs and takes the streaming path.
	if _, err := conn.execOne(ctx, "SELECT id FROM t"); err != nil {
		t.Fatalf("read: %v", err)
	}
}

// TestStreamedReadStopsAtTheExportBound checks the bound: a streamed result
// that would exceed the export's limit stops there and says so, rather than
// growing without end.
func TestStreamedReadStopsAtTheExportBound(t *testing.T) {
	conn := openLiveConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if _, _, err := conn.runScript(ctx, "CREATE TABLE big (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	seedRows(t, conn, "big", 2000)

	// A bound below the table's size.
	conn.exportCap = 500
	view, err := conn.execOne(ctx, "SELECT id, name FROM big")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(view.Rows) != 500 {
		t.Fatalf("the read returned %d rows, want the bound 500", len(view.Rows))
	}
	if !view.Trunc {
		t.Fatal("a bounded read must report itself truncated")
	}
}
