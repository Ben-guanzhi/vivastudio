package main

// tx_test.go — the manual transaction (DBeaver's commit mode) against the
// real built-in SQLite driver: the pool-path routing hazard the old comment
// warned about is closed by construction, and these tests pin it. A statement
// inside an open manual transaction MUST land inside it — committed only by
// CommitManualTx, gone after RollbackManualTx — including the automatic
// first-statement Begin of manual mode.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func newLiveConn(t *testing.T) *dbConn {
	t.Helper()
	conn, _, err := openLiveFile(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return conn
}

// openLiveFile opens one temp SQLite file and returns the connection plus
// the path, so a second connection can open the SAME file — the reader that
// must not see uncommitted writes. The temp dir's removal is best-effort:
// Windows releases a SQLite file's lock a beat after Close, and a leftover
// temp dir must not fail an otherwise green test.
func openLiveFile(t *testing.T) (*dbConn, string, error) {
	t.Helper()
	dir, err := os.MkdirTemp("", "vivastudio-tx-*")
	if err != nil {
		return nil, "", err
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	file := filepath.Join(dir, "tx.db")
	conn, err := openConnection(context.Background(), connProfile{Name: "tx-live", Kind: builtInKind, File: file}, "", "", "")
	return conn, file, err
}

func countRows(t *testing.T, conn *dbConn, table string) int {
	t.Helper()
	res, err := conn.execOne(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		t.Fatalf("count shape wrong: %+v", res)
	}
	n := 0
	for _, r := range res.Rows[0][0] {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func TestManualTxCommitPersists(t *testing.T) {
	conn, file, err := openLiveFile(t)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)
	ctx := context.Background()
	if _, err := conn.execOne(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if !conn.InManualTx() {
		t.Fatal("Begin did not open the transaction")
	}
	// The write rides the held transaction: visible to the same connection,
	// but not committed (a second connection on the same file must not see
	// it — SQLite holds it uncommitted until the COMMIT).
	if _, err := conn.execOne(ctx, "INSERT INTO t (id, v) VALUES (1, 'a')"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if countRows(t, conn, "t") != 1 {
		t.Fatal("the write is not visible inside its own transaction")
	}
	other, err := openConnection(context.Background(), connProfile{Name: "tx-reader", Kind: builtInKind, File: file}, "", "", "")
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	t.Cleanup(other.Close)
	if n := countRows(t, other, "t"); n != 0 {
		t.Fatalf("an uncommitted write leaked to another connection: %d rows", n)
	}
	if err := conn.CommitManualTx(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if conn.InManualTx() {
		t.Fatal("commit left the transaction open")
	}
	if n := countRows(t, other, "t"); n != 1 {
		t.Fatalf("the committed write did not persist: %d rows", n)
	}
}

func TestManualTxRollbackDiscards(t *testing.T) {
	conn := newLiveConn(t)
	ctx := context.Background()
	if _, err := conn.execOne(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := conn.execOne(ctx, "INSERT INTO t (id, v) VALUES (1, 'a')"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if err := conn.RollbackManualTx(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if conn.InManualTx() {
		t.Fatal("rollback left the transaction open")
	}
	if n := countRows(t, conn, "t"); n != 0 {
		t.Fatalf("rollback did not discard the write: %d rows", n)
	}
}

func TestManualModeAutoBeginsOnFirstStatement(t *testing.T) {
	conn := newLiveConn(t)
	ctx := context.Background()
	if _, err := conn.execOne(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Flip the mode; the next statement opens the transaction by itself.
	conn.txmu.Lock()
	conn.manualMode = true
	conn.txmu.Unlock()
	if _, err := conn.execOne(ctx, "INSERT INTO t (id, v) VALUES (1, 'a')"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if !conn.InManualTx() {
		t.Fatal("manual mode did not auto-begin on the first statement")
	}
	// The second statement joins the SAME transaction (the count above and
	// this insert see one consistent world).
	if _, err := conn.execOne(ctx, "INSERT INTO t (id, v) VALUES (2, 'b')"); err != nil {
		t.Fatalf("second insert: %v", err)
	}
	if countRows(t, conn, "t") != 2 {
		t.Fatal("statements of one manual session do not share the transaction")
	}
	if err := conn.RollbackManualTx(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if n := countRows(t, conn, "t"); n != 0 {
		t.Fatalf("rollback lost writes: %d rows", n)
	}
}
