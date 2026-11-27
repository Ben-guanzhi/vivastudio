package main

// oracle_plan_live_test.go — Oracle graphical execution plan verified against
// a REAL Oracle instance (system/FREEPDB1 on localhost:1521). Unlike the pure
// parser test, this drives the client's own EXPLAIN PLAN + DBMS_XPLAN path,
// so it proves the dialect recipe and the parser agree with the server.
//
// Prerequisites: start poly-oracle and use service FREEPDB1, user system.

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestOraclePlanLive(t *testing.T) {
	plugins.load()
	profile := connProfile{
		Name: "oracle-plan-live", Kind: "oracle", Host: "127.0.0.1", Port: 1521,
		User: "system", Database: "FREEPDB1",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	conn, err := openConnection(ctx, profile, "oracle", "", "")
	if err != nil {
		t.Skipf("no live Oracle (system/FREEPDB1@127.0.0.1:1521): %v", err)
	}
	defer conn.Close()
	// Seed a table if one is not already present from an earlier run.
	if _, err := conn.execOne(ctx, "CREATE TABLE VIVA_PLAN_PROBE (id NUMBER PRIMARY KEY, name VARCHAR2(64))"); err != nil {
		if !strings.Contains(err.Error(), "ORA-00955") {
			t.Fatalf("seed: %v", err)
		}
	}
	if _, err := conn.execOne(ctx, "EXPLAIN PLAN FOR SELECT * FROM VIVA_PLAN_PROBE WHERE id = 1"); err != nil {
		t.Fatalf("explain plan: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT * FROM TABLE(DBMS_XPLAN.DISPLAY(NULL, NULL, 'ALL'))")
	if err != nil {
		t.Fatalf("display: %v", err)
	}
	var b strings.Builder
	for _, row := range view.Rows {
		b.WriteString(strings.Join(row, " | "))
		b.WriteByte('\n')
	}
	root, err := parseOraclePlan(b.String())
	if err != nil {
		t.Fatalf("parse live Oracle plan: %v", err)
	}
	if root.Kind != "SELECT STATEMENT" {
		t.Fatalf("root kind = %q, want SELECT STATEMENT", root.Kind)
	}
	if planRows(root) < 2 {
		t.Fatalf("plan rows = %d, want at least root + one operator", planRows(root))
	}
	if len(planFlatten(root)) < 2 {
		t.Fatal("plan tree has no child operators")
	}
}
