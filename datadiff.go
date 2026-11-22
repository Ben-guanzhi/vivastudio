package main

// datadiff.go — pure row-level data comparison between two row sets.
// No database access, no UI: given two snapshots of grid rows (rowset), match
// rows by key columns and report only-left / only-right / changed rows.
// Column identity is matched case-insensitively, but cell values are compared
// strictly: NULLMark ("␀") and the empty string are different values and are
// never normalized into each other.

import (
	"sort"
	"strings"
)

// rowset is one side of a data comparison: column names plus raw cell values.
// Values are the same strings the grid shows — NULLs are already NULLMark.
type rowset struct {
	Columns []string
	Rows    [][]string
}

// Kinds reported in rowDiff.Kind.
const (
	rowKindOnlyLeft  = "only-left"
	rowKindOnlyRight = "only-right"
	rowKindChanged   = "changed"
)

// rowDiff is one key-level difference between the two row sets.
// Kind is one of "only-left", "only-right", "changed". Left/Right are the
// original rows of each side (nil when that side has no such key). Changed
// lists the common column names whose values differ (left-side spelling).
type rowDiff struct {
	Key     string
	Kind    string
	Left    []string
	Right   []string
	Changed []string
}

// rowDiffReport is the complete result of comparing two row sets.
// OnlyLeft/OnlyRight/Changed/Same are totals over the whole input and are not
// affected by Diffs truncation. KeyUsed lists the key columns actually used
// (caller spelling); KeyMissing lists requested key columns that could not be
// located on at least one side.
type rowDiffReport struct {
	Diffs      []rowDiff
	OnlyLeft   int
	OnlyRight  int
	Changed    int
	Same       int
	LeftRows   int
	RightRows  int
	Truncated  bool
	KeyUsed    []string
	KeyMissing []string
}

// rowKeySep joins per-column key values into one map key. NUL cannot appear
// in ordinary cell text, so the join is unambiguous for practical data.
const rowKeySep = "\x00"

// lowerIndex returns the index of the first column whose lower-cased name
// equals the lower-cased wanted name, or -1 if absent.
func lowerIndex(cols []string, name string) int {
	want := strings.ToLower(name)
	for i, c := range cols {
		if strings.ToLower(c) == want {
			return i
		}
	}
	return -1
}

// cellAt returns the raw value of row at index i; a row shorter than the
// column index counts as an empty string.
func cellAt(row []string, i int) string {
	if i >= 0 && i < len(row) {
		return row[i]
	}
	return ""
}

// rowKey builds the comparison key of one row from resolved column indexes;
// an index of -1 (column absent on that side) contributes an empty string.
func rowKey(row []string, idx []int) string {
	parts := make([]string, len(idx))
	for i, ix := range idx {
		parts[i] = cellAt(row, ix)
	}
	return strings.Join(parts, rowKeySep)
}

// diffRowsetsReport compares two row sets by key columns and returns a full
// report.
//
// Key resolution: each entry of keyCols is located by (case-insensitive) name
// on both sides. A column missing on either side goes to KeyMissing and is
// dropped from KeyUsed. If nothing usable remains, all left column names are
// used as the key instead (KeyUsed reflects this); if the left row set has no
// columns at all, an empty report is returned.
//
// Matching: rows are matched by their key value (raw values joined with
// "\x00"; an unresolved column contributes an empty string; comparison is
// exact — no case folding, no NULLMark normalization). A key present on one
// side only is "only-left"/"only-right"; a key on both sides compares every
// common column (matched case-insensitively by name, columns missing on one
// side are skipped): all equal → Same, any difference → "changed" with the
// differing column names. Duplicate keys within one side keep the first row.
//
// Diffs holds only the three diff kinds, sorted by key ascending. When
// maxDiffs > 0 and more diffs exist, Diffs is truncated to maxDiffs and
// Truncated is set; maxDiffs <= 0 means unlimited. The OnlyLeft/OnlyRight/
// Changed/Same totals always cover the full input. LeftRows/RightRows are
// the raw row counts of both sides.
func diffRowsetsReport(left, right rowset, keyCols []string, maxDiffs int) rowDiffReport {
	rep := rowDiffReport{
		Diffs:     make([]rowDiff, 0),
		LeftRows:  len(left.Rows),
		RightRows: len(right.Rows),
	}

	// Resolve the explicitly requested key columns on both sides.
	leftIdx := make([]int, 0, len(keyCols))
	rightIdx := make([]int, 0, len(keyCols))
	for _, kc := range keyCols {
		li := lowerIndex(left.Columns, kc)
		ri := lowerIndex(right.Columns, kc)
		if li < 0 || ri < 0 {
			rep.KeyMissing = append(rep.KeyMissing, kc)
			continue
		}
		rep.KeyUsed = append(rep.KeyUsed, kc)
		leftIdx = append(leftIdx, li)
		rightIdx = append(rightIdx, ri)
	}

	// Fallback: no requested key column resolved on both sides — use every
	// left column as the key. A column absent on the right contributes an
	// empty string for that side's key value.
	if len(rep.KeyUsed) == 0 {
		for _, c := range left.Columns {
			rep.KeyUsed = append(rep.KeyUsed, c)
			leftIdx = append(leftIdx, lowerIndex(left.Columns, c))
			rightIdx = append(rightIdx, lowerIndex(right.Columns, c))
		}
	}
	if len(rep.KeyUsed) == 0 {
		// Nothing to key on (no columns at all): empty report.
		return rowDiffReport{LeftRows: rep.LeftRows, RightRows: rep.RightRows}
	}

	// Index each side by key value; duplicate keys keep the first row.
	leftByKey := make(map[string][]string, len(left.Rows))
	for _, row := range left.Rows {
		k := rowKey(row, leftIdx)
		if _, ok := leftByKey[k]; !ok {
			leftByKey[k] = row
		}
	}
	rightByKey := make(map[string][]string, len(right.Rows))
	for _, row := range right.Rows {
		k := rowKey(row, rightIdx)
		if _, ok := rightByKey[k]; !ok {
			rightByKey[k] = row
		}
	}

	// Walk the union of keys in ascending order so Diffs comes out sorted.
	keys := make([]string, 0, len(leftByKey)+len(rightByKey))
	seen := make(map[string]struct{}, len(leftByKey)+len(rightByKey))
	for k := range leftByKey {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	for k := range rightByKey {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	for _, k := range keys {
		lrow, inLeft := leftByKey[k]
		rrow, inRight := rightByKey[k]
		switch {
		case inLeft && !inRight:
			rep.OnlyLeft++
			rep.Diffs = append(rep.Diffs, rowDiff{Key: k, Kind: rowKindOnlyLeft, Left: lrow})
		case inRight && !inLeft:
			rep.OnlyRight++
			rep.Diffs = append(rep.Diffs, rowDiff{Key: k, Kind: rowKindOnlyRight, Right: rrow})
		default:
			// Present on both sides: compare common columns by
			// case-insensitive name, skipping columns missing on
			// either side. Values are compared strictly.
			var changed []string
			for li, name := range left.Columns {
				ri := lowerIndex(right.Columns, name)
				if ri < 0 {
					continue
				}
				if cellAt(lrow, li) != cellAt(rrow, ri) {
					changed = append(changed, name)
				}
			}
			if len(changed) == 0 {
				rep.Same++
			} else {
				rep.Changed++
				rep.Diffs = append(rep.Diffs, rowDiff{
					Key:     k,
					Kind:    rowKindChanged,
					Left:    lrow,
					Right:   rrow,
					Changed: changed,
				})
			}
		}
	}

	if maxDiffs > 0 && len(rep.Diffs) > maxDiffs {
		rep.Diffs = rep.Diffs[:maxDiffs]
		rep.Truncated = true
	}
	return rep
}
