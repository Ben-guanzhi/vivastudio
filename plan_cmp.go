package main

// plan_cmp.go — the plan comparison dialog: two statements, two plans, one
// aligned report. The left statement is usually the plan already generated
// (pre-index), the right the rewritten one (post-index) — the report says
// whether the total cost moved and which positions changed.

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/ui"
)

// planCmpState is the dialog's transient state: the two statements and the
// outcome of running both plans.
type planCmpState struct {
	LeftSQL  string
	RightSQL string
	Done     bool
	Rows     []planDiffRow
	Left     *planNode
	Right    *planNode
	LeftRaw  string
	RightRaw string
	Err      string
}

// planCmpDialog renders the comparison: two statement fields, the report,
// and the aligned positions. The plans run through the same effect path the
// toolbar's 计划 button uses, so dialect handling stays in one place.
func (m *model) planCmpDialog(c ui.C) {
	ui.Modal(c, &m.planCmpOpen, tr("计划对比"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("左右各输入一条语句（或同一语句的两个版本），对比它们的执行计划。")).FontSize(10).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("左")).FontSize(11).Bold().Width(20)
				ui.TextField(c, &m.planCmp.LeftSQL, tr("原语句"), "").Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("右")).FontSize(11).Bold().Width(20)
				ui.TextField(c, &m.planCmp.RightSQL, tr("改写后"), "").Grow(1)
			})
			if ui.Button(c, tr("对比计划")).Outline().Small().Clicked() {
				m.runPlanCompare()
			}
			if m.planCmp.Err != "" {
				ui.Text(c, m.planCmp.Err).FontSize(11).Color(c.Theme().Danger)
			}
			if m.planCmp.Done {
				m.planCmpReport(c)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.planCmpOpen = false
			}
		})
	})
}

// planCmpReport renders the aligned report: the headline, the per-position
// table, and both trees for context.
func (m *model) planCmpReport(c ui.C) {
	theme := c.Theme()
	headline := planDiffSummary(m.planCmp.Left, m.planCmp.Right)
	ui.Text(c, headline).FontSize(12).Bold()
	if !planDiffHasFindings(m.planCmp.Rows) {
		ui.Text(c, tr("两个计划一致：没有可报告的差异。")).FontSize(11).Muted()
		return
	}
	ui.Text(c, tr("差异位置")).FontSize(11).Bold().Muted()
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, tr("#")).FontSize(10).Muted().Width(28)
		ui.Text(c, tr("左")).FontSize(10).Muted().Grow(1)
		ui.Text(c, tr("右")).FontSize(10).Muted().Grow(1)
	})
	for _, row := range m.planCmp.Rows {
		if row.Kind == "same" {
			continue
		}
		color := theme.Accent
		if row.Kind == "only-left" || row.Kind == "only-right" {
			color = theme.Danger
		}
		ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("%d", row.Pos)).FontSize(10).Muted().Mono().Width(28)
			ui.Text(c, planDiffRowLabel(row.LeftName, row.LeftCost, row.LeftRows)).FontSize(10).Mono().Grow(1)
			ui.Text(c, planDiffRowLabel(row.RightName, row.RightCost, row.RightRows)).FontSize(10).Mono().Grow(1)
			ui.Text(c, planDiffKindLabel(row.Kind)).FontSize(10).Color(color).Width(60)
		})
	}
	// Both trees, for the operator detail the table cannot carry.
	for _, side := range []struct {
		label string
		root  *planNode
	}{{tr("左计划"), m.planCmp.Left}, {tr("右计划"), m.planCmp.Right}} {
		if side.root == nil {
			continue
		}
		ui.Text(c, side.label).FontSize(11).Bold().Muted()
		m.renderPlanNode(c, *side.root, 0, "")
	}
}

// planDiffKindLabel names an alignment kind for the report.
func planDiffKindLabel(kind string) string {
	switch kind {
	case "changed":
		return tr("已变化")
	case "only-left":
		return tr("仅左侧")
	case "only-right":
		return tr("仅右侧")
	default:
		return tr("一致")
	}
}

// planCmpRowsText renders the diff rows as text, for the copy button.
func (m *model) planCmpRowsText() string {
	var b strings.Builder
	b.WriteString(planDiffSummary(m.planCmp.Left, m.planCmp.Right) + "\n")
	for _, row := range m.planCmp.Rows {
		if row.Kind == "same" {
			continue
		}
		fmt.Fprintf(&b, "#%d [%s] %s | %s\n", row.Pos, planDiffKindLabel(row.Kind),
			planDiffRowLabel(row.LeftName, row.LeftCost, row.LeftRows),
			planDiffRowLabel(row.RightName, row.RightCost, row.RightRows))
	}
	return b.String()
}
