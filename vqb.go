package main

// vqb.go — the visual query builder (DBeaver's visual query builder, in
// dialog form): pick a main table, optionally join a second one on a
// condition, tick the columns, add a WHERE and an ORDER BY, and the SELECT
// statement is built. The builder writes SQL; it never runs it.

import (
	"fmt"
	"strings"
)

// vqbState is the builder's dialog state. Tick holds the chosen columns as
// "table.column" so a two-table build cannot tick the same column name
// twice; Where and Order stay free text, because that is what they are.
type vqbState struct {
	MainTable  string
	JoinTable  string
	JoinOn     string
	Tick       map[string]bool
	Where      string
	Order      string
	TickSource string // the table the tick list was built from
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
	main := strings.TrimSpace(s.MainTable)
	if main == "" {
		return "", fmt.Errorf("先选主表")
	}
	mainQ := vqbQualified(main)

	join := strings.TrimSpace(s.JoinTable)
	if join != "" && strings.TrimSpace(s.JoinOn) == "" {
		return "", fmt.Errorf("选了第二张表就要写 JOIN 条件（如 a.id = b.uid）")
	}
	joinQ := vqbQualified(join)

	// The column list: the ticked keys are the columns (they carry the
	// table they came from), or *.
	var cols []string
	for col, on := range s.Tick {
		if on {
			cols = append(cols, vqbQualified(col))
		}
	}
	if len(cols) == 0 {
		cols = []string{"*"}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "SELECT %s\nFROM %s", strings.Join(cols, ", "), mainQ)
	if join != "" {
		fmt.Fprintf(&b, "\nJOIN %s ON %s", joinQ, strings.TrimSpace(s.JoinOn))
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
func vqbQualified(name string) string {
	parts := strings.Split(name, ".")
	for i, p := range parts {
		parts[i] = designerIdent(strings.TrimSpace(p))
	}
	return strings.Join(parts, ".")
}
