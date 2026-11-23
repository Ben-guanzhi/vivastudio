package main

// structdiff.go — pure structure comparison between two schemas.
// No database access, no UI: given two catalog snapshots (schemaNode slices),
// report table-level and column-level differences. Table and column identities
// are matched case-insensitively; results are sorted for deterministic output.

import (
	"sort"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// colDiff is one column-level difference between the two schemas.
// Kind is one of "only-left", "only-right", "type-changed".
type colDiff struct {
	Table     string
	Column    string
	LeftType  string
	RightType string
	Kind      string
}

// tableDiff is one table-level difference (or a common table) between the two
// schemas. Kind is one of "only-left", "only-right", "common".
type tableDiff struct {
	Name string
	Kind string
}

// indexDiff is one index-level difference on a common table. Kind is
// "only-left"/"only-right" when one side has the index at all, or
// "columns-changed" when both have it but the key columns differ.
type indexDiff struct {
	Table        string
	Name         string
	LeftColumns  []string
	RightColumns []string
	LeftUnique   bool
	RightUnique  bool
	Kind         string
}

// fkDiff is one foreign-key difference on a common table. Kind is
// "only-left"/"only-right", or "definition-changed" when both exist with a
// different target or column set.
type fkDiff struct {
	Table       string
	Name        string
	LeftTarget  string
	RightTarget string
	Kind        string
}

// schemaDiff is the complete result of comparing two schemas.
type schemaDiff struct {
	Tables      []tableDiff
	Columns     []colDiff
	Indexes     []indexDiff
	ForeignKeys []fkDiff
	LeftCount   int
	RightCount  int
}

// diffSchemas compares two catalog snapshots and returns their structural
// differences. Tables are matched by name (case-insensitive); a table present
// only on one side is reported as "only-left"/"only-right", a table present on
// both as "common". Columns of common tables are compared by name
// (case-insensitive): a type mismatch is "type-changed" (recording both
// types), and a column present on only one side is "only-left"/"only-right".
// Tables whose Columns slice is empty have not been expanded yet and produce
// no column differences, but still participate in table-level comparison.
//
// The Tables list is sorted by table name and the Columns list is sorted by
// (Table, Column), both case-sensitively on the reported names, so the output
// is stable regardless of the input order.
func diffSchemas(left, right []schemaNode) schemaDiff {
	out := schemaDiff{
		Tables:     make([]tableDiff, 0),
		Columns:    make([]colDiff, 0),
		LeftCount:  len(left),
		RightCount: len(right),
	}

	// Index each side by lower-cased table name so matching is
	// case-insensitive while we keep the original name for reporting.
	leftTables := make(map[string]tableNode, len(left))
	for _, s := range left {
		for _, t := range s.Tables {
			leftTables[strings.ToLower(t.Name)] = t
		}
	}
	rightTables := make(map[string]tableNode, len(right))
	for _, s := range right {
		for _, t := range s.Tables {
			rightTables[strings.ToLower(t.Name)] = t
		}
	}

	// Collect the union of lower-cased table names, then sort so the
	// table-level output is deterministic.
	names := make([]string, 0, len(leftTables)+len(rightTables))
	seen := make(map[string]struct{}, len(leftTables)+len(rightTables))
	for k := range leftTables {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			names = append(names, k)
		}
	}
	for k := range rightTables {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			names = append(names, k)
		}
	}
	sort.Strings(names)

	for _, key := range names {
		lt, inLeft := leftTables[key]
		rt, inRight := rightTables[key]
		switch {
		case inLeft && !inRight:
			out.Tables = append(out.Tables, tableDiff{Name: lt.Name, Kind: "only-left"})
		case inRight && !inLeft:
			out.Tables = append(out.Tables, tableDiff{Name: rt.Name, Kind: "only-right"})
		default:
			// Report the left-side spelling for a common table; both
			// sides exist, so at least one spelling is available.
			name := lt.Name
			out.Tables = append(out.Tables, tableDiff{Name: name, Kind: "common"})
			// An expanded table (its columns were fetched) carries a real
			// answer for its indexes and keys too: an empty list there means
			// "none", not "unknown". A table neither side expanded yields no
			// object diffs — guessing "absent" would invent a difference.
			expanded := len(lt.Columns) > 0 && len(rt.Columns) > 0
			if expanded {
				out.Columns = append(out.Columns, diffSchemaColumns(name, lt.Columns, rt.Columns)...)
				out.Indexes = append(out.Indexes, diffSchemaIndexes(name, lt.Indexes, rt.Indexes)...)
				out.ForeignKeys = append(out.ForeignKeys, diffSchemaFKs(name, lt.Foreigns, rt.Foreigns)...)
			}
		}
	}

	sort.Slice(out.Columns, func(i, j int) bool {
		a, b := out.Columns[i], out.Columns[j]
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.Column < b.Column
	})
	sort.Slice(out.Indexes, func(i, j int) bool {
		a, b := out.Indexes[i], out.Indexes[j]
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.Name < b.Name
	})
	sort.Slice(out.ForeignKeys, func(i, j int) bool {
		a, b := out.ForeignKeys[i], out.ForeignKeys[j]
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.Name < b.Name
	})

	return out
}

// diffSchemaColumns compares the columns of one common table. Columns are matched by
// lower-cased name; an empty Columns slice on either side means that side has
// not been expanded and yields no column differences at all.
func diffSchemaColumns(table string, left, right []dbcore.ColumnInfo) []colDiff {
	if len(left) == 0 || len(right) == 0 {
		return nil
	}

	leftCols := make(map[string]dbcore.ColumnInfo, len(left))
	for _, c := range left {
		leftCols[strings.ToLower(c.Name)] = c
	}
	rightCols := make(map[string]dbcore.ColumnInfo, len(right))
	for _, c := range right {
		rightCols[strings.ToLower(c.Name)] = c
	}

	keys := make([]string, 0, len(leftCols)+len(rightCols))
	seen := make(map[string]struct{}, len(leftCols)+len(rightCols))
	for k := range leftCols {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	for k := range rightCols {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var out []colDiff
	for _, key := range keys {
		lc, inLeft := leftCols[key]
		rc, inRight := rightCols[key]
		switch {
		case inLeft && !inRight:
			out = append(out, colDiff{Table: table, Column: lc.Name, LeftType: lc.Type, Kind: "only-left"})
		case inRight && !inLeft:
			out = append(out, colDiff{Table: table, Column: rc.Name, RightType: rc.Type, Kind: "only-right"})
		case lc.Type != rc.Type:
			out = append(out, colDiff{
				Table:     table,
				Column:    lc.Name,
				LeftType:  lc.Type,
				RightType: rc.Type,
				Kind:      "type-changed",
			})
		}
	}
	return out
}

// diffSchemaIndexes compares the indexes of one common table. Indexes are
// matched by lower-cased name; both sides must have been expanded — an
// unexpanded table has no index list, and guessing "absent" would report a
// difference that is not there. An expanded table's empty index list is a
// real "this side has no indexes".
func diffSchemaIndexes(table string, left, right []dbcore.IndexInfo) []indexDiff {
	if len(left) == 0 && len(right) == 0 {
		return nil
	}
	leftIdx := make(map[string]dbcore.IndexInfo, len(left))
	for _, x := range left {
		leftIdx[strings.ToLower(x.Name)] = x
	}
	rightIdx := make(map[string]dbcore.IndexInfo, len(right))
	for _, x := range right {
		rightIdx[strings.ToLower(x.Name)] = x
	}
	keys := unionKeys(len(leftIdx), len(rightIdx),
		func(add func(string)) {
			for k := range leftIdx {
				add(k)
			}
		},
		func(add func(string)) {
			for k := range rightIdx {
				add(k)
			}
		})
	var out []indexDiff
	for _, key := range keys {
		li, inLeft := leftIdx[key]
		ri, inRight := rightIdx[key]
		switch {
		case inLeft && !inRight:
			out = append(out, indexDiff{Table: table, Name: li.Name, LeftColumns: li.Columns, LeftUnique: li.Unique, Kind: "only-left"})
		case inRight && !inLeft:
			out = append(out, indexDiff{Table: table, Name: ri.Name, RightColumns: ri.Columns, RightUnique: ri.Unique, Kind: "only-right"})
		case !sameColumnSet(li.Columns, ri.Columns) || li.Unique != ri.Unique:
			out = append(out, indexDiff{
				Table: table, Name: li.Name,
				LeftColumns: li.Columns, RightColumns: ri.Columns,
				LeftUnique: li.Unique, RightUnique: ri.Unique,
				Kind: "columns-changed",
			})
		}
	}
	return out
}

// diffSchemaFKs compares the foreign keys of one common table by name. A
// same-named key pointing at a different table or column set is
// "definition-changed". An expanded table's empty list is a real "none".
func diffSchemaFKs(table string, left, right []dbcore.ForeignKeyInfo) []fkDiff {
	if len(left) == 0 && len(right) == 0 {
		return nil
	}
	leftFK := make(map[string]dbcore.ForeignKeyInfo, len(left))
	for _, fk := range left {
		leftFK[strings.ToLower(fk.Name)] = fk
	}
	rightFK := make(map[string]dbcore.ForeignKeyInfo, len(right))
	for _, fk := range right {
		rightFK[strings.ToLower(fk.Name)] = fk
	}
	keys := unionKeys(len(leftFK), len(rightFK),
		func(add func(string)) {
			for k := range leftFK {
				add(k)
			}
		},
		func(add func(string)) {
			for k := range rightFK {
				add(k)
			}
		})
	var out []fkDiff
	for _, key := range keys {
		lf, inLeft := leftFK[key]
		rf, inRight := rightFK[key]
		switch {
		case inLeft && !inRight:
			out = append(out, fkDiff{Table: table, Name: lf.Name, LeftTarget: fkTarget(lf), Kind: "only-left"})
		case inRight && !inLeft:
			out = append(out, fkDiff{Table: table, Name: rf.Name, RightTarget: fkTarget(rf), Kind: "only-right"})
		case fkTarget(lf) != fkTarget(rf) || !sameColumnSet(lf.Columns, rf.Columns):
			out = append(out, fkDiff{
				Table: table, Name: lf.Name,
				LeftTarget: fkTarget(lf), RightTarget: fkTarget(rf),
				Kind: "definition-changed",
			})
		}
	}
	return out
}

// fkTarget renders a foreign key's destination as "schema.table(col, ...)"
// for comparison and display.
func fkTarget(fk dbcore.ForeignKeyInfo) string {
	target := fk.RefTable
	if fk.RefSchema != "" {
		target = fk.RefSchema + "." + target
	}
	return target + "(" + strings.Join(fk.RefColumns, ",") + ")"
}

// sameColumnSet compares two column lists positionally under lower-cased
// names: an index's column ORDER is part of its definition.
func sameColumnSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

// unionKeys collects both sides' keys and returns them sorted, the shared
// shape the index and foreign-key comparisons use.
func unionKeys(leftCount, rightCount int, addLeft, addRight func(add func(string))) []string {
	seen := make(map[string]struct{}, leftCount+rightCount)
	keys := make([]string, 0, leftCount+rightCount)
	add := func(k string) {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	addLeft(add)
	addRight(add)
	sort.Strings(keys)
	return keys
}
