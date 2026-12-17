package main

// vqbdrag.go — the canvas drag that creates a JOIN between two tables.
//
// DBeaver's visual query builder connects tables by dragging them, and the
// condition appears automatically from the foreign keys the navigator loaded.
// Here the same idea is achieved without a free-form connector line: dragging
// a table box onto another table box appends the derived condition to the form
//'s JOIN field, which vqbBuildSQL already turns into the ON clause.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// vqbDragHint is one candidate drop target produced by dragging a main box
// onto another table.
type vqbDragHint struct {
	// From is the table being dragged (its node ID).
	From string
	// To is the table the box is dropped on.
	To string
	// Conditions are the derived JOIN conditions (may be several for a
	// composite key).
	Conditions []string
	// Reason says where the condition came from, so a mistaken guess is
	// visible in the status line.
	Reason string
}

// vqbDragHintsFor returns the candidates offered when dragging `from` over
// `to`. The condition comes from the two tables' foreign keys — the same
// derivation the "自动建议" button uses — so what the user drops is already
// supported by the builder. An empty list means "drop and type the condition".
func (m *model) vqbDragHints(from, to string) []vqbDragHint {
	main, join := from, to
	if from == "" {
		from = main
	}
	if to == "" {
		to = join
	}
	if from == to {
		return nil
	}
	decls := catalogFKsBetween(main, join, m.schemas)
	if len(decls) == 0 {
		return nil
	}
	var out []vqbDragHint
	for _, decl := range decls {
		cond := conditionBetween(main, join, decl, m.dialectOfDetail())
		if cond == "" {
			continue
		}
		out = append(out, vqbDragHint{
			From:       main,
			To:         join,
			Conditions: []string{cond},
			Reason:     sourceLabel(decl.FK, decl.Declared),
		})
	}
	return out
}

// applyDragHint fills the form's JOIN field from the hint the drop landed on,
// so the SQL builder uses exactly the condition the drag produced.
func (m *model) applyDragHint(h vqbDragHint) {
	m.vqb = m.vqbWithJoinState(h)
}

// vqbWithJoinState copies the builder state with a JOIN condition from the
// hint, so the SQL builder uses exactly the condition the drag produced.
func (m *model) vqbWithJoinState(h vqbDragHint) vqbState {
	s := m.vqb
	joins := s.allJoins()
	if len(joins) == 0 {
		joins = []vqbJoin{{}}
	}
	// The drag connects the main table to a joined one: set the first join's
	// table and condition, keeping any additional joins untouched.
	joins[0] = vqbJoin{Table: h.To, On: strings.Join(h.Conditions, " AND ")}
	s.setJoins(joins)
	return s
}

// vqbDragDropHint maps a drop on the canvas to the hint that produced it, so
// the UI can offer the derived condition before the row is committed.
func (m *model) vqbDragDropHint(from, to string) (vqbDragHint, bool) {
	hints := m.vqbDragHints(from, to)
	if len(hints) == 0 {
		return vqbDragHint{}, false
	}
	return hints[0], true
}

// vqbDragConnect fills the JOIN condition from a canvas drop. There is one
// main and one joined table in the form, so no box identity needs decoding:
// the pair is already in m.vqb. If the catalog offers no key for it the drop
// reports that plainly instead of leaving a blank JOIN condition.
func (m *model) vqbDragConnect() {
	main, join := strings.TrimSpace(m.vqb.MainTable), strings.TrimSpace(m.vqb.JoinTable)
	if main == "" || join == "" {
		m.toast.Show(tr("先选主表和关联表，画布才能生成 JOIN 条件"), "", ui.ToastWarning)
		return
	}
	h, ok := m.vqbDragDropHint(main, join)
	if !ok {
		m.toast.Show(tr("这两张表之间没有可用的外键"), tr("请手写 JOIN 条件"), ui.ToastWarning)
		return
	}
	m.applyDragHint(h)
	m.toast.Show(tr("JOIN 条件已填入"), h.Reason, ui.ToastSuccess)
	m.requestRepaint()
}
