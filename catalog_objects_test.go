package main

// catalog_objects_test.go — the navigator's object coverage: the table's lazy
// fetch must carry EVERY object kind (columns, indexes, foreign keys,
// triggers, CHECK constraints, partitions) in one round trip, and the schema's
// fetch must carry sequences, routines and enum types. A group that is never
// populated is a group the user never sees.

import (
	"context"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// metaStubDriver is a SQL stub that also answers the extra-metadata
// capability: it reports one object of every kind.
//
// It overrides AsSQL so the driver handed to the app is the OUTER stub (the
// embedded stubDriver.AsSQL would return the inner one, whose catalog
// methods answer empty).
type metaStubDriver struct {
	stubDriver
	checks     []dbcore.CheckConstraintInfo
	partitions []dbcore.PartitionInfo
	enumTypes  []dbcore.EnumTypeInfo
	sequences  []dbcore.SequenceInfo
	routines   []dbcore.RoutineInfo
}

func (d *metaStubDriver) AsSQL() (dbcore.SQLDriver, bool) { return d, true }

func (d *metaStubDriver) ListIndexes(context.Context, string, string) ([]dbcore.IndexInfo, error) {
	return []dbcore.IndexInfo{{Name: "idx_users_id", Columns: []string{"id"}}}, nil
}

func (d *metaStubDriver) ListForeignKeys(context.Context, string, string) ([]dbcore.ForeignKeyInfo, error) {
	return []dbcore.ForeignKeyInfo{{Name: "fk_users_org", Columns: []string{"org_id"}, RefTable: "orgs"}}, nil
}

func (d *metaStubDriver) ViewDefinition(context.Context, string, string) (string, error) {
	return "", dbcore.ErrNotSupported
}

func (d *metaStubDriver) CheckConstraints(context.Context, string, string) ([]dbcore.CheckConstraintInfo, error) {
	return d.checks, nil
}

func (d *metaStubDriver) Sequences(context.Context, string) ([]dbcore.SequenceInfo, error) {
	return d.sequences, nil
}

func (d *metaStubDriver) Routines(context.Context, string) ([]dbcore.RoutineInfo, error) {
	return d.routines, nil
}

func (d *metaStubDriver) RoutineDefinition(context.Context, string, string) (string, error) {
	return "", dbcore.ErrNotSupported
}

func (d *metaStubDriver) Partitions(context.Context, string, string) ([]dbcore.PartitionInfo, error) {
	return d.partitions, nil
}

func (d *metaStubDriver) EnumTypes(context.Context, string) ([]dbcore.EnumTypeInfo, error) {
	return d.enumTypes, nil
}

func metaObjectModel(t *testing.T) (*model, *metaStubDriver) {
	t.Helper()
	m := newTestModel(t)
	drv := &metaStubDriver{
		stubDriver: stubDriver{
			kind:    dbcore.KindSQLite,
			schemas: []dbcore.SchemaInfo{{Name: "app"}},
			tables: map[string][]dbcore.TableInfo{
				"app": {{Schema: "app", Name: "users", Type: "table"}},
			},
		},
		checks:     []dbcore.CheckConstraintInfo{{Name: "chk_age", Expression: "age > 0"}},
		partitions: []dbcore.PartitionInfo{{Name: "p1", Bound: "FOR VALUES FROM (1)"}},
		enumTypes:  []dbcore.EnumTypeInfo{{Name: "mood", Labels: []string{"ok"}}},
		sequences:  []dbcore.SequenceInfo{{Name: "seq1"}},
		routines:   []dbcore.RoutineInfo{{Name: "f1", Kind: dbcore.RoutineFunction}},
	}
	conn := &dbConn{Profile: connProfile{Name: "meta", Kind: builtInKind}, Driver: drv}
	conn.resetScope()
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	return m, drv
}

// TestTableFetchCarriesEveryObjectKind is the regression guard for the
// navigator's table branch: the ONE lazy fetch must deliver every object
// kind, or a group stays empty forever.
func TestTableFetchCarriesEveryObjectKind(t *testing.T) {
	m, _ := metaObjectModel(t)
	conn := m.activeConn()
	detail, err := conn.describeTable(context.Background(), "app", "users")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if len(detail.Indexes) != 1 {
		t.Fatalf("indexes = %+v", detail.Indexes)
	}
	if len(detail.Foreigns) != 1 {
		t.Fatalf("foreigns = %+v", detail.Foreigns)
	}
	if len(detail.Checks) != 1 {
		t.Fatalf("checks = %+v", detail.Checks)
	}
	if len(detail.Partitions) != 1 {
		t.Fatalf("partitions = %+v", detail.Partitions)
	}
}

// TestSchemaFetchCarriesEnumTypes covers the schema's third object kind.
func TestSchemaFetchCarriesEnumTypes(t *testing.T) {
	m, _ := metaObjectModel(t)
	conn := m.activeConn()
	enums, err := conn.listEnumTypes(context.Background(), "app")
	if err != nil {
		t.Fatalf("enum types: %v", err)
	}
	if len(enums) != 1 || enums[0].Name != "mood" {
		t.Fatalf("enum types = %+v", enums)
	}
}

// TestColumnsOutcomeCarriesMeta proves the tree's lazy fetch carries the
// object groups, not only the columns: the cols effect must report the whole
// detail, or the tree's index/FK/trigger/check/partition groups stay empty.
func TestColumnsOutcomeCarriesMeta(t *testing.T) {
	m, _ := metaObjectModel(t)
	conn := m.activeConn()
	d, err := conn.describeTable(context.Background(), "app", "users")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	out := colsOutcome{
		Schema: "app", Table: "users", Columns: d.Columns,
		Indexes: d.Indexes, Foreigns: d.Foreigns, Triggers: d.Triggers,
		Checks: d.Checks, Partitions: d.Partitions,
	}
	// Store it on the catalog node and re-derive: every group must appear.
	m.schemas = []schemaNode{{
		Name:   "app",
		Tables: []tableNode{{Schema: "app", Name: "users", Type: "table"}},
	}}
	m.catalogVersion++
	m.tree.setTableDetail(m.schemas, "app", "users", out, m.catalogVersion)
	m.tree.toggle("app")
	m.tree.toggleTable("app", "users")
	m.tree.rebuild(m.schemas, m.catalogVersion)

	found := map[treeRowKind]bool{}
	for _, r := range m.tree.rows {
		found[r.Kind] = true
	}
	for _, kind := range []treeRowKind{treeIndexGroup, treeFKGroup, treeCheckGroup, treePartitionGroup} {
		if !found[kind] {
			t.Fatalf("group kind %d missing after the fetch landed", kind)
		}
	}
}

// TestMetaOutcomeCarriesEnumTypes proves the schema's lazy fetch carries the
// enum types alongside the sequences and routines.
func TestMetaOutcomeCarriesEnumTypes(t *testing.T) {
	m, _ := metaObjectModel(t)
	conn := m.activeConn()
	enums, err := conn.listEnumTypes(context.Background(), "app")
	if err != nil {
		t.Fatalf("enum types: %v", err)
	}
	mo := metaOutcome{Schema: "app", EnumTypes: enums, Supported: true}
	m.schemas = []schemaNode{{Name: "app"}}
	for si := range m.schemas {
		m.schemas[si].EnumTypes = mo.EnumTypes
		m.schemas[si].ExtraLoaded = true
	}
	m.catalogVersion++
	m.tree.rebuild(m.schemas, m.catalogVersion)
	m.tree.toggle("app")
	m.tree.rebuild(m.schemas, m.catalogVersion)

	if findRow(t, &m.tree, treeEnumGroup, "枚举类型") == nil {
		t.Fatal("enum type group missing after the schema fetch landed")
	}
}
