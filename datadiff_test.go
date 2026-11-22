package main

// datadiff_test.go — tests for the pure row-level data comparison in datadiff.go.

import (
	"reflect"
	"testing"
)

func rs(cols []string, rows ...[]string) rowset {
	return rowset{Columns: cols, Rows: rows}
}

// TestRowDiffTypical: one same row, one changed row, one only-right row.
func TestRowDiffTypical(t *testing.T) {
	left := rs([]string{"id", "v"}, []string{"1", "a"}, []string{"2", "b"})
	right := rs([]string{"id", "v"}, []string{"1", "a"}, []string{"2", "c"}, []string{"3", "d"})

	rep := diffRowsetsReport(left, right, []string{"id"}, 100)

	if rep.Same != 1 || rep.Changed != 1 || rep.OnlyRight != 1 || rep.OnlyLeft != 0 {
		t.Fatalf("counts = Same:%d Changed:%d OnlyRight:%d OnlyLeft:%d, want 1/1/1/0",
			rep.Same, rep.Changed, rep.OnlyRight, rep.OnlyLeft)
	}
	if rep.LeftRows != 2 || rep.RightRows != 3 {
		t.Fatalf("row counts Left:%d Right:%d, want 2/3", rep.LeftRows, rep.RightRows)
	}
	if rep.Truncated {
		t.Fatal("Truncated = true, want false")
	}
	if !reflect.DeepEqual(rep.KeyUsed, []string{"id"}) || len(rep.KeyMissing) != 0 {
		t.Fatalf("KeyUsed=%v KeyMissing=%v, want [id]/[]", rep.KeyUsed, rep.KeyMissing)
	}
	wantChanged := rowDiff{Key: "2", Kind: "changed", Left: []string{"2", "b"}, Right: []string{"2", "c"}, Changed: []string{"v"}}
	wantOnlyRight := rowDiff{Key: "3", Kind: "only-right", Left: nil, Right: []string{"3", "d"}, Changed: nil}
	if len(rep.Diffs) != 2 || !reflect.DeepEqual(rep.Diffs[0], wantChanged) || !reflect.DeepEqual(rep.Diffs[1], wantOnlyRight) {
		t.Fatalf("Diffs = %+v, want [%+v %+v]", rep.Diffs, wantChanged, wantOnlyRight)
	}
}

// TestRowDiffKeyFallbackAllColumns: a key column that exists nowhere falls
// back to using every left column as the key.
func TestRowDiffKeyFallbackAllColumns(t *testing.T) {
	left := rs([]string{"a", "b"}, []string{"1", "2"}, []string{"3", "4"})
	right := rs([]string{"A", "B"}, []string{"1", "2"}, []string{"9", "9"})

	rep := diffRowsetsReport(left, right, []string{"nope"}, 100)

	if !reflect.DeepEqual(rep.KeyMissing, []string{"nope"}) {
		t.Fatalf("KeyMissing = %v, want [nope]", rep.KeyMissing)
	}
	if !reflect.DeepEqual(rep.KeyUsed, []string{"a", "b"}) {
		t.Fatalf("KeyUsed = %v, want [a b]", rep.KeyUsed)
	}
	if rep.Same != 1 || rep.OnlyLeft != 1 || rep.OnlyRight != 1 || rep.Changed != 0 {
		t.Fatalf("counts = Same:%d OnlyLeft:%d OnlyRight:%d Changed:%d, want 1/1/1/0",
			rep.Same, rep.OnlyLeft, rep.OnlyRight, rep.Changed)
	}
	if len(rep.Diffs) != 2 {
		t.Fatalf("len(Diffs) = %d, want 2", len(rep.Diffs))
	}
	for _, d := range rep.Diffs {
		if d.Kind != "only-left" && d.Kind != "only-right" {
			t.Fatalf("unexpected kind %q in %+v", d.Kind, d)
		}
	}
}

// TestRowDiffCaseInsensitiveColumns: column names match case-insensitively
// for key resolution and for value comparison, while values stay exact.
func TestRowDiffCaseInsensitiveColumns(t *testing.T) {
	left := rs([]string{"ID", "Name"}, []string{"1", "x"}, []string{"2", "y"})
	right := rs([]string{"id", "name"}, []string{"1", "X"}, []string{"2", "y"})

	rep := diffRowsetsReport(left, right, []string{"iD"}, 100)

	if !reflect.DeepEqual(rep.KeyUsed, []string{"iD"}) || len(rep.KeyMissing) != 0 {
		t.Fatalf("KeyUsed=%v KeyMissing=%v, want [iD]/[]", rep.KeyUsed, rep.KeyMissing)
	}
	if rep.Same != 1 || rep.Changed != 1 {
		t.Fatalf("Same:%d Changed:%d, want 1/1", rep.Same, rep.Changed)
	}
	want := rowDiff{Key: "1", Kind: "changed", Left: []string{"1", "x"}, Right: []string{"1", "X"}, Changed: []string{"Name"}}
	if len(rep.Diffs) != 1 || !reflect.DeepEqual(rep.Diffs[0], want) {
		t.Fatalf("Diffs = %+v, want single %+v", rep.Diffs, want)
	}
}

// TestRowDiffKeyMissingOnRight: a key column present on the left but absent
// on the right is reported and dropped; the fallback all-columns key applies.
func TestRowDiffKeyMissingOnRight(t *testing.T) {
	left := rs([]string{"id", "name"}, []string{"1", "a"})
	right := rs([]string{"code", "name"}, []string{"c1", "a"})

	rep := diffRowsetsReport(left, right, []string{"id"}, 100)

	if !reflect.DeepEqual(rep.KeyMissing, []string{"id"}) {
		t.Fatalf("KeyMissing = %v, want [id]", rep.KeyMissing)
	}
	if !reflect.DeepEqual(rep.KeyUsed, []string{"id", "name"}) {
		t.Fatalf("KeyUsed = %v, want [id name]", rep.KeyUsed)
	}
	// Keys "1\x00a" (left) vs "\x00a" (right): no match on either side.
	if rep.OnlyLeft != 1 || rep.OnlyRight != 1 || rep.Same != 0 {
		t.Fatalf("counts = OnlyLeft:%d OnlyRight:%d Same:%d, want 1/1/0",
			rep.OnlyLeft, rep.OnlyRight, rep.Same)
	}
}

// TestRowDiffTruncation: Diffs is capped at maxDiffs and Truncated is set,
// while the totals still cover the full input.
func TestRowDiffTruncation(t *testing.T) {
	left := rs([]string{"id"}, []string{"1"}, []string{"2"}, []string{"3"})
	right := rs([]string{"id"}, []string{"4"}, []string{"5"}, []string{"6"})

	rep := diffRowsetsReport(left, right, []string{"id"}, 2)

	if len(rep.Diffs) != 2 {
		t.Fatalf("len(Diffs) = %d, want 2", len(rep.Diffs))
	}
	if !rep.Truncated {
		t.Fatal("Truncated = false, want true")
	}
	if rep.OnlyLeft != 3 || rep.OnlyRight != 3 {
		t.Fatalf("totals OnlyLeft:%d OnlyRight:%d, want 3/3 (unaffected by truncation)",
			rep.OnlyLeft, rep.OnlyRight)
	}
	if rep.Diffs[0].Key != "1" || rep.Diffs[1].Key != "2" {
		t.Fatalf("kept keys = %q, %q; want \"1\", \"2\"", rep.Diffs[0].Key, rep.Diffs[1].Key)
	}

	// maxDiffs <= 0 means unlimited.
	full := diffRowsetsReport(left, right, []string{"id"}, 0)
	if len(full.Diffs) != 6 || full.Truncated {
		t.Fatalf("maxDiffs=0: len(Diffs)=%d Truncated=%v, want 6/false", len(full.Diffs), full.Truncated)
	}
}

// TestRowDiffNullVsEmpty: NULLMark and the empty string are distinct values;
// comparing them yields a change, with the original rows preserved.
func TestRowDiffNullVsEmpty(t *testing.T) {
	left := rs([]string{"id", "v"}, []string{"1", NULLMark})
	right := rs([]string{"id", "v"}, []string{"1", ""})

	rep := diffRowsetsReport(left, right, []string{"id"}, 100)

	if rep.Changed != 1 || rep.Same != 0 {
		t.Fatalf("Changed:%d Same:%d, want 1/0", rep.Changed, rep.Same)
	}
	if len(rep.Diffs) != 1 || !reflect.DeepEqual(rep.Diffs[0].Changed, []string{"v"}) {
		t.Fatalf("Diffs = %+v, want changed on [v]", rep.Diffs)
	}
	if !reflect.DeepEqual(rep.Diffs[0].Left, []string{"1", NULLMark}) || !reflect.DeepEqual(rep.Diffs[0].Right, []string{"1", ""}) {
		t.Fatalf("Left=%q Right=%q, want [1 %q] / [1 \"\"]", rep.Diffs[0].Left, rep.Diffs[0].Right, NULLMark)
	}

	// The reverse direction differs too — no normalization either way.
	rev := diffRowsetsReport(right, left, []string{"id"}, 100)
	if rev.Changed != 1 || rev.Same != 0 {
		t.Fatalf("reversed Changed:%d Same:%d, want 1/0", rev.Changed, rev.Same)
	}
}

// TestRowDiffKeyOrder: Diffs is sorted by key ascending (string order).
func TestRowDiffKeyOrder(t *testing.T) {
	left := rs([]string{"id"})
	right := rs([]string{"id"}, []string{"10"}, []string{"2"}, []string{"1"})

	rep := diffRowsetsReport(left, right, []string{"id"}, 100)

	got := make([]string, 0, len(rep.Diffs))
	for _, d := range rep.Diffs {
		got = append(got, d.Key)
	}
	if !reflect.DeepEqual(got, []string{"1", "10", "2"}) {
		t.Fatalf("keys = %v, want [1 10 2] (ascending)", got)
	}
}

// TestRowDiffEmptyRowsets: two empty row sets produce a clean report.
func TestRowDiffEmptyRowsets(t *testing.T) {
	left := rs([]string{"id", "v"})
	right := rs([]string{"id", "v"})

	rep := diffRowsetsReport(left, right, []string{"id"}, 100)

	if len(rep.Diffs) != 0 || rep.OnlyLeft != 0 || rep.OnlyRight != 0 || rep.Changed != 0 || rep.Same != 0 {
		t.Fatalf("report = %+v, want all zero and no diffs", rep)
	}
	if rep.LeftRows != 0 || rep.RightRows != 0 {
		t.Fatalf("LeftRows:%d RightRows:%d, want 0/0", rep.LeftRows, rep.RightRows)
	}
}

// TestRowDiffNoColumns: with no key columns and a column-less left row set,
// there is nothing to key on and the report is empty.
func TestRowDiffNoColumns(t *testing.T) {
	left := rowset{Rows: [][]string{{"x"}}}
	right := rowset{Rows: [][]string{{"y"}}}

	rep := diffRowsetsReport(left, right, nil, 100)

	if len(rep.Diffs) != 0 || rep.OnlyLeft != 0 || rep.OnlyRight != 0 || rep.Same != 0 {
		t.Fatalf("report = %+v, want empty", rep)
	}
	if len(rep.KeyUsed) != 0 || len(rep.KeyMissing) != 0 {
		t.Fatalf("KeyUsed=%v KeyMissing=%v, want both empty", rep.KeyUsed, rep.KeyMissing)
	}
}
