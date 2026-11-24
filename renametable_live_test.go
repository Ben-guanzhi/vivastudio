package main

// renametable_live_test.go — a rename against a real engine, then the proof
// that the table moved: the old name is gone and the new one has the rows.
// SQLite is the in-process engine, so this always runs.

import (
	"context"
	"testing"
)

func TestRenameTableLive(t *testing.T) {
	profile := connProfile{Name: "ren-live", Kind: builtInKind, File: ":memory:"}
	conn, err := openConnection(context.Background(), profile, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer conn.Close()
	ctx := context.Background()

	for _, stmt := range []string{
		"CREATE TABLE zz_orders (id INTEGER PRIMARY KEY, note TEXT)",
		"INSERT INTO zz_orders VALUES (1, 'a'), (2, 'b')",
	} {
		if _, err := conn.execOne(ctx, stmt); err != nil {
			t.Fatalf("%.40s: %v", stmt, err)
		}
	}

	stmt, err := renameTableDDL("", "zz_orders", "zz_orders_renamed", "sqlite")
	if err != nil {
		t.Fatalf("ddl: %v", err)
	}
	if _, err := conn.execOne(ctx, stmt); err != nil {
		t.Fatalf("rename: %v", err)
	}

	// The old name is gone.
	if _, err := conn.execOne(ctx, "SELECT count(*) FROM zz_orders"); err == nil {
		t.Fatal("the old table still answers")
	}
	// The new name carries the rows.
	res, err := conn.execOne(ctx, "SELECT count(*) FROM zz_orders_renamed")
	if err != nil {
		t.Fatalf("new table: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != "2" {
		t.Fatalf("renamed table rows = %+v, want 2", res.Rows)
	}

	// And the DDL refuser agrees that renaming again to the same name is a
	// no-op the client must not send.
	if _, err := renameTableDDL("", "zz_orders_renamed", "zz_orders_renamed", "sqlite"); err == nil {
		t.Fatal("a same-name rename was accepted")
	}
}
