package main

// cmp_test.go — the data-compare flow: form validation, key derivation, and
// the read-both-sides → diff pipeline against two real SQLite files.

import (
	"context"
	"testing"
	"time"
)

func TestArmDataCompareValidation(t *testing.T) {
	m := newTestModel(t)

	// No connection at all.
	m.armDataCompare()
	if m.cmpRunning || m.cmpErr == "" {
		t.Fatalf("no-connection arm: running=%v err=%q", m.cmpRunning, m.cmpErr)
	}

	// A connection but no target chosen.
	conn := openLiveConn(t)
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	m.schemas = []schemaNode{{Name: ""}} // single empty schema → "" is the schema
	m.armDataCompare()
	if m.cmpRunning || m.cmpErr == "" {
		t.Fatalf("no-target arm: running=%v err=%q", m.cmpRunning, m.cmpErr)
	}

	// Target chosen, no table anywhere.
	m.cmpTargetConn = conn.Profile.Name
	m.armDataCompare()
	if m.cmpRunning || m.cmpErr == "" {
		t.Fatalf("no-table arm: running=%v err=%q", m.cmpRunning, m.cmpErr)
	}

	// Everything set: the key carries both connections, the table and the cap.
	m.cmpTable = "items"
	m.armDataCompare()
	if !m.cmpRunning {
		t.Fatal("compare did not arm")
	}
	if m.cmpKey.left != conn || m.cmpKey.right != conn || m.cmpKey.leftTable != "items" || m.cmpKey.limit != 5000 {
		t.Fatalf("key = %+v", m.cmpKey)
	}
}

func TestDataCompareEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	left := openLiveConn(t)
	if _, _, err := left.runScript(ctx,
		"CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);"+
			"INSERT INTO items (id, name) VALUES (1,'a'), (2,'b')"); err != nil {
		t.Fatalf("left seed: %v", err)
	}
	right := openLiveConn(t)
	right.Profile.Name = "right"
	if _, _, err := right.runScript(ctx,
		"CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);"+
			"INSERT INTO items (id, name) VALUES (1,'a'), (2,'c'), (3,'d')"); err != nil {
		t.Fatalf("right seed: %v", err)
	}

	// The key comes from the left table's primary key.
	if pks := primaryKeyOf(ctx, left, "", "items"); len(pks) != 1 || pks[0] != "id" {
		t.Fatalf("primary key = %v, want [id]", pks)
	}

	leftRows, leftCols, err := left.readTableRows(ctx, "", "items", 5000)
	if err != nil {
		t.Fatalf("left read: %v", err)
	}
	rightRows, rightCols, err := right.readTableRows(ctx, "", "items", 5000)
	if err != nil {
		t.Fatalf("right read: %v", err)
	}
	rep := diffRowsetsReport(
		rowset{Columns: leftCols, Rows: leftRows},
		rowset{Columns: rightCols, Rows: rightRows},
		primaryKeyOf(ctx, left, "", "items"), 500)

	if rep.LeftRows != 2 || rep.RightRows != 3 {
		t.Fatalf("row counts = %d/%d, want 2/3", rep.LeftRows, rep.RightRows)
	}
	if rep.Same != 1 || rep.Changed != 1 || rep.OnlyRight != 1 || rep.OnlyLeft != 0 {
		t.Fatalf("counts = same:%d changed:%d onlyR:%d onlyL:%d",
			rep.Same, rep.Changed, rep.OnlyRight, rep.OnlyLeft)
	}
	var changed *rowDiff
	for i := range rep.Diffs {
		if rep.Diffs[i].Kind == "changed" {
			changed = &rep.Diffs[i]
		}
	}
	if changed == nil || changed.Key != "2" || len(changed.Changed) != 1 || changed.Changed[0] != "name" {
		t.Fatalf("changed diff = %+v", changed)
	}
	if len(rep.KeyUsed) != 1 || rep.KeyUsed[0] != "id" {
		t.Fatalf("key used = %v", rep.KeyUsed)
	}
}
