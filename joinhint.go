package main

// joinhint.go — the JOIN condition suggestions the builder offers.
//
// A join condition is the one field the builder cannot guess from syntax: it
// needs to know that orders.uid references users.id. That knowledge is
// already in the catalog — the foreign keys the navigator loaded when the
// user expanded the tables, plus the virtual foreign keys the user declared —
// so the suggestions are read from there rather than invented.
//
// Both directions are offered: a foreign key from main to join and one from
// join to main describe the same relationship, and the direction only decides
// which table the condition names first.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

// joinSuggestion is one proposed join condition.
type joinSuggestion struct {
	// Condition is the full predicate text: "users.id = orders.uid".
	Condition string
	// Source says where the suggestion came from, so the user can judge how
	// much to trust it: the foreign key's name, or the virtual marker.
	Source string
	// Fk is the foreign key the suggestion came from, for callers that want
	// the structure rather than the text.
	Fk dbcore.ForeignKeyInfo
}

// fkDecl is a foreign key together with the table that declares it. The
// kernel's ForeignKeyInfo is written from "this table points AT RefTable", so
// the declaring table travels beside it: the direction decides how the
// condition names the two tables.
type fkDecl struct {
	FK       dbcore.ForeignKeyInfo
	Declared string // the table the key is declared on (schema-qualified when known)
}

// joinSuggestionsFor proposes join conditions between two tables.
//
// The catalog's foreign keys are read from the tables the navigator has
// expanded (an unexpanded table has none to offer — the suggestion list is
// then empty, and the user types the condition as before). Virtual foreign
// keys participate on equal terms, marked as such.
func joinSuggestionsFor(main, join string, catalog []schemaNode, vfks []virtualFK, dialect string) []joinSuggestion {
	main = strings.TrimSpace(main)
	join = strings.TrimSpace(join)
	if main == "" || join == "" || strings.EqualFold(main, join) {
		return nil
	}
	decls := catalogFKsBetween(main, join, catalog)
	decls = append(decls, virtualFKsBetween(main, join, vfks)...)

	var out []joinSuggestion
	for _, decl := range decls {
		fk := decl.FK
		if len(fk.Columns) == 0 || len(fk.Columns) != len(fk.RefColumns) {
			continue // a malformed key cannot be turned into a condition
		}
		cond := conditionBetween(main, join, decl, dialect)
		if cond == "" {
			continue
		}
		out = append(out, joinSuggestion{Condition: cond, Source: sourceLabel(fk, decl.Declared), Fk: fk})
	}
	return out
}

// conditionBetween renders the predicate naming main first. The declaring
// table decides the direction: a key declared on main points at join (its
// columns are main's, RefColumns are join's), and a key declared on join is
// the reverse.
func conditionBetween(main, join string, decl fkDecl, dialect string) string {
	mainQ := vqbQualified(main, dialect)
	joinQ := vqbQualified(join, dialect)

	onMain := refTableBareMatches(decl.Declared, main)
	onJoin := refTableBareMatches(decl.Declared, join)
	switch {
	case onMain:
		return pairedCondition(mainQ, joinQ, decl.FK.Columns, decl.FK.RefColumns, dialect)
	case onJoin:
		return pairedCondition(mainQ, joinQ, decl.FK.RefColumns, decl.FK.Columns, dialect)
	}
	return ""
}

// pairedCondition renders "a.c1 = b.d1" pairs for one or many columns. The
// tables arrive already quoted by vqbQualified; the columns are quoted once
// here.
func pairedCondition(aTable, bTable string, aCols, bCols []string, dialect string) string {
	if len(aCols) != len(bCols) || len(aCols) == 0 {
		return ""
	}
	var parts []string
	for i := range aCols {
		parts = append(parts, fmt.Sprintf("%s.%s = %s.%s",
			aTable, sqlIdent(aCols[i], dialect),
			bTable, sqlIdent(bCols[i], dialect)))
	}
	return strings.Join(parts, " AND ")
}

// refTableBareMatches compares a referenced table to a name the catalog may
// have qualified ("public.users" vs "users").
func refTableBareMatches(referenced, table string) bool {
	return strings.EqualFold(referenced, table) ||
		strings.HasSuffix(strings.ToLower(referenced), "."+strings.ToLower(table))
}

// catalogFKsBetween collects the two tables' foreign keys that connect them,
// each recorded with the table that declares it.
func catalogFKsBetween(main, join string, catalog []schemaNode) []fkDecl {
	var out []fkDecl
	for _, s := range catalog {
		for _, t := range s.Tables {
			if !tableMatches(s.Name, t.Name, main, join) {
				continue
			}
			for _, fk := range t.Foreigns {
				if !connectsTables(fk, s.Name, t.Name, main, join) {
					continue
				}
				declared := s.Name + "." + t.Name
				if s.Name == "" || strings.EqualFold(s.Name, t.Name) {
					declared = t.Name
				}
				out = append(out, fkDecl{FK: fk, Declared: declared})
			}
		}
	}
	return out
}

// tableMatches reports whether the (schema-qualified) table is one of the two
// tables being joined.
func tableMatches(schema, table, a, b string) bool {
	return strings.EqualFold(table, a) || strings.EqualFold(schema+"."+table, a) ||
		strings.EqualFold(table, b) || strings.EqualFold(schema+"."+table, b)
}

// connectsTables reports whether fk links the table it is declared on to one
// of the two tables being joined.
func connectsTables(fk dbcore.ForeignKeyInfo, schema, table, main, join string) bool {
	ref := fk.RefTable
	if ref == "" {
		return false
	}
	onMain := strings.EqualFold(table, main) || strings.EqualFold(schema+"."+table, main)
	onJoin := strings.EqualFold(table, join) || strings.EqualFold(schema+"."+table, join)
	refMain := refTableBareMatches(ref, main)
	refJoin := refTableBareMatches(ref, join)
	return (onMain && refJoin) || (onJoin && refMain)
}

// virtualFKsBetween collects the user's declared relationships that connect
// the two tables, recorded with the table that declares them.
func virtualFKsBetween(main, join string, vfks []virtualFK) []fkDecl {
	var out []fkDecl
	for _, v := range vfks {
		if !virtualMatches(v, main, join) {
			continue
		}
		declared := v.Table
		if v.Schema != "" && !strings.EqualFold(v.Schema, v.Table) {
			declared = v.Schema + "." + v.Table
		}
		out = append(out, fkDecl{FK: v.asForeignKey(), Declared: declared})
	}
	return out
}

// virtualMatches reports whether the virtual key links the two tables in
// either direction.
func virtualMatches(v virtualFK, a, b string) bool {
	onA := strings.EqualFold(v.Table, a) || refTableBareMatches(v.Table, a)
	onB := strings.EqualFold(v.RefTable, b) || refTableBareMatches(v.RefTable, b)
	return (onA && onB) || (strings.EqualFold(v.Table, b) && refTableBareMatches(v.RefTable, a))
}

// isVirtualBetween reports whether fk is one of the virtual keys linking the
// two tables (the catalog's real keys and the user's declared ones can carry
// the same name, so the check is by shape, not by name).
func isVirtualBetween(fk dbcore.ForeignKeyInfo, main, join string, vfks []virtualFK) bool {
	for _, v := range vfks {
		if !virtualMatches(v, main, join) {
			continue
		}
		if strings.EqualFold(v.Name, fk.Name) && refTableBareMatches(v.RefTable, fk.RefTable) {
			return true
		}
	}
	return false
}

// sourceLabel names a suggestion's origin for the UI: the key's name and the
// two tables it connects.
func sourceLabel(fk dbcore.ForeignKeyInfo, declared string) string {
	name := fk.Name
	if name == "" {
		name = tr("虚拟外键")
	}
	return fmt.Sprintf("%s（%s → %s）", name, declared, fk.RefTable)
}

// joinHintForTable applies the FIRST suggestion between the main table and
// the given joined table. The source is returned for the status line; a
// button that silently does nothing is worse than one that says why.
func (m *model) joinHintForTable(joinTable string) (source, condition string, err error) {
	joinTable = strings.TrimSpace(joinTable)
	if joinTable == "" {
		return "", "", fmt.Errorf("先为此 JOIN 选一张表")
	}
	suggestions := joinSuggestionsFor(m.vqb.MainTable, joinTable, m.schemas, m.vFks, m.dialectOfDetail())
	if len(suggestions) == 0 {
		return "", "", fmt.Errorf("目录里没有这两张表之间的外键（展开两表可加载）；请手写 JOIN 条件")
	}
	return suggestions[0].Source, suggestions[0].Condition, nil
}

// applyJoinHint fills the first JOIN's condition from the catalog.
func (m *model) applyJoinHint() {
	m.applyJoinHintAt(0)
}

// applyJoinHintAt fills one JOIN row's condition from the catalog. The index
// is into the join list; the derived condition targets that row's table.
func (m *model) applyJoinHintAt(index int) {
	joins := m.vqb.allJoins()
	if index < 0 || index >= len(joins) {
		m.toast.Show(tr("没有可用的 JOIN 建议"), tr("请先添加这一行 JOIN"), ui.ToastWarning)
		return
	}
	source, condition, err := m.joinHintForTable(joins[index].Table)
	if err != nil {
		m.toast.Show(tr("没有可用的 JOIN 建议"), err.Error(), ui.ToastWarning)
		return
	}
	joins[index].On = condition
	m.vqb.setJoins(joins)
	m.toast.Show(tr("JOIN 条件已填入"), source, ui.ToastSuccess)
	m.requestRepaint()
}

// removeJoinAt drops one JOIN row and keeps the rest, so a mis-added join
// can be undone without losing the others.
func (m *model) removeJoinAt(index int) {
	joins := m.vqb.allJoins()
	if index < 0 || index >= len(joins) {
		return
	}
	m.vqb.setJoins(append(joins[:index], joins[index+1:]...))
	m.requestRepaint()
}
