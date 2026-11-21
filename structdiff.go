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

// schemaDiff is the complete result of comparing two schemas.
type schemaDiff struct {
	Tables     []tableDiff
	Columns    []colDiff
	LeftCount  int
	RightCount int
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
			out.Columns = append(out.Columns, diffSchemaColumns(name, lt.Columns, rt.Columns)...)
		}
	}

	sort.Slice(out.Columns, func(i, j int) bool {
		a, b := out.Columns[i], out.Columns[j]
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.Column < b.Column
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
