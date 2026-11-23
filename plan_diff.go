package main

// plan_diff.go — comparing two execution plans of one statement family: the
// plan before an index and after, a rewritten JOIN against the original.
// The two trees are flattened and aligned by position, because two plans of
// the same statement rarely have the same shape — the useful report is
// where they stopped matching, plus each side's totals.

import (
	"fmt"
	"strings"
)

// planDiffRow is one aligned position of the two flattened trees.
// Kind is "same" (same operator, same estimates), "changed" (same position,
// different operator or estimates), "only-left" / "only-right" (one tree is
// deeper at that position).
type planDiffRow struct {
	Pos       int
	LeftName  string
	RightName string
	LeftCost  float64
	RightCost float64
	LeftRows  int64
	RightRows int64
	Kind      string
}

// planTotals is the headline a comparison opens with: a plan whose total
// cost dropped is the interesting one, whatever the per-node detail says.
type planTotals struct {
	Nodes int
	Cost  float64
	Rows  int64
}

func planTotalsOf(root *planNode) planTotals {
	nodes, cost, rows := 0, 0.0, int64(0)
	var walk func(n *planNode)
	walk = func(n *planNode) {
		if n == nil {
			return
		}
		nodes++
		cost += n.Cost
		rows += n.Rows
		for _, c := range n.Children {
			walk(&c)
		}
	}
	walk(root)
	return planTotals{Nodes: nodes, Cost: cost, Rows: rows}
}

// diffPlanTrees aligns two flattened plans position by position. An estimate
// differs by more than 1% (or flips zero/nonzero) counts as changed — the
// planner's own numbers are estimates, and a 0.4% wiggle is not a finding.
func diffPlanTrees(left, right *planNode) []planDiffRow {
	l := planFlatten(left)
	r := planFlatten(right)
	n := max(len(l), len(r))
	out := make([]planDiffRow, 0, n)
	for i := 0; i < n; i++ {
		row := planDiffRow{Pos: i + 1}
		if i < len(l) {
			row.LeftName, row.LeftCost, row.LeftRows = l[i].Name, l[i].Cost, l[i].Rows
		}
		if i < len(r) {
			row.RightName, row.RightCost, row.RightRows = r[i].Name, r[i].Cost, r[i].Rows
		}
		switch {
		case i >= len(l):
			row.Kind = "only-right"
		case i >= len(r):
			row.Kind = "only-left"
		case row.LeftName != row.RightName:
			row.Kind = "changed"
		case planCostDiffers(row.LeftCost, row.RightCost) || row.LeftRows != row.RightRows:
			row.Kind = "changed"
		default:
			row.Kind = "same"
		}
		out = append(out, row)
	}
	return out
}

// planCostDiffers reports whether two cost estimates are different enough to
// report: relative difference over 1%, or one side zero and the other not.
func planCostDiffers(a, b float64) bool {
	if a == b {
		return false
	}
	if a == 0 || b == 0 {
		return true
	}
	hi := a
	if b > hi {
		hi = b
	}
	lo := a
	if b < lo {
		lo = b
	}
	return (hi-lo)/lo > 0.01
}

// planDiffSummary is the headline: the two totals and how they moved, in one
// sentence a user can read before the table.
func planDiffSummary(left, right *planNode) string {
	lt, rt := planTotalsOf(left), planTotalsOf(right)
	move := func(a, b float64) string {
		switch {
		case b < a*0.99:
			return tr("成本下降")
		case b > a*1.01:
			return tr("成本上升")
		default:
			return tr("成本持平")
		}
	}
	return fmt.Sprintf("%s: %s %.2f → %.2f, %s %d → %d",
		tr("对比"), move(lt.Cost, rt.Cost), lt.Cost, rt.Cost,
		tr("估算行数"), lt.Rows, rt.Rows)
}

// planDiffHasFindings reports whether the comparison has anything worth a
// table: identical plans render the headline alone.
func planDiffHasFindings(rows []planDiffRow) bool {
	for _, r := range rows {
		if r.Kind != "same" {
			return true
		}
	}
	return false
}

// planDiffRowLabel renders one row's left/right cell text the tree would
// show, so the diff table and the trees read the same vocabulary.
func planDiffRowLabel(name string, cost float64, rows int64) string {
	if name == "" {
		return tr("（无）")
	}
	parts := []string{name}
	if cost > 0 {
		parts = append(parts, fmt.Sprintf("cost %.2f", cost))
	}
	if rows > 0 {
		parts = append(parts, fmt.Sprintf("rows %d", rows))
	}
	return strings.Join(parts, " · ")
}
