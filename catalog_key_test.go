package main

// catalog_key_test.go — the "连接后闪退" bug: a catalog with duplicate table
// names (real MySQL sys schema has views of the same name across schemas, and
// the plugin protocol carries no schema) used to key two sibling rows with
// the same string, panicking the whole paint. Keys must be unique by index.

import (
	"testing"
)

func TestCatalogTreeWithDuplicateTableNames(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)

	// Simulate a connected state with a catalog that has the SAME table name
	// twice in one schema — exactly the shape that crashed ("table-.sys_dict_data").
	m.conns["dup"] = &dbConn{Profile: connProfile{Name: "dup", Kind: "mysql"}}
	m.activeKey = "dup"
	m.schemas = []schemaNode{{
		Name: "sys",
		Tables: []tableNode{
			{Schema: "", Name: "sys_dict_data", Type: "view", RowsText: "1"},
			{Schema: "", Name: "sys_dict_data", Type: "view", RowsText: "2"},
			{Schema: "", Name: "other", Type: "table", RowsText: "3"},
		},
	}}

	// Rendering the page must not panic (the driver turns a panic into a
	// failed test). Old code panicked here with "two siblings have the key".
	if err := driver.Paint(); err != nil {
		t.Fatalf("catalog paint failed with duplicate names: %v", err)
	}
	// Force a second paint through the wake path too.
	m.requestRepaint()
	if err := driver.Pump(); err != nil {
		t.Fatalf("catalog repaint failed: %v", err)
	}
}

func TestCatalogKeysUniqueAcrossSchemas(t *testing.T) {
	// Two schemas each containing a same-named table must also be safe.
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["dup2"] = &dbConn{Profile: connProfile{Name: "dup2", Kind: "mysql"}}
	m.activeKey = "dup2"
	m.schemas = []schemaNode{
		{Name: "db1", Tables: []tableNode{{Name: "t"}}},
		{Name: "db2", Tables: []tableNode{{Name: "t"}}},
	}
	if err := driver.Paint(); err != nil {
		t.Fatalf("multi-schema catalog paint failed: %v", err)
	}
}
