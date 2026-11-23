package main

// plan_cmp_effect.go — running both plans of a comparison through the same
// effect path the toolbar's 计划 button uses. The key carries both
// statements: one effect, two EXPLAINs, one aligned report.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// planCmpKey names one comparison run: one connection, two statements.
type planCmpKey struct {
	conn  *dbConn
	left  string
	right string
	gen   int
}

// planCmpOutcome carries both parsed trees and the raw fallbacks.
type planCmpOutcome struct {
	Left     *planNode
	Right    *planNode
	LeftRaw  string
	RightRaw string
	Err      string
}

// runPlanCompare arms the comparison effect. The dialog's fields are read
// here, on the window thread, and copied into the key (comparable, as keys
// must be).
func (m *model) runPlanCompare() {
	conn := m.activeConn()
	if conn == nil {
		m.toast.Show(tr("没有连接"), tr("先连接一个引擎"), ui.ToastWarning)
		return
	}
	left := strings.TrimSpace(m.planCmp.LeftSQL)
	right := strings.TrimSpace(m.planCmp.RightSQL)
	if left == "" || right == "" {
		m.toast.Show(tr("两条语句都要填"), "", ui.ToastWarning)
		return
	}
	m.gen++
	m.planCmpKey = planCmpKey{conn: conn, left: left, right: right, gen: m.gen}
	m.planCmpOut = planCmpOutcome{}
	m.requestRepaint()
}
