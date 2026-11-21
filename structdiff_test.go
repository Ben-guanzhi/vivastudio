package main

import (
	"reflect"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// helpers to build catalog snapshots concisely.
func sdTable(name string, cols ...dbcore.ColumnInfo) tableNode {
	return tableNode{Name: name, Columns: cols}
}

func sdCol(name, typ string) dbcore.ColumnInfo {
	return dbcore.ColumnInfo{Name: name, Type: typ}
}

func sdSchema(name string, tables ...tableNode) schemaNode {
	return schemaNode{Name: name, Tables: tables}
}

func TestSchemaDiff_Comprehensive(t *testing.T) {
	left := []schemaNode{sdSchema("L",
		// common table: type change on one column, column only on left
		sdTable("Users",
			sdCol("id", "INTEGER"),
			sdCol("email", "VARCHAR(255)"),
			sdCol("legacy", "TEXT"),
		),
		// common table: identical
		sdTable("Orders", sdCol("id", "INTEGER")),
		// only on left
		sdTable("Audit", sdCol("when", "TEXT")),
	)}
	right := []schemaNode{sdSchema("R",
		// same table name, different case, type change + column only on right
		sdTable("USERS",
			sdCol("ID", "INTEGER"),
			sdCol("Email", "TEXT"),
			sdCol("extra", "BOOLEAN"),
		),
		// common table: identical
		sdTable("orders", sdCol("id", "INTEGER")),
		// only on right
		sdTable("Settings", sdCol("key", "TEXT")),
	)}

	got := diffSchemas(left, right)

	if got.LeftCount != 1 || got.RightCount != 1 {
		t.Fatalf("counts = (%d, %d), want (1, 1)", got.LeftCount, got.RightCount)
	}

	wantTables := []tableDiff{
		{Name: "Audit", Kind: "only-left"},
		{Name: "Orders", Kind: "common"},
		{Name: "Settings", Kind: "only-right"},
		{Name: "Users", Kind: "common"},
	}
	if !reflect.DeepEqual(got.Tables, wantTables) {
		t.Fatalf("tables = %#v, want %#v", got.Tables, wantTables)
	}

	wantCols := []colDiff{
		// Column names are reported using the left side's actual spelling.
		{Table: "Users", Column: "email", LeftType: "VARCHAR(255)", RightType: "TEXT", Kind: "type-changed"},
		{Table: "Users", Column: "extra", RightType: "BOOLEAN", Kind: "only-right"},
		{Table: "Users", Column: "legacy", LeftType: "TEXT", Kind: "only-left"},
	}
	if !reflect.DeepEqual(got.Columns, wantCols) {
		t.Fatalf("columns = %#v, want %#v", got.Columns, wantCols)
	}
}

func TestSchemaDiff_CaseInsensitive(t *testing.T) {
	left := []schemaNode{sdSchema("L", sdTable("MiXeD", sdCol("Foo", "INT")))}
	right := []schemaNode{sdSchema("R", sdTable("mixed", sdCol("foo", "INT")))}

	got := diffSchemas(left, right)

	wantTables := []tableDiff{{Name: "MiXeD", Kind: "common"}}
	if !reflect.DeepEqual(got.Tables, wantTables) {
		t.Fatalf("tables = %#v, want %#v", got.Tables, wantTables)
	}
	if len(got.Columns) != 0 {
		t.Fatalf("columns = %#v, want none for case-only differences", got.Columns)
	}
}

func TestSchemaDiff_EmptySchemas(t *testing.T) {
	// both empty
	got := diffSchemas(nil, nil)
	if got.LeftCount != 0 || got.RightCount != 0 || len(got.Tables) != 0 || len(got.Columns) != 0 {
		t.Fatalf("both empty: got %#v", got)
	}

	// left has one table, right empty
	got = diffSchemas([]schemaNode{sdSchema("L", sdTable("T", sdCol("c", "INT")))}, nil)
	want := schemaDiff{
		Tables:     []tableDiff{{Name: "T", Kind: "only-left"}},
		Columns:    []colDiff{},
		LeftCount:  1,
		RightCount: 0,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("left only: got %#v, want %#v", got, want)
	}

	// right has one table, left empty
	got = diffSchemas(nil, []schemaNode{sdSchema("R", sdTable("T", sdCol("c", "INT")))})
	want = schemaDiff{
		Tables:     []tableDiff{{Name: "T", Kind: "only-right"}},
		Columns:    []colDiff{},
		LeftCount:  0,
		RightCount: 1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("right only: got %#v, want %#v", got, want)
	}
}

func TestSchemaDiff_UnloadedColumns(t *testing.T) {
	// A table with no columns loaded still participates in table-level diff,
	// but produces no column-level differences even if the other side has cols.
	// A table with columns loaded on both sides is compared normally.
	left := []schemaNode{sdSchema("L",
		sdTable("Loaded", sdCol("a", "INT")),
		sdTable("Empty"), // Columns == nil
	)}
	right := []schemaNode{sdSchema("R",
		sdTable("Loaded", sdCol("a", "BIGINT")), // both loaded: type change reported
		sdTable("Empty", sdCol("b", "TEXT")),    // one side unloaded: no column diff
	)}

	got := diffSchemas(left, right)

	wantTables := []tableDiff{
		{Name: "Empty", Kind: "common"},
		{Name: "Loaded", Kind: "common"},
	}
	if !reflect.DeepEqual(got.Tables, wantTables) {
		t.Fatalf("tables = %#v, want %#v", got.Tables, wantTables)
	}
	// Only the "Loaded" table (both sides expanded) yields a column diff;
	// "Empty" has no loaded columns on the left, so it yields none.
	wantCols := []colDiff{
		{Table: "Loaded", Column: "a", LeftType: "INT", RightType: "BIGINT", Kind: "type-changed"},
	}
	if !reflect.DeepEqual(got.Columns, wantCols) {
		t.Fatalf("columns = %#v, want %#v", got.Columns, wantCols)
	}
}

func TestSchemaDiff_StableOrder(t *testing.T) {
	// Same content supplied in different orders must produce identical output.
	leftA := []schemaNode{sdSchema("L",
		sdTable("Zebra", sdCol("z", "INT"), sdCol("a", "INT")),
		sdTable("Alpha", sdCol("b", "INT")),
		sdTable("Middle"),
	)}
	leftB := []schemaNode{sdSchema("L",
		sdTable("Middle"),
		sdTable("Alpha", sdCol("b", "INT")),
		sdTable("Zebra", sdCol("a", "INT"), sdCol("z", "INT")),
	)}
	rightA := []schemaNode{sdSchema("R",
		sdTable("middle"),
		sdTable("alpha", sdCol("b", "BIGINT")),
		sdTable("zebra", sdCol("a", "INT"), sdCol("z", "TEXT")),
	)}

	a := diffSchemas(leftA, rightA)
	b := diffSchemas(leftB, rightA)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("reordered input changed result:\na = %#v\nb = %#v", a, b)
	}

	wantTables := []tableDiff{
		{Name: "Alpha", Kind: "common"},
		{Name: "Middle", Kind: "common"},
		{Name: "Zebra", Kind: "common"},
	}
	if !reflect.DeepEqual(a.Tables, wantTables) {
		t.Fatalf("tables = %#v, want %#v", a.Tables, wantTables)
	}
	wantCols := []colDiff{
		{Table: "Alpha", Column: "b", LeftType: "INT", RightType: "BIGINT", Kind: "type-changed"},
		{Table: "Zebra", Column: "z", LeftType: "INT", RightType: "TEXT", Kind: "type-changed"},
	}
	if !reflect.DeepEqual(a.Columns, wantCols) {
		t.Fatalf("columns = %#v, want %#v", a.Columns, wantCols)
	}
}

func TestStructDiff_EmptySlicesNotNil(t *testing.T) {
	// Even with no column differences, Columns is a non-nil empty slice so
	// JSON rendering / ranges behave predictably. The table itself is still
	// reported as "common": empty (unloaded) columns do not remove a table
	// from table-level comparison.
	got := diffSchemas([]schemaNode{sdSchema("L", sdTable("T"))}, []schemaNode{sdSchema("R", sdTable("T"))})
	if got.Columns == nil {
		t.Fatalf("expected non-nil empty Columns slice, got %v", got.Columns)
	}
	if len(got.Columns) != 0 {
		t.Fatalf("expected no column diffs, got %#v", got.Columns)
	}
	wantTables := []tableDiff{{Name: "T", Kind: "common"}}
	if !reflect.DeepEqual(got.Tables, wantTables) {
		t.Fatalf("tables = %#v, want %#v", got.Tables, wantTables)
	}
}
