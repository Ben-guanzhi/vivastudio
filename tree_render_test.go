package main

// tree_render_test.go — the object tree rendered by the real page. The
// headless driver turns a paint panic into a test failure, so a tree that
// cannot be drawn (a row without an identity, a duplicate key) is caught here
// rather than as a crash in the window.

import (
	"testing"

	"github.com/Ben-guanzhi/dbcore"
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

// TestTreeRendersEnumTypesAndPartitions covers the rows that carry their own
// context menu: a context menu needs a target with an identity, so a row that
// has one must be given a Hit — a missing one panics the paint.
func TestTreeRendersEnumTypesAndPartitions(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.conns["objs"] = &dbConn{Profile: connProfile{Name: "objs", Kind: "postgresql"}}
	m.activeKey = "objs"
	m.schemas = []schemaNode{{
		Name: "app",
		Tables: []tableNode{{
			Schema: "app", Name: "events", Type: "table",
			Partitions: []dbcore.PartitionInfo{{Name: "events_2024", Bound: "FOR VALUES FROM ('2024-01-01')"}},
		}},
		EnumTypes:   []dbcore.EnumTypeInfo{{Name: "mood", Labels: []string{"ok"}}},
		ExtraLoaded: true,
	}}
	m.catalogVersion++
	m.tree.rebuild(m.schemas, m.catalogVersion)
	m.tree.toggle("app")
	m.tree.rebuild(m.schemas, m.catalogVersion+1)
	m.tree.toggleTable("app", "events")
	m.tree.rebuild(m.schemas, m.catalogVersion+2)
	m.tree.toggleGroup("app", "events", "分区")
	m.tree.rebuild(m.schemas, m.catalogVersion+3)
	m.tree.toggleGroup("app", "", "枚举类型")
	m.tree.rebuild(m.schemas, m.catalogVersion+4)

	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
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
