package main

// mockdata_test.go — the generator is deterministic (same seed, same rows),
// primary keys stay unique and never NULL, and the script's literals follow
// the paste path's rules.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

var mockColumns = []dbcore.ColumnInfo{
	{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
	{Name: "name", Type: "VARCHAR(64)"},
	{Name: "score", Type: "DECIMAL(8,2)"},
	{Name: "created", Type: "TIMESTAMP"},
	{Name: "active", Type: "BOOLEAN"},
	{Name: "blob", Type: "BLOB"},
}

func TestMockGenerationIsDeterministic(t *testing.T) {
	plan := mockPlan{Rows: 50, NullRatio: 20, Seed: 42}
	a := generateMockRows(mockColumns, plan, newMockRand(42))
	b := generateMockRows(mockColumns, plan, newMockRand(42))
	if len(a) != len(b) || len(a) != 50 {
		t.Fatalf("row count = %d / %d", len(a), len(b))
	}
	for i := range a {
		for _, col := range mockColumns {
			if a[i][col.Name] != b[i][col.Name] {
				t.Fatalf("row %d col %s differs: %q vs %q",
					i, col.Name, a[i][col.Name], b[i][col.Name])
			}
		}
	}
	// A different seed produces different data.
	c := generateMockRows(mockColumns, plan, newMockRand(43))
	same := true
	for i := range a {
		if a[i]["name"] != c[i]["name"] {
			same = false
			break
		}
	}
	if same {
		t.Fatal("a different seed generated identical data")
	}
}

func TestMockPrimaryKeysAreUniqueAndNeverNull(t *testing.T) {
	plan := mockPlan{Rows: 500, NullRatio: 90, Seed: 7}
	rows := generateMockRows(mockColumns, plan, newMockRand(7))
	seen := map[string]bool{}
	for i, row := range rows {
		id := row["id"]
		if id == NULLMark || id == "" {
			t.Fatalf("row %d has a NULL primary key", i)
		}
		if seen[id] {
			t.Fatalf("duplicate primary key %q at row %d", id, i)
		}
		seen[id] = true
	}
	if len(seen) != 500 {
		t.Fatalf("%d unique keys out of 500 rows", len(seen))
	}
}

func TestMockNullRatioBoundsNullableColumns(t *testing.T) {
	plan := mockPlan{Rows: 1000, NullRatio: 50, Seed: 3}
	rows := generateMockRows(mockColumns, plan, newMockRand(3))
	nulls := 0
	for _, row := range rows {
		if row["name"] == NULLMark {
			nulls++
		}
	}
	// 50% ratio with 1000 rows: a tolerance band catches a broken RNG
	// without flaking on statistical noise.
	if nulls < 350 || nulls > 650 {
		t.Fatalf("NULL ratio far off: %d of 1000", nulls)
	}
}

func TestMockKindsFollowTheColumnType(t *testing.T) {
	if k := inferMockKind("VARCHAR(64)"); k != mockText {
		t.Fatalf("VARCHAR = %v", k)
	}
	if k := inferMockKind("BIGINT"); k != mockInt {
		t.Fatalf("BIGINT = %v", k)
	}
	if k := inferMockKind("NUMERIC(10,2)"); k != mockFloat {
		t.Fatalf("NUMERIC = %v", k)
	}
	if k := inferMockKind("timestamp with time zone"); k != mockDate {
		t.Fatalf("TIMESTAMP = %v", k)
	}
	if k := inferMockKind(""); k != mockText {
		t.Fatalf("unknown type = %v, want the text fallback", k)
	}
	// Generated values must match their column's family: a DECIMAL column
	// never yields letters, an INT column never a dot.
	plan := mockPlan{Rows: 20, NullRatio: 0, Seed: 11}
	rows := generateMockRows(mockColumns, plan, newMockRand(11))
	for _, row := range rows {
		if strings.ContainsAny(row["score"], "abcdefghijk") {
			t.Fatalf("DECIMAL cell got text: %q", row["score"])
		}
		if strings.Contains(row["id"], ".") {
			t.Fatalf("INT cell got a dot: %q", row["id"])
		}
	}
}

func TestMockScriptEscapesAndBatches(t *testing.T) {
	columns := []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "note", Type: "TEXT"},
	}
	plan := mockPlan{Rows: 250, NullRatio: 0, Seed: 5}
	r := newMockRand(plan.Seed)
	rows := generateMockRows(columns, plan, r)
	script := mockScript("orders", columns, rows, plan)
	if strings.Count(script, "INSERT INTO") != 3 {
		t.Fatalf("250 rows in batches of 100 should make 3 INSERTs, got %d",
			strings.Count(script, "INSERT INTO"))
	}
	if !strings.Contains(script, `"orders"`) || !strings.Contains(script, `"id"`) {
		t.Fatalf("table or column names are not quoted:\n%s", script[:300])
	}
	// A NULL mark in a generated row renders as bare NULL, never '␀'.
	for _, row := range rows {
		if row["note"] == NULLMark &&
			strings.Contains(script, "'"+NULLMark+"'") {
			t.Fatal("the NULL mark was quoted as a string")
		}
	}
}

func TestMockColumnSetFallsBackToBrowseNames(t *testing.T) {
	m := newTestModel(t)
	m.browseTable = "items"
	m.browseData = &resultView{Columns: []string{"id", "name"}}
	cols, typed := m.mockColumnSet("main", "items")
	if len(cols) != 2 || typed {
		t.Fatalf("browse fallback = %+v typed=%v", cols, typed)
	}
}
