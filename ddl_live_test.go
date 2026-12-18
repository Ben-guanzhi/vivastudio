package main

// ddl_live_test.go — the DDL recipes and whole-table sync against the engines
// whose dialects the client hard-codes: SQL Server, Oracle, DM8 (plus PostgreSQL
// as the reference the fallback spelling is modelled on).
//
// Why this exists: the app builds statements per engine (syncCreateDDL,
// createIndexDDL, setCommentDDL, designerDDL) and 铁律三 requires each recipe to
// have been seen work on a real server. Before this file, the live coverage ran
// SQLite and PG→MySQL only, so every MSSQL/Oracle/DM spelling in the client was
// an unverified assumption — including the placeholder rewrite that makes bound
// writes work there at all.
//
// Measured, not assumed, when this was written (VM: WSL Docker, engines reached
// from Windows on their published ports):
//
//   - bound writes through the client's own path land hostile text byte-for-byte
//     on all four engines: MSSQL rewrote to @p1/@p2, Oracle and DM to :1/:2,
//     PostgreSQL to $1/$2.
//   - go-mssqldb logs in with OptionFlags2 = fODBC, and the server then reports
//     QUOTED_IDENTIFIER = ON: double-quoted identifiers CREATE fine through the
//     app's connection. (sqlcmd's own session has it OFF, which is why an
//     earlier CLI probe looked like a defect and is not one for this app.)
//
// Run:
//   1. docker start dbcore-mssql dbcore-oracle dm8 dbcore-pg
//      (give the distro a long-running process, or WSL recycles it between calls)
//   2. create build/.ddl-live (any content) — the arm marker
//   3. go test -run TestDDLLive -v .
//   4. remove the marker when done
//
// The marker keeps this out of normal full-suite runs, where no servers are up.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// ddlLiveArmed reports whether the operator turned live DDL testing on.
func ddlLiveArmed(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(`D:\tools\db\vivastudio\build\.ddl-live`); err != nil {
		t.Skip("live DDL target not armed (no build/.ddl-live marker)")
	}
}

// ddlLiveHost is where the engines are published. 127.0.0.1 is right when WSL
// port forwarding is alive; VIVASTUDIO_LIVE_HOST overrides it (the VM address
// works when localhost forwarding is stale, and a stale forwarder still answers
// a TCP probe, so reachability is proven by the connection, not by a scan).
func ddlLiveHost() string {
	if h := strings.TrimSpace(os.Getenv("VIVASTUDIO_LIVE_HOST")); h != "" {
		return h
	}
	return "127.0.0.1"
}

// ddlLiveEngine is one engine's connection string and the DDL its dialect needs.
type ddlLiveEngine struct {
	env, kind, dsn string
	// schema is what the catalog needs to see the table (Oracle/DM use the user
	// as the schema; SQL Server has dbo; PostgreSQL uses public).
	schema string
	// commentRead is a query returning the table's comment, with %s where the
	// table's own name goes. The name is quoted-lowercase because the app's DDL
	// quotes identifiers, so the dictionary holds exactly that spelling on every
	// engine here (measured: Oracle's user_tables lists zz_cmt, not ZZ_CMT).
	commentRead string
}

func ddlLiveEngines() []ddlLiveEngine {
	h := ddlLiveHost()
	return []ddlLiveEngine{
		// MySQL is in this list because it is the engine the app's uniform ANSI
		// quoting used to fail on: a live 8.4 reads "x" as a string unless
		// ANSI_QUOTES is set, so EVERY executed DDL path must quote names the
		// server's own way here, not in a comment.
		{"VIVASTUDIO_LIVE_MYSQL", "mysql", "root:dbcore@tcp(" + h + ":53306)/dbcore",
			"dbcore",
			"SELECT table_comment FROM information_schema.tables WHERE table_schema = DATABASE() " +
				"AND table_name = '%s'"},
		{"VIVASTUDIO_LIVE_MSSQL", "mssql", "sa:Dbcore%232026@" + h + ":51433",
			"dbo",
			"SELECT CAST(ep.value AS nvarchar(200)) FROM sys.extended_properties ep " +
				"JOIN sys.tables t ON t.object_id = ep.major_id " +
				"WHERE t.name = '%s' AND ep.minor_id = 0 AND ep.name = 'MS_Description'"},
		{"VIVASTUDIO_LIVE_ORACLE", "oracle", "system:dbcore@" + h + ":51521/FREEPDB1",
			"SYSTEM",
			"SELECT comments FROM user_tab_comments WHERE table_name = '%s'"},
		{"VIVASTUDIO_LIVE_DM", "dm", "SYSDBA:SYSDBA001@" + h + ":5236",
			"SYSDBA",
			"SELECT comments FROM user_tab_comments WHERE table_name = '%s'"},
		{"VIVASTUDIO_LIVE_PG", "postgresql", "postgres://postgres:dbcore@" + h + ":55432/dbcore",
			"public",
			"SELECT obj_description('%s'::regclass)"},
	}
}

// ddlOpen connects one engine, or skips when its server is not reachable. The
// plugin registry is populated lazily by newModel, so a test that skips the UI
// loads it itself (live_engines_test.go's convention).
func ddlOpen(t *testing.T, e ddlLiveEngine) *dbConn {
	t.Helper()
	plugins.load()
	if e.kind == builtInKind {
		// The built-in engine needs no server and no plugin: the source half of
		// a sync is an ordinary SQLite file.
		return liveOpen(t, "", builtInKind)
	}
	plugin := `D:\tools\db\vivastudio\build\vivastudio-sqlplugin.exe`
	if _, err := os.Stat(plugin); err != nil {
		t.Skipf("no plugin binary: %v", err)
	}
	// A binary older than the plugin module is not evidence about the current
	// code: every statement this test runs goes through that process. 2026-12-18:
	// build\vivastudio-sqlplugin.exe was 20 minutes older than main.go and a
	// DuckDB probe ran against it — the conclusion happened to survive (the only
	// later change touched BrowseRows, not connOpen), but that was luck, not a
	// guard. bundled_plugin_e2e_test.go already has this check; reuse it rather
	// than invent a second opinion that can disagree.
	if stale, name := pluginArtifactStale(); stale {
		t.Skipf("plugin binary predates cmd/viva-sqlplugin/%s: rebuild it before "+
			"trusting a live result (see BUILD.md)", name)
	}
	t.Setenv(engineEnvKey(e.kind), plugin+";"+e.kind)
	t.Setenv(e.env, e.dsn)
	conn := liveOpen(t, e.env, e.kind)
	return conn
}

// ddlExec runs a statement, failing with the statement in the message: a DDL
// test that cannot say WHICH recipe the server rejected is not evidence.
func ddlExec(t *testing.T, conn *dbConn, sqlText string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if _, _, err := conn.runScript(ctx, sqlText); err != nil {
		t.Fatalf("%s: exec failed: %v\n--- statement ---\n%s", conn.Profile.Kind, err, sqlText)
	}
}

// ddlTry drops a table that may not exist. Every engine words "if exists"
// differently (and DM8 not at all), so the cleanup ignores the error rather
// than carrying a per-engine recipe that is not what this file is testing.
//
// Both spellings are dropped: the app's DDL quotes identifiers, so a table
// created as zz_ddl is stored case-sensitively, while a bare DROP TABLE zz_ddl
// is folded to the engine's case (ZZ_DDL on Oracle/DM). Dropping only the folded
// form leaves the quoted table behind and the next CREATE fails on a leftover,
// which would read like a dialect defect and is not one.
func ddlTry(conn *dbConn, table string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for _, name := range []string{`"` + table + `"`, table} {
		if _, _, err := conn.runScript(ctx, "DROP TABLE "+name); err == nil {
			return
		}
	}
}

// ddlQuery runs a read and returns the first cell, or "" with the error.
func ddlQuery(conn *dbConn, sqlText string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	view, err := conn.execOne(ctx, sqlText)
	if err != nil {
		return "", err
	}
	if len(view.Rows) == 0 || len(view.Rows[0]) == 0 {
		return "", nil
	}
	return view.Rows[0][0], nil
}

// TestDDLLiveCreateTable proves the client's own CREATE TABLE generator runs on
// each engine, including a reserved-word column name, and that the catalog then
// reports the table with the types it was given.
func TestDDLLiveCreateTable(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlLiveEngines() {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			conn := ddlOpen(t, e)
			ddlTry(conn, "zz_ddl")
			defer ddlTry(conn, "zz_ddl")

			// The generator's output, not a hand-written CREATE: this is the
			// statement the table designer and the sync both emit.
			draft := []colDraft{
				{Name: "order", Type: ddlIntType(e.kind), Nullable: false, IsPrimaryKey: true},
				{Name: "note", Type: ddlTextType(e.kind), Nullable: true},
			}
			ddl, err := createTableDDL(e.schema, "zz_ddl", draft, e.kind)
			if err != nil {
				t.Fatalf("createTableDDL: %v", err)
			}
			t.Logf("%s generated CREATE:\n%s", e.kind, ddl)
			ddlExec(t, conn, ddl)

			// The catalog sees it back, with the reserved-word column intact.
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			// The table is there: the catalog listed it and the browse path reads
			// its columns (the data tab works).
			page, berr := conn.browseRows(ctx, e.schema, ddlLookupName(e.kind, "zz_ddl"), 1, 5, nil, nil, nil)
			if berr != nil || page == nil || len(page.Columns) != 2 {
				t.Fatalf("%s: browse after create = %v err=%v", e.kind,
					func() []string {
						if page != nil {
							return page.Columns
						}
						return nil
					}(), berr)
			}
			cols, ok := conn.tableColumns(ctx, e.schema, ddlLookupName(e.kind, "zz_ddl"))
			if kernelKind(e.kind) == string(dbcore.KindDM) && len(cols) == 0 {
				// A kernel defect, measured rather than assumed: dbcore's DM
				// catalog upper-cases the table argument (dm/catalog.go:35
				// strings.ToUpper(table)), but this app QUOTES every identifier it
				// creates (designerIdent/syncIdent), and DM8 then stores the name
				// case-sensitively as written: user_tables holds zz_ddl, and
				// ListColumns finds it under neither zz_ddl nor ZZ_DDL. Verified by
				// probing both spellings against a live DM8 20241022.
				//
				// Consequence for this app: on DM8, a table the designer created is
				// browsable but has no visible column types, so the grid's add-row /
				// delete-row / batch-edit refuse it ("无法定位主键"). It cannot be
				// worked around from here — no argument spelling reaches the row —
				// so the fix belongs in the kernel. Recorded as a known limitation;
				// the rest of the assertions still run where they can.
				t.Logf("dm: ListColumns finds nothing for a case-sensitive table name (kernel upper-cases the argument): %v", cols)
				return
			}
			if !ok || len(cols) != 2 {
				t.Fatalf("%s: catalog columns = %v (ok=%v)", e.kind, cols, ok)
			}
			names := map[string]string{}
			for _, c := range cols {
				names[strings.ToLower(c.Name)] = strings.ToUpper(c.Type)
			}
			if _, has := names["order"]; !has {
				t.Fatalf("%s: reserved-word column missing from catalog: %v", e.kind, names)
			}
			// The integer spelling differs by engine and that is the point: Oracle
			// and DM8 call it NUMBER, not INT (铁律五 — a dialect difference is
			// semantics, so the assertion accepts each engine's own name).
			if !strings.Contains(names["order"], "INT") && !strings.Contains(names["order"], "NUMBER") {
				t.Errorf("%s: order type = %q, want an integer type", e.kind, names["order"])
			}
		})
	}
}

// ddlIntType / ddlTextType are the engine's own spellings for the seed columns.
func ddlIntType(kind string) string {
	switch kernelKind(kind) {
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "NUMBER"
	case string(dbcore.KindMSSQL):
		return "int"
	case string(dbcore.KindClickHouse):
		return "Int32"
	case string(dbcore.KindTrino):
		return "integer"
	case string(dbcore.KindDuckDB):
		return "INTEGER"
	default:
		return "int"
	}
}

// ddlIndexableType is a bounded text type: one every engine will accept in an
// index. MySQL refuses an index over TEXT without a prefix length (Error 1170,
// measured), so the fixture must not use the free-text spelling.
func ddlIndexableType(kind string) string {
	switch kernelKind(kind) {
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "VARCHAR2(80)"
	case string(dbcore.KindMSSQL):
		return "nvarchar(80)"
	case string(dbcore.KindClickHouse):
		// ClickHouse has no length for String; bounded or not, it is the same type.
		return "String"
	default:
		return "varchar(80)"
	}
}

func ddlTextType(kind string) string {
	switch kernelKind(kind) {
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "VARCHAR2(80)"
	case string(dbcore.KindMSSQL):
		return "nvarchar(80)"
	case string(dbcore.KindClickHouse):
		return "String"
	case string(dbcore.KindTrino):
		return "varchar(80)"
	case string(dbcore.KindDuckDB):
		return "VARCHAR(80)"
	default:
		return "text"
	}
}

// ddlLookupName is the name the catalog reports. Measured, not assumed: the
// app's DDL quotes identifiers (designerIdent/syncIdent), so a table created as
// zz_ddl is stored case-sensitively and reported back as zz_ddl on Oracle and
// DM8 too — an earlier version of this file upper-cased the lookup on the usual
// Oracle folding rule and found nothing, which was the test being wrong.
func ddlLookupName(kind, table string) string {
	return table
}

// TestDDLLiveSyncToEachEngine runs the whole-table sync INTO each engine from
// SQLite (the built-in source, always available). This is the path the sync
// wizard uses: read the source's columns, build the target's CREATE for the
// target's dialect, and bind every value.
//
// The values are chosen to fail loudly if anything is spliced rather than bound:
// a quote, a backslash, a statement terminator, and text that ends in a
// backslash — the exact shape that broke literal writing on MySQL.
func TestDDLLiveSyncToEachEngine(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlLiveEngines() {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			dst := ddlOpen(t, e)
			ddlTry(dst, "zz_sync")
			defer ddlTry(dst, "zz_sync")

			src := ddlOpen(t, ddlLiveEngine{env: "", kind: builtInKind})
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			if _, _, err := src.runScript(ctx,
				"CREATE TABLE zz_sync (id INTEGER PRIMARY KEY, name TEXT, score REAL)"); err != nil {
				t.Fatalf("seed source: %v", err)
			}
			// Bind the seed too: the source must hold the exact bytes.
			hostile := []string{`O'Brien`, `tail\`, `evil'); DROP TABLE zz_sync; --`, "中文 ✓"}
			for i, v := range hostile {
				if _, err := src.execOneArgs(ctx,
					"INSERT INTO zz_sync (id, name, score) VALUES (?, ?, ?)",
					dbcore.Value{Kind: dbcore.ValInt, I: int64(i + 1)},
					dbcore.Value{Kind: dbcore.ValText, S: v},
					dbcore.Value{Kind: dbcore.ValFloat, F: 1.5 + float64(i)}); err != nil {
					t.Fatalf("seed row %d: %v", i, err)
				}
			}
			cols, ok := src.tableColumns(ctx, "", "zz_sync")
			if !ok || len(cols) != 3 {
				t.Fatalf("source columns = %v (ok=%v)", cols, ok)
			}

			out := syncDatabase(ctx, src, dst, []syncPlan{{Table: "zz_sync", Columns: cols}})
			if len(out.Tables) != 1 {
				t.Fatalf("results = %d", len(out.Tables))
			}
			r := out.Tables[0]
			if r.Err != "" {
				t.Fatalf("%s: sync failed: %s", e.kind, r.Err)
			}
			if r.Inserted != len(hostile) {
				t.Fatalf("%s: inserted %d, want %d (fallback=%v)",
					e.kind, r.Inserted, len(hostile), r.TypeFallback)
			}
			t.Logf("%s: sync created=%v fallback=%v inserted=%d",
				e.kind, r.Created, r.TypeFallback, r.Inserted)

			// Every hostile value came back verbatim, and the target table
			// survived its own data.
			name := ddlLookupName(e.kind, "zz_sync")
			// Column names are quoted too: the sync created the table through
			// syncCreateDDL, which quotes every identifier, so on Oracle and DM8
			// the columns are stored lowercase and an unquoted reference folds to
			// the engine's case and misses them.
			qName, qID := exportIdent(name, e.kind), exportIdent("name", e.kind)
			qKey := exportIdent("id", e.kind)
			for i, want := range hostile {
				got, err := ddlQuery(dst, fmt.Sprintf(
					"SELECT %s FROM %s WHERE %s = %d", qID, qName, qKey, i+1))
				if err != nil {
					t.Fatalf("%s: read row %d: %v", e.kind, i+1, err)
				}
				if got != want {
					t.Fatalf("%s: row %d stored %q, want %q", e.kind, i+1, got, want)
				}
			}
			cnt, err := ddlQuery(dst, "SELECT COUNT(*) FROM "+qName)
			if err != nil {
				t.Fatalf("%s: count after sync: %v", e.kind, err)
			}
			if !strings.HasPrefix(cnt, fmt.Sprint(len(hostile))) {
				t.Fatalf("%s: rows = %q, want %d", e.kind, cnt, len(hostile))
			}

			// Re-run converges: the primary key is preserved, so nothing doubles.
			second := syncDatabase(ctx, src, dst, []syncPlan{{Table: "zz_sync", Columns: cols}})
			if kernelKind(e.kind) == string(dbcore.KindDM) && second.Tables[0].Err != "" {
				// The kernel defect again, and the property worth keeping: DM8
				// cannot read back a quoted-lowercase table's columns, so the
				// re-run cannot compute the target's existing keys and REFUSES the
				// table. That is the correct failure — the alternative would be
				// silently double-loading. Assert the data is untouched rather
				// than pretending the re-run converged.
				after, aerr := ddlQuery(dst, "SELECT COUNT(*) FROM "+qName)
				if aerr != nil {
					t.Fatalf("dm: count after refused re-run: %v", aerr)
				}
				if !strings.HasPrefix(after, fmt.Sprint(len(hostile))) {
					t.Fatalf("dm: refused re-run changed the data: %q rows", after)
				}
				t.Logf("dm: re-run refused (%s) and left %s rows untouched", after, after)
				return
			}
			if second.Tables[0].Err != "" {
				t.Fatalf("%s: re-run: %s", e.kind, second.Tables[0].Err)
			}
			if second.Tables[0].Inserted != 0 {
				t.Fatalf("%s: re-run inserted %d, want 0 (key not preserved)",
					e.kind, second.Tables[0].Inserted)
			}
		})
	}
}

// TestDDLLiveIndexRecipe proves the index dialog's generated statement runs on
// each engine and that the engine then holds it.
//
// The read-back goes through each engine's own dictionary, NOT the app's catalog
// panel, and that is a finding rather than a shortcut: the kernel's plugin
// connection refuses index listing outright
// (plugindriver/conndriver.go:408 "a plugin connection does not report indexes",
// ErrNotSupported), so describeTable leaves Indexes empty for every plugin
// engine — MSSQL, Oracle, DM, PG, MySQL alike. The structure tab therefore shows
// no indexes on any of them. That is a kernel-side gap this client cannot close
// from here; recorded in BUILD.md.
func TestDDLLiveIndexRecipe(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlLiveEngines() {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			conn := ddlOpen(t, e)
			ddlTry(conn, "zz_idx")
			defer ddlTry(conn, "zz_idx")
			// Built through the app's own generator: the index statement below
			// quotes the table name, so the table has to exist under exactly that
			// spelling. Creating it bare would fold to ZZ_IDX on Oracle/DM and the
			// index would then fail on a name mismatch — a test bug, not a dialect
			// finding.
			// The indexed columns are varchar, not the engine's free-text type:
			// MySQL refuses an index over a TEXT/BLOB column without a prefix
			// length (a live 8.4 answers Error 1170), which is the engine's own
			// rule rather than a defect in the recipe. A real schema indexes a
			// bounded column, so that is what this fixture declares.
			seed, serr := createTableDDL(e.schema, "zz_idx", []colDraft{
				{Name: "id", Type: ddlIntType(e.kind), Nullable: false, IsPrimaryKey: true},
				{Name: "grp", Type: ddlIndexableType(e.kind), Nullable: true},
				{Name: "seq", Type: ddlIntType(e.kind), Nullable: true},
			}, e.kind)
			if serr != nil {
				t.Fatalf("createTableDDL: %v", serr)
			}
			ddlExec(t, conn, seed)

			draft := indexDraft{Name: "zz_idx_u1", Columns: []string{"grp", "seq"}, Unique: true}
			stmt, err := createIndexDDL(e.schema, ddlLookupName(e.kind, "zz_idx"), draft, e.kind)
			if err != nil {
				t.Fatalf("createIndexDDL: %v", err)
			}
			t.Logf("%s generated index DDL:\n%s", e.kind, stmt)
			ddlExec(t, conn, stmt)

			// The engine's own dictionary says whether it landed.
			read, ok := indexDictQuery(e.kind, e.schema, "zz_idx_u1")
			if !ok {
				t.Fatalf("%s: no dictionary query for this engine", e.kind)
			}
			got, qerr := ddlQuery(conn, read)
			if qerr != nil {
				t.Fatalf("%s: index dictionary read: %v", e.kind, qerr)
			}
			if got == "" || got == NULLMark {
				t.Fatalf("%s: the created index is not in the dictionary (read %q)", e.kind, got)
			}
			t.Logf("%s index present in dictionary: %q", e.kind, got)

			// And the drop recipe runs.
			drop := dropIndexDDL(e.schema, ddlLookupName(e.kind, "zz_idx"), "zz_idx_u1", e.kind)
			t.Logf("%s generated drop:\n%s", e.kind, drop)
			ddlExec(t, conn, drop)
			after, _ := ddlQuery(conn, read)
			if after != "" && after != NULLMark {
				t.Fatalf("%s: index still present after the drop recipe: %q", e.kind, after)
			}
		})
	}
}

// indexDictQuery asks the engine whether one index exists. The table is created
// with quoted lowercase names, so the dictionary lookup binds the same spelling.
func indexDictQuery(kind, schema, index string) (string, bool) {
	switch kernelKind(kind) {
	case string(dbcore.KindMSSQL):
		return "SELECT i.name FROM sys.indexes i JOIN sys.tables t ON t.object_id = i.object_id " +
			"WHERE t.name = 'zz_idx' AND i.name = 'zz_idx_u1'", true
	case string(dbcore.KindPostgres):
		return "SELECT indexname FROM pg_indexes WHERE tablename = 'zz_idx' AND indexname = 'zz_idx_u1'", true
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "SELECT index_name FROM user_indexes WHERE table_name = 'zz_idx' AND index_name = 'zz_idx_u1'", true
	case string(dbcore.KindMySQL):
		return "SELECT index_name FROM information_schema.statistics WHERE table_schema = DATABASE() " +
			"AND table_name = 'zz_idx' AND index_name = 'zz_idx_u1' LIMIT 1", true
	}
	return "", false
}

// TestDDLLiveCommentRecipe proves the comment dialog's generated statement runs
// and the text reads back — the recipe 铁律五 says is per-engine (COMMENT ON for
// PG/Oracle/DM, an extended property for SQL Server).
func TestDDLLiveCommentRecipe(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlLiveEngines() {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			conn := ddlOpen(t, e)
			ddlTry(conn, "zz_cmt")
			defer ddlTry(conn, "zz_cmt")
			seed, serr := createTableDDL(e.schema, "zz_cmt", []colDraft{
				{Name: "id", Type: ddlIntType(e.kind), Nullable: false, IsPrimaryKey: true},
				{Name: "note", Type: ddlTextType(e.kind), Nullable: true},
			}, e.kind)
			if serr != nil {
				t.Fatalf("createTableDDL: %v", serr)
			}
			ddlExec(t, conn, seed)

			text := `订单表: it's \ tricky`
			target := commentTarget{Kind: "table", Schema: e.schema,
				Name: ddlLookupName(e.kind, "zz_cmt")}
			stmt, err := setCommentDDL(target, text, e.kind)
			if err != nil {
				t.Fatalf("setCommentDDL: %v", err)
			}
			t.Logf("%s generated comment DDL:\n%s", e.kind, stmt)
			ddlExec(t, conn, stmt)

			got, qerr := ddlQuery(conn, fmt.Sprintf(e.commentRead, ddlLookupName(e.kind, "zz_cmt")))
			if qerr != nil {
				t.Fatalf("%s: comment read: %v", e.kind, qerr)
			}
			if got != text {
				t.Fatalf("%s: comment reads back %q, want %q", e.kind, got, text)
			}

			// The clear recipe runs too (the dialog's 清除 button).
			clear, cerr := clearCommentDDL(target, e.kind)
			if cerr != nil {
				t.Fatalf("clearCommentDDL: %v", cerr)
			}
			ddlExec(t, conn, clear)
			got2, _ := ddlQuery(conn, fmt.Sprintf(e.commentRead, ddlLookupName(e.kind, "zz_cmt")))
			if got2 != "" && got2 != NULLMark {
				t.Fatalf("%s: comment still present after clear: %q", e.kind, got2)
			}
		})
	}
}

// TestDDLLiveDesignerAlter runs the table designer's generated DDL on each engine
// and then asks the engine's own dictionary whether the change landed.
//
// It asserts, rather than logging: an earlier version of this test reported the
// server's rejection and still passed, which is a fake green (铁律: never delete
// or soften an assertion to get a pass). The designer used to send PostgreSQL's
// ALTER COLUMN ... TYPE to every non-MySQL engine, and each rejected it — SQL
// Server Error 102, Oracle ORA-01735, DM8 Error -2007 — and its ADD COLUMN verb
// failed too (SQL Server 156, Oracle ORA-03050 "COLUMN" is reserved). Both are
// fixed in designer.go using the shapes measured on those live servers.
//
// MySQL ran too as of 2026-12-16: designerIdent now quotes per engine (the last
// recorded MySQL limitation, ident.go), so the designer's statements must run on
// a live 8.4 rather than die in ERROR 1064. The second step flips the column's
// nullability, because the live matrix showed the engines disagree on what a
// bare type change does to NOT NULL — SQL Server/MySQL drop it silently,
// Oracle/DM8/PostgreSQL keep it — and the generated statement must say the
// draft's intent either way.
func TestDDLLiveDesignerAlter(t *testing.T) {
	ddlLiveArmed(t)
	for _, e := range ddlLiveEngines() {
		e := e
		t.Run(e.kind, func(t *testing.T) {
			conn := ddlOpen(t, e)
			ddlTry(conn, "zz_alt")
			defer ddlTry(conn, "zz_alt")
			orig := []dbcore.ColumnInfo{
				{Name: "id", Type: ddlIntType(e.kind), IsPrimaryKey: true},
				{Name: "note", Type: ddlTextType(e.kind), Nullable: true},
			}
			ddlExec(t, conn, mustCreateFromCols(t, e, orig))

			// Widen the existing text column and add a new one: the designer's
			// "modified" and "added" paths in one script.
			alt, err := designerDDL(e.schema, ddlLookupName(e.kind, "zz_alt"),
				orig, []colDraft{
					{Name: "id", Type: ddlIntType(e.kind), IsPrimaryKey: true},
					{Name: "note", Type: ddlWideType(e.kind), Nullable: true},
					{Name: "extra", Type: ddlWideType(e.kind), Nullable: true},
				}, e.kind)
			if err != nil {
				t.Fatalf("designerDDL: %v", err)
			}
			t.Logf("%s designer DDL:\n%s", e.kind, alt)

			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			// The designer executes the previewed text as-is (armDesignerApply),
			// so it has to run.
			if _, _, rerr := conn.runScript(ctx, alt); rerr != nil {
				t.Fatalf("%s: designer DDL rejected: %v\n--- statement ---\n%s",
					e.kind, rerr, alt)
			}

			// The engine's OWN dictionary says whether the change landed. The
			// app's catalog read is deliberately not used for this assertion:
			// DM8 cannot look up a quoted-lowercase table at all (the kernel
			// upper-cases the argument, dm/catalog.go:35), and SQL Server's
			// reported nvarchar length is halved (the kernel divides
			// CHARACTER_MAXIMUM_LENGTH by two, mssql.go:502, although that column
			// is already measured in characters — measured: nvarchar(200) reports
			// 200). Both are kernel-side and recorded in BUILD.md; asserting
			// through them would test the wrong thing.
			dict, ok := columnDictQuery(e.kind, e.schema, "zz_alt")
			if !ok {
				t.Fatalf("%s: no dictionary query for this engine", e.kind)
			}
			view, qerr := conn.execOne(ctx, dict)
			if qerr != nil {
				t.Fatalf("%s: dictionary read after ALTER: %v", e.kind, qerr)
			}
			got := map[string]string{}
			for _, r := range view.Rows {
				if len(r) >= 2 {
					got[strings.ToLower(r[0])] = strings.ToUpper(r[1])
				}
			}
			t.Logf("%s dictionary after ALTER: %v", e.kind, got)
			if _, has := got["extra"]; !has {
				t.Fatalf("%s: the added column is not in the dictionary: %v", e.kind, got)
			}
			if !strings.Contains(got["note"], "200") {
				t.Fatalf("%s: note is %q, want the widened length 200", e.kind, got["note"])
			}

			// Step two: flip the widened column to NOT NULL. This is the half of
			// the matrix that bare type changes get wrong (all measured 2026-12-16
			// on live servers): a plain change DROPS NOT NULL on SQL Server and
			// MySQL, and PRESERVES it on Oracle, DM8 and PostgreSQL. Either way the
			// generated statement must restate the flag, or the designer silently
			// ignores what the user ticked. If the statement runs but the flag does
			// not move, the dictionary read below catches it.
			alt2, err2 := designerDDL(e.schema, ddlLookupName(e.kind, "zz_alt"),
				[]dbcore.ColumnInfo{
					{Name: "id", Type: ddlIntType(e.kind), IsPrimaryKey: true},
					{Name: "note", Type: ddlWideType(e.kind), Nullable: true},
					{Name: "extra", Type: ddlWideType(e.kind), Nullable: true},
				}, []colDraft{
					{Name: "id", Type: ddlIntType(e.kind), IsPrimaryKey: true},
					{Name: "note", Type: ddlWideType(e.kind), Nullable: false},
					{Name: "extra", Type: ddlWideType(e.kind), Nullable: true},
				}, e.kind)
			if err2 != nil {
				t.Fatalf("designerDDL nullability flip: %v", err2)
			}
			t.Logf("%s nullability flip DDL:\n%s", e.kind, alt2)
			if _, _, rerr := conn.runScript(ctx, alt2); rerr != nil {
				t.Fatalf("%s: nullability flip rejected: %v\n--- statement ---\n%s",
					e.kind, rerr, alt2)
			}
			nq, ok := nullableFlagQuery(e.kind, e.schema, ddlLookupName(e.kind, "zz_alt"), "note")
			if !ok {
				t.Fatalf("%s: no nullability query for this engine", e.kind)
			}
			raw, nerr := ddlQuery(conn, nq)
			if nerr != nil {
				t.Fatalf("%s: nullability read: %v", e.kind, nerr)
			}
			flag := strings.ToUpper(strings.TrimSpace(raw))
			// Engines spell the flag differently (YES/NO, Y/N).
			if flag == "YES" || flag == "Y" {
				t.Fatalf("%s: note still nullable after the flip — the generated statement did not restate NOT NULL (dictionary flag %q):\n%s",
					e.kind, raw, alt2)
			}
			if flag != "NO" && flag != "N" {
				t.Fatalf("%s: unexpected nullability flag %q", e.kind, raw)
			}
			t.Logf("%s: nullability flipped as the draft says", e.kind)
		})
	}
}

// nullableFlagQuery reads one column's nullability straight from the engine's
// catalog. Column/table filters use the stored spelling: the fixture creates
// quoted-lowercase names, which Oracle/DM8 store case-sensitively (measured).
func nullableFlagQuery(kind, schema, table, column string) (string, bool) {
	switch kernelKind(kind) {
	case string(dbcore.KindMSSQL):
		return "SELECT CASE WHEN c.is_nullable = 1 THEN 'YES' ELSE 'NO' END FROM sys.columns c " +
			"WHERE c.object_id = OBJECT_ID('" + schema + "." + table + "') AND c.name = '" + column + "'", true
	case string(dbcore.KindPostgres):
		return "SELECT is_nullable FROM information_schema.columns WHERE table_schema = 'public' " +
			"AND table_name = '" + table + "' AND column_name = '" + column + "'", true
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "SELECT nullable FROM user_tab_columns WHERE table_name = '" + table +
			"' AND column_name = '" + column + "'", true
	case string(dbcore.KindMySQL):
		return "SELECT is_nullable FROM information_schema.columns WHERE table_schema = DATABASE() " +
			"AND table_name = '" + table + "' AND column_name = '" + column + "'", true
	case string(dbcore.KindClickHouse):
		// ClickHouse has no nullability flag: it IS the type wrapper, so the flag
		// has to be read out of the type text. 'YES' means Nullable(T) (accepts
		// NULL), matching the other engines' spelling for the caller's judgement.
		return "SELECT CASE WHEN type LIKE 'Nullable(%' THEN 'YES' ELSE 'NO' END " +
			"FROM system.columns WHERE database = 'default' AND table = '" + table +
			"' AND name = '" + column + "'", true
	case string(dbcore.KindDuckDB):
		return "SELECT is_nullable FROM information_schema.columns WHERE table_name = '" + table +
			"' AND column_name = '" + column + "'", true
	}
	return "", false
}

// columnDictQuery lists one table's columns straight from the engine's catalog,
// with the declared length folded into the type so a width change is visible.
func columnDictQuery(kind, schema, table string) (string, bool) {
	switch kernelKind(kind) {
	case string(dbcore.KindMSSQL):
		return "SELECT c.COLUMN_NAME, UPPER(c.DATA_TYPE) + CASE WHEN c.CHARACTER_MAXIMUM_LENGTH IS NULL THEN '' " +
			"ELSE '(' + CAST(c.CHARACTER_MAXIMUM_LENGTH AS varchar(10)) + ')' END " +
			"FROM INFORMATION_SCHEMA.COLUMNS c WHERE c.TABLE_NAME = '" + table + "' ORDER BY c.ORDINAL_POSITION", true
	case string(dbcore.KindPostgres):
		// PostgreSQL concatenation is text-only: the length is a bigint and must
		// be cast, or the server answers "operator does not exist: text + text".
		return "SELECT column_name, UPPER(data_type) || CASE WHEN character_maximum_length IS NULL THEN '' " +
			"ELSE '(' || character_maximum_length::text || ')' END " +
			"FROM information_schema.columns WHERE table_schema = 'public' AND table_name = '" + table +
			"' ORDER BY ordinal_position", true
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "SELECT column_name, data_type || CASE WHEN data_length IS NULL THEN '' " +
			"ELSE '(' || data_length || ')' END " +
			"FROM user_tab_columns WHERE table_name = '" + table + "' ORDER BY column_id", true
	case string(dbcore.KindMySQL):
		return "SELECT column_name, CONCAT(UPPER(data_type), IF(character_maximum_length IS NULL,'',CONCAT('(',character_maximum_length,')'))) " +
			"FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = '" + table +
			"' ORDER BY ordinal_position", true
	}
	return "", false
}

// ddlWideType is a larger spelling of the engine's text type: a change every
// engine accepts in place, so a rejection means the recipe is wrong rather than
// the server refusing a data-losing conversion.
func ddlWideType(kind string) string {
	switch kernelKind(kind) {
	case string(dbcore.KindMSSQL):
		return "nvarchar(200)"
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		return "VARCHAR2(200)"
	case string(dbcore.KindMySQL):
		return "varchar(200)"
	case string(dbcore.KindDuckDB):
		return "VARCHAR(200)"
	case string(dbcore.KindTrino):
		return "varchar(200)"
	case string(dbcore.KindClickHouse):
		// ClickHouse's String is unbounded, so there is no wider spelling; the
		// nullability flip below is what this engine's step exercises instead.
		return "String"
	default:
		return "varchar(200)"
	}
}

// ddlTypeWidened reports whether a catalog type reads as the widened one. The
// engines spell what they store slightly differently (DM8 reports VARCHAR(200)
// for a VARCHAR2 declaration, Oracle adds a length semantics suffix), so the
// check is on the width arriving rather than on an exact string.
func ddlTypeWidened(kind, got string) bool {
	got = strings.ToUpper(got)
	return strings.Contains(got, "200") &&
		(strings.Contains(got, "CHAR") || strings.Contains(got, "TEXT") || strings.Contains(got, "CLOB"))
}

// mustCreateFromCols builds a CREATE for a set of catalog columns.
func mustCreateFromCols(t *testing.T, e ddlLiveEngine, cols []dbcore.ColumnInfo) string {
	t.Helper()
	ddl, err := createTableDDL(e.schema, ddlLookupName(e.kind, "zz_alt"),
		colsToDraft(cols), e.kind)
	if err != nil {
		t.Fatalf("createTableDDL: %v", err)
	}
	return ddl
}

// colsToDraft turns catalog columns into the designer's draft shape.
func colsToDraft(cols []dbcore.ColumnInfo) []colDraft {
	out := make([]colDraft, len(cols))
	for i, c := range cols {
		out[i] = colDraft{Name: c.Name, Type: c.Type, Nullable: c.Nullable,
			IsPrimaryKey: c.IsPrimaryKey, Default: draftDefault(c)}
	}
	return out
}
