package main

// planoracle_test.go — Oracle DBMS_XPLAN.DISPLAY text plan normalization.
// The fixture is the REAL output captured from a live Oracle 23ai/26ai
// instance (2026-11), not a hand-written guess.

import (
	"strings"
	"testing"
)

const oraclePlanFixture = `Plan hash value: 2667695528

-------------------------------------------------------------------------------------------
| Id  | Operation                   | Name        | Rows  | Bytes | Cost (%CPU)| Time     |
-------------------------------------------------------------------------------------------
|   0 | SELECT STATEMENT            |             |     1 |    56 |     1   (0)| 00:00:01 |
|   1 |  TABLE ACCESS BY INDEX ROWID| VIVA_PROBE  |     1 |    56 |     1   (0)| 00:00:01 |
|*  2 |   INDEX UNIQUE SCAN         | SYS_C008727 |     1 |       |     1   (0)| 00:00:01 |
-------------------------------------------------------------------------------------------

Query Block Name / Object Alias (identified by operation id):
-------------------------------------------------------------

   1 - SEL$1 / "VIVA_PROBE"@"SEL$1"
   2 - SEL$1 / "VIVA_PROBE"@"SEL$1"

Predicate Information (identified by operation id):
---------------------------------------------------

   2 - access("ID"=1)

Column Projection Information (identified by operation id):
-----------------------------------------------------------

   1 - "ID"[NUMBER,22], "VIVA_PROBE"."NAME"[VARCHAR2,64]`

func TestParseOraclePlanTree(t *testing.T) {
	root, err := parseOraclePlan(oraclePlanFixture)
	if err != nil {
		t.Fatalf("parse real Oracle plan: %v", err)
	}
	if root.Kind != "SELECT STATEMENT" || root.Rows != 1 || root.Cost != 1 {
		t.Fatalf("root wrong: %+v", root)
	}
	if len(root.Children) != 1 {
		t.Fatalf("root children = %d, want 1: %+v", len(root.Children), root.Children)
	}
	child := root.Children[0]
	if child.Kind != "TABLE ACCESS BY INDEX ROWID" || child.Name != "VIVA_PROBE" {
		t.Fatalf("child wrong: %+v", child)
	}
	if len(child.Children) != 1 {
		t.Fatalf("grandchildren = %d, want 1", len(child.Children))
	}
	leaf := child.Children[0]
	if leaf.Kind != "INDEX UNIQUE SCAN" || leaf.Name != "SYS_C008727" {
		t.Fatalf("leaf wrong: %+v", leaf)
	}
	if !strings.Contains(leaf.Detail, `access("ID"=1)`) {
		t.Fatalf("leaf predicate missing: %q", leaf.Detail)
	}
	if !strings.Contains(leaf.Detail, "cpu=0") {
		t.Fatalf("leaf cpu missing: %q", leaf.Detail)
	}
	flat := planFlatten(root)
	if len(flat) != 3 {
		t.Fatalf("flatten = %d, want 3", len(flat))
	}
}

func TestParseOraclePlanIgnoresSections(t *testing.T) {
	root, err := parseOraclePlan(oraclePlanFixture)
	if err != nil {
		t.Fatal(err)
	}
	// Section text must not become nodes — only the pipe-prefixed table rows.
	for _, n := range planFlatten(root) {
		if strings.Contains(n.Kind, "Predicate") || strings.Contains(n.Kind, "Projection") {
			t.Fatalf("a section header became a node: %q", n.Kind)
		}
	}
}

func TestParseOraclePlanNoRowsRefused(t *testing.T) {
	if _, err := parseOraclePlan("Plan hash value: 123\n\nsome prose"); err == nil {
		t.Fatal("a text with no plan table rows should be refused")
	}
}

func TestOracleCostParsing(t *testing.T) {
	cost, cpu := oracleCost("  42   (7)")
	if cost != 42 || cpu != "7" {
		t.Fatalf("oracleCost = %v, %q", cost, cpu)
	}
	cost, cpu = oracleCost("1")
	if cost != 1 || cpu != "" {
		t.Fatalf("oracleCost(no cpu) = %v, %q", cost, cpu)
	}
}
