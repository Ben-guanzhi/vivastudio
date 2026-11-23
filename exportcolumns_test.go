package main

// exportcolumns_test.go — an export can write only the grid's visible
// columns. The projection leaves the original result intact, so the grid and
// a later full export still see every column.

import (
	"strings"
	"testing"
)

func sampleResultForProjection() *resultView {
	return &resultView{
		Columns: []string{"id", "secret", "email"},
		Rows: [][]string{
			{"1", "s1", "a@x.io"},
			{"2", "s2", "b@x.io"},
		},
		Blobs: map[int][]byte{0*1000 + 1: []byte("raw")},
	}
}

func TestProjectResultColumns(t *testing.T) {
	res := sampleResultForProjection()
	out := projectResultColumns(res, []int{0, 2})
	if len(out.Columns) != 2 || out.Columns[0] != "id" || out.Columns[1] != "email" {
		t.Fatalf("columns = %v", out.Columns)
	}
	if len(out.Rows) != 2 || len(out.Rows[0]) != 2 || out.Rows[0][1] != "a@x.io" {
		t.Fatalf("rows = %v", out.Rows)
	}
	// The original is unchanged.
	if len(res.Columns) != 3 || len(res.Rows[0]) != 3 {
		t.Fatal("the projection mutated the source result")
	}
}

func TestProjectResultColumnsKeepsBlobsAtProjectedIndex(t *testing.T) {
	res := sampleResultForProjection()
	out := projectResultColumns(res, []int{1, 0}) // swap the first two
	// Source column 1 is now projected column 0; the blob moves with it.
	if b, ok := out.Blobs[0]; !ok || string(b) != "raw" {
		t.Fatalf("projected blob = %q, ok=%v", b, ok)
	}
	if _, ok := out.Blobs[2]; ok {
		t.Fatal("the blob stayed at its old index")
	}
}

func TestProjectResultColumnsNilMeansAll(t *testing.T) {
	res := sampleResultForProjection()
	if got := projectResultColumns(res, nil); got != res {
		t.Fatal("a nil projection should return the result itself")
	}
}

func TestVisibleColumnIndices(t *testing.T) {
	m := newTestModel(t)
	res := sampleResultForProjection()
	if got := m.visibleColumnIndices(res); len(got) != 3 {
		t.Fatalf("all visible = %v", got)
	}
	m.hiddenCols = map[string]bool{"secret": true}
	got := m.visibleColumnIndices(res)
	if len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatalf("visible = %v", got)
	}
}

func TestExportResultHonoursTheChoice(t *testing.T) {
	m := newTestModel(t)
	m.result = sampleResultForProjection()
	m.hiddenCols = map[string]bool{"secret": true}

	// Default: every column, and the exact same view.
	if got := m.exportResult(); got != m.result {
		t.Fatal("the default export should use the whole result")
	}
	// Asked for visible only: a projected copy.
	m.exportVisibleOnly = true
	got := m.exportResult()
	if got == m.result || len(got.Columns) != 2 {
		t.Fatalf("visible-only export = %+v", got)
	}
	// The serializers see the projection: no secret in the CSV.
	if csv := string(csvOf(got)); strings.Contains(csv, "secret") || strings.Contains(csv, "s1") {
		t.Fatalf("a hidden column leaked into the CSV: %q", csv)
	}
}
