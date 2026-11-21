package main

// tree_render_test.go — the object tree rendered by the real page. The
// headless driver turns a paint panic into a test failure, so a tree that
// cannot be drawn (a row without an identity, a duplicate key) is caught here
// rather than as a crash in the window.

import (
	"testing"
)

func TestTreeRendersWithRealCatalog(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)

	m.conns["tree"] = &dbConn{Profile: connProfile{Name: "tree", Kind: builtInKind}}
	m.activeKey = "tree"
	m.schemas = sampleCatalog()
	m.catalogVersion++
	m.tree.rebuild(m.schemas, m.catalogVersion)

	if err := driver.Paint(); err != nil {
		t.Fatalf("the tree did not paint: %v", err)
	}
	// The schema branch is visible with its chevron.
	if !shows(driver, "campus_imaotai") {
		t.Fatal("the tree does not show the schema")
	}
	// Opening the branch shows the tables (bare names, no schema prefix).
	m.tree.toggle("campus_imaotai")
	m.tree.rebuild(m.schemas, m.catalogVersion)
	if err := driver.Paint(); err != nil {
		t.Fatalf("the open tree did not paint: %v", err)
	}
	if !shows(driver, "sys_user") {
		t.Fatal("the open tree does not show the table")
	}
	if shows(driver, "campus_imaotai.sys_user") {
		t.Fatal("the table name carries a redundant schema prefix")
	}
}

func TestTreeRendersWithDuplicateNames(t *testing.T) {
	// The crash that was reported: two objects of the same name in one
	// catalog. The tree must render them, not panic.
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["dup"] = &dbConn{Profile: connProfile{Name: "dup", Kind: "mysql"}}
	m.activeKey = "dup"
	m.schemas = []schemaNode{{Name: "sys", Tables: []tableNode{
		{Name: "sys_dict_data", Type: "view"},
		{Name: "sys_dict_data", Type: "view"},
	}}}
	m.catalogVersion++
	m.tree.rebuild(m.schemas, m.catalogVersion)
	m.tree.expandAll()
	m.tree.rebuild(m.schemas, m.catalogVersion)

	if err := driver.Paint(); err != nil {
		t.Fatalf("the tree with duplicate names did not paint: %v", err)
	}
}
