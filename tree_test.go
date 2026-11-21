package main

// tree_test.go — the object tree's structure logic: schemas as branches,
// tables sorted under them, the filter, and the open/closed state.

import (
	"testing"
)

func sampleCatalog() []schemaNode {
	return []schemaNode{
		{Name: "campus_imaotai", Tables: []tableNode{
			{Name: "sys_user", Type: "table", RowsText: "12"},
			{Name: "ai_test_energy_consumption", Type: "table", RowsText: "1.2k"},
			{Name: "campus_imaotai_role", Type: "table", RowsText: "8"},
		}},
		{Name: "information_schema", Tables: []tableNode{
			{Name: "TABLES", Type: "view"},
		}},
	}
}

func TestTreeGroupsSchemasAndSortsTables(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)

	// Two schema branches. A closed schema contributes one row only — the
	// tree is not a flat list until a branch is opened.
	if len(tr.rows) != 2 {
		t.Fatalf("rows = %d, want 2: %+v", len(tr.rows), tr.rows)
	}
	if tr.rows[0].Kind != treeSchema || tr.rows[0].Label != "campus_imaotai" {
		t.Fatalf("first row = %+v", tr.rows[0])
	}
	if tr.rows[0].Branch != true || tr.rows[0].Open {
		t.Fatalf("schema row = %+v", tr.rows[0])
	}
	if tr.rows[1].Kind != treeSchema || tr.rows[1].Label != "information_schema" {
		t.Fatalf("second row = %+v", tr.rows[1])
	}
}

func TestTreeOpenSchemaRevealsSortedTables(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)
	tr.toggle("campus_imaotai")
	tr.rebuild(sampleCatalog(), 1)

	// The opened schema + its three tables, sorted by name; the other schema
	// stays a single row.
	if len(tr.rows) != 5 {
		t.Fatalf("rows = %d, want 5: %+v", len(tr.rows), tr.rows)
	}
	var names []string
	for _, r := range tr.rows {
		if r.Kind != treeSchema {
			names = append(names, r.Label)
		}
	}
	want := []string{"ai_test_energy_consumption", "campus_imaotai_role", "sys_user"}
	if len(names) != 3 {
		t.Fatalf("tables = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("tables = %v, want %v", names, want)
		}
	}
	// A table's name is bare — the schema is the row above it, so the
	// "schema." prefix is not repeated on every row.
	for _, r := range tr.rows {
		if r.Kind != treeSchema && r.Label == "campus_imaotai.sys_user" {
			t.Fatal("the table name carries a redundant schema prefix")
		}
	}
	// A table under its schema reports that schema.
	for _, r := range tr.rows {
		if r.Label == "sys_user" && r.Schema != "campus_imaotai" {
			t.Fatalf("sys_user schema = %q", r.Schema)
		}
	}
}

func TestTreeFilterKeepsMatchingTablesOnly(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)
	tr.filter = "role"
	tr.rebuild(sampleCatalog(), 1)

	// Only the schema holding a match survives, and the match is visible:
	// the filter opens the branch, so the answer is on screen.
	if len(tr.rows) != 2 {
		t.Fatalf("filtered rows = %d, want 2 (schema + match): %+v", len(tr.rows), tr.rows)
	}
	if tr.rows[0].Kind != treeSchema || tr.rows[0].Label != "campus_imaotai" {
		t.Fatalf("filtered schema = %+v", tr.rows[0])
	}
	if !tr.rows[0].Open {
		t.Fatal("the filtered schema is closed — the match would be hidden")
	}
	if tr.rows[1].Label != "campus_imaotai_role" {
		t.Fatalf("filtered table = %+v", tr.rows[1])
	}
	// A schema with no match is not shown at all.
	for _, r := range tr.rows {
		if r.Label == "information_schema" {
			t.Fatal("a schema with no match was shown")
		}
	}
}

func TestTreeFilterIsCaseInsensitive(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)
	tr.filter = "TABLES"
	tr.rebuild(sampleCatalog(), 1)
	found := false
	for _, r := range tr.rows {
		if r.Label == "TABLES" {
			found = true
		}
	}
	if !found {
		t.Fatalf("case-insensitive filter missed: %+v", tr.rows)
	}
}

func TestTreeExpandAllAndCollapseAll(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)
	tr.expandAll()
	tr.rebuild(sampleCatalog(), 1)
	if len(tr.rows) != 5+1 { // 2 schemas + 3 + 1 tables
		t.Fatalf("expand all: %d rows", len(tr.rows))
	}
	tr.collapseAll()
	tr.rebuild(sampleCatalog(), 1)
	if len(tr.rows) != 2 { // the two schema branches only
		t.Fatalf("collapse all: %d rows", len(tr.rows))
	}
}

func TestTreeToggleClosesAnOpenSchema(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)
	tr.toggle("campus_imaotai")
	tr.rebuild(sampleCatalog(), 1)
	if len(tr.rows) != 5 {
		t.Fatalf("after open: %d rows", len(tr.rows))
	}
	tr.toggle("campus_imaotai")
	tr.rebuild(sampleCatalog(), 1)
	if len(tr.rows) != 2 {
		t.Fatalf("after close: %d rows", len(tr.rows))
	}
}

func TestTreeDistinguishesViewsFromTables(t *testing.T) {
	var tr treeState
	tr.rebuild(sampleCatalog(), 1)
	tr.expandAll()
	tr.rebuild(sampleCatalog(), 1)
	kinds := map[string]treeRowKind{}
	for _, r := range tr.rows {
		if r.Kind != treeSchema {
			kinds[r.Label] = r.Kind
		}
	}
	if kinds["sys_user"] != treeTable {
		t.Fatalf("sys_user kind = %v", kinds["sys_user"])
	}
	if kinds["TABLES"] != treeView {
		t.Fatalf("TABLES kind = %v", kinds["TABLES"])
	}
}
