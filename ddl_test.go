package main

// ddl_test.go — the DDL generators' dialect rules, pinned offline. The live
// counterpart (ddl_live_test.go) proves each shape on a real server; these prove
// the generator emits that shape without needing one, so a regression is caught in
// a normal run.
//
// The rules encoded here are the measured ones: see ident.go for identifier
// quoting and designer.go for the ALTER/ADD verb per engine.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestSQLIdentPerDialect(t *testing.T) {
	cases := []struct {
		dialect string
		want    string
		why     string
	}{
		// MySQL reads "x" as a string unless ANSI_QUOTES is set (live 8.4:
		// ERROR 1064 on ALTER TABLE "mi1" COMMENT = …).
		{"mysql", "`order`", "backticks"},
		{"mariadb", "`order`", "speaks the MySQL protocol"},
		// SQL Server: brackets work with QUOTED_IDENTIFIER either way, and are
		// what its own Go driver emits.
		{"mssql", "[order]", "brackets"},
		{"postgresql", `"order"`, "ANSI"},
		{"postgres", `"order"`, "ANSI"},
		{"oracle", `"order"`, "ANSI"},
		{"dm", `"order"`, "ANSI"},
		{builtInKind, `"order"`, "ANSI"},
		{"clickhouse", `"order"`, "ANSI (live 24.8 accepted it)"},
		{"duckdb", `"order"`, "ANSI"},
		{"trino", `"order"`, "ANSI"},
		{"", `"order"`, "unknown dialect keeps ANSI"},
	}
	for _, c := range cases {
		if got := sqlIdent("order", c.dialect); got != c.want {
			t.Fatalf("sqlIdent(order, %q) = %s, want %s (%s)", c.dialect, got, c.want, c.why)
		}
	}
	// The engine's own closing delimiter must not end the identifier.
	if got := sqlIdent("a`b", "mysql"); got != "`a``b`" {
		t.Fatalf("mysql backtick escape: %s", got)
	}
	if got := sqlIdent("a]b", "mssql"); got != "[a]]b]" {
		t.Fatalf("mssql bracket escape: %s", got)
	}
	if got := sqlIdent(`a"b`, "postgres"); got != `"a""b"` {
		t.Fatalf("ANSI quote escape: %s", got)
	}
}

func TestSQLTableQualifiesPerDialect(t *testing.T) {
	if got := sqlTable("app", "users", "mysql"); got != "`app`.`users`" {
		t.Fatalf("qualified mysql: %s", got)
	}
	if got := sqlTable("dbo", "users", "mssql"); got != "[dbo].[users]" {
		t.Fatalf("qualified mssql: %s", got)
	}
	if got := sqlTable("public", "users", "postgres"); got != `"public"."users"` {
		t.Fatalf("qualified postgres: %s", got)
	}
	// No schema: the bare name, still quoted.
	if got := sqlTable("", "users", "postgres"); got != `"users"` {
		t.Fatalf("unqualified: %s", got)
	}
	if got := sqlTable("   ", "users", "mysql"); got != "`users`" {
		t.Fatalf("blank schema treated as none: %s", got)
	}
}

// TestSyncTargetType pins the type corrections measured on live servers. The
// two that lose data if missed are SQL Server TEXT (non-Unicode: 中文 arrives as
// "?? ?") and Oracle TEXT (not a type at all: ORA-00902).
func TestSyncTargetType(t *testing.T) {
	cases := []struct {
		typ, dialect, want, why string
	}{
		{"TEXT", "mssql", "nvarchar(max)", "mssql TEXT is non-Unicode and corrupts"},
		{"text", "mssql", "nvarchar(max)", "case-insensitive"},
		{"NTEXT", "mssql", "nvarchar(max)", "also deprecated"},
		{"CLOB", "mssql", "nvarchar(max)", "the generic fallback name"},
		{"VARCHAR", "mssql", "nvarchar(max)", "bare VARCHAR has no width"},
		{"VARCHAR(50)", "mssql", "nvarchar(50)", "width preserved, charset fixed"},
		{"CHAR(8)", "mssql", "nchar(8)", "width preserved"},
		{"BOOLEAN", "mssql", "bit", "mssql has no BOOLEAN"},
		{"TIMESTAMP", "mssql", "datetime2", "mssql TIMESTAMP is a rowversion"},
		{"int", "mssql", "int", "valid, untouched"},
		{"bigint", "mssql", "bigint", "valid, untouched"},
		{"numeric(12,2)", "mssql", "numeric(12,2)", "precision preserved"},
		{"REAL", "mssql", "REAL", "a type mssql accepts"},

		{"TEXT", "oracle", "CLOB", "oracle has no TEXT"},
		{"LONGTEXT", "oracle", "CLOB", "mysql's spelling is not oracle's"},
		{"VARCHAR(50)", "oracle", "VARCHAR(50)", "oracle accepts VARCHAR as a synonym"},
		{"BOOLEAN", "oracle", "NUMBER(1)", "oracle has no BOOLEAN"},
		{"DOUBLE", "oracle", "BINARY_DOUBLE", "bare DOUBLE is not oracle's name"},
		{"DOUBLE PRECISION", "oracle", "DOUBLE PRECISION", "oracle does have this"},
		{"NUMBER(12,2)", "oracle", "NUMBER(12,2)", "native, untouched"},
		{"DATE", "oracle", "DATE", "oracle has DATE"},

		{"BOOLEAN", "dm", "NUMBER(1)", "dm8 has no BOOLEAN"},
		{"TEXT", "dm", "TEXT", "dm8 stores Unicode in TEXT (measured)"},
		{"VARCHAR(80)", "dm", "VARCHAR(80)", "untouched"},

		// Engines that were already right must not be rewritten: that would lose
		// the width and semantics the source declared.
		{"TEXT", "postgres", "TEXT", "postgres has TEXT"},
		{"VARCHAR(50)", "postgres", "VARCHAR(50)", "width untouched"},
		{"BOOLEAN", "postgres", "BOOLEAN", "postgres has BOOLEAN"},
		{"TEXT", builtInKind, "TEXT", "sqlite is permissive"},
		{"TEXT", "mysql", "TEXT", "mysql has TEXT"},
		{"BOOLEAN", "mysql", "BOOLEAN", "mysql accepts it as a TINYINT synonym"},
		{"TEXT", "", "TEXT", "unknown dialect is left alone"},
	}
	for _, c := range cases {
		if got := syncTargetType(c.typ, c.dialect); got != c.want {
			t.Fatalf("syncTargetType(%q, %q) = %q, want %q (%s)",
				c.typ, c.dialect, got, c.want, c.why)
		}
	}
}

// TestSyncCreateDDLAppliesTargetTypes checks the mapping is actually wired into
// the generator, on both the declared and the portable path — the portable one
// emits generic names (TEXT, BOOLEAN) that Oracle rejects outright, so it needs
// the same corrections.
func TestSyncCreateDDLAppliesTargetTypes(t *testing.T) {
	// A source that reports a free-text column and a boolean: exactly what a
	// SQLite source does, and exactly what Oracle and SQL Server cannot store.
	cols := []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
		{Name: "body", Type: "TEXT", Nullable: true},
		{Name: "flag", Type: "BOOLEAN", Nullable: true},
	}
	for _, c := range []struct{ dialect, mustNot, must string }{
		{"oracle", "TEXT", "CLOB"},
		{"mssql", "TEXT", "nvarchar(max)"},
		{"oracle", "BOOLEAN", "NUMBER(1)"},
		{"mssql", "BOOLEAN", "bit"},
	} {
		for _, portable := range []bool{false, true} {
			ddl, err := syncCreateDDL("t", cols, c.dialect, portable)
			if err != nil {
				t.Fatalf("%s portable=%v: %v", c.dialect, portable, err)
			}
			if strings.Contains(ddl, c.mustNot) {
				t.Fatalf("%s portable=%v still emits %s:\n%s", c.dialect, portable, c.mustNot, ddl)
			}
			if !strings.Contains(ddl, c.must) {
				t.Fatalf("%s portable=%v missing %s:\n%s", c.dialect, portable, c.must, ddl)
			}
		}
	}
	// A dialect with no corrections keeps its declared types.
	ddl, err := syncCreateDDL("t", syncCols(), "postgres", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bigint", "varchar(255)", "numeric(12,2)"} {
		if !strings.Contains(strings.ToLower(ddl), want) {
			t.Errorf("postgres DDL lost %s:\n%s", want, ddl)
		}
	}
}

// TestDesignerModifyStmt pins each engine's type-change shape. Every verb
// replaced a single PostgreSQL spelling sent to all of them, which each server
// rejected in its own words (live: mssql Error 102, Oracle ORA-01735, DM8
// -2007). The nullability clauses follow the measured 2026-12-16 matrix and the
// FLIP-ONLY rule: SQL Server/MySQL silently drop NOT NULL on a bare change, so
// NOT NULL is restated whenever the draft wants it (even redundantly — allowed,
// measured); Oracle/DM8/PostgreSQL silently preserve it, so a clause appears only
// when the flag actually flips — Oracle rejects a redundant NULL with ORA-01451
// (measured: the live designer test caught exactly this). Identifiers are quoted
// per engine through designerIdent (ident.go's rule): MySQL backticks, SQL Server
// brackets, ANSI elsewhere.
func TestDesignerModifyStmt(t *testing.T) {
	// draft vs. original nullability: no-flip on either state, then both flips.
	colNN := dbcore.ColumnInfo{Name: "note", Type: "varchar(100)"} // NOT NULL
	colN := dbcore.ColumnInfo{Name: "note", Type: "varchar(100)", Nullable: true}
	dNull := colDraft{Name: "note", Type: "varchar(200)", Nullable: true}
	dNN := colDraft{Name: "note", Type: "varchar(200)"}
	pk := colDraft{Name: "id", Type: "int", IsPrimaryKey: true}
	pkCol := dbcore.ColumnInfo{Name: "id", Type: "int", IsPrimaryKey: true}
	cases := []struct {
		dialect string
		d       colDraft
		o       dbcore.ColumnInfo
		want    string
	}{
		// no flip: bare everywhere EXCEPT SQL Server/MySQL, where the bare change
		// would silently drop the flag the draft keeps.
		{"mssql", dNull, colN, `ALTER TABLE [t] ALTER COLUMN [note] varchar(200);`},
		{"oracle", dNull, colN, `ALTER TABLE "t" MODIFY ("note" varchar(200));`},
		{"dm", dNull, colN, `ALTER TABLE "t" MODIFY "note" varchar(200);`},
		{"mysql", dNull, colN, "ALTER TABLE `t` MODIFY COLUMN `note` varchar(200);"},
		{"postgres", dNull, colN, `ALTER TABLE "t" ALTER COLUMN "note" TYPE varchar(200);`},
		{builtInKind, dNull, colN, `ALTER TABLE "t" ALTER COLUMN "note" TYPE varchar(200);`},
		{"mssql", dNN, colNN, `ALTER TABLE [t] ALTER COLUMN [note] varchar(200) NOT NULL;`},
		{"oracle", dNN, colNN, `ALTER TABLE "t" MODIFY ("note" varchar(200));`},
		{"dm", dNN, colNN, `ALTER TABLE "t" MODIFY "note" varchar(200);`},
		{"mysql", dNN, colNN, "ALTER TABLE `t` MODIFY COLUMN `note` varchar(200) NOT NULL;"},
		{"postgres", dNN, colNN, `ALTER TABLE "t" ALTER COLUMN "note" TYPE varchar(200);`},
		// flip NOT NULL → nullable…
		{"mssql", dNull, colNN, `ALTER TABLE [t] ALTER COLUMN [note] varchar(200);`},
		{"oracle", dNull, colNN, `ALTER TABLE "t" MODIFY ("note" varchar(200) NULL);`},
		{"dm", dNull, colNN, `ALTER TABLE "t" MODIFY "note" varchar(200) NULL;`},
		{"mysql", dNull, colNN, "ALTER TABLE `t` MODIFY COLUMN `note` varchar(200);"},
		{"postgres", dNull, colNN,
			`ALTER TABLE "t" ALTER COLUMN "note" TYPE varchar(200), ALTER COLUMN "note" DROP NOT NULL;`},
		// flip nullable → NOT NULL: every engine states it.
		{"mssql", dNN, colN, `ALTER TABLE [t] ALTER COLUMN [note] varchar(200) NOT NULL;`},
		{"oracle", dNN, colN, `ALTER TABLE "t" MODIFY ("note" varchar(200) NOT NULL);`},
		{"dm", dNN, colN, `ALTER TABLE "t" MODIFY "note" varchar(200) NOT NULL;`},
		{"mysql", dNN, colN, "ALTER TABLE `t` MODIFY COLUMN `note` varchar(200) NOT NULL;"},
		{"postgres", dNN, colN,
			`ALTER TABLE "t" ALTER COLUMN "note" TYPE varchar(200), ALTER COLUMN "note" SET NOT NULL;`},
		// A primary key carries nullability by definition: no clause anywhere.
		{"mssql", pk, pkCol, `ALTER TABLE [t] ALTER COLUMN [id] int;`},
		{"oracle", pk, pkCol, `ALTER TABLE "t" MODIFY ("id" int);`},
		{"dm", pk, pkCol, `ALTER TABLE "t" MODIFY "id" int;`},
		{"mysql", pk, pkCol, "ALTER TABLE `t` MODIFY COLUMN `id` int;"},
		{"postgres", pk, pkCol, `ALTER TABLE "t" ALTER COLUMN "id" TYPE int;`},
	}
	for _, c := range cases {
		q := designerIdent("t", c.dialect)
		got := designerModifyStmt(q, c.d, c.o, c.dialect)
		if !strings.Contains(got, q) {
			t.Fatalf("%s: table not quoted for the engine: %s", c.dialect, got)
		}
		if got != c.want {
			t.Fatalf("%s form for draft %+v vs original %+v =\n got %q\nwant %q",
				c.dialect, c.d, c.o, got, c.want)
		}
		// The mssql form must not carry the TYPE keyword (live: Error 102).
		if c.dialect == "mssql" && strings.Contains(got, " TYPE ") {
			t.Fatalf("mssql form must not say TYPE: %s", got)
		}
		// Oracle/DM use MODIFY, not ALTER COLUMN (live: ORA-01735, -2007).
		if (c.dialect == "oracle" || c.dialect == "dm") && strings.Contains(got, "ALTER COLUMN") {
			t.Fatalf("%s form must be MODIFY: %s", c.dialect, got)
		}
		if !strings.HasSuffix(got, ";") {
			t.Fatalf("%s: statement not terminated: %s", c.dialect, got)
		}
	}
}

// TestDesignerAddVerb pins the ADD spelling: SQL Server rejects ADD COLUMN
// (Error 156 near 'COLUMN') and Oracle rejects it as a reserved word
// (ORA-03050), while PostgreSQL, MySQL and DM8 accept it.
func TestDesignerAddVerb(t *testing.T) {
	for _, d := range []string{"mssql", "oracle"} {
		if got := designerAddVerb(d); got != "ADD " {
			t.Fatalf("%s verb = %q, want %q", d, got, "ADD ")
		}
	}
	for _, d := range []string{"postgres", "mysql", "dm", builtInKind, ""} {
		if got := designerAddVerb(d); got != "ADD COLUMN " {
			t.Fatalf("%s verb = %q, want %q", d, got, "ADD COLUMN ")
		}
	}
}

// TestDesignerDDLAddVerbInText checks the verb AND the quoting reach the script.
func TestDesignerDDLAddVerbInText(t *testing.T) {
	orig := []dbcore.ColumnInfo{
		{Name: "id", Type: "int", IsPrimaryKey: true},
	}
	added := []colDraft{
		{Name: "id", Type: "int", IsPrimaryKey: true},
		{Name: "note", Type: "varchar(80)", Nullable: true},
	}
	for _, c := range []struct{ dialect, want, mustNot string }{
		{"mssql", `ALTER TABLE [t] ADD [note]`, "ADD COLUMN"},
		{"oracle", `ALTER TABLE "t" ADD "note"`, "ADD COLUMN"},
		{"postgres", `ALTER TABLE "t" ADD COLUMN "note"`, ""},
		{"mysql", "ALTER TABLE `t` ADD COLUMN `note`", ""},
	} {
		got, err := designerDDL("", "t", orig, added, c.dialect)
		if err != nil {
			t.Fatalf("%s: %v", c.dialect, err)
		}
		if !strings.Contains(got, c.want) {
			t.Fatalf("%s: missing %q:\n%s", c.dialect, c.want, got)
		}
		if c.mustNot != "" && strings.Contains(got, c.mustNot) {
			t.Fatalf("%s: must not contain %q:\n%s", c.dialect, c.mustNot, got)
		}
	}
}

// TestCommentLiteralBackslash pins the metadata-corruption fix: a comment holding
// a backslash must survive MySQL's escape reading, and must NOT be doubled on the
// engines that store a backslash literally.
func TestCommentLiteralBackslash(t *testing.T) {
	text := `it's \ tricky`
	// MySQL: quote doubled AND backslash doubled.
	if got := commentLiteral(text, "mysql"); got != `'it''s \\ tricky'` {
		t.Fatalf("mysql literal = %s", got)
	}
	// Everything else: only the quote doubles.
	for _, d := range []string{"postgres", "oracle", "dm", "mssql", builtInKind, ""} {
		if got := commentLiteral(text, d); got != `'it''s \ tricky'` {
			t.Fatalf("%s literal = %s, want the backslash untouched", d, got)
		}
	}
	// The MySQL comment statement carries the doubled form.
	stmt, err := setCommentDDL(commentTarget{Kind: "table", Name: "t"}, `a\b`, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stmt, `'a\\b'`) {
		t.Fatalf("mysql comment statement lost the doubling: %s", stmt)
	}
	// And it is quoted for MySQL, not with ANSI double quotes (live: ERROR 1064).
	if !strings.Contains(stmt, "ALTER TABLE `t`") {
		t.Fatalf("mysql comment statement used the wrong quoting: %s", stmt)
	}
}

// TestMSSQLExtendedPropertyShape pins the two things the live server settled:
// the type name is bare inside the N-prefixed literal (the old shape wrapped an
// already-quoted value in another pair of quotes, which the server reads as an
// empty string followed by a bare keyword: a syntax error), and a table property
// carries no level 2 at all.
func TestMSSQLExtendedPropertyShape(t *testing.T) {
	stmt, err := setCommentDDL(commentTarget{Kind: "table", Schema: "dbo", Name: "t"}, "x", "mssql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stmt, `N''`) {
		t.Fatalf("doubled quotes survived: %s", stmt)
	}
	if !strings.Contains(stmt, "@level1type = N'TABLE'") {
		t.Fatalf("level1 type wrong: %s", stmt)
	}
	if strings.Contains(stmt, "level2") {
		t.Fatalf("a table property must have no level 2: %s", stmt)
	}
	// @value needs the N prefix or non-ASCII text arrives as "???" (measured).
	if !strings.Contains(stmt, "@value = N'x'") {
		t.Fatalf("@value lost its N prefix: %s", stmt)
	}

	// A column property does carry level 2, naming the COLUMN type.
	cstmt, err := setCommentDDL(commentTarget{Kind: "column", Schema: "dbo", Name: "t", Column: "c"}, "y", "mssql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cstmt, "@level2type = N'COLUMN'") || !strings.Contains(cstmt, "@level2name = 'c'") {
		t.Fatalf("column property missing level 2: %s", cstmt)
	}
	if !strings.Contains(cstmt, "@level1type = N'TABLE'") {
		t.Fatalf("a column comment still hangs off the TABLE at level 1: %s", cstmt)
	}

	// The clear mirrors it, including the drop of level 2 for a table.
	clear, err := clearCommentDDL(commentTarget{Kind: "table", Schema: "dbo", Name: "t"}, "mssql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(clear, "level2") || strings.Contains(clear, `N''`) {
		t.Fatalf("clear statement wrong: %s", clear)
	}
}

// TestCreateTableKeyHasNoDefaultClause pins the MySQL fix: a primary-key column
// must not carry DEFAULT NULL (live 8.4: Error 1171 "All parts of a PRIMARY KEY
// must be NOT NULL"), while an ordinary nullable column keeps it.
func TestCreateTableKeyHasNoDefaultClause(t *testing.T) {
	draft := []colDraft{
		{Name: "id", Type: "INT", IsPrimaryKey: true, Nullable: true},
		{Name: "note", Type: "TEXT", Nullable: true},
		{Name: "req", Type: "INT", Nullable: false},
	}
	for _, d := range []string{"mysql", "postgres", builtInKind, "oracle"} {
		stmt, err := createTableDDL("", "t", draft, d)
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		for _, line := range strings.Split(stmt, "\n") {
			if strings.Contains(line, "id") && strings.Contains(line, "DEFAULT NULL") {
				t.Fatalf("%s: key column carries DEFAULT NULL (MySQL rejects it): %q", d, line)
			}
		}
		if !strings.Contains(stmt, "DEFAULT NULL") {
			t.Fatalf("%s: the nullable non-key column lost its DEFAULT NULL:\n%s", d, stmt)
		}
		if !strings.Contains(stmt, "NOT NULL") {
			t.Fatalf("%s: a non-nullable column must say NOT NULL:\n%s", d, stmt)
		}
	}
}

// TestCreateIndexDDLQuotesForEngine pins the fix that made index creation work on
// MySQL at all: a live 8.4 rejected the ANSI-quoted form with ERROR 1064.
func TestCreateIndexDDLQuotesForEngine(t *testing.T) {
	d := indexDraft{Name: "t_x", Columns: []string{"grp", "seq"}, Unique: true}
	my, err := createIndexDDL("", "t", d, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if my != "CREATE UNIQUE INDEX `t_x` ON `t` (`grp`, `seq`);" {
		t.Fatalf("mysql index DDL: %s", my)
	}
	ms, err := createIndexDDL("dbo", "t", d, "mssql")
	if err != nil {
		t.Fatal(err)
	}
	if ms != "CREATE UNIQUE INDEX [t_x] ON [dbo].[t] ([grp], [seq]);" {
		t.Fatalf("mssql index DDL: %s", ms)
	}
	pg, err := createIndexDDL("public", "t", d, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	if pg != `CREATE UNIQUE INDEX "t_x" ON "public"."t" ("grp", "seq");` {
		t.Fatalf("postgres index DDL: %s", pg)
	}
	// A refused draft says so instead of emitting a broken statement.
	if _, err := createIndexDDL("", "t", indexDraft{Columns: []string{"a"}}, "mysql"); err == nil {
		t.Fatal("an unnamed index was accepted")
	}
	if _, err := createIndexDDL("", "t", indexDraft{Name: "x"}, "mysql"); err == nil {
		t.Fatal("an index with no columns was accepted")
	}
}

func TestDropIndexDDLQuotesForEngine(t *testing.T) {
	if got := dropIndexDDL("", "t", "t_x", "mysql"); got != "DROP INDEX `t_x` ON `t`;" {
		t.Fatalf("mysql drop: %s", got)
	}
	if got := dropIndexDDL("dbo", "t", "t_x", "mssql"); got != "DROP INDEX [t_x] ON [dbo].[t];" {
		t.Fatalf("mssql drop: %s", got)
	}
	if got := dropIndexDDL("public", "t", "t_x", "postgres"); got != `DROP INDEX "public"."t_x";` {
		t.Fatalf("postgres drop: %s", got)
	}
	if got := dropIndexDDL("", "t", "t_x", builtInKind); got != `DROP INDEX "t_x";` {
		t.Fatalf("sqlite drop: %s", got)
	}
	if got := dropIndexDDL("", "t", "", "mysql"); got != "" {
		t.Fatalf("an unnamed index must build nothing: %q", got)
	}
}

// TestNullableTypeWrapped pins the ClickHouse wrapper rule: NULL-ability there is
// the type, never a clause. Measured on a live 24.8, which rejected
// `ADD COLUMN nn String NOT NULL` as a parse error and flipped the flag through
// Nullable(String) <-> String in both directions.
func TestNullableTypeWrapped(t *testing.T) {
	if !nullableTypeWrapped("clickhouse") {
		t.Fatal("clickhouse must use the wrapper form")
	}
	for _, d := range []string{"postgres", "mysql", "mssql", "oracle", "dm", "duckdb", "trino", builtInKind} {
		if nullableTypeWrapped(d) {
			t.Fatalf("%s does not wrap nullability in the type", d)
		}
	}
	cases := []struct {
		typ      string
		nullable bool
		want     string
	}{
		{"String", true, "Nullable(String)"},
		{"String", false, "String"},
		{"Nullable(String)", true, "Nullable(String)"},
		{"Nullable(String)", false, "String"},
		{"Int32", true, "Nullable(Int32)"},
		{"Int32", false, "Int32"},
		{"Nullable(UInt64)", false, "UInt64"},
	}
	for _, c := range cases {
		if got := wrapNullable(c.typ, c.nullable, "clickhouse"); got != c.want {
			t.Fatalf("wrapNullable(%q,%v) = %q, want %q", c.typ, c.nullable, got, c.want)
		}
	}
	// Other engines never see their type rewritten.
	for _, d := range []string{"postgres", "mysql", "mssql"} {
		if got := wrapNullable("varchar(80)", true, d); got != "varchar(80)" {
			t.Fatalf("%s: type was wrapped: %q", d, got)
		}
	}
}

// TestDesignerThreeEngineShapes pins the three branches added for DuckDB,
// ClickHouse and Trino — each measured on a live server, each different from the
// PostgreSQL fallback the app used to emit for them.
func TestDesignerThreeEngineShapes(t *testing.T) {
	colNN := dbcore.ColumnInfo{Name: "note", Type: "varchar(50)"}
	colN := dbcore.ColumnInfo{Name: "note", Type: "Nullable(String)"}
	dNull := colDraft{Name: "note", Type: "Nullable(String)", Nullable: true}
	dNN := colDraft{Name: "note", Type: "String"}

	// DuckDB: PG type verb, and a flip becomes a SECOND statement (it parses one
	// alter action per ALTER TABLE: "Only one ALTER command per statement").
	duckNN := dbcore.ColumnInfo{Name: "note", Type: "VARCHAR(50)"}
	got := designerModifyStmt(designerIdent("t", "duckdb"),
		colDraft{Name: "note", Type: "VARCHAR(200)", Nullable: true}, duckNN, "duckdb")
	if !strings.Contains(got, `ALTER COLUMN "note" TYPE VARCHAR(200);`) {
		t.Fatalf("duckdb lost the PG type verb: %q", got)
	}
	if !strings.Contains(got, "\nALTER TABLE \"t\" ALTER COLUMN \"note\" DROP NOT NULL;") {
		t.Fatalf("duckdb flip must be its own statement: %q", got)
	}
	if strings.Contains(got, ",") {
		t.Fatalf("duckdb must not combine actions with a comma: %q", got)
	}

	// ClickHouse: MODIFY COLUMN, nullability as the type wrapper, never a clause.
	chNull := designerModifyStmt(designerIdent("t", "clickhouse"), dNull, colN, "clickhouse")
	if !strings.Contains(chNull, "MODIFY COLUMN") {
		t.Fatalf("clickhouse must MODIFY COLUMN: %q", chNull)
	}
	if !strings.Contains(chNull, "Nullable(String)") || strings.Contains(chNull, "NOT NULL") {
		t.Fatalf("clickhouse nullability must be the wrapper, not a clause: %q", chNull)
	}
	chNN := designerModifyStmt(designerIdent("t", "clickhouse"), dNN, colN, "clickhouse")
	if !strings.Contains(chNN, "`note` String") && !strings.Contains(chNN, `"note" String`) {
		t.Fatalf("clickhouse NOT NULL draft must unwrap the type: %q", chNN)
	}
	if strings.Contains(chNN, "NOT NULL") {
		t.Fatalf("clickhouse has no NOT NULL keyword: %q", chNN)
	}
	// An ADDED column follows the same rule.
	if def := designerAddDef(colDraft{Name: "x", Type: "String"}, "clickhouse"); strings.Contains(def, "NOT NULL") {
		t.Fatalf("clickhouse added column must not say NOT NULL: %q", def)
	}
	if def := designerAddDef(colDraft{Name: "x", Type: "String", Nullable: true}, "clickhouse"); !strings.Contains(def, "Nullable(String)") {
		t.Fatalf("clickhouse added nullable column must wrap: %q", def)
	}

	// Trino: SET DATA TYPE only (its parser rejects TYPE and a quoted-column
	// SET NOT NULL); whether it runs is the connector's decision.
	tr := designerModifyStmt(designerIdent("t", "trino"),
		colDraft{Name: "note", Type: "varchar(200)", Nullable: true}, colNN, "trino")
	if !strings.Contains(tr, "ALTER COLUMN \"note\" SET DATA TYPE varchar(200);") {
		t.Fatalf("trino must use SET DATA TYPE: %q", tr)
	}
	if strings.Contains(tr, " TYPE ") && !strings.Contains(tr, "SET DATA TYPE") {
		t.Fatalf("trino must not use a bare TYPE: %q", tr)
	}
}

// TestCreateTableClickHouseNeedsEngine pins the fix for a wizard that could never
// run: a ClickHouse table without an ENGINE is rejected (live 24.8: Error 42).
func TestCreateTableClickHouseNeedsEngine(t *testing.T) {
	draft := []colDraft{
		{Name: "id", Type: "Int32", IsPrimaryKey: true},
		{Name: "note", Type: "String", Nullable: true},
	}
	stmt, err := createTableDDL("", "t", draft, "clickhouse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stmt, "ENGINE = MergeTree") {
		t.Fatalf("clickhouse table needs an ENGINE or the server refuses it: %s", stmt)
	}
	if !strings.Contains(stmt, "ORDER BY `id`") && !strings.Contains(stmt, `ORDER BY "id"`) {
		t.Fatalf("MergeTree needs an ORDER BY naming the key columns: %s", stmt)
	}
	if strings.Contains(stmt, "PRIMARY KEY") {
		t.Fatalf("clickhouse has no PRIMARY KEY clause: %s", stmt)
	}
	// A keyless draft still produces a valid ORDER BY.
	keyless, err := createTableDDL("", "t2", []colDraft{{Name: "a", Type: "Int32"}}, "clickhouse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(keyless, "ORDER BY tuple()") {
		t.Fatalf("a keyless clickhouse table needs ORDER BY tuple(): %s", keyless)
	}
	// And no other engine gained the clause.
	for _, d := range []string{"postgres", "mysql", "mssql", "oracle", "dm", "duckdb", "trino", builtInKind} {
		other, err := createTableDDL("", "t", draft, d)
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		if strings.Contains(other, "ENGINE =") {
			t.Fatalf("%s must not get a ClickHouse ENGINE clause: %s", d, other)
		}
	}
}

// TestCreateTableClickHouseNullabilityIsTheWrapper pins the 2026-12-21
// unification (docs/dialect-facts.md §6.1): on ClickHouse the wizard's CREATE
// now states nullability the way the designer always did — the Nullable(T)
// wrapper — instead of relying on the DEFAULT NULL side effect. The two spellings
// produced the same readback on a live 24.8, so this is an intent fix, not a
// behavior fix: the statement must now carry the wrapper the engine itself
// declares, and no NOT NULL / DEFAULT NULL keyword may appear at all (CH has no
// NOT NULL keyword; the clause there is dead text).
func TestCreateTableClickHouseNullabilityIsTheWrapper(t *testing.T) {
	stmt, err := createTableDDL("", "t", []colDraft{
		{Name: "id", Type: "Int32"},
		{Name: "note", Type: "String", Nullable: true},
	}, "clickhouse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stmt, `"note" Nullable(String)`) {
		t.Fatalf("nullable column must carry the type wrapper:\n%s", stmt)
	}
	if strings.Contains(stmt, "DEFAULT NULL") {
		t.Fatalf("clickhouse must not rely on the DEFAULT NULL side effect:\n%s", stmt)
	}
	if strings.Contains(stmt, "NOT NULL") {
		t.Fatalf("clickhouse has no NOT NULL keyword:\n%s", stmt)
	}
	// A non-nullable draft stays the bare type — already the NOT NULL form.
	if !strings.Contains(stmt, `"id" Int32`) {
		t.Fatalf("non-nullable column lost its bare type:\n%s", stmt)
	}
}
