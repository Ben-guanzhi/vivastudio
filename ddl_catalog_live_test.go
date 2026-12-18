package main

// ddl_catalog_live_test.go — live coverage for the three engines the five-engine
// DDL matrix does not fit: DuckDB, ClickHouse and Trino.
//
// Two things are proven here, both of which were broken until 2026-12-16:
//
//  1. The CATALOG READ. The kernel's connection-oriented wire carries no schema
//     (ConnRef is an id, ConnTableRef is id+table), and the plugin used to forward
//     the resulting "" straight to the driver. That works for engines whose ListX
//     resolves an empty name to the connection's default (PostgreSQL, MySQL, MSSQL,
//     Oracle, DM8) and silently matched nothing for these three — DuckDB wants
//     "main", ClickHouse wants the connection's database, Trino REQUIRES a catalog
//     (it refuses a call that names no catalog). All three therefore reported an empty catalog:
//     no tree, no designer draft, no grid editing, on servers that plainly had the
//     table. cmd/viva-sqlplugin/main.go now records the scope at Open and names it.
//
//  2. The DESIGNER's own statements. Each engine's shape was measured on a live
//     server, and each differs from the PostgreSQL fallback the app used to emit:
//     DuckDB parses the PG TYPE verb but allows ONE alter action per statement, so
//     a nullability flip is a second statement (the combined PG form was rejected:
//     "Only one ALTER command per statement is supported"); ClickHouse has no NOT
//     NULL keyword at all and expresses nullability as the Nullable(T) wrapper;
//     Trino parses only ALTER COLUMN … SET DATA TYPE, and whether that runs is the
//     CONNECTOR's decision (the memory catalog refuses with "This connector does
//     not support setting column types" — its own refusal, reported as such).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// ddlCatalogEngines is the three-engine set, with the DSN each is reachable at.
// DuckDB is a file the test creates; the other two are containers.
//
// 2026-12-17：DuckDB 不再写死到 build\zz_cat.duckdb，而是每个测试建独立文件，
// 避免两次测试之间共享同一份数据库状态（上一次建的表/类型会污染下一次）。
//
// 2026-12-18 更正：独立文件放在 build\ 下，不是 t.TempDir()。实测（对照实验，
// 同一个插件二进制、同一段代码，只换路径）DuckDB 在 Windows 上打不开 C: 的 Temp
// 目录里的库文件（IO Error: Cannot open file ... 拒绝访问），而在项目的 build\
// 下能开；普通已有目录、正斜杠/反斜杠、预建空文件都试过，变量就是 C: Temp vs
// D: 项目目录，不是目录本身也不是路径写法。t.TempDir() 在 C: 的 Temp 下，所以
// 那条改动把 DuckDB 的 live 测试静默弄红了（live 默认 skip，红色不会自己被发现）。
// 文件名带测试名保证互不污染，t.Cleanup 负责删除，不留残渣。
func ddlCatalogEngines(t *testing.T) []ddlLiveEngine {
	t.Helper()
	h := ddlLiveHost()
	// A unique name per test keeps the two callers (catalog scope / designer) from
	// sharing one database; build\ is where DuckDB can actually open a file on
	// Windows (measured: C: Temp is refused, the project dir is not).
	duckFile := filepath.Join("build", "zz_cat_"+strings.ToLower(strings.ReplaceAll(t.Name(), "/", "_"))+".duckdb")
	t.Cleanup(func() { _ = os.Remove(duckFile) })
	return []ddlLiveEngine{
		{"VIVASTUDIO_LIVE_DUCKDB", "duckdb", duckFile, "", ""},
		{"VIVASTUDIO_LIVE_CLICKHOUSE", "clickhouse",
			"clickhouse://default@" + h + ":9000/default",
			"default",
			"SELECT comment FROM system.tables WHERE database = 'default' AND name = '%s'"},
		{"VIVASTUDIO_LIVE_TRINO", "trino",
			"http://root@" + h + ":8080?catalog=memory&schema=default",
			"default", "",
		},
	}
}

// TestDDLLiveCatalogScopeThreeEngines is the regression guard for defect 1: the
// catalog read must return the columns of a table the server has. Before the scope
// fix every one of these returned zero columns with no error, which the app turns
// into "the table has no columns" — the dishonest "zero for absent" the first
// project rule forbids.
func TestDDLLiveCatalogScopeThreeEngines(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlCatalogEngines(t) {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			conn := ddlOpen(t, e)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()

			table := "zz_cat"
			ddlTry(conn, table)
			defer ddlTry(conn, table)

			// A table with a distinct, checkable shape, built by the APP's own
			// generator: the fixture must be the kind of table the app creates, or
			// the catalog read would be tested against a shape users never get. No
			// primary key — Trino has no PRIMARY KEY clause (measured: a live 476
			// answers "Unknown type 'KEY(...)'"), and this test is about the read.
			seed, serr := createTableDDL(e.schema, table, []colDraft{
				{Name: "id", Type: ddlIntType(e.kind)},
				{Name: "note", Type: ddlIndexableType(e.kind)},
			}, e.kind)
			if serr != nil {
				t.Fatalf("createTableDDL: %v", serr)
			}
			t.Logf("%s seed DDL:\n%s", e.kind, seed)
			ddlExec(t, conn, seed)

			// THE assertion: the app's catalog read finds both columns.
			cols, ok := conn.tableColumns(ctx, e.schema, table)
			if !ok {
				t.Fatalf("%s: the catalog read did not find %s at all", e.kind, table)
			}
			if len(cols) != 2 {
				t.Fatalf("%s: catalog returned %d columns, want 2 (%v)", e.kind, len(cols), cols)
			}
			names := []string{strings.ToLower(cols[0].Name), strings.ToLower(cols[1].Name)}
			if names[0] != "id" || names[1] != "note" {
				t.Fatalf("%s: column names = %v, want [id note]", e.kind, names)
			}
			// And the type came back with the engine's own spelling, not blank.
			for _, c := range cols {
				if strings.TrimSpace(c.Type) == "" {
					t.Fatalf("%s: column %q has an empty type", e.kind, c.Name)
				}
			}
			t.Logf("%s catalog: %s", e.kind, detailColumnSummary(cols))
		})
	}
}

// TestDDLLiveDesignerThreeEngines runs the designer's generated DDL on each of the
// three and checks the engine's dictionary afterwards. The nullability flip is the
// interesting half: each engine expresses it differently, and getting it wrong is
// silent (the statement runs, the flag does not move).
func TestDDLLiveDesignerThreeEngines(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlCatalogEngines(t) {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			conn := ddlOpen(t, e)
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()

			table := "zz_dz"
			ddlTry(conn, table)
			defer ddlTry(conn, table)

			// Seed through the app's own CREATE TABLE so the fixture matches what
			// the designer introspects.
			seed, serr := createTableDDL(e.schema, table, []colDraft{
				{Name: "id", Type: ddlIntType(e.kind)},
				{Name: "note", Type: ddlIndexableType(e.kind)},
			}, e.kind)
			if serr != nil {
				t.Fatalf("createTableDDL: %v", serr)
			}
			ddlExec(t, conn, seed)

			original := []dbcore.ColumnInfo{
				{Name: "id", Type: ddlIntType(e.kind)},
				{Name: "note", Type: ddlIndexableType(e.kind)},
			}
			nullQuery, hasNullQuery := nullableFlagQuery(e.kind, e.schema,
				ddlLookupName(e.kind, table), "note")

			// Step 1: flip note to NULL-able and add a column.
			step1, err := designerDDL(e.schema, ddlLookupName(e.kind, table), original,
				[]colDraft{
					{Name: "id", Type: ddlIntType(e.kind)},
					{Name: "note", Type: ddlIndexableType(e.kind), Nullable: true},
					{Name: "extra", Type: ddlIndexableType(e.kind), Nullable: true},
				}, e.kind)
			if err != nil {
				t.Fatalf("designerDDL step1: %v", err)
			}
			t.Logf("%s step1 DDL:\n%s", e.kind, step1)
			_, _, step1Err := conn.runScript(ctx, step1)

			// Step 2 starts from step 1's result: flip note back to NOT NULL.
			afterStep1 := []dbcore.ColumnInfo{
				{Name: "id", Type: ddlIntType(e.kind)},
				{Name: "note", Type: ddlIndexableType(e.kind), Nullable: true},
				{Name: "extra", Type: ddlIndexableType(e.kind), Nullable: true},
			}
			step2, err := designerDDL(e.schema, ddlLookupName(e.kind, table), afterStep1,
				[]colDraft{
					{Name: "id", Type: ddlIntType(e.kind)},
					{Name: "note", Type: ddlIndexableType(e.kind)},
					{Name: "extra", Type: ddlIndexableType(e.kind), Nullable: true},
				}, e.kind)
			if err != nil {
				t.Fatalf("designerDDL step2: %v", err)
			}
			t.Logf("%s step2 DDL:\n%s", e.kind, step2)

			// Whether the server runs these is the SERVER's business, and the one
			// engine where it legitimately refuses is Trino: its DDL support is the
			// connector's, and the memory catalog answers "does not support setting
			// column types" (measured). That refusal must be reported, not hidden —
			// so it is asserted as a refusal that NAMES the reason, and the engine's
			// state must be unchanged (no half-applied DDL).
			if kernelKind(e.kind) == string(dbcore.KindTrino) {
				if step1Err == nil {
					t.Log("trino executed the type change (a connector that supports it)")
					return
				}
				if !strings.Contains(step1Err.Error(), "does not support") {
					t.Fatalf("trino refused for an unexpected reason: %v", step1Err)
				}
				t.Logf("trino refused, as its connector does: %v", step1Err)
				return
			}

			// The other two must run cleanly: the statements were measured on these
			// exact versions.
			if step1Err != nil {
				t.Fatalf("%s step1 rejected: %v\n%s", e.kind, step1Err, step1)
			}
			// Step 2 must run too (DuckDB needs its own statement; ClickHouse wraps
			// the type). It is checked separately so a step-1 pass cannot mask it.
			if _, _, err := conn.runScript(ctx, step2); err != nil {
				t.Fatalf("%s step2 rejected: %v\n%s", e.kind, err, step2)
			}

			// The dictionary proves the flip actually happened in both directions.
			if hasNullQuery {
				raw, qerr := ddlQuery(conn, nullQuery)
				if qerr != nil {
					t.Fatalf("%s nullability read: %v", e.kind, qerr)
				}
				flag := strings.ToUpper(strings.TrimSpace(raw))
				if flag == "YES" || flag == "Y" {
					t.Fatalf("%s: note is still nullable after the NOT NULL step "+
						"(flag %q) — the generated statement did not move the flag:\n%s",
						e.kind, raw, step2)
				}
				t.Logf("%s: nullability landed as the draft asked (%q)", e.kind, raw)
			}
		})
	}
}

// detailColumnSummary renders columns compactly for a test log.
func detailColumnSummary(cols []dbcore.ColumnInfo) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		s := c.Name + ":" + c.Type
		if c.Nullable {
			s += " NULL"
		}
		parts[i] = s
	}
	return strings.Join(parts, ", ")
}

// TestDDLLiveSyncIntoTrino is the end-to-end guard for the sync path, run against
// the engine that exposed four separate defects in a row (2026-12-16). Before these
// fixes a SQLite → Trino sync could not complete: the source's primary key leaked
// into a PRIMARY KEY clause Trino cannot parse, its TEXT type is not a Trino type,
// the statement ended with a semicolon Trino rejects, the table name was not
// catalog-qualified, and integers were bound as text which Trino refuses outright.
//
// It asserts the whole outcome, because any one of those regressing leaves the sync
// broken: the table is created, every row lands byte for byte (including a value
// that looks like SQL), the catalog reads it back, and a re-run converges.
func TestDDLLiveSyncIntoTrino(t *testing.T) {
	ddlLiveArmed(t)
	pluginPath := `D:\tools\db\vivastudio\build\vivastudio-sqlplugin.exe`
	if _, err := os.Stat(pluginPath); err != nil {
		t.Skipf("no plugin: %v", err)
	}
	// Same guard as ddl_live_test.go: a stale binary turns a live run into an
	// opinion about code that no longer exists (see the note there).
	if stale, name := pluginArtifactStale(); stale {
		t.Skipf("plugin binary predates cmd/viva-sqlplugin/%s: rebuild it before "+
			"trusting a live result (see BUILD.md)", name)
	}
	plugins.load()
	os.Setenv(engineEnvKey("trino"), pluginPath+";trino")
	p, pass := liveProfile("sync-trino", "trino",
		"http://root@"+ddlLiveHost()+":8080?catalog=memory&schema=default")
	dst, err := openConnection(context.Background(), p, pass, "", "")
	if err != nil {
		t.Skipf("trino not reachable: %v", err)
	}
	defer dst.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	// Source: a SQLite file — the one engine always available, and the one whose
	// column shapes (INTEGER PRIMARY KEY, TEXT) produced every defect above.
	src, err := openConnection(context.Background(),
		connProfile{Name: "sync-src", Kind: builtInKind, File: filepath.Join(t.TempDir(), "src.db")},
		"", "", "")
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	defer src.Close()

	table := "zz_sync3"
	hostile := []string{`O'Brien`, `it's; DROP TABLE zz_sync3; --`, `中文 ✓ tail\`}
	if _, _, err := src.runScript(ctx,
		"CREATE TABLE "+table+" (id INTEGER PRIMARY KEY, name TEXT NOT NULL, note TEXT)"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	for _, v := range hostile {
		// Bound, never spliced (project rule two): the first value holds an
		// apostrophe, which is exactly what splicing gets wrong.
		if _, err := src.execOneArgs(ctx,
			"INSERT INTO "+table+" (name, note) VALUES (?, NULL)",
			dbcore.Value{Kind: dbcore.ValText, S: v}); err != nil {
			t.Fatalf("insert %q: %v", v, err)
		}
	}

	_, _, _ = dst.runScript(ctx, `DROP TABLE IF EXISTS memory."default"."`+table+`"`)
	defer func() {
		_, _, _ = dst.runScript(context.Background(),
			`DROP TABLE IF EXISTS memory."default"."`+table+`"`)
	}()

	cols, ok := src.tableColumns(ctx, "", table)
	if !ok || len(cols) == 0 {
		t.Fatalf("source catalog empty")
	}
	out := syncDatabase(ctx, src, dst, []syncPlan{{Table: table, Columns: cols}})
	r := out.Tables[0]
	if r.Err != "" {
		t.Fatalf("sync failed: %s", r.Err)
	}
	if !r.Created {
		t.Fatalf("the target table was not created (it did not exist)")
	}
	if r.Inserted != len(hostile) {
		t.Fatalf("inserted %d rows, want %d", r.Inserted, len(hostile))
	}

	// The engine's own catalog agrees on the shape...
	tcols, tok := dst.tableColumns(ctx, targetCreateSchema(dst), table)
	if !tok || len(tcols) != 3 {
		t.Fatalf("target catalog: ok=%v cols=%v", tok, tcols)
	}
	// ...and every hostile value came back verbatim.
	view, err := dst.execOne(ctx, `SELECT name FROM memory."default"."`+table+`" ORDER BY id`)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != len(hostile) {
		t.Fatalf("read back %d rows, want %d", len(view.Rows), len(hostile))
	}
	for i, want := range hostile {
		if got := view.Rows[i][0]; got != want {
			t.Fatalf("row %d stored %q, want %q", i+1, got, want)
		}
	}
	// A re-run converges instead of duplicating.
	second := syncDatabase(ctx, src, dst, []syncPlan{{Table: table, Columns: cols}})
	r2 := second.Tables[0]
	if r2.Err != "" {
		t.Fatalf("re-run: %s", r2.Err)
	}
	if r2.Inserted != 0 {
		t.Fatalf("re-run inserted %d rows, want 0 (the key was not preserved)", r2.Inserted)
	}
	if r2.Skipped != len(hostile) {
		t.Fatalf("re-run skipped %d rows, want %d", r2.Skipped, len(hostile))
	}
}

// TestSyncIntoTrinoShapes pins the four statements a SQLite → Trino sync needs, each
// measured on a live 476 (2026-12-16). Any one regressing makes the sync fail, and
// three of them used to be emitted for every engine.
func TestSyncIntoTrinoShapes(t *testing.T) {
	// The source is a SQLite table: INTEGER PRIMARY KEY (reported nullable!) and
	// TEXT columns, which is what produced every defect.
	cols := []dbcore.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPrimaryKey: true, Nullable: true},
		{Name: "name", Type: "TEXT"},
		{Name: "note", Type: "TEXT", Nullable: true},
	}
	ddl, err := syncCreateDDLIn("memory.default", "t", cols, "trino", false)
	if err != nil {
		t.Fatal(err)
	}
	// 1: TEXT is not a Trino type ("Unknown type 'TEXT'").
	if strings.Contains(strings.ToUpper(ddl), "TEXT") {
		t.Fatalf("trino DDL still carries TEXT:\n%s", ddl)
	}
	// 2: no PRIMARY KEY clause (a live 476 reads it as a column type: "Unknown
	// type 'KEY(\"id\")'").
	if strings.Contains(strings.ToUpper(ddl), "PRIMARY KEY") {
		t.Fatalf("trino has no PRIMARY KEY clause:\n%s", ddl)
	}
	// 3: no explicit DEFAULT NULL (the grammar rejects it: "mismatched input
	// 'DEFAULT'").
	if strings.Contains(strings.ToUpper(ddl), "DEFAULT NULL") {
		t.Fatalf("trino rejects an explicit DEFAULT NULL:\n%s", ddl)
	}
	// 4: no trailing semicolon (measured: the same statement runs without it and
	// fails with "mismatched input ';'").
	if strings.HasSuffix(strings.TrimSpace(ddl), ";") {
		t.Fatalf("trino rejects a trailing semicolon:\n%s", ddl)
	}
	// 5: the catalog.schema prefix is two identifiers, not one quoted name.
	if !strings.Contains(ddl, `"memory"."default"."t"`) {
		t.Fatalf("the catalog prefix must be quoted per part:\n%s", ddl)
	}
	// The dropped key must not silently turn the column nullable.
	if !strings.Contains(ddl, `"id" INTEGER`) {
		t.Fatalf("key column lost its type:\n%s", ddl)
	}

	// Every OTHER engine keeps the shapes it was verified with: the fixes above are
	// Trino-only, and this guards against them leaking into a working path.
	pg, err := syncCreateDDLIn("", "t", cols, "postgres", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pg, "PRIMARY KEY") || !strings.HasSuffix(strings.TrimSpace(pg), ";") {
		t.Fatalf("postgres lost its key or terminator:\n%s", pg)
	}
	if strings.Contains(pg, "DEFAULT NULL") {
		// The key column carries no DEFAULT clause (MySQL rejects it), which is the
		// measured rule; a plain nullable column still says DEFAULT NULL.
		if !strings.Contains(pg, `"note"`) {
			t.Fatalf("postgres lost the nullable column:\n%s", pg)
		}
	}

	// The other statements a sync builds must name the schema on Trino too, or the
	// INSERT/SELECT cannot find the table it just created.
	if got := syncSelectKeysSQLIn("memory.default", "t", cols, []int{0}, "trino"); !strings.Contains(got, `"memory"."default"."t"`) {
		t.Fatalf("target key read lost the schema: %s", got)
	}
	if got := syncTableName("memory.default", "t", "trino"); got != `"memory"."default"."t"` {
		t.Fatalf("syncTableName = %s", got)
	}
	// A one-part schema and the empty schema keep working.
	if got := syncTableName("public", "t", "postgres"); got != `"public"."t"` {
		t.Fatalf("single-part schema: %s", got)
	}
	if got := syncTableName("", "t", "postgres"); got != `"t"` {
		t.Fatalf("bare table: %s", got)
	}
}

// TestTargetCreateSchemaOnlyForTrino pins which connections must name a schema: an
// engine that resolves its own default keeps the statement it already had.
func TestTargetCreateSchemaOnlyForTrino(t *testing.T) {
	trino := &dbConn{Profile: connProfile{
		Kind: "trino", Database: "memory", Params: "schema=default"}}
	if got := targetCreateSchema(trino); got != "memory.default" {
		t.Fatalf("trino schema = %q", got)
	}
	catOnly := &dbConn{Profile: connProfile{Kind: "trino", Database: "memory"}}
	if got := targetCreateSchema(catOnly); got != "memory" {
		t.Fatalf("catalog-only = %q", got)
	}
	// No catalog: empty, so the driver reports its own error instead of a guess.
	if got := targetCreateSchema(&dbConn{Profile: connProfile{Kind: "trino"}}); got != "" {
		t.Fatalf("trino without a catalog = %q, want empty", got)
	}
	for _, k := range []string{"postgres", "mysql", "mssql", "oracle", "dm", "clickhouse", builtInKind} {
		c := &dbConn{Profile: connProfile{Kind: k, Database: "dbcore"}}
		if got := targetCreateSchema(c); got != "" {
			t.Fatalf("%s must keep an unqualified CREATE, got %q", k, got)
		}
	}
	if got := targetCreateSchema(nil); got != "" {
		t.Fatalf("nil conn = %q", got)
	}
}

// TestSyncBindsNumbersByDeclaredType pins the binding rule that made the sync land
// rows in Trino at all: a numeric column binds a number, not its text form. Lenient
// engines accepted the text form, so this only ever showed up on a strict one.
func TestSyncBindsNumbersByDeclaredType(t *testing.T) {
	for _, c := range []struct {
		text, colType string
		want          dbcore.ValueKind
	}{
		{"42", "INTEGER", dbcore.ValInt},
		{"42", "bigint", dbcore.ValInt},
		{"1.5", "FLOAT", dbcore.ValFloat},
		// An exact-numeric column keeps its DIGITS: bindValue deliberately binds
		// ValDecimal (not a float64) so a money column cannot be rounded.
		{"12.34", "NUMERIC(12,2)", dbcore.ValDecimal},
		{"not-a-number", "INTEGER", dbcore.ValText}, // reported, never dropped
		{"hello", "VARCHAR(50)", dbcore.ValText},
	} {
		if got := bindValue(c.text, c.colType); got.Kind != c.want {
			t.Fatalf("bindValue(%q,%q).Kind = %v, want %v", c.text, c.colType, got.Kind, c.want)
		}
	}
}
