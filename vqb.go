package main

// vqb.go — the visual query builder (DBeaver's visual query builder, in
// dialog form): pick a main table, optionally join a second one on a
// condition, tick the columns, add a WHERE and an ORDER BY, and the SELECT
// statement is built. The builder writes SQL; it never runs it.

import (
	"fmt"
	"sort"
	"strings"
)

// vqbJoin is one joined table and its ON condition.
type vqbJoin struct {
	Table string
	On    string
}

// vqbState is the builder's dialog state. Tick holds the chosen columns as
// "table.column" so a two-table build cannot tick the same column name
// twice; Where and Order stay free text, because that is what they are.
//
// JoinTable/JoinOn are the FIRST join and are kept for compatibility with the
// form's original single-JOIN controls and older saved state. Joins holds
// every join; the first element mirrors JoinTable/JoinOn so both views edit
// the same state. A join without a condition is never emitted.
type vqbState struct {
	MainTable  string
	JoinTable  string
	JoinOn     string
	Joins      []vqbJoin
	Tick       map[string]bool
	Where      string
	Order      string
	TickSource string // the table the tick list was built from
}

// allJoins returns the builder's joins, with the legacy first-join fields
// treated as a join when Joins is empty (older state and tests).
func (s vqbState) allJoins() []vqbJoin {
	if len(s.Joins) == 0 {
		if j := strings.TrimSpace(s.JoinTable); j != "" {
			return []vqbJoin{{Table: j, On: s.JoinOn}}
		}
		return nil
	}
	return s.Joins
}

// setJoins writes a join list and mirrors its first element into the legacy
// fields, so the form and the SQL builder agree.
func (s *vqbState) setJoins(joins []vqbJoin) {
	s.Joins = append([]vqbJoin(nil), joins...)
	if len(s.Joins) > 0 {
		s.JoinTable = s.Joins[0].Table
		s.JoinOn = s.Joins[0].On
	} else {
		s.JoinTable, s.JoinOn = "", ""
	}
}

// addJoin appends a join, rejecting the same table twice: joining a table to
// itself under two aliases is a different feature the builder does not model.
func (s *vqbState) addJoin(table, on string) bool {
	table = strings.TrimSpace(table)
	if table == "" || strings.EqualFold(table, strings.TrimSpace(s.MainTable)) {
		return false
	}
	for _, j := range s.allJoins() {
		if strings.EqualFold(j.Table, table) {
			return false
		}
	}
	joins := append(s.allJoins(), vqbJoin{Table: table, On: on})
	s.setJoins(joins)
	return true
}

// removeJoin drops one join by table name, keeping the rest in order.
func (s *vqbState) removeJoin(table string) bool {
	joins := s.allJoins()
	out := make([]vqbJoin, 0, len(joins))
	found := false
	for _, j := range joins {
		if strings.EqualFold(j.Table, table) {
			found = true
			continue
		}
		out = append(out, j)
	}
	if found {
		s.setJoins(out)
	}
	return found
}

// vqbTables is the dialog's table choices: the catalog's qualified names.
func (m *model) vqbTables() []string { return m.catalogNames() }

// vqbColumns returns one table's columns for the tick list, read from the
// catalog when the navigator has expanded it. An unknown table yields no
// columns: the builder then selects *.
func (m *model) vqbColumns(table string) []string {
	var out []string
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			if t.Name != table && s.Name+"."+t.Name != table {
				continue
			}
			for _, c := range t.Columns {
				out = append(out, c.Name)
			}
		}
	}
	return out
}

// vqbBuildSQL renders the statement. Each clause is honest: a table with no
// ticked columns becomes SELECT *, a join without a condition is refused
// (a cross join is a mistake 99 times out of 100), and the quoted
// identifiers come from the same helpers the designer uses.
func (m *model) vqbBuildSQL(s vqbState) (string, error) {
	// Quoting follows the connection's engine: a double-quoted name is a string
	// literal on MySQL, so the statement this builder hands to the editor would
	// not run there.
	dialect := m.dialectOfDetail()
	main := strings.TrimSpace(s.MainTable)
	if main == "" {
		return "", fmt.Errorf("先选主表")
	}
	mainQ := vqbQualified(main, dialect)

	// The column list: the ticked keys are the columns (they carry the
	// table they came from), or *.
	var cols []string
	for col, on := range s.Tick {
		if on {
			cols = append(cols, vqbQualified(col, dialect))
		}
	}
	// A map's iteration order is random: without sorting, the same builder
	// state generates a different SELECT list on every run, and a parse ->
	// build round trip cannot be byte-identical.
	sort.Strings(cols)
	if len(cols) == 0 {
		cols = []string{"*"}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "SELECT %s\nFROM %s", strings.Join(cols, ", "), mainQ)
	// A join without a condition is refused: a cross join is a mistake 99
	// times out of 100, and silently dropping the condition would return
	// rows the user did not ask for.
	for _, j := range s.allJoins() {
		table := strings.TrimSpace(j.Table)
		on := strings.TrimSpace(j.On)
		if table == "" {
			continue
		}
		if on == "" {
			return "", fmt.Errorf("表 %s 的 JOIN 缺少条件（如 a.id = b.uid）", table)
		}
		fmt.Fprintf(&b, "\nJOIN %s ON %s", vqbQualified(table, dialect), on)
	}
	if w := strings.TrimSpace(s.Where); w != "" {
		fmt.Fprintf(&b, "\nWHERE %s", w)
	}
	if o := strings.TrimSpace(s.Order); o != "" {
		fmt.Fprintf(&b, "\nORDER BY %s", o)
	}
	b.WriteString(";")
	return b.String(), nil
}

// vqbColumnsOfState returns the tick-list source table's columns: the join
// table when the tick list was built from it, otherwise the main table's.
func (m *model) vqbColumnsOfState(s vqbState) []string {
	return m.vqbColumns(s.TickSource)
}

// vqbQualified quotes a possibly schema-qualified table name: each part
// through the designer's identifier quoting, joined with a dot.
func vqbQualified(name, dialect string) string {
	parts := strings.Split(name, ".")
	for i, p := range parts {
		parts[i] = sqlIdent(strings.TrimSpace(p), dialect)
	}
	return strings.Join(parts, ".")
}
