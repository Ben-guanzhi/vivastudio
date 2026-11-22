package main

// indexfk_test.go — the index and foreign-key editor's DDL: the statement
// must be right for the engine, and it must never be a half-written one.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestCreateIndexDDL(t *testing.T) {
	d := indexDraft{Name: "idx_users_email", Columns: []string{"email"}}
	stmt, err := createIndexDDL("app", "users", d, "postgresql")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if stmt != `CREATE INDEX "idx_users_email" ON "app"."users" ("email");` {
		t.Fatalf("stmt = %q", stmt)
	}
	// A unique index says so.
	d.Unique = true
	stmt, err = createIndexDDL("app", "users", d, "postgresql")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.Contains(stmt, "CREATE UNIQUE INDEX") {
		t.Fatalf("stmt = %q", stmt)
	}
	// Several columns keep their order.
	d = indexDraft{Name: "idx_a", Columns: []string{"a", "b", "c"}}
	stmt, _ = createIndexDDL("", "t", d, "sqlite")
	if !strings.Contains(stmt, `("a", "b", "c")`) {
		t.Fatalf("stmt = %q", stmt)
	}
}

func TestCreateIndexDDLRefusesAnIncompleteIndex(t *testing.T) {
	if _, err := createIndexDDL("app", "users", indexDraft{Columns: []string{"a"}}, "postgresql"); err == nil {
		t.Fatal("an index without a name was accepted")
	}
	if _, err := createIndexDDL("app", "users", indexDraft{Name: "i"}, "postgresql"); err == nil {
		t.Fatal("an index without columns was accepted")
	}
}

func TestDropIndexDDLSpellsPerEngine(t *testing.T) {
	// MySQL and SQL Server drop an index FROM its table: the table must be
	// named or the statement is a syntax error.
	if got := dropIndexDDL("app", "users", "idx_a", "mysql"); got != `DROP INDEX "idx_a" ON "app"."users";` {
		t.Fatalf("mysql: %q", got)
	}
	if got := dropIndexDDL("app", "users", "idx_a", "mssql"); got != `DROP INDEX "idx_a" ON "app"."users";` {
		t.Fatalf("mssql: %q", got)
	}
	// SQLite and the standard engines treat an index as an object of its own.
	if got := dropIndexDDL("app", "users", "idx_a", "sqlite"); got != `DROP INDEX "idx_a";` {
		t.Fatalf("sqlite: %q", got)
	}
	// PostgreSQL and Oracle name the schema with the index.
	got := dropIndexDDL("app", "users", "idx_a", "postgresql")
	if !strings.Contains(got, `"app"."idx_a"`) {
		t.Fatalf("postgres: %q", got)
	}
	if got := dropIndexDDL("", "users", "idx_a", "postgresql"); got != `DROP INDEX "idx_a";` {
		t.Fatalf("no schema: %q", got)
	}
	// An empty name yields nothing.
	if got := dropIndexDDL("app", "users", "  ", "postgresql"); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

// TestDropIndexDDLMariaDBIsMySQLSpelling is the regression guard: a MariaDB
// profile speaks the MySQL protocol, so it must get the MySQL spelling. The
// dialect used to be compared raw, and "mariadb" fell into the standard
// branch — a statement the server rejects.
func TestDropIndexDDLMariaDBIsMySQLSpelling(t *testing.T) {
	want := dropIndexDDL("app", "users", "idx_a", "mysql")
	if got := dropIndexDDL("app", "users", "idx_a", "mariadb"); got != want {
		t.Fatalf("mariadb = %q, want the mysql spelling %q", got, want)
	}
	// The same holds for the other two spellings.
	if got := dropForeignKeyDDL("app", "users", "fk", "mariadb"); got != dropForeignKeyDDL("app", "users", "fk", "mysql") {
		t.Fatalf("mariadb fk = %q", got)
	}
	if got := dropIndexDDL("app", "users", "i", "postgres"); got != dropIndexDDL("app", "users", "i", "postgresql") {
		t.Fatalf("postgres/postgresql differ: %q vs %q", got, dropIndexDDL("app", "users", "i", "postgresql"))
	}
}

// TestDropForeignKeyDDLSaysNothingForSQLite guards the other half of the
// same bug: SQLite has no DROP FOREIGN KEY at all, so it must produce no
// statement rather than one the server rejects.
func TestDropForeignKeyDDLSaysNothingForSQLite(t *testing.T) {
	if got := dropForeignKeyDDL("app", "users", "fk", "sqlite"); got != "" {
		t.Fatalf("sqlite: %q, want no statement", got)
	}
	// MySQL drops the constraint by name; the standard engines name the table.
	if got := dropForeignKeyDDL("app", "users", "fk", "mysql"); !strings.Contains(got, "DROP FOREIGN KEY") {
		t.Fatalf("mysql: %q", got)
	}
	if got := dropForeignKeyDDL("app", "users", "fk", "postgresql"); !strings.Contains(got, "DROP CONSTRAINT") {
		t.Fatalf("postgres: %q", got)
	}
}

func TestCreateForeignKeyDDL(t *testing.T) {
	d := foreignKeyDraft{
		Name: "fk_users_org", Columns: []string{"org_id"},
		RefTable: "orgs", RefColumns: []string{"id"},
		OnDelete: "CASCADE",
	}
	stmt, err := createForeignKeyDDL("app", "users", d, "postgresql")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	want := `ALTER TABLE "app"."users" ADD CONSTRAINT "fk_users_org" FOREIGN KEY ("org_id") REFERENCES "orgs" ("id") ON DELETE CASCADE;`
	if stmt != want {
		t.Fatalf("stmt = %q", stmt)
	}
	// The referenced schema is named when there is one.
	d.RefSchema = "core"
	stmt, _ = createForeignKeyDDL("app", "users", d, "postgresql")
	if !strings.Contains(stmt, `REFERENCES "core"."orgs"`) {
		t.Fatalf("stmt = %q", stmt)
	}
	// Both actions are rendered.
	d.RefSchema = ""
	d.OnUpdate = "SET NULL"
	stmt, _ = createForeignKeyDDL("app", "users", d, "postgresql")
	if !strings.Contains(stmt, "ON DELETE CASCADE") || !strings.Contains(stmt, "ON UPDATE SET NULL") {
		t.Fatalf("stmt = %q", stmt)
	}
}

func TestCreateForeignKeyDDLRefusesMismatchedColumns(t *testing.T) {
	d := foreignKeyDraft{
		Name: "fk", Columns: []string{"a", "b"},
		RefTable: "t", RefColumns: []string{"id"},
	}
	if _, err := createForeignKeyDDL("app", "users", d, "postgresql"); err == nil {
		t.Fatal("mismatched column counts were accepted")
	}
	// A missing name or target table is refused too.
	if _, err := createForeignKeyDDL("app", "users", foreignKeyDraft{Columns: []string{"a"}, RefTable: "t", RefColumns: []string{"id"}}, "postgresql"); err == nil {
		t.Fatal("a constraint without a name was accepted")
	}
	if _, err := createForeignKeyDDL("app", "users", foreignKeyDraft{Name: "fk", Columns: []string{"a"}, RefColumns: []string{"id"}}, "postgresql"); err == nil {
		t.Fatal("a constraint without a target table was accepted")
	}
}

func TestDropForeignKeyDDLSpellsPerEngine(t *testing.T) {
	// MySQL and SQLite drop the constraint by name.
	got := dropForeignKeyDDL("app", "users", "fk_users_org", "mysql")
	if !strings.Contains(got, "DROP FOREIGN KEY") {
		t.Fatalf("mysql: %q", got)
	}
	// The standard engines drop the constraint.
	got = dropForeignKeyDDL("app", "users", "fk_users_org", "postgresql")
	if !strings.Contains(got, "DROP CONSTRAINT") {
		t.Fatalf("postgres: %q", got)
	}
	if got := dropForeignKeyDDL("app", "users", "", "postgresql"); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

func TestSplitIndexColumns(t *testing.T) {
	got := splitIndexColumns(" a, b ,c ")
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("columns = %v", got)
	}
	// An empty list yields nothing.
	if len(splitIndexColumns("  ,  ")) != 0 {
		t.Fatal("an empty list yielded columns")
	}
}

func TestIndexColumnsOfFallsBackToParts(t *testing.T) {
	// A plain column list is used as it is.
	idx := dbcore.IndexInfo{Name: "i", Columns: []string{"a", "b"}}
	if got := indexColumnsOf(idx); len(got) != 2 {
		t.Fatalf("columns = %v", got)
	}
	// An index made of expressions reports its parts.
	idx = dbcore.IndexInfo{Name: "i", Parts: []dbcore.IndexPart{
		{Column: "a"},
		{Expression: "lower(name)"},
	}}
	got := indexColumnsOf(idx)
	if len(got) != 2 || got[1] != "lower(name)" {
		t.Fatalf("columns = %v", got)
	}
}

func TestIndexKindLabel(t *testing.T) {
	if indexKindLabel(dbcore.IndexInfo{Primary: true}) != "PRIMARY" {
		t.Fatal("the primary index is not labelled")
	}
	if indexKindLabel(dbcore.IndexInfo{Unique: true}) != "UNIQUE" {
		t.Fatal("the unique index is not labelled")
	}
	if indexKindLabel(dbcore.IndexInfo{}) != "INDEX" {
		t.Fatal("a plain index is not labelled")
	}
}
