package main

import (
	"reflect"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestVirtualFKValidation(t *testing.T) {
	var list []virtualFK
	if _, err := addVirtualFK(list, virtualFK{Table: "a", RefTable: "b"}); err != errInvalidVirtualFK {
		t.Fatalf("empty columns: got %v", err)
	}
	if _, err := addVirtualFK(list, virtualFK{Table: "a", RefTable: "b", Columns: []string{"x"}, RefColumns: []string{"p", "q"}}); err != errVirtualFKArity {
		t.Fatalf("arity: got %v", err)
	}
}

func TestVirtualFKHelpers(t *testing.T) {
	cols := splitColumnList("id, name  ,x")
	if !reflect.DeepEqual(cols, []string{"id", "name", "x"}) {
		t.Fatalf("split = %v", cols)
	}
	vf := virtualFK{Name: "fk", Schema: "s", Table: "orders", Columns: []string{"uid"}, RefSchema: "s", RefTable: "users", RefColumns: []string{"id"}}
	fks := virtualFKsForTable([]virtualFK{vf}, "S", "ORDERS")
	if len(fks) != 1 {
		t.Fatalf("match = %d", len(fks))
	}
	if fks[0].RefTable != "users" || fks[0].Columns[0] != "uid" {
		t.Fatalf("converted = %+v", fks[0])
	}
	if len(virtualFKsForTable([]virtualFK{vf}, "s", "other")) != 0 {
		t.Fatal("different table matched")
	}
}

func TestVirtualFKInERD(t *testing.T) {
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{
		{Schema: "main", Name: "users", Type: "table", Columns: []dbcore.ColumnInfo{{Name: "id", Type: "int", IsPrimaryKey: true}}},
		{Schema: "main", Name: "orders", Type: "table", Columns: []dbcore.ColumnInfo{{Name: "uid", Type: "int"}}},
	}}}
	vf := []virtualFK{{Name: "vfk", Schema: "main", Table: "orders", Columns: []string{"uid"}, RefTable: "users", RefColumns: []string{"id"}}}
	_, edges := buildERDWithVirtual(schemas, defaultERDOptions(), vf)
	if len(edges) != 1 {
		t.Fatalf("edges = %d, want 1", len(edges))
	}
	if edges[0].Label != "vfk" {
		t.Fatalf("edge label = %q", edges[0].Label)
	}
}
