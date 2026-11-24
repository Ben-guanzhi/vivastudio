package main

// live_test.go 鈥?the kernel glue against a real engine. The workspace rule:
// any client-side connection change must also run a real-database smoke, or
// "kernel green, client red" returns. SQLite needs no server, so this runs
// everywhere.

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func TestLiveSQLiteEndToEnd(t *testing.T) {
	file := filepath.Join(t.TempDir(), "live.db")
	profile := connProfile{Name: "live-sqlite", Kind: builtInKind, File: file}

	conn, err := openConnection(context.Background(), profile, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Schema + seed through the script path (two statements, two messages).
	view, msgs, err := conn.runScript(ctx, "CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT)")
	if err != nil {
		t.Fatalf("create: %v / msgs %+v", err, msgs)
	}
	_ = view
	if _, _, err := conn.runScript(ctx, "INSERT INTO items (name) VALUES ('alpha'), ('beta'), ('gamma')"); err != nil {
		t.Fatalf("insert: %v", err)
	}

	// Read back through the script path; decimal/text fidelity asserted.
	res, _, err := conn.runScript(ctx, "SELECT id, name, CAST(id AS TEXT) FROM items ORDER BY id")
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if res == nil || len(res.Rows) != 3 || res.Rows[0][1] != "alpha" || res.Rows[2][1] != "gamma" {
		t.Fatalf("unexpected rows: %+v", res)
	}

	// Catalog through the kernel paths.
	schemas, err := conn.listSchemas(ctx)
	if err != nil {
		t.Fatalf("schemas: %v", err)
	}
	tables := 0
	for _, s := range schemas {
		tables += len(s.Tables)
	}
	if tables == 0 {
		t.Fatal("catalog listed no tables")
	}

	// Row browsing (the data tab's path).
	page, err := conn.browseRows(ctx, "", "items", 1, 2, nil, nil, nil)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	if len(page.Rows) != 2 || page.Note == "" {
		t.Fatalf("browse page wrong: %d rows, note %q", len(page.Rows), page.Note)
	}

	// EXPLAIN wraps in the engine's plan statement and returns its rows.
	plan, err := conn.explain(ctx, "SELECT * FROM items WHERE id = 1")
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if len(plan.Rows) == 0 || len(plan.Columns) == 0 {
		t.Fatalf("explain returned nothing: %+v", plan)
	}

	// Structure (the structure tab's path).
	detail, err := conn.describeTable(ctx, "", "items")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if len(detail.Columns) != 2 || !detail.Columns[0].IsPrimaryKey {
		t.Fatalf("describe wrong: %+v", detail.Columns)
	}
	if detail.DDL == "" {
		t.Fatal("describe returned no DDL")
	}

	// A syntax error surfaces as an error, not a crash.
	if _, _, err := conn.runScript(ctx, "SELETC nope"); err == nil {
		t.Fatal("a broken statement was accepted")
	}

	// Statement result (no result set) renders the OK line.
	ok, msgs, err := conn.runScript(ctx, "DELETE FROM items WHERE name = 'gamma'")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if ok != nil || len(msgs) != 1 {
		t.Fatalf("statement result wrong: view %v, msgs %d", ok, len(msgs))
	}

	// Cancellation: a long-running statement is interrupted by the scope's
	// cancel (a fast one can finish before the cancellation lands, so this
	// deliberately uses an expensive query).
	slow, slowCancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		conn.mu.Lock()
		scope := conn.ctx
		conn.mu.Unlock()
		stop := context.AfterFunc(scope, slowCancel)
		defer stop()
		d, _ := conn.Driver.AsSQL()
		_, err := d.Execute(slow, "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 20000000) SELECT COUNT(*) FROM c")
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	conn.cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the cancelled long query completed without error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cancelled query neither returned nor errored")
	}

	// Transactions are SQL-level in this client (the kernel's session tx runs
	// on a dedicated connection the pool-path Execute cannot reach 鈥?a client
	// UI driving it would run statements outside the tx it claims). BEGIN/
	// COMMIT as statements is the supported shape, and the guard sees each.
	if _, _, err := conn.runScript(ctx, "BEGIN"); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, _, err := conn.runScript(ctx, "INSERT INTO items (name) VALUES ('tx-row')"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if _, _, err := conn.runScript(ctx, "ROLLBACK"); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	check, _, err := conn.runScript(ctx, "SELECT COUNT(*) FROM items WHERE name = 'tx-row'")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if check == nil || check.Rows[0][0] != "0" {
		t.Fatalf("rollback did not discard: %+v", check)
	}

	// Streaming: rows arrive in batches. A 99,999-row recursive read is far
	// the cursor-by-cursor stream. Count the batches and every row, and check
	// the last frame is the terminal one. The CTE yields 1..100000 inclusive.
	const total = 100000
	batches, lastBatchRows, terminal := 0, 0, 0
	stream, err := conn.streamQuery(ctx,
		"WITH RECURSIVE s(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM s WHERE x < 100000) SELECT x FROM s",
		func(v *resultView, done bool) {
			if done {
				terminal++
				return
			}
			batches++
			// Each frame carries the view accumulated so far, not a delta.
			lastBatchRows = len(v.Rows)
		})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if terminal != 1 {
		t.Fatalf("the stream sent %d terminal frames, want exactly 1", terminal)
	}
	if batches < 2 {
		t.Fatalf("the stream sent %d batches, want several (500 rows each)", batches)
	}
	if stream == nil || len(stream.Rows) != total {
		t.Fatalf("the stream returned %d rows, want all %d (materialization cap bypassed)",
			len(stream.Rows), total)
	}
	if stream.Trunc {
		t.Fatal("a 100,000-row read at the 100,000-row bound must not report truncation")
	}
	if lastBatchRows != total {
		t.Fatalf("the last batch held %d rows, want %d", lastBatchRows, total)
	}

	// The bound stops the stream: the same read with a small cap stops early,
	// reports itself truncated, and never exceeds the cap.
	conn.exportCap = 1000
	capped, err := conn.streamQuery(ctx,
		"WITH RECURSIVE s(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM s WHERE x < 100000) SELECT x FROM s", nil)
	if err != nil {
		t.Fatalf("capped stream: %v", err)
	}
	if capped == nil || len(capped.Rows) != 1000 {
		t.Fatalf("the capped stream returned %d rows, want the 1000-row bound", len(capped.Rows))
	}
	if !capped.Trunc {
		t.Fatal("a stream stopped at its bound must report itself truncated")
	}

	// The kernel's keyset path accepts an After cursor on a sorted request:
	// page 1 with a sort, then page 2 via the After cursor of the last row.
	// (Enough rows for two pages: 1,2 stayed after the deletes above.)
	if _, _, err := conn.runScript(ctx, "INSERT INTO items (name) VALUES ('delta'), ('epsilon'), ('zeta')"); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	sqlD, _ := conn.Driver.AsSQL()
	req := &dbcore.TableRowsRequest{Page: 1, PageSize: 2, Sort: []dbcore.SortKey{{Column: "id"}}}
	p1, err := sqlD.BrowseRows(ctx, "", "items", req)
	if err != nil {
		t.Fatalf("keyset page 1: %v", err)
	}
	if len(p1.Rows) == 0 {
		t.Fatal("keyset page 1 empty")
	}
	after := []dbcore.Value{p1.Rows[len(p1.Rows)-1][0]}
	req2 := &dbcore.TableRowsRequest{Page: 2, PageSize: 2, Sort: []dbcore.SortKey{{Column: "id"}}, After: after}
	p2, err := sqlD.BrowseRows(ctx, "", "items", req2)
	if err != nil {
		t.Fatalf("keyset page 2: %v", err)
	}
	if len(p2.Rows) == 0 {
		t.Fatal("keyset page 2 empty 鈥?the cursor did not continue")
	}
	if p2.Rows[0][0].String() == p1.Rows[0][0].String() {
		t.Fatal("keyset page 2 repeated page 1's first row")
	}
}
