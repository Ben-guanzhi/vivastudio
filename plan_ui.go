package main

// plan_ui.go — the graphical execution-plan pane. It renders the normalized
// planNode tree from plan.go as an indented operator tree with per-node
// estimates, and keeps the raw payload (or the parse error) in a collapsible
// strip so nothing is hidden when a dialect's JSON shape is unexpected.

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// planPane renders the last structured plan. A missing plan is an explicit empty
// state that names the gesture which fills it.
func (m *model) planPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("执行计划")).FontSize(14).Bold()
			if m.planOutcome.Format != "" {
				ui.Text(c, strings.ToUpper(m.planOutcome.Format)).FontSize(10).Muted().Mono()
			}
			ui.Spacer(c)
			// Optimize with AI: the plan is the evidence, so hand it over
			// rather than asking the model to guess from the SQL alone.
			if ui.Button(c, tr("AI 优化")).Ghost().XSmall().Tooltip(tr("把语句与这份计划交给 AI 提优化建议")).Clicked() {
				c.After(func() { m.aiOptimizeRun() })
			}
			if ui.Button(c, tr("对比")).Ghost().XSmall().Tooltip(tr("两个语句的执行计划对比")).Clicked() {
				m.planCmpOpen = true
				m.requestRepaint()
			}
			if m.planOutcome.Raw != "" {
				if ui.Button(c, tr("复制原文")).Ghost().XSmall().Clicked() {
					c.After(func() {
						_ = app.SetClipboardText(m.planOutcome.Raw)
						m.toast.Show(tr("已复制执行计划原文"), "", ui.ToastSuccess)
					})
				}
			}
		})
		if m.planOutcome.Err != "" {
			ui.Text(c, m.planOutcome.Err).FontSize(12).Color(theme.Danger)
		}
		if m.planOutcome.Root == nil {
			if m.planOutcome.Raw == "" && m.planOutcome.Err == "" {
				ui.Text(c, tr("点工具栏的“计划”（或 EXPLAIN 第一条语句）生成图形化执行计划。")).FontSize(12).Muted()
				return
			}
			// No tree, but there is a raw plan: show it verbatim.
			ui.Scroll(c).Fill().Children(func() {
				ui.Paragraph(c, m.planOutcome.Raw, 200).FontSize(11).Mono()
			})
			return
		}
		ui.Scroll(c).Fill().Gap(2).Children(func() {
			m.renderPlanNode(c, *m.planOutcome.Root, 0, "")
		})
		// The raw payload stays available for diagnosis (a parse that dropped
		// detail is still inspectable).
		if m.planOutcome.Raw != "" && m.planOutcome.Format == "json" {
			ui.Text(c, tr("原始 JSON（前 20 行）")).FontSize(10).Bold().Muted()
			ui.Paragraph(c, firstNLines(m.planOutcome.Raw, 20), 20).FontSize(10).Mono()
		}
	})
}

// renderPlanNode draws one node and its children with an ASCII tree trunk. Each
// row names the operator, its object, the estimates and the detail string — the
// information a DBeaver-style plan column set would carry, in one readable line.
func (m *model) renderPlanNode(c ui.C, node planNode, depth int, prefix string) {
	theme := c.Theme()
	connector := "├─ "
	if prefix == "last" {
		connector = "└─ "
	}
	label := node.Kind
	if node.Name != "" && node.Name != node.Kind {
		label += " · " + node.Name
	}
	ui.Row(c).FillWidth().PadY(2).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, strings.Repeat("    ", depth)+connector+label).FontSize(12).Mono().Color(theme.Accent)
		if node.Rows > 0 {
			ui.Text(c, fmt.Sprintf(tr("≈%d 行"), node.Rows)).FontSize(10).Muted().Mono()
		}
		if node.Cost > 0 {
			ui.Text(c, fmt.Sprintf("cost %.2f", node.Cost)).FontSize(10).Muted().Mono()
		}
		if node.Detail != "" {
			ui.Text(c, node.Detail).FontSize(10).Muted().Grow(1)
		}
	})
	for i := range node.Children {
		childPrefix := ""
		if prefix == "last" || depth == 0 && i == len(node.Children)-1 {
			childPrefix = "last"
		}
		// The root's children get the "last" marker on the final sibling.
		if depth == 0 {
			childPrefix = ""
			if i == len(node.Children)-1 {
				childPrefix = "last"
			}
		}
		m.renderPlanNode(c, node.Children[i], depth+1, childPrefix)
	}
}

// firstNLines keeps a long raw plan to its first n lines for the preview strip.
func firstNLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, "\n")
}
