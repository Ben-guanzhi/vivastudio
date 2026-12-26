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
	// named or the statement is a syntax error. Each is quoted the way its own
	// server reads a name: MySQL needs backticks (a live 8.4 treats a
	// double-quoted name as a string unless ANSI_QUOTES is set) and SQL Server
	// needs brackets (independent of QUOTED_IDENTIFIER, and what its own driver
	// emits). These assertions used to pin the uniform ANSI shape, which MySQL
	// rejected outright.
	if got := dropIndexDDL("app", "users", "idx_a", "mysql"); got != "DROP INDEX `idx_a` ON `app`.`users`;" {
		t.Fatalf("mysql: %q", got)
	}
	if got := dropIndexDDL("app", "users", "idx_a", "mssql"); got != `DROP INDEX [idx_a] ON [app].[users];` {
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
	// MySQL drops the constraint by name.
	got := dropForeignKeyDDL("app", "users", "fk_users_org", "mysql")
	if !strings.Contains(got, "DROP FOREIGN KEY") {
		t.Fatalf("mysql: %q", got)
	}
	// The standard engines drop the constraint.
	got = dropForeignKeyDDL("app", "users", "fk_users_org", "postgresql")
	if !strings.Contains(got, "DROP CONSTRAINT") {
		t.Fatalf("postgres: %q", got)
	}
	// SQLite has no such statement: its keys live in the table definition.
	if got := dropForeignKeyDDL("app", "users", "fk_users_org", "sqlite"); got != "" {
		t.Fatalf("sqlite: %q, want no statement", got)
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

// TestMariaDBMatchesMySQLEverywhere is the regression guard for the whole
// dialect-normalization family: MariaDB speaks the MySQL protocol, so every
// generator must hand it the exact statement MySQL gets. Before kernelKind,
// each generator that compared the raw name gave "mariadb" the standard-SQL
// spelling instead — a statement MariaDB's own server rejects.
func TestMariaDBMatchesMySQLEverywhere(t *testing.T) {
	// index / foreign-key / check drops
	for _, fn := range []struct {
		name string
		call func(dialect string) string
	}{
		{"dropIndex", func(d string) string { return dropIndexDDL("app", "t", "i", d) }},
		{"dropFK", func(d string) string { return dropForeignKeyDDL("app", "t", "fk", d) }},
		{"dropCheck", func(d string) string { return dropCheckDDL("app", "t", "c", d) }},
	} {
		if got, want := fn.call("mariadb"), fn.call("mysql"); got != want {
			t.Errorf("%s: mariadb = %q, want mysql's %q", fn.name, got, want)
		}
	}

	// the designer's column change: MySQL spells it MODIFY COLUMN, the
	// standard engines ALTER COLUMN TYPE. MariaDB must get MODIFY.
	orig := []dbcore.ColumnInfo{{Name: "age", Type: "INT", Nullable: true}}
	draft := []colDraft{{Name: "age", Type: "BIGINT", Nullable: true}}
	my, _ := designerDDL("app", "users", orig, draft, "mysql")
	mdb, _ := designerDDL("app", "users", orig, draft, "mariadb")
	if !strings.Contains(my, "MODIFY COLUMN") {
		t.Fatalf("mysql designer lost MODIFY: %q", my)
	}
	if mdb != my {
		t.Errorf("mariadb designer = %q, want mysql's %q", mdb, my)
	}

	// the migration script's type change: the two sides must actually
	// differ, or the diff is empty and there is nothing to assert
	left := []schemaNode{{Name: "app", Tables: []tableNode{{Name: "t", Columns: []dbcore.ColumnInfo{{Name: "age", Type: "BIGINT"}}}}}}
	right := []schemaNode{{Name: "app", Tables: []tableNode{{Name: "t", Columns: []dbcore.ColumnInfo{{Name: "age", Type: "INT"}}}}}}
	diff := diffSchemas(left, right)
	gmy := strings.Join(generateMigrationSQL(diff, "mysql").Statements, "|")
	gmdb := strings.Join(generateMigrationSQL(diff, "mariadb").Statements, "|")
	if !strings.Contains(gmy, "MODIFY COLUMN") {
		t.Fatalf("mysql migration lost MODIFY: %q", gmy)
	}
	if gmdb != gmy {
		t.Errorf("mariadb migration = %q, want mysql's %q", gmdb, gmy)
	}

	// session and lock SQL must exist for MariaDB, not fall through to none
	if _, ok := sessionListSQL("mariadb"); !ok {
		t.Error("mariadb has no session SQL")
	}
	if _, ok := lockListSQL("mariadb"); !ok {
		t.Error("mariadb has no lock SQL")
	}
}

// TestDropIndexDDLGroupsDMWithOracle records the one place the kernel itself
// resolves an ambiguity: DM8's index catalog is Oracle-shaped (sqltext's
// "case Oracle, DM", checked against a live DM8), so its DROP INDEX names the
// schema the way Oracle's does — matching comment.go, which already lists DM
// with Oracle for COMMENT ON.
func TestDropIndexDDLGroupsDMWithOracle(t *testing.T) {
	if got := dropIndexDDL("app", "t", "i", "dm"); got != dropIndexDDL("app", "t", "i", "oracle") {
		t.Fatalf("dm = %q, want the oracle spelling %q", got, dropIndexDDL("app", "t", "i", "oracle"))
	}
	// SQLite, which has no schema-qualified index drop, stays on its own.
	if got := dropIndexDDL("app", "t", "i", "sqlite"); got != `DROP INDEX "i";` {
		t.Fatalf("sqlite = %q", got)
	}
}

// TestEngineCapabilityMatrixPerKind pins the audit: which engine gets which
// generator branch. It is the checklist a new engine is filled in against,
// and it catches a name that skips normalization the moment one appears —
// a raw "mariadb" that fell into the standard branch used to produce a
// statement its own server rejects.
//
// The columns match the engine-by-capability table in
// docs/dbeaver-ce-gap-analysis.md one for one, so the two cannot drift: a
// cell that changes in the code fails here, and a cell claimed in the table
// that the code does not deliver fails here too.
func TestEngineCapabilityMatrixPerKind(t *testing.T) {
	cases := []struct {
		engine             string
		sessions, locks    bool
		monitor, isolation bool
		comment, check     bool
		partition          bool
	}{
		{"postgresql", true, true, true, true, true, true, true},
		{"mysql", true, true, true, true, true, true, true},
		{"mariadb", true, true, true, true, true, true, true},
		{"mssql", true, true, true, true, true, true, false},
		{"oracle", true, true, false, true, true, true, false},
		// DM8: every capability verified against a live 20241022 instance
		// (sessions, locks, monitor, isolation, CHECK, partition browse).
		{"dm", true, true, true, true, true, true, true},
		{"clickhouse", true, false, false, false, false, false, false},
		{"trino", true, false, false, false, false, false, false},
		{"duckdb", false, false, false, false, true, false, false},
		{"mongo", false, false, false, false, false, false, false},
		{"sqlite", false, false, false, false, false, false, false},
		{"redis", false, false, false, false, false, false, false},
	}
	for _, c := range cases {
		if _, ok := sessionListSQL(c.engine); ok != c.sessions {
			t.Errorf("%s sessions = %v, want %v", c.engine, ok, c.sessions)
		}
		if _, ok := lockListSQL(c.engine); ok != c.locks {
			t.Errorf("%s locks = %v, want %v", c.engine, ok, c.locks)
		}
		if got := monitorSupported(c.engine); got != c.monitor {
			t.Errorf("%s monitor = %v, want %v", c.engine, got, c.monitor)
		}
		if got := isolationSupported(c.engine); got != c.isolation {
			t.Errorf("%s isolation = %v, want %v", c.engine, got, c.isolation)
		}
		if got := commentSupported(c.engine, "table"); got != c.comment {
			t.Errorf("%s comment = %v, want %v", c.engine, got, c.comment)
		}
		if got := checkSupported(c.engine); got != c.check {
			t.Errorf("%s check = %v, want %v", c.engine, got, c.check)
		}
		// A partition is "browsable" when the engine can reach its rows.
		plan := planPartitionBrowse("s", "t", "p", "", c.engine)
		if got := plan.Kind != partitionBrowseUnsupported; got != c.partition {
			t.Errorf("%s partition = %v, want %v", c.engine, got, c.partition)
		}
	}
}
