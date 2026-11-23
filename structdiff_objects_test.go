package main

// structdiff_objects_test.go — the structure compare must reach beyond
// tables and columns: an index that exists on one side, a same-named index
// with different keys, and a foreign key pointing elsewhere are all
// differences a migration should carry (DBeaver's schema diff does).

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// objectCatalog builds a one-schema catalog pair for the object-diff tests.
func objectCatalog(left, right []tableNode) ([]schemaNode, []schemaNode) {
	return []schemaNode{{Name: "main", Tables: left}},
		[]schemaNode{{Name: "main", Tables: right}}
}

func TestIndexDiffOnlyOnOneSide(t *testing.T) {
	left := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Indexes: []dbcore.IndexInfo{{Name: "idx_email", Columns: []string{"email"}}}}}
	right := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}}}}
	l, r := objectCatalog(left, right)
	diff := diffSchemas(l, r)
	if len(diff.Indexes) != 1 || diff.Indexes[0].Kind != "only-left" ||
		diff.Indexes[0].Name != "idx_email" {
		t.Fatalf("indexes = %+v", diff.Indexes)
	}
}

func TestIndexDiffColumnsChanged(t *testing.T) {
	left := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Indexes: []dbcore.IndexInfo{{Name: "ix", Columns: []string{"a", "b"}}}}}
	right := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Indexes: []dbcore.IndexInfo{{Name: "ix", Columns: []string{"a"}}}}}
	l, r := objectCatalog(left, right)
	diff := diffSchemas(l, r)
	if len(diff.Indexes) != 1 || diff.Indexes[0].Kind != "columns-changed" {
		t.Fatalf("indexes = %+v, want columns-changed", diff.Indexes)
	}
	// Same columns on both sides is NOT a difference.
	right[0].Indexes[0].Columns = []string{"A", "B"}
	diff = diffSchemas(l, r)
	if len(diff.Indexes) != 0 {
		t.Fatalf("a case-insensitive same-columns index reported a diff: %+v", diff.Indexes)
	}
}

func TestIndexDiffIgnoresUnexpandedTables(t *testing.T) {
	// Neither side expanded its indexes: no diff is possible, so none is
	// reported (guessing "absent" would invent a difference).
	left := []tableNode{{Name: "users"}}
	right := []tableNode{{Name: "users"}}
	l, r := objectCatalog(left, right)
	if diff := diffSchemas(l, r); len(diff.Indexes) != 0 || len(diff.ForeignKeys) != 0 {
		t.Fatalf("unexpanded tables produced object diffs: %+v / %+v",
			diff.Indexes, diff.ForeignKeys)
	}
}

func TestFKDiffTargetChanged(t *testing.T) {
	left := []tableNode{{Name: "orders", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Foreigns: []dbcore.ForeignKeyInfo{{Name: "fk_user", Columns: []string{"uid"},
			RefTable: "users", RefColumns: []string{"id"}}}}}
	right := []tableNode{{Name: "orders", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Foreigns: []dbcore.ForeignKeyInfo{{Name: "fk_user", Columns: []string{"uid"},
			RefTable: "customers", RefColumns: []string{"id"}}}}}
	l, r := objectCatalog(left, right)
	diff := diffSchemas(l, r)
	if len(diff.ForeignKeys) != 1 || diff.ForeignKeys[0].Kind != "definition-changed" {
		t.Fatalf("fks = %+v, want definition-changed", diff.ForeignKeys)
	}
	if !strings.Contains(diff.ForeignKeys[0].LeftTarget, "users") ||
		!strings.Contains(diff.ForeignKeys[0].RightTarget, "customers") {
		t.Fatalf("targets = %q / %q", diff.ForeignKeys[0].LeftTarget, diff.ForeignKeys[0].RightTarget)
	}
}

func TestMigrationCarriesIndexStatements(t *testing.T) {
	left := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Indexes: []dbcore.IndexInfo{{Name: "idx_email", Columns: []string{"email"}, Unique: true}}}}
	right := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}}}}
	l, r := objectCatalog(left, right)
	script := generateMigrationSQL(diffSchemas(l, r), "postgresql")
	joined := strings.Join(script.Statements, "\n")
	if !strings.Contains(joined, `CREATE UNIQUE INDEX "idx_email" ON "users" ("email");`) {
		t.Fatalf("migration is missing the index create:\n%s", joined)
	}
	if script.Indexes != 1 {
		t.Fatalf("script counters = %+v", script)
	}
}

func TestMigrationDropsAndRecreatesChangedIndex(t *testing.T) {
	left := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Indexes: []dbcore.IndexInfo{{Name: "ix", Columns: []string{"a", "b"}}}}}
	right := []tableNode{{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}},
		Indexes: []dbcore.IndexInfo{{Name: "ix", Columns: []string{"a"}}}}}
	l, r := objectCatalog(left, right)
	script := generateMigrationSQL(diffSchemas(l, r), "mysql")
	joined := strings.Join(script.Statements, "\n")
	if !strings.Contains(joined, "DROP INDEX") || !strings.Contains(joined, "CREATE INDEX") {
		t.Fatalf("a changed index needs drop+create:\n%s", joined)
	}
}
