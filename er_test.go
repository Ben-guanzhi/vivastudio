package main

import (
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func erdTable(schema, name string, cols []dbcore.ColumnInfo, fks []dbcore.ForeignKeyInfo) tableNode {
	return tableNode{Schema: schema, Name: name, Type: "table", Columns: cols, Foreigns: fks}
}

func TestERDLayoutAndEdges(t *testing.T) {
	cols := []dbcore.ColumnInfo{
		{Name: "id", Type: "integer", IsPrimaryKey: true},
		{Name: "name", Type: "text"},
	}
	fks := []dbcore.ForeignKeyInfo{{Name: "fk_user", Columns: []string{"user_id"}, RefTable: "users", RefColumns: []string{"id"}}}
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{
		erdTable("main", "users", cols, nil),
		erdTable("main", "orders", []dbcore.ColumnInfo{{Name: "id", Type: "integer", IsPrimaryKey: true}, {Name: "user_id", Type: "integer"}}, fks),
		erdTable("main", "logs", cols, nil),
	}}}
	opts := defaultERDOptions()
	entities, edges := buildERD(schemas, opts)
	if len(entities) != 3 {
		t.Fatalf("entities = %d, want 3", len(entities))
	}
	if len(edges) != 1 {
		t.Fatalf("edges = %d, want 1", len(edges))
	}
	e := edges[0]
	if entities[e.From].Name != "orders" || entities[e.To].Name != "users" {
		t.Fatalf("edge %s -> %s, want orders -> users", entities[e.From].Name, entities[e.To].Name)
	}
	if e.Label != "fk_user" || len(e.FromCols) != 1 || e.FromCols[0] != "user_id" {
		t.Fatalf("edge payload = %+v", e)
	}
	// 3 columns: grid positions should not overlap.
	for i := range entities {
		for j := i + 1; j < len(entities); j++ {
			a, b := entities[i], entities[j]
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				t.Fatalf("entities %d and %d overlap", i, j)
			}
		}
	}
	if !entities[0].PK {
		t.Fatal("users has a PK column")
	}
}

func TestERDSelfReferenceAndCaseInsensitive(t *testing.T) {
	fks := []dbcore.ForeignKeyInfo{{Name: "fk_parent", Columns: []string{"parent_id"}, RefTable: "NODE", RefColumns: []string{"id"}}}
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{
		{ Schema: "main", Name: "node", Type: "table", Columns: []dbcore.ColumnInfo{{Name: "id", Type: "int"}}, Foreigns: fks },
	}}}
	entities, edges := buildERD(schemas, defaultERDOptions())
	if len(entities) != 1 || len(edges) != 1 {
		t.Fatalf("entities=%d edges=%d, want 1/1", len(entities), len(edges))
	}
	if edges[0].From != 0 || edges[0].To != 0 {
		t.Fatalf("self edge = %d -> %d", edges[0].From, edges[0].To)
	}
	if erdFindEntity(entities, "main", "NODE") != 0 {
		t.Fatal("case-insensitive lookup failed")
	}
}

func TestERDSkipsViewsAndMaxCols(t *testing.T) {
	var many []dbcore.ColumnInfo
	for i := 0; i < 20; i++ {
		many = append(many, dbcore.ColumnInfo{Name: "c", Type: "int"})
	}
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{
		{Schema: "main", Name: "v", Type: "view", Columns: many},
		{Schema: "main", Name: "t", Type: "table", Columns: many},
	}}}
	opts := defaultERDOptions()
	opts.MaxCols = 5
	entities, edges := buildERD(schemas, opts)
	if len(entities) != 1 || entities[0].Name != "t" {
		t.Fatalf("view not skipped: %+v", entities)
	}
	if len(entities[0].Columns) != 5 {
		t.Fatalf("columns = %d, want 5", len(entities[0].Columns))
	}
	if len(edges) != 0 {
		t.Fatalf("unexpected edges: %d", len(edges))
	}
}

func TestERDEmptyAndMissingRef(t *testing.T) {
	entities, edges := buildERD(nil, defaultERDOptions())
	if len(entities) != 0 || len(edges) != 0 {
		t.Fatalf("empty catalog: %d/%d", len(entities), len(edges))
	}
	// FK pointing at a table not in the diagram is skipped.
	fks := []dbcore.ForeignKeyInfo{{Name: "fk_x", Columns: []string{"x"}, RefTable: "missing"}}
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{
		erdTable("main", "t", nil, fks),
	}}}
	_, edges = buildERD(schemas, defaultERDOptions())
	if len(edges) != 0 {
		t.Fatalf("dangling FK produced %d edges", len(edges))
	}
}
