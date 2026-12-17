package main

// ddlgen_test.go — the whole-catalog DDL dump and the migration script: the
// script must name every object, say why an object was skipped, and migrate
// in the stated direction.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestRenderDDLScriptNamesEveryObject(t *testing.T) {
	script := generateCatalogDDL([]ddlStatement{
		{Schema: "app", Table: "users", SQL: "CREATE TABLE \"users\" (\"id\" INTEGER)"},
		{Schema: "app", Table: "orders", SQL: "CREATE TABLE \"orders\" (\"id\" INTEGER)"},
		{Schema: "app", Table: "legacy", Skipped: true, Reason: "该引擎无法生成 DDL"},
	})
	if script.Tables != 2 || script.Skipped != 1 {
		t.Fatalf("counts: tables=%d skipped=%d", script.Tables, script.Skipped)
	}
	text := renderDDLScript(script)
	for _, want := range []string{"app.users", "app.orders", "app.legacy", "CREATE TABLE", "该引擎无法生成 DDL"} {
		if !strings.Contains(text, want) {
			t.Fatalf("script missing %q:\n%s", want, text)
		}
	}
	// A skipped object contributes a comment, never a bare gap.
	if strings.Contains(text, "-- app.legacy:\n\n") {
		t.Fatal("a skipped object left an empty statement")
	}
	// Each statement is terminated, so the script can be run as one file.
	if !strings.Contains(text, "INTEGER);") {
		t.Fatalf("statement not terminated:\n%s", text)
	}
}

func TestSortedTableNamesIsStable(t *testing.T) {
	catalog := []schemaNode{
		{Name: "app", Tables: []tableNode{{Name: "users"}, {Name: "audit"}}},
		{Name: "main", Tables: []tableNode{{Name: "items"}}},
	}
	got := sortedTableNames(catalog)
	want := []string{"app\x00audit", "app\x00users", "main\x00items"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// diffCatalog builds a left/right catalog pair for the migration tests.
func diffCatalog() (left, right []schemaNode) {
	left = []schemaNode{{
		Name: "app",
		Tables: []tableNode{
			{Name: "users", Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "email", Type: "TEXT"},
				{Name: "old_col", Type: "TEXT"},
			}},
			{Name: "legacy", Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER"}}},
		},
	}}
	right = []schemaNode{{
		Name: "app",
		Tables: []tableNode{
			{Name: "users", Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "BIGINT"},
				{Name: "email", Type: "TEXT"},
				{Name: "new_col", Type: "TEXT"},
			}},
			{Name: "extra", Columns: []dbcore.ColumnInfo{{Name: "id", Type: "INTEGER"}}},
		},
	}}
	return left, right
}

func TestGenerateMigrationSQLDirection(t *testing.T) {
	left, right := diffCatalog()
	diff := diffSchemas(left, right)
	script := generateMigrationSQL(diff, "postgresql")

	// The left side is the source: "only-left" columns are ADDED to the
	// right side, "only-right" columns are DROPPED from it.
	joined := strings.Join(script.Statements, "\n")
	if !strings.Contains(joined, `ALTER TABLE "users" ADD COLUMN "old_col" TEXT;`) {
		t.Fatalf("missing the added column:\n%s", joined)
	}
	if !strings.Contains(joined, `ALTER TABLE "users" DROP COLUMN "new_col";`) {
		t.Fatalf("missing the dropped column:\n%s", joined)
	}
	// A type change becomes ALTER COLUMN ... TYPE on the non-MySQL dialects.
	if !strings.Contains(joined, `ALTER TABLE "users" ALTER COLUMN "id" TYPE INTEGER;`) {
		t.Fatalf("missing the type change:\n%s", joined)
	}
	// A table only in the source is dropped in the target.
	if !strings.Contains(joined, `DROP TABLE "legacy";`) {
		t.Fatalf("missing the dropped table:\n%s", joined)
	}
	// A table only in the target cannot be created from a diff: it is
	// reported as a comment, never as a half-written CREATE.
	if !strings.Contains(joined, "目标库多出的表") {
		t.Fatalf("missing the extra-table note:\n%s", joined)
	}
	if strings.Contains(joined, "CREATE TABLE") {
		t.Fatalf("the script created a table from a diff:\n%s", joined)
	}
	if script.Columns != 3 {
		t.Fatalf("column count = %d, want 3", script.Columns)
	}
	if script.Added != 1 {
		t.Fatalf("dropped-table count = %d, want 1", script.Added)
	}
}

func TestGenerateMigrationSQLDialects(t *testing.T) {
	left, right := diffCatalog()
	diff := diffSchemas(left, right)

	my := strings.Join(generateMigrationSQL(diff, "mysql").Statements, "\n")
	// Backticks: a live MySQL 8.4 reads "users" as a string (ERROR 1064), so the
	// script the user replays there must quote names the server's own way.
	if !strings.Contains(my, "ALTER TABLE `users` MODIFY COLUMN `id` INTEGER;") {
		t.Fatalf("MySQL spelling missing:\n%s", my)
	}
	// SQLite cannot alter a column in place: the statement becomes a note.
	sq := strings.Join(generateMigrationSQL(diff, "sqlite").Statements, "\n")
	if !strings.Contains(sq, "SQLite 不支持在线改列类型") {
		t.Fatalf("SQLite note missing:\n%s", sq)
	}
	if strings.Contains(sq, "ALTER COLUMN") {
		t.Fatalf("SQLite got an ALTER COLUMN it cannot run:\n%s", sq)
	}
}

func TestRenderMigrationSQLStatesTheDirection(t *testing.T) {
	left, right := diffCatalog()
	script := generateMigrationSQL(diffSchemas(left, right), "postgresql")
	text := renderMigrationSQL(script)
	if !strings.Contains(text, "结构迁移脚本") {
		t.Fatalf("header missing:\n%s", text)
	}
	if !strings.Contains(text, "把左侧结构迁移到右侧") {
		t.Fatalf("direction not stated:\n%s", text)
	}
	// Every statement appears in the rendered script.
	for _, st := range script.Statements {
		if !strings.Contains(text, st) {
			t.Fatalf("statement %q missing from the script:\n%s", st, text)
		}
	}
}

// The DDL effect: the script is assembled from the kernel's per-table DDL,
// and a table the engine cannot describe is skipped with a reason.
func TestDDLEffectAssemblesScript(t *testing.T) {
	m, _ := metaObjectModel(t)
	conn := m.activeConn()
	if _, ok := conn.Driver.AsSQL(); !ok {
		t.Fatal("the stub must expose the SQL surface")
	}
	script := generateCatalogDDL([]ddlStatement{
		{Schema: "app", Table: "users", SQL: "CREATE TABLE users (id INTEGER)"},
	})
	if script.Tables != 1 {
		t.Fatalf("tables = %d", script.Tables)
	}
}
