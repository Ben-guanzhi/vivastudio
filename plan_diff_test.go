package main

// plan_diff_test.go — two flattened plans align position by position: an
// estimate that moves beyond planner noise is "changed", a different
// operator is "changed", and a deeper tree is "only-*". The headline says
// whether the total cost went up or down.

import (
	"strings"
	"testing"
)

func planLeaf(name string, cost float64, rows int64) planNode {
	return planNode{Name: name, Cost: cost, Rows: rows}
}

func TestPlanDiffIdentical(t *testing.T) {
	a := planLeaf("Seq Scan", 100, 1000)
	rows := diffPlanTrees(&a, &a)
	if len(rows) != 1 || rows[0].Kind != "same" {
		t.Fatalf("rows = %+v", rows)
	}
	if planDiffHasFindings(rows) {
		t.Fatal("identical plans reported findings")
	}
}

func TestPlanDiffCostMove(t *testing.T) {
	a := planLeaf("Seq Scan", 100, 1000)
	b := planLeaf("Index Scan", 2, 10)
	rows := diffPlanTrees(&a, &b)
	if len(rows) != 1 || rows[0].Kind != "changed" {
		t.Fatalf("rows = %+v, want changed", rows)
	}
	if !planDiffHasFindings(rows) {
		t.Fatal("a 50x cost drop is not a finding?")
	}
	// A 0.4% wiggle is planner noise, not a finding.
	a2 := planLeaf("Seq Scan", 100, 1000)
	b2 := planLeaf("Seq Scan", 100.4, 1000)
	if rows := diffPlanTrees(&a2, &b2); planDiffHasFindings(rows) {
		t.Fatalf("planner noise reported as a finding: %+v", rows)
	}
}

func TestPlanDiffDepthChange(t *testing.T) {
	a := planLeaf("Seq Scan", 100, 1000)
	b := planNode{Name: "Nested Loop", Cost: 5, Rows: 10,
		Children: []planNode{planLeaf("Index Scan", 2, 10)}}
	rows := diffPlanTrees(&a, &b)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Kind != "changed" || rows[1].Kind != "only-right" {
		t.Fatalf("kinds = %s / %s", rows[0].Kind, rows[1].Kind)
	}
}

func TestPlanTotalsSumTheTree(t *testing.T) {
	tree := planNode{Name: "root", Cost: 10, Rows: 1,
		Children: []planNode{
			planLeaf("a", 5, 100),
			planLeaf("b", 7, 200),
		}}
	tot := planTotalsOf(&tree)
	if tot.Nodes != 3 || tot.Cost != 22 || tot.Rows != 301 {
		t.Fatalf("totals = %+v", tot)
	}
}

func TestPlanDiffSummaryNamesTheDirection(t *testing.T) {
	a := planLeaf("Seq Scan", 100, 1000)
	b := planLeaf("Index Scan", 2, 10)
	s := planDiffSummary(&a, &b)
	if !strings.Contains(s, tr("成本下降")) {
		t.Fatalf("summary = %q", s)
	}
	s = planDiffSummary(&b, &a)
	if !strings.Contains(s, tr("成本上升")) {
		t.Fatalf("summary = %q", s)
	}
}

func TestPlanDiffRowLabelEmptySide(t *testing.T) {
	if got := planDiffRowLabel("", 0, 0); got != tr("（无）") {
		t.Fatalf("label = %q", got)
	}
	if got := planDiffRowLabel("Index Scan", 2, 10); !strings.Contains(got, "Index Scan") {
		t.Fatalf("label = %q", got)
	}
}
