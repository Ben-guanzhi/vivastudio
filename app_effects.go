package main

// app_effects.go — the effect keys and outcomes: the comparable keys every
// ui.Effect is keyed by, and the result types its worker hands back through Take.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"github.com/Ben-guanzhi/dbcore"
)

// connectKey names one connect run: the profile snapshot and password captured
// on the window thread, plus a generation so retrying the same profile re-runs.
// The snapshot strips Params (a map is not comparable) — the key only needs
// identity, and openConnection reads the full profile from a *copy kept
// separately* when the run starts. For that reason the run reads pCopy.
type connectKey struct {
	profile       connProfile
	password      string
	sshPassword   string
	proxyPassword string
	gen           int
}

// loadKey names one catalog read for one connection.
type loadKey struct {
	conn *dbConn
	gen  int
}

// queryKey names one script run (possibly several statements). Explain wraps
// the run's first statement in the engine's plan statement instead.
type queryKey struct {
	conn    *dbConn
	sql     string
	explain bool
	// params carries the named-parameter values ("name\x00value" joined with
	// \x01) when the statement uses :name parameters; "" runs unbound.
	params string
	// bound carries a pre-built, parameterized script (the grid's row-level
	// DML): the JSON of []boundStmt. "" means the run is text-only (editor).
	// When set, the worker runs each statement with its own bound values and
	// the sql field is the human-readable display form (history, confirm).
	bound string
	// ec records who asked and why: only purposeUser enters query history.
	// Carrying it on the key ties the recording decision to the exact run
	// whose result lands, not to a model boolean that could be left behind.
	ec  execContext
	gen int
	// consoleID names the SQL console this run belongs to ("" = non-editor
	// run such as grid DML, which still uses the model-wide m.exec effect).
	// Editor runs execute on per-console m.consoles[i].exec so two consoles
	// can run — and hold transactions — concurrently.
	consoleID string
	// openSession asks the worker to open an independent server session for
	// a Multi-mode console before running (avoids blocking the UI thread on
	// a network login). The opened *dbConn is handed back in execOutcome.session.
	openSession bool
}

// browseKey names one table-data page read.
type browseKey struct {
	conn     *dbConn
	schema   string
	table    string
	page     int
	pageSize int
	sortCol  string
	sortDesc bool
	// colFilter is the column filter's column and raw value ("" both = none).
	filterCol   string
	filterValue string
	gen         int
}

// detailKey names one table-structure read.
type detailKey struct {
	conn   *dbConn
	schema string
	table  string
	gen    int
}

// metaKey names one schema's extra-metadata fetch (sequences, routines).
type metaKey struct {
	conn   *dbConn
	schema string
	gen    int
}

// srcKey names one object-definition fetch (a trigger's, a routine's or a
// view's source text) for the tree's 查看源码 action.
type srcKey struct {
	conn   *dbConn
	kind   string // "trigger" | "routine" | "view"
	schema string
	name   string
	gen    int
}

// searchKey names one full-text search run across the loaded catalog.
type searchKey struct {
	conn   *dbConn
	term   string
	tables string // "schema\x00table\x00cols" entries joined with \x01 (comparable)
	limit  int
	gen    int
}

// kvScanKey names one keyspace page: the pattern, the SCAN cursor to resume
// from and how many keys to fill the page with.
type kvScanKey struct {
	conn    *dbConn
	pattern string
	cursor  uint64
	count   int
	gen     int
}

type kvScanOutcome struct {
	Cursor uint64
	Keys   []dbcore.RedisKeyEntry
}

// kvValueKey names one key's bounded value read.
type kvValueKey struct {
	conn *dbConn
	key  string
	gen  int
}

// kvAdminKey names one key-admin operation: delete / rename / ttl, with arg
// carrying the rename target or the TTL in seconds.
type kvAdminKey struct {
	conn *dbConn
	op   string
	key  string
	arg  string
	gen  int
}

// kvElemKey names one element-level operation on one key: overwrite a cell
// ("set"), remove one element ("delete"), or append a row ("append").
type kvElemKey struct {
	conn     *dbConn
	op       string
	key      string
	identity string // "key" | "field" | "index" | "member" | "id"
	id       string
	column   string // "value" | "score"
	value    string
	rowKind  string // append: the target key type ("set" | "stream")
	fields   string // append stream: "name=value, name=value"
	gen      int
}

// kvCmdEntry is one line of the command console's history: the command as
// typed and the raw reply (or error) it produced.
type kvCmdEntry struct {
	Cmd   string
	Reply string
	IsErr bool
}

// kvCmdKey names one raw Redis command execution.
type kvCmdKey struct {
	conn *dbConn
	cmd  string // the whole command line, tokenized on the worker
	gen  int
}

// kvCmdOutcome is what one command produced.
type kvCmdOutcome struct {
	Reply string
}

// tmplValue is one placeholder's value in the template dialog. A slice (not
// a map) because the dialog binds a text field to each value, and a map's
// index cannot be addressed.
type tmplValue struct {
	Name  string
	Value string
}

// chkKey names one CHECK-constraint statement to send.
type chkKey struct {
	conn *dbConn
	stmt string
	gen  int
}

// cmtKey names one comment statement to send.
type cmtKey struct {
	conn *dbConn
	stmt string
	gen  int
}

// monKey names one monitoring read: the connection to ask.
type monKey struct {
	conn *dbConn
	gen  int
}

// idxApplyKey names one index or foreign-key DDL to send to the server.
type idxApplyKey struct {
	conn *dbConn
	stmt string
	gen  int
}

// ddlKey names one whole-catalog DDL pass: the connection to read and the
// table list to walk (the pairs joined with "\x01" so the key stays
// comparable — an effect key must be).
type ddlKey struct {
	conn   *dbConn
	tables string
	gen    int
}

// cmpKey names one row-level data comparison: two live connections and the
// table to read on both, keyed by that table's primary key.
type cmpKey struct {
	left       *dbConn
	right      *dbConn
	schema     string
	leftTable  string
	rightTable string
	limit      int
	gen        int
}

// lockKey names one lock-list read for the active connection.
type lockKey struct {
	conn *dbConn
	gen  int
}

// batchKey names one batch column edit: the generated UPDATE statements, each
// with its own bound values, run on the connection in order. bound is the
// encodeBound payload (铁律二: values are parameters, never spliced text).
type batchKey struct {
	conn  *dbConn
	bound string
	gen   int
}

// batchOutcome reports how many UPDATE statements ran.
type batchOutcome struct {
	Count int
}

// sessKey names one session-list read for the active connection.
type sessKey struct {
	conn *dbConn
	gen  int
}

// sessKillKey names one session kill (the engine's kill statement).
type sessKillKey struct {
	conn *dbConn
	sql  string
	gen  int
}

// designApplyKey names one table-designer execution: the connection and the
// generated statements (joined with \x01 so the key stays comparable).
type designApplyKey struct {
	conn  *dbConn
	stmts string
	gen   int
}

// designApplyOutcome reports how many statements ran.
type designApplyOutcome struct {
	Count int
}

// planKey names one structured-plan run. explain wraps the first statement.
type planKey struct {
	conn *dbConn
	sql  string
	gen  int
}

// planOutcome carries the parsed tree plus the raw text fallback.
type planOutcome struct {
	Root   *planNode
	Raw    string
	Format string // "json" | "rows" | "xml" | "text"
	Err    string
}

// xferKey names one table-to-table transfer: the source connection/table and
// the destination connection/table. Pointers keep the key comparable.
type xferKey struct {
	src       *dbConn
	dst       *dbConn
	srcSchema string
	srcTable  string
	dstTable  string
	limit     int
	gen       int
}

// xferOutcome reports how many rows landed and whether the target table was
// created (the catalog then needs a reload).
type xferOutcome struct {
	Rows    int
	Created bool
}

// multiExportKey names one multi-table export run: the connection, the chosen
// tables (schema\x00table keys), the format, the output directory and the row
// bound each table is read to.
type multiExportKey struct {
	conn   *dbConn
	tables string // selected table keys joined with "\x01" (comparable)
	kind   string
	dir    string
	limit  int
	gen    int
}

// aiGenKey is one generation request. gen makes repeated identical questions
// distinct requests — the effect machinery keys on the whole struct, so a new
// press of "generate" must start a new run.
type aiGenKey struct {
	provider aiProviderKind
	base     string
	model    string
	apiKey   string
	question string // the user's words, for the history turn
	prompt   string // the question plus the catalog context actually sent
	gen      int
}

// multiExportOutcome reports how many files were written, how many rows were
// left out of them, and any partial error.
type multiExportOutcome struct {
	Files int
	// Dropped counts the tables whose rows did not all fit the bound. The
	// wizard names them: a file that is short without saying so is the
	// failure this field exists to prevent.
	Dropped []string
	Err     string
}

// importKey names one CSV import: the file, the target table and whether the
// file's first row is the header. The run parses, creates the table when it
// does not exist, and inserts in chunks inside one transaction.
// mapping (per source column → target column index, -1 = skip) overrides
// name matching; nil means match by name as before. The mapping rides in the
// key as JSON because a slice is not comparable and would break the keyed
// effect; armImport encodes it and the effect decodes it.
type importKey struct {
	conn    *dbConn
	schema  string
	path    string
	table   string
	header  bool
	gen     int
	mapping string // JSON-encoded []int; "" means name matching
}

// importTargetKey names one fetch of a target table's column list, used to
// build the import column-mapping UI.
type importTargetKey struct {
	conn   *dbConn
	schema string
	table  string
	gen    int
}

// importOutcome reports the run: how many rows landed, into what table.
type importOutcome struct {
	Rows  int
	Table string
}

// colsKey names one column-list fetch for one table: the navigator's lazy
// load, fired the first time a table branch opens (DBeaver's navigator asks
// the server on expansion, not during the catalog pass).
type colsKey struct {
	conn   *dbConn
	schema string
	table  string
	gen    int
}

// colsOutcome is a column-list fetch's payload: the table the columns belong
// to (the effect's result lands after the user may have opened another), and
// the columns themselves.
type colsOutcome struct {
	Schema     string
	Table      string
	Columns    []dbcore.ColumnInfo
	Indexes    []dbcore.IndexInfo
	Foreigns   []dbcore.ForeignKeyInfo
	Triggers   []dbcore.TriggerInfo
	Checks     []dbcore.CheckConstraintInfo
	Partitions []dbcore.PartitionInfo
}

// metaOutcome is one schema's extra metadata (sequences, routines), loaded
// on the schema's first expansion. Supported=false means the engine answered
// ErrNotSupported: the tree records the load and never asks again.
type metaOutcome struct {
	Schema    string
	Sequences []dbcore.SequenceInfo
	Routines  []dbcore.RoutineInfo
	EnumTypes []dbcore.EnumTypeInfo
	// The Oracle-family families; nil on engines without them.
	Packages  []dbcore.PackageInfo
	Jobs      []dbcore.JobInfo
	Synonyms  []dbcore.SynonymInfo
	Supported bool
}

// execOutcome is a script run's payload: every result set the script produced
// (one per statement with columns) and every message line. The UI shows the
// sets as result tabs; m.result is the active one.
type execOutcome struct {
	Views    []*resultView
	Messages []messageLine
	// consoleID routes the outcome back to the console that launched it.
	consoleID string
	// session carries a freshly opened Multi-mode session connection so the
	// UI thread (not the worker goroutine) attaches it to sqlConsole.
	session *dbConn
}

// txKey names one manual-transaction action (commit or rollback) on one
// connection. The op rides the key so a re-click with the same gen re-runs.
type txKey struct {
	conn *dbConn
	op   string // "commit" | "rollback"
	gen  int
}

// txOutcome carries the action's user-facing message ("" = silent success).
type txOutcome struct {
	Op      string
	Message string
}

// txProbeKey names one server-side transaction-state read-back on one
// connection. gen is a monotonic observation generation: a newer arm or an
// invalidate changes it so an earlier read-back is discarded.
type txProbeKey struct {
	conn *dbConn
	gen  uint64
}

// txProbeOutcome is one read-back result. reason is the probe's error text
// when the state is unknown (铁律二: unknown never shown as idle).
type txProbeOutcome struct {
	conn   *dbConn
	gen    uint64
	state  txState
	reason string
}
