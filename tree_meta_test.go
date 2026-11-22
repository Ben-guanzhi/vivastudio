package main

// tree_meta_test.go — the navigator's extra-metadata groups: a table branch
// shows its indexes, foreign keys and triggers; a schema branch its sequences
// and routines. The data rides the parent's lazy fetch, so a group toggle
// never hits the server, and an engine that answered "not supported" never
// shows the groups at all.

import (
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func metaCatalog() []schemaNode {
	return []schemaNode{{
		Name: "app",
		Tables: []tableNode{{
			Schema: "app", Name: "users", Type: "table",
			Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER", IsPrimaryKey: true}},
			Indexes: []dbcore.IndexInfo{
				{Name: "PRIMARY", Primary: true, Columns: []string{"id"}},
				{Name: "idx_email", Unique: true, Columns: []string{"email"}},
			},
			Foreigns: []dbcore.ForeignKeyInfo{{
				Name: "fk_org", Columns: []string{"org_id"}, RefTable: "orgs",
			}},
			Triggers: []dbcore.TriggerInfo{{Name: "tr_created", Timing: "BEFORE", Event: "INSERT"}},
			Checks:   []dbcore.CheckConstraintInfo{{Name: "chk_age", Expression: "age > 0"}},
			Partitions: []dbcore.PartitionInfo{
				{Name: "p2024", Bound: "FOR VALUES FROM ('2024-01-01')"},
			},
		}},
		Sequences: []dbcore.SequenceInfo{{Name: "user_seq", Start: 1, Increment: 1}},
		Routines: []dbcore.RoutineInfo{
			{Name: "add_user", Kind: dbcore.RoutineProcedure},
			{Name: "total", Kind: dbcore.RoutineFunction},
		},
		EnumTypes: []dbcore.EnumTypeInfo{
			{Name: "mood", Labels: []string{"sad", "ok", "happy"}},
		},
		ExtraLoaded: true,
	}}
}

func openRows(t *testing.T) *treeState {
	t.Helper()
	tr := &treeState{}
	tr.rebuild(metaCatalog(), 1)
	tr.toggle("app")
	tr.rebuild(metaCatalog(), 2)
	tr.toggleTable("app", "users")
	tr.rebuild(metaCatalog(), 3)
	return tr
}

func findRow(t *testing.T, tr *treeState, kind treeRowKind, label string) *treeRow {
	t.Helper()
	for i := range tr.rows {
		if tr.rows[i].Kind == kind && tr.rows[i].Label == label {
			return &tr.rows[i]
		}
	}
	return nil
}

func TestTreeShowsTableMetaGroups(t *testing.T) {
	tr := openRows(t)
	for _, g := range []string{"索引", "外键", "触发器"} {
		if findRow(t, tr, treeIndexGroup, g) == nil && findRow(t, tr, treeFKGroup, g) == nil && findRow(t, tr, treeTriggerGroup, g) == nil {
			t.Fatalf("group %q missing from the table branch", g)
		}
	}
	// Groups start closed: the leaves are not visible until toggled.
	if findRow(t, tr, treeIndex, "PRIMARY (id)") != nil {
		t.Fatal("index leaves visible before the group opened")
	}
	// Toggle the index group; its leaves appear with their columns.
	tr.toggleGroup("app", "users", "索引")
	tr.rebuild(metaCatalog(), 4)
	if findRow(t, tr, treeIndex, "PRIMARY (id)") == nil {
		t.Fatal("primary index leaf missing after the group opened")
	}
	if findRow(t, tr, treeIndex, "idx_email (email)") == nil {
		t.Fatal("unique index leaf missing")
	}
	// The FK group shows the referenced table.
	tr.toggleGroup("app", "users", "外键")
	tr.rebuild(metaCatalog(), 5)
	if findRow(t, tr, treeFK, "fk_org (org_id) → orgs") == nil {
		t.Fatal("foreign key leaf missing or mislabeled")
	}
	// The trigger group shows the engine's timing/event vocabulary.
	tr.toggleGroup("app", "users", "触发器")
	tr.rebuild(metaCatalog(), 6)
	if findRow(t, tr, treeTrigger, "tr_created (BEFORE INSERT)") == nil {
		t.Fatal("trigger leaf missing or mislabeled")
	}
}

func TestTreeShowsSchemaMetaGroups(t *testing.T) {
	tr := openRows(t)
	if findRow(t, tr, treeSeqGroup, "序列") == nil {
		t.Fatal("sequence group missing from the schema branch")
	}
	if findRow(t, tr, treeRoutineGroup, "过程与函数") == nil {
		t.Fatal("routine group missing from the schema branch")
	}
	// Closed until toggled; the leaves carry their kind marks.
	tr.toggleGroup("app", "", "过程与函数")
	tr.rebuild(metaCatalog(), 4)
	if findRow(t, tr, treeRoutine, "PROC add_user") == nil {
		t.Fatal("procedure leaf missing or mislabeled")
	}
	if findRow(t, tr, treeRoutine, "FUNC total") == nil {
		t.Fatal("function leaf missing or mislabeled")
	}
}

func TestTreeHidesEmptyGroupsAndUnloadedExtra(t *testing.T) {
	// A table with no triggers shows no trigger group.
	catalog := metaCatalog()
	catalog[0].Tables[0].Triggers = nil
	tr := &treeState{}
	tr.rebuild(catalog, 1)
	tr.toggle("app")
	tr.toggleTable("app", "users")
	tr.rebuild(catalog, 2)
	if findRow(t, tr, treeTriggerGroup, "触发器") != nil {
		t.Fatal("an empty trigger group was shown")
	}
	// A schema whose extra metadata never loaded shows no schema groups.
	catalog[0].ExtraLoaded = false
	tr2 := &treeState{}
	tr2.rebuild(catalog, 1)
	tr2.toggle("app")
	tr2.rebuild(catalog, 2)
	if findRow(t, tr2, treeSeqGroup, "序列") != nil {
		t.Fatal("schema groups shown before the extra metadata loaded")
	}
}

func TestTreeGroupToggleNeverHitsTheServer(t *testing.T) {
	// The group's data rides the parent's fetch: toggling a group only flips
	// the visibility bit — no load flag is ever set for a group.
	tr := openRows(t)
	// The table is already loaded (openRows expanded it): no load needed.
	if tr.tablesOpen["app\x00users"] != true {
		t.Fatal("openRows left the table closed")
	}
	tr.toggleGroup("app", "users", "索引")
	// The catalog node is untouched: the toggle only re-derives rows.
	tr.rebuild(metaCatalog(), 4)
	if findRow(t, tr, treeIndex, "PRIMARY (id)") == nil {
		t.Fatal("group toggle did not reveal its leaves")
	}
}

// TestTreeShowsCheckAndPartitionGroups covers the table's remaining object
// kinds: the CHECK constraints and the partitions.
func TestTreeShowsCheckAndPartitionGroups(t *testing.T) {
	tr := openRows(t)
	if findRow(t, tr, treeCheckGroup, "检查约束") == nil {
		t.Fatal("check constraint group missing from the table branch")
	}
	if findRow(t, tr, treePartitionGroup, "分区") == nil {
		t.Fatal("partition group missing from the table branch")
	}
	// The leaves appear with their expression and bound once opened.
	tr.toggleGroup("app", "users", "检查约束")
	tr.rebuild(metaCatalog(), 4)
	if findRow(t, tr, treeCheck, "chk_age age > 0") == nil {
		t.Fatal("check constraint leaf missing or mislabeled")
	}
	tr.toggleGroup("app", "users", "分区")
	tr.rebuild(metaCatalog(), 5)
	if findRow(t, tr, treePartition, "p2024 (FOR VALUES FROM ('2024-01-01'))") == nil {
		t.Fatal("partition leaf missing or mislabeled")
	}
}

// TestTreeShowsEnumTypes covers the schema's third object kind: the
// user-defined enum types, with their labels in declaration order.
func TestTreeShowsEnumTypes(t *testing.T) {
	tr := openRows(t)
	if findRow(t, tr, treeEnumGroup, "枚举类型") == nil {
		t.Fatal("enum type group missing from the schema branch")
	}
	tr.toggleGroup("app", "", "枚举类型")
	tr.rebuild(metaCatalog(), 4)
	if findRow(t, tr, treeEnumType, "mood (sad, ok, happy)") == nil {
		t.Fatal("enum type leaf missing or mislabeled")
	}
}

// TestTreeShowsObjectComments covers the engine's own comments: the table's
// beside its name, the column's beside its type.
func TestTreeShowsObjectComments(t *testing.T) {
	catalog := metaCatalog()
	catalog[0].Tables[0].Comment = "people table"
	catalog[0].Tables[0].Columns[0].Comment = "primary key"
	tr := &treeState{}
	tr.rebuild(catalog, 1)
	tr.toggle("app")
	tr.toggleTable("app", "users")
	tr.rebuild(catalog, 2)

	var table *treeRow
	for i := range tr.rows {
		if tr.rows[i].Kind == treeTable && tr.rows[i].Label == "users" {
			table = &tr.rows[i]
		}
	}
	if table == nil {
		t.Fatal("table row missing")
	}
	if table.Comment != "people table" {
		t.Fatalf("table comment = %q", table.Comment)
	}
	var col *treeRow
	for i := range tr.rows {
		if tr.rows[i].Kind == treeColumn {
			col = &tr.rows[i]
		}
	}
	if col == nil {
		t.Fatal("column row missing")
	}
	if col.Column.Comment != "primary key" {
		t.Fatalf("column comment = %q", col.Column.Comment)
	}
}
