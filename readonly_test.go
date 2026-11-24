package main

// readonly_test.go — a read-only connection refuses writes at the
// connection's execution entry point, so every path that writes through it
// is covered, not just the editor's guard.

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReadOnlyRefusesWritesAndPassesReads(t *testing.T) {
	conn := &dbConn{readOnly: true}
	writes := []string{
		"INSERT INTO t VALUES (1)",
		"UPDATE t SET a = 1",
		"DELETE FROM t",
		"DROP TABLE t",
		"CREATE TABLE t (id INT)",
		"ALTER TABLE t ADD COLUMN x INT",
		"TRUNCATE TABLE t",
		"GRANT SELECT ON t TO u",
	}
	for _, sql := range writes {
		if err := conn.refuseWriteOnReadOnly(sql); !errors.Is(err, errReadOnly) {
			t.Errorf("%q was not refused: %v", sql, err)
		}
	}
	reads := []string{
		"SELECT * FROM t",
		"WITH x AS (SELECT 1) SELECT * FROM x",
		"EXPLAIN SELECT * FROM t",
		"SET TRANSACTION ISOLATION LEVEL READ COMMITTED",
	}
	for _, sql := range reads {
		if err := conn.refuseWriteOnReadOnly(sql); err != nil {
			t.Errorf("read %q was refused: %v", sql, err)
		}
	}
}

func TestWritableConnectionPassesEverything(t *testing.T) {
	conn := &dbConn{readOnly: false}
	for _, sql := range []string{"INSERT INTO t VALUES (1)", "SELECT 1"} {
		if err := conn.refuseWriteOnReadOnly(sql); err != nil {
			t.Errorf("%q was refused on a writable connection: %v", sql, err)
		}
	}
}

// TestReadOnlyGuardIgnoresQuotedWriteWords pins the lexical check: a WHERE
// or an INSERT inside a string literal must not fool the classifier.
func TestReadOnlyGuardIgnoresQuotedWriteWords(t *testing.T) {
	conn := &dbConn{readOnly: true}
	if err := conn.refuseWriteOnReadOnly("SELECT 'DELETE FROM t'"); err != nil {
		t.Fatalf("a string literal triggered the write guard: %v", err)
	}
	if err := conn.refuseWriteOnReadOnly("SELECT 1 WHERE 1 = 1 -- INSERT"); err != nil {
		t.Fatalf("a comment triggered the write guard: %v", err)
	}
}

// TestExecOneArgsRefusesOnReadOnly proves the check is at the execution
// entry point: the statement never reaches a driver.
func TestExecOneArgsRefusesOnReadOnly(t *testing.T) {
	conn := &dbConn{readOnly: true}
	_, err := conn.execOneArgs(context.Background(), "DELETE FROM t")
	if !errors.Is(err, errReadOnly) {
		t.Fatalf("execOneArgs on a read-only connection = %v", err)
	}
}

// TestReadOnlyKVPaths proves the KV half: admin and element writes are
// blocked, and the command console allows reads but refuses writes and
// commands it has not classified as harmless.
func TestReadOnlyKVPaths(t *testing.T) {
	conn := &dbConn{readOnly: true}
	if err := conn.refuseKVWriteOnReadOnly(); !errors.Is(err, errReadOnly) {
		t.Fatalf("a KV admin write was not refused: %v", err)
	}
	for _, cmd := range []string{"GET", "HGETALL", "ZRANGE", "PING"} {
		if err := conn.refuseKVCommandOnReadOnly(strings.Fields(cmd)); err != nil {
			t.Errorf("read command %s was refused: %v", cmd, err)
		}
	}
	for _, cmd := range []string{"SET k v", "DEL k", "FLUSHALL", "SOME_UNKNOWN_CMD"} {
		if err := conn.refuseKVCommandOnReadOnly(strings.Fields(cmd)); !errors.Is(err, errReadOnly) {
			t.Errorf("write/unknown command %q was not refused: %v", cmd, err)
		}
	}
	// A writable connection passes them all.
	conn.readOnly = false
	for _, cmd := range []string{"SET k v", "FLUSHALL", "GET k"} {
		if err := conn.refuseKVCommandOnReadOnly(strings.Fields(cmd)); err != nil {
			t.Errorf("%q was refused on a writable connection: %v", cmd, err)
		}
	}
}

func TestOpenConnectionCarriesReadOnly(t *testing.T) {
	// The flag must be set on the connection, not only on the profile.
	profile := connProfile{Name: "ro", Kind: builtInKind, File: ":memory:", ReadOnly: true}
	conn, err := openConnection(context.Background(), profile, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer conn.Close()
	if !conn.readOnly {
		t.Fatal("the profile's read-only choice did not reach the connection")
	}
}
