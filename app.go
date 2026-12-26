package main

// app.go — the UI model, effect wiring, and the actions the page calls. The
// page is a pure function of the model; background work is ui.Effect (never a
// hand-started goroutine), and results land on the window thread through Take.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/sqlformat"
	"github.com/Ben-guanzhi/dbcore/sqltext"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// tabKind is which pane the right side shows.
type tabKind int

const (
	tabQuery tabKind = iota
	tabData
	tabStructure
	tabER
	tabPlan
	tabSearch
	tabScripts
	tabDiff
	tabSessions
	tabKV
	tabHistory
	tabAbout
)

var tabNames = []string{"SQL", tr("数据"), tr("结构"), tr("ER 图"), tr("计划"), tr("搜索"), tr("脚本"), tr("对比"), tr("会话"), tr("键"), tr("历史"), tr("关于")}

// detailTab is the structure pane's sub-tab: the object detail's sections are
// separated instead of stacked, so a wide index list never buries the DDL.
type detailTab int

const (
	detailColumns detailTab = iota
	detailIndexes
	detailForeigns
	detailTriggers
	detailChecks
	detailGrants
	detailDDL
)

var detailTabValues = []detailTab{detailColumns, detailIndexes, detailForeigns, detailTriggers, detailChecks, detailGrants, detailDDL}

func detailTabLabel(t detailTab) string {
	switch t {
	case detailColumns:
		return tr("属性")
	case detailIndexes:
		return tr("索引")
	case detailForeigns:
		return tr("外键")
	case detailTriggers:
		return tr("触发器")
	case detailChecks:
		return tr("约束")
	case detailGrants:
		return tr("授权")
	default:
		return "DDL"
	}
}

const browsePageSize = 200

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

// model is everything the window shows. The page reads it; clicks and bound
// controls write into it where they are declared.
type model struct {
	settings   settings
	profiles   []connProfile
	pluginErrs []string
	editIndex  int         // -1 = new profile
	editing    connProfile // the connection dialog's fields
	portText   string      // dialog port, edited as text
	editOpen   bool
	password   string // dialog password field (string-bound)
	// sshPassword is the dialog's SSH-bastion password (string-bound, stored
	// under "<name>:ssh" in the secret store).
	sshPassword string
	// sshPortText is the dialog's SSH port as typed ("" = default 22).
	sshPortText string
	// proxyPortText is the dialog's proxy port as typed ("" = 0, meaning
	// no port is set). The proxy has no conventional default port, so it
	// is required when the proxy is enabled.
	proxyPortText string
	// proxyPassword is the dialog's proxy password (string-bound; unlike the
	// SSH password it is not persisted, since proxies rarely need one).
	proxyPassword string
	dialogErr     string

	inv app.Invalidator
	gen int // bumped per request: re-runs an effect whose key fields repeat

	// connections: the live map plus which one the panes address. A new
	// connect adds; Disconnect drops the selected one.
	conns     map[string]*dbConn
	activeKey string // profiles are unique by name; "" = none
	// sessionScopes is the Stage 4 indirection layer: each SQL console's
	// session handle is registered here (window/console scope vs container).
	sessionScopes  *sessionRegistry
	nextSessionSeq int
	consoleExecRun func(context.Context, queryKey) (execOutcome, error)
	confirmConsole string // consoleID owning the pending write confirmation
	paramConsole   string // consoleID owning the pending named-parameter prompt

	schemas   []schemaNode
	schemaErr string

	// query pane
	query        ui.Field
	queryEditor  *text.Editor          // the editor behind query, for caret/selection
	sqlView      components.CodeEditor // GPU 语法高亮的只读 SQL 视图
	highlightSQL bool                  // 编辑器是否原地着色
	sqlMirror    bool                  // 是否另开只读高亮视图（对照用）
	// sqlFolded holds the headers whose fold is collapsed in the read-only
	// view. Keyed by header line: folding is a view concern and never changes
	// the editor's text or the statement that runs.
	sqlFolded map[int]bool

	// the find/replace bar (DBeaver's Ctrl+F) and the SQL templates.
	findOpen       bool
	findText       string
	findReplace    string
	findIgnoreCase bool
	findMatchIndex int
	findMsg        string

	// the error's place in the editor: which statement failed and where it
	// sits, so the editor can point at it.
	errLoc       errorLocation
	errLocSet    bool
	errStmtIndex int

	// the SQL template picker.
	tmplOpen   bool
	tmplIndex  int
	tmplValues []tmplValue
	tmplPicked int
	// tmplEditing is the template-editor sub-page: 0 = list, 1 = editor.
	tmplEditing    int
	tmplDraft      sqlTemplate
	tmplDraftIndex int // -1 = new, >=0 = the user template being edited
	tmplEditErr    string
	result         *resultView
	// results is every result set the last script produced; result is the
	// active one (results[resultIdx]). A script that runs several SELECTs
	// fills this, and the results pane shows a tab per set (DBeaver's
	// multi-result behavior).
	results      []*resultView
	resultIdx    int
	filter       string     // grid filter (lower-cased on read; "" = all rows)
	filteredRows [][]string // the filter's view, re-derived where the field is declared
	messages     []messageLine
	runErr       string
	running      bool
	// The statement in flight: what is running, since when, and on which
	// connection. The running-query panel shows them, so a long statement
	// says what it is instead of only spinning.
	runSQL     string
	runConn    string
	runStarted time.Time
	// runCancelled records that the user asked to stop: the panel says the
	// statement is being cancelled rather than pretending it stopped.
	runCancelled bool
	// runPurpose is read back from ExecContextFrom(ctx) inside the effect
	// worker, so the running-query panel reports the declared purpose of the
	// statement actually in flight rather than guessing from a model flag.
	runPurpose execPurpose
	// queryCancels holds the per-run cancel function of every in-flight user
	// statement and data-grid browse, keyed by its effect generation. Stage 3
	// separates the query channel from the metadata slot, so stopping a run
	// must cancel only that run — never the connection or a sibling console.
	queryCancels  map[int]queryCancelEntry
	queryCancelMu sync.Mutex
	history       *history
	histUp        int    // ↑ recall index into recent()
	historyConn   string // the history pane's connection filter ("" = all)
	historySearch string // the history pane's SQL text filter (substring)
	// historyViewVersion stamps the refresh the current historyConn produced,
	// so changing the filter re-derives the view even though the log did not
	// move.
	historyViewVersion uint64
	queryGrid          ui.TableState

	// SQL consoles: DBeaver's multi-tab editor. One console = one SQL text +
	// one tab strip entry; Ctrl+T opens another, Ctrl+Tab (and the strip)
	// switches. The bound Field is one control: switching consoles swaps the
	// text into it, so completion/history stay shared.
	consoles   []sqlConsole
	consoleIdx int

	// cellCol is the selected cell's column in the result grid (the row is
	// the TableState's selection). Keyboard left/right move it, a copy or
	// "use in filter" acts on it — DBeaver's cell semantics on a row grid.
	cellCol int

	// The browse grid's inline cell editor (the data tab's overlay): which
	// row/column is open and the text being edited.
	editCol      int
	editRow      int
	editValue    string
	editOpenCell bool

	// The connection dialog's 测试连接: an armed probe (the same openConnection
	// the real connect runs) whose outcome lands as a message in the dialog.
	testing       bool
	testGen       int
	testOk        string
	testConnKey   connectKey
	testConnState *ui.EffectState[*dbConn, connectKey]

	// fitColumns asks the next grid paint to size every column by its
	// content (the context menu's 调整列宽). One-shot: cleared when applied.
	fitColumns bool

	// hiddenCols are the result-grid columns the user hid (keyed by column
	// name, session-scoped — DBeaver's column chooser). When a new result
	// replaces the grid, the set is cleared in adopt.
	hiddenCols   map[string]bool
	showColsMenu bool // the column chooser popup

	// cellDetail shows the selected cell's full value in a panel under the
	// grid (DBeaver's value viewer for long text/JSON).
	cellDetail bool

	// transposed flips the result grid (rows ↔ columns), a view-only toggle
	// (DBeaver's "transpose result set"): the underlying result is unchanged.
	transposed bool

	// multiRows is the result grid's selected row set (DBeaver's Ctrl/Shift
	// click multi-select). TableState keeps one anchor; this set carries the
	// rest. Empty means "use the single TableState selection".
	multiRows    map[int]bool
	selectAnchor int // the last plain-clicked row, for Shift-range selection

	// pageSizeChoice is the data tab's page-size Select value (a string, for
	// the bound control); pageSizeOptions renders its choices.
	pageSizeChoice string

	// completion popup (Ctrl+Space in the editor)
	completeOpen bool
	completeList ui.ListState
	completeOpts []string
	// completeKinds is parallel to completeOpts: the category of each
	// candidate (table, column, alias, function, keyword), shown as a glyph.
	completeKinds []completionKind
	// completionMRU holds the recently-picked candidates, used as a tie-break
	// within each candidate kind. In memory only, per session.
	completeMRU *completionMRU
	// completeHints are the per-candidate type hints, parallel to
	// completeOpts: the popup shows them beside the names.
	completeHints []string
	// completeSelected is the highlighted row index, kept in the model so the
	// paint callback can draw it before the framework's ListState settles
	// (Select(0) after declaration is otherwise invisible in the same paint).
	completeSelected int
	completeWord     string // the prefix the popup replaces
	// completeBefore / completeAfter split the editor text at the caret when
	// the popup opened. A semantic completion replaces the word before the
	// caret and leaves the text after it alone, which is what makes
	// mid-statement completion safe.
	completeBefore string
	completeAfter  string

	// named parameters (:name): the prompt dialog's rows, the session's
	// remembered values, and the statement waiting for its values.
	paramOpen       bool
	paramRows       []paramRow
	paramValues     map[string]string
	paramPendingSQL string

	// data pane
	browseSchema string
	browseTable  string
	browsePage   int
	browseSort   *dbSort
	browseAfter  []afterValue
	// browseColFilter is the data tab's column filter (DBeaver's column
	// header filter): one column, one value, applied server-side.
	browseColFilter string
	browseColValue  string

	// The data tab's insert-row dialog (DBeaver's "add row"): one text per
	// browsed column, committed as a guarded INSERT, then the page refreshes.
	insertOpen  bool
	insertCols  []dbcore.ColumnInfo
	insertTexts []string
	insertErr   string

	// column picker for the browse grid: Viva's Table reports row clicks only,
	// so the cell actions (edit/copy/filter/view/batch) ask for the column via
	// this popover, then dispatch on the chosen one.
	colPickOpen bool
	colPickFor  string // "edit" | "copy" | "filter" | "view" | "batch"

	// batch column edit: set one value on every selected row.
	batchOpen     bool
	batchCol      string
	batchValue    string
	batchErr      string
	batchCount    int
	batchApplying bool

	batchKey batchKey
	batch    *ui.EffectState[batchOutcome, batchKey]

	// large-value viewer: one browse cell's full text (BLOB/CLOB/long text).
	cellViewerOpen bool
	cellViewerCol  string
	cellViewerText string
	// cellViewerBlob is the raw cell bytes, set when the cell was a BLOB.
	cellViewerBlob   []byte
	cellViewerIsBlob bool
	cellViewerHex    bool
	// cellViewerImage is a third view for a BLOB that is a PNG/JPEG: the
	// framework already has a bitmap control, so the decoded picture needs no
	// renderer changes.
	cellViewerImage    bool
	cellViewerBitmap   gfx.Bitmap
	cellViewerHasImage bool

	// foldersOpen tracks which navigator connection folders are expanded.
	foldersOpen map[string]bool

	// drag is the navigator's drag-and-drop state: a connection row dragged
	// onto a folder branch re-folders the profile (DBeaver's navigator drag).
	drag ui.DragState

	// lastBrowse remembers each connection's most recently browsed table
	// (the context menu's 打开数据), and pendingOpen re-opens it once the
	// connection's connect effect lands.
	lastBrowse  map[string]lastTable
	pendingOpen lastTable
	// deferredOpen is the pendingOpen promoted after its connect landed; the
	// catalog-load adopt consumes it (the tree needs the schema first).
	deferredOpen lastTable

	// themePtr/themeValue: the page paints through the pointer; flipping the
	// value in place switches light/dark (see newTestPage).
	themePtr   *gfx.Theme
	themeValue gfx.Theme

	// idTree is the identity tree the page names its elements in: the drag
	// callbacks decode a source id through it (nameOf). The model owns it so
	// the window thread's callbacks can read it without a page handle.
	idTree     *gfx.Tree
	browseData *resultView
	browseErr  string
	browsing   bool
	browseGrid ui.TableState

	// structure pane
	detailTable   string
	detail        *tableDetail
	detailErr     string
	detailLoading bool
	detailSubTab  detailTab // 属性/索引/外键/触发器/DDL 分离
	detailGrid1   ui.TableState

	// the index and foreign-key editor: a draft, its DDL preview, and the
	// confirmation before it is sent.
	idxOpen        bool
	idxMode        string // "index" | "fk"
	idxEdit        bool   // an existing object is being changed (not created)
	idxTarget      string // the index's or constraint's name
	idxDraft       indexDraft
	fkDraft        foreignKeyDraft
	idxColumnsText string
	fkLocalText    string
	fkRefText      string
	idxDDL         string
	idxErr         string
	idxPending     string // the object a delete is waiting for
	idxApplyKey    idxApplyKey
	idxApply       *ui.EffectState[int, idxApplyKey]

	// the CHECK-constraint editor: a draft, its statement, and the
	// confirmation before it is sent.
	chkOpen    bool
	chkDraft   checkDraft
	chkDDL     string
	chkErr     string
	chkPending string
	chkKey     chkKey
	chk        *ui.EffectState[int, chkKey]

	// table designer MVP: editable column drafts + live DDL preview.
	designOpen   bool
	designSchema string
	designTable  string
	designCols   []colDraft // the editable column rows (name/type/default)
	// createTable is the standalone new-table wizard's dialog state.
	createTableOpen    bool
	createTableName    string
	createTableCols    []colDraft
	createTableDDL     string
	createTableErr     string
	pendingCreateTable string
	designErr          string
	designDDL          string
	designChanged      bool
	designConfirm      bool // the inline "run this DDL?" confirmation
	designApplying     bool
	// ren* is the table-rename dialog state (schema change, two-step confirm).
	renOpen    bool
	renSchema  string
	renOld     string
	renNew     string
	renDDL     string
	renErr     string
	renConfirm bool
	// dp* is the driver-property editor (the profile's Params as rows).
	dpOpen  bool
	dpErr   string
	dpPairs []paramPair

	designApplyKey designApplyKey
	designApply    *ui.EffectState[designApplyOutcome, designApplyKey]

	// history pane — a cached display view, re-derived only when the log's
	// version moved (otherwise the pane re-derives 100 entries a frame).
	historyView    []historyEntry
	historyVersion uint64

	// connNamesCache — sorted live-connection names, re-derived when the
	// connection map changes. A Go map's iteration order is random, and the
	// connection picker would reshuffle between paints without this.
	connNamesCache []string

	// statusCache — the header's status line, re-derived in the adopt pass.
	statusCache string

	// browseTitleCache — the data pane's "schema·table" heading.
	browseTitleCache string

	// split states for the window's two dividers (dbstudio's arrangement:
	// a navigator on the left, an editor over the results on the right).
	// The positions are the initial sizes; Ratio keeps the arrangement across
	// a resize, so a user who drags the divider does not lose it.
	splitSide   ui.SplitterState
	splitEditor ui.SplitterState

	// object tree: the visible rows, what is open, the filter, and the
	// catalog version the rows were derived from.
	tree           treeState
	treeUI         ui.TreeState
	treeFilter     string
	catalogVersion uint64
	// catalogGeneration is the content-derived generation of the last loaded
	// catalog; comparing it with the fresh load tells us whether the schema
	// actually changed instead of blindly rebuilding on every refresh.
	catalogGeneration string
	lastTheme         *ui.Theme

	// export state (dialog keeps target path; the write runs on confirm)
	exportKind string // csv | json | sql | md | html | xml | xlsx
	// exportVisibleOnly writes only the grid's visible columns (the "选择列"
	// hiding applied); the default exports every source column.
	exportVisibleOnly bool
	exportPath        string
	exportErr         string
	exportOpen        bool
	// exportQueue runs the exports off the window thread; tasksOpen shows the
	// unified background task panel (queue + in-flight effect workers).
	exportQueue *exportQueue
	tasksOpen   bool

	// multi-table export wizard: pick several catalog tables, one format, one
	// output directory; the worker writes one file per table.
	multiOpen    bool
	multiDir     string
	multiKind    string
	multiSel     map[string]bool // key "schema\x00table" -> selected
	multiErr     string
	multiRunning bool
	multiDone    string
	// multiProgress counts tables finished in the multi-table export run.
	multiProgress taskProgress
	// multiDropped names the tables whose rows did not all fit the export's
	// bound. The wizard lists them: a short file that says nothing is the
	// failure this field exists to prevent.
	multiDropped []string
	// rowTints marks data-grid rows with a background colour (DBeaver's
	// row colouring). Keyed by the row's position in the current browse page.
	rowTints map[int]gfx.Color
	// exportNote records that a single-result export inherited the grid's
	// display bound, so a test and the dialog can state it.
	exportNote string

	// last connect failure (the toast shows it; this keeps it inspectable)
	connectErr string

	// confirm fields (write-guard dialog)
	confirmQuestion string
	confirmStmts    string
	// confirmBound carries the parameterized payload (encodeBound) when the
	// confirmation is for a grid DML write: the dialog shows confirmStmts (the
	// filled display) but the confirmed run executes confirmBound, so a value
	// never rides the executed text. "" means the editor's text-only confirm.
	confirmBound string
	confirmOpen  bool
	// history recall state. execRecorder holds user statements between arming
	// an effect and its result landing, keyed by execution purpose.
	lastExecutedSQL string
	execRecorder    execRecorder
	tabDetailTable  string

	// export menu open flag (the anchor is the button box, declared in-page)
	exportMenu bool
	favMenu    bool
	// mockOpen is the mock data generator's dialog; its fields are the
	// dialog's transient Select/TextField state.
	mockOpen      bool
	mockRows      string
	mockNullRatio string
	mockSeed      string
	// pendingDestructive holds the label of the destructive maintenance
	// action awaiting its second click (the two-step guard).
	pendingDestructive string
	// outlineOpen is the SQL editor's outline strip (the script's statement
	// chips); hidden until asked for, like the find bar.
	outlineOpen bool
	// planCmp is the plan comparison dialog: two statements, two plans, one
	// aligned report.
	planCmpOpen   bool
	planCmp       planCmpState
	planCmpKey    planCmpKey
	planCmpOut    planCmpOutcome
	planCmpEffect *ui.EffectState[planCmpOutcome, planCmpKey]
	// vqb is the visual query builder's dialog state.
	vqbOpenDlg bool
	vqb        vqbState
	vqbPreview string
	// vqbCanvasMode shows the canvas instead of the form. Both edit the same
	// state, so the SQL they produce is always the same.
	vqbCanvasMode bool
	// aiKeyInput is the API key the user is typing (never persisted in the
	// settings file — it goes to the OS secret store).
	aiKeyInput string
	// ai is the local AI assistant's dialog state (question in, SQL out).
	aiOpenDlg  bool
	aiQuestion string
	aiSQL      string
	aiErr      string
	aiBusy     bool
	// aiGen runs the model off the window thread: a cloud model can take
	// tens of seconds, and a frozen window cannot cancel the request.
	aiGen    *ui.EffectState[aiGenerateResult, aiGenKey]
	aiGenKey aiGenKey
	aiGenSeq int
	aiRaw    string // the model's unextracted answer, for review and copy
	// aiHist holds the session's question/answer turns so the assistant is a
	// conversation rather than a scratchpad: follow-ups, retry and replay.
	aiHist *aiHistory
	// aiHistStack holds the conversations a fork was taken from, so branching
	// is reversible (Navicat's forking keeps the original thread).
	aiHistStack []*aiHistory
	// aiTotalUsage accumulates the tokens the providers billed this session.
	aiTotalUsage aiUsage
	// aiTarget binds the conversation to the namespace where it started, and
	// aiLastRefs are the tables explicitly @-mentioned in the last prompt.
	aiTarget   aiTarget
	aiLastRefs []string
	// aiInstructions are the user's global rules injected into every AI
	// generation (DBX's "global instructions"). Session-scoped, like the
	// conversation: not a setting to persist.
	aiInstructions string
	// aiAudit is the in-memory log of requests actually sent, and aiPending
	// is a generation awaiting the first-use consent confirmation.
	aiAudit   *aiAudit
	aiPending *aiGenKey
	// aiConsentText is what the first-use dialog will show.
	aiConsentText string
	aiAuditOpen   bool
	// aiFixKind / aiFixSQL / aiFixNote carry an explain-or-fix request and its
	// answer: the fixed statement is what the user can apply.
	aiFixKind aiFixKind
	aiFixSQL  string
	aiFixNote string
	// aiCommandPending is the @ai directive awaiting its answer: the landing
	// handler rewrites that line instead of showing a dialog.
	aiCommandPending *aiCommand
	// aiCompare is the current side-by-side comparison, and aiCompareOpen
	// shows its panel.
	aiCompare     *aiCompare
	aiCompareOpen bool
	aiCompareSeq  int
	// aiCompareQueue is the models still to ask, and aiCompareGen/Question
	// pin the comparison so a mid-flight edit cannot change it.
	aiCompareQueue    []aiModelTarget
	aiCompareGen      int
	aiCompareQuestion string
	aiCompareSchema   string
	// aiCompareActive marks a comparison in flight: the generation landing
	// belongs to it rather than to the single-answer panel.
	aiCompareActive bool
	// editorSeen/editorSnapInit track the editor text across paints, so the
	// autocompletion can tell an edit from a repaint without depending on the
	// framework's Changed (which a paint settles before the caller reads it).
	editorSeen     string
	editorSnapInit bool
	// connDBsOpen / connDBs cache the per-connection database lists the
	// navigator shows under each connection, so one profile reaches every
	// database on the server.
	connDBsOpen  map[string]bool
	connDBs      map[string]*connDatabases
	connDBsState *ui.EffectState[[]string, connDBsKey]
	connDBsKey   connDBsKey
	connDBsGen   int

	xferOpen     bool
	xferDstConn  string
	xferDstTable string
	xferRunning  bool
	xferErr      string
	xferSrcName  string // the source connection's name, for the summary line
	xferProgress taskProgress

	xferKey xferKey
	xfer    *ui.EffectState[xferOutcome, xferKey]

	// The whole-database sync wizard: source connection, target, the ticked
	// tables, and the per-table report of the last run.
	syncOpen      bool
	syncSrcName   string
	syncDstConn   string
	syncSel       map[string]bool
	syncRows      int
	syncErr       string
	syncRunning   bool
	syncProgress  taskProgress
	syncResult    syncOutcome
	syncConfirmed bool
	syncKey       syncKey
	syncState     *ui.EffectState[syncOutcome, syncKey]

	multiKey multiExportKey
	multi    *ui.EffectState[multiExportOutcome, multiExportKey]

	planKey     planKey
	planOutcome planOutcome
	plan        *ui.EffectState[planOutcome, planKey]

	searchKey searchKey
	search    *ui.EffectState[searchResult, searchKey]

	erZoom float32 // ER 图缩放（1 = 原始逻辑尺寸）
	// erForce asks the ER diagram for a force-directed layout instead of
	// the default grid. The switch keeps the computed positions for the
	// current catalog; a layout is deterministic, so the re-computation is
	// only a few milliseconds even for hundreds of tables.
	erForce bool
	// erForceCache is the layout computed for one catalog snapshot; it is
	// invalidated when the entity/edge counts change.
	erForceCache   []erEntity
	erForceCacheID struct{ n, e int }

	// the ER diagram's SVG export.
	erExportPath string
	erExportKind string // "svg" (default) or "png"
	erExportErr  string

	// preferences dialog (Phase 0): transient Select/Checkbox state.
	prefOpen     bool
	prefLang     string
	prefPageSize string
	// prefDensity is the preferences dialog's UI size choice.
	prefDensity string
	// prefFont is the editor font choice in the preferences dialog.
	prefFont string
	// prefExportCap is the preferences dialog's export row bound choice.
	prefExportCap  string
	prefGuard      string
	prefEngine     string
	prefPluginPath string
	// prefBindAction is the action whose chord is being recorded in the
	// preferences dialog; empty means no capture is pending.
	prefBindAction string

	// virtual foreign keys (P2-12): user-defined logical relationships.
	vFks       []virtualFK
	vFKOpen    bool
	vFKErr     string
	vFKForm    virtualFK // the add dialog's fields
	vFKCols    string    // raw comma-separated column inputs
	vFKRefCols string

	// full-text search (P2-13)
	searchTerm    string
	searchResult  searchResult
	searchRunning bool
	searchErr     string
	searchGrid    ui.TableState

	// script/project manager (P2-15): named SQL scripts stored on disk.
	scripts       []sqlScript
	scriptActive  string // currently open script name ("" = none)
	scriptText    string // the open script's buffer
	scriptNewName string // name field for save-as
	scriptErr     string
	scriptList    ui.ListState

	// schema comparison (P2-16): compare the live catalog against a cached one.
	diffLeftName  string
	diffRightName string
	diffResult    schemaDiff
	diffErr       string
	diffGrid      ui.TableState

	// row-level data comparison (Phase 2/3): two live connections, same-named
	// table, keyed by primary key.
	diffMode      string // "struct" (default) | "data"
	cmpTargetConn string
	cmpTable      string
	cmpRunning    bool
	cmpErr        string
	cmpGrid       ui.TableState
	rowDiffReport rowDiffReport

	// whole-catalog DDL dump (Phase 3): one background pass reads every
	// table's CREATE statement and assembles a script.
	ddlRunning bool
	ddlErr     string
	ddlScript  ddlScript
	ddlKey     ddlKey
	ddl        *ui.EffectState[ddlScript, ddlKey]

	// migration script: the structure diff turned into ALTER statements.
	migScript migrationScript
	migOpen   bool

	// the monitoring panel: the server's own counters, read on demand.
	monLoading bool
	monErr     string
	monVars    []dbcore.ServerVariable
	monFilter  string
	monConn    string
	monKey     monKey
	mon        *ui.EffectState[[]dbcore.ServerVariable, monKey]

	// the object-comment editor: a target, the text, and the statement.
	cmtOpen   bool
	cmtTarget commentTarget
	cmtText   string
	cmtErr    string
	cmtDDL    string
	// pendingCommentColumn is the column whose comment is being edited: the
	// row's button names it before the dialog opens.
	pendingCommentColumn string
	cmtKey               cmtKey
	cmt                  *ui.EffectState[int, cmtKey]

	cmpKey cmpKey
	cmp    *ui.EffectState[rowDiffReport, cmpKey]

	// session manager (Phase 4): list and kill other sessions on the live
	// connection, per engine. Two-step kill: 结束 arms, 确认结束 fires.
	// sessMode switches the tab between 会话 and 锁 views.
	sessRows        []sessionInfo
	sessErr         string
	sessLoading     bool
	sessKillPending string
	sessMode        string // "sessions" (default) | "locks"

	lockRows    []lockInfo
	lockLoading bool

	sessKey     sessKey
	sessList    *ui.EffectState[[]sessionInfo, sessKey]
	sessKillKey sessKillKey
	sessKill    *ui.EffectState[string, sessKillKey]

	lockKey  lockKey
	lockList *ui.EffectState[[]lockInfo, lockKey]

	// The database browser: list the databases the server hosts and open one
	// as a connection of its own.
	dbListOpen    bool
	dbListLoading bool
	dbListErr     string
	dbListItems   []databaseInfo
	dbListSrc     string
	dbListKey     dbKey
	dbListState   *ui.EffectState[[]databaseInfo, dbKey]

	// The plugin manager: read a catalog, download a build, register it.
	plugOpen       bool
	plugLoading    bool
	plugErr        string
	plugEntries    []catalogEntry
	plugInstalling string
	plugCatKey     plugCatKey
	plugCat        *ui.EffectState[catalogLanding, plugCatKey]
	plugDlKey      plugDlKey
	plugDl         *ui.EffectState[string, plugDlKey]

	// T5.1：market 目录里的扩展（kind=extension）条目——不下载，随宿主编译，
	// 市场界面对它们做展示：版本历史 + 权限。它们与 plugEntries（可下载的
	// plugin 条目）来自同一份目录文档，走各自的 effect（插件列表要按平台过滤，
	// 扩展列表不过滤——扩展在哪跑取决于宿主构建）。
	plugExts       []catalogComponent
	plugExtDetail  int // 展开查看详情的扩展下标；-1 = 无
	plugExtLoading bool
	// 市场专项：窗口线程抓取的安装信任策略快照（兼容窗口 + 信任根）。
	// 这里只用于展示；下载 effect 用的是 plugDlKey 里的副本，worker 不回读模型。
	plugTrust *pluginTrust

	// KV (Redis) browser: pattern-driven SCAN pages, one selected key's value,
	// and the key admin ops (delete/rename/TTL).
	kvPattern       string
	kvCursor        uint64 // the cursor the current page was read from
	kvNextCursor    uint64 // the cursor the next page continues from; 0 = exhausted
	kvPrevCursor    []uint64
	kvKeys          []dbcore.RedisKeyEntry
	kvSel           string
	kvValue         dbcore.BoundedRedisValue
	kvErr           string
	kvLoading       bool
	kvValueLoading  bool
	kvDeletePending string
	kvSelKind       dbcore.RedisKeyType // the selected key's type (drives element ops)

	// element-level editing: one dialog serves edit/add per key type, and the
	// delete takes a two-step confirm per row.
	kvElemOpen          bool
	kvElemOp            string // "edit" | "add"
	kvElemID            string // field name / index / member / stream id
	kvElemValue         string // the writable value or score
	kvElemFields        string // stream append: "name=value, name=value"
	kvElemErr           string
	kvElemApplying      bool
	kvElemDeletePending string

	kvElemKey kvElemKey
	kvElem    *ui.EffectState[string, kvElemKey]

	// 命令控制台：执行任意 Redis 命令并保留历史。
	kvCmdInput   string
	kvCmdRunning bool
	kvCmdErr     string
	kvCmdHistory []kvCmdEntry
	kvCmdKey     kvCmdKey
	kvCmd        *ui.EffectState[kvCmdOutcome, kvCmdKey]
	kvRenameOpen bool
	kvRenameText string
	kvTTLOpen    bool
	kvTTLText    string
	kvGrid       ui.TableState

	kvScanKey    kvScanKey
	kvScan       *ui.EffectState[kvScanOutcome, kvScanKey]
	kvValueKey   kvValueKey
	kvValueState *ui.EffectState[dbcore.BoundedRedisValue, kvValueKey]
	kvAdminKey   kvAdminKey
	kvAdminState *ui.EffectState[string, kvAdminKey]

	tab   tabKind
	toast ui.Toaster

	// effect keys (what the next declared run will be)
	connectKey  connectKey
	loadKey     loadKey
	qKey        queryKey
	bKey        browseKey
	dKey        detailKey
	cKey        colsKey
	mKey        metaKey
	sKey        srcKey
	iKey        importKey
	txKey       txKey
	colsLoading bool
	treeErr     string

	// The CSV import dialog (DBeaver's import): the file's parsed preview,
	// the target table and the header switch. The run is an effect; the
	// dialog stays open (with the spinner) until it lands.
	importOpen     bool
	importing      bool
	importProgress taskProgress
	importPath     string
	importTable    string
	importHeader   bool
	importCols     []string // source columns from the parsed file
	importRows     int
	importErr      string

	// importTargetCols are the target table's existing column names (fetched
	// async when the target table is set). importMapping maps each source
	// column index to a target column index (-1 = skip). Nil/empty means
	// name matching as before.
	importTargetCols []string
	importMapSel     []string // per source column dropdown value ("" = match by name)
	iTargetKey       importTargetKey

	// effects (declared once with the model)
	connect      *ui.EffectState[*dbConn, connectKey]
	load         *ui.EffectState[[]schemaNode, loadKey]
	exec         *ui.EffectState[execOutcome, queryKey]
	browse       *ui.EffectState[*resultView, browseKey]
	struct_      *ui.EffectState[*tableDetail, detailKey]
	cols         *ui.EffectState[colsOutcome, colsKey]
	meta         *ui.EffectState[metaOutcome, metaKey]
	src          *ui.EffectState[string, srcKey]
	imp          *ui.EffectState[importOutcome, importKey]
	tx           *ui.EffectState[txOutcome, txKey]
	importTarget *ui.EffectState[[]string, importTargetKey]

	// manualCommit mirrors the active connection's mode for the effect
	// plumbing; the toolbar reads the connection directly (per-connection
	// mode, DBeaver's semantics). txMsg carries the last action's note.
	manualCommit bool
	txMsg        string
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

// sqlConsole is one editor tab: its text and the scroll the editor had.
type sqlConsole struct {
	Text string

	// Stage 4 session binding:
	//   pinnedTo      connection container (profile name) this console's
	//                 dedicated session belongs to ("" = unpinned, follows
	//                 the active connection);
	//   sessionMode   "multi" (independent session per console, default) or
	//                 "single" (share the connection container's dbConn);
	//   sessionConn   the independent dbConn when in Multi mode (nil until
	//                 opened, or when Single mode is active);
	//   exec / execKey / result(s) / running / runErr / messages are the
	//                 console's own execution channel and result set, so two
	//                 consoles never overwrite each other's results.
	pinnedTo    string
	sessionMode string
	sessionConn *dbConn
	sessionID   string
	exec        *ui.EffectState[execOutcome, queryKey]
	execKey     queryKey
	running     bool
	cancelled   bool
	result      *resultView
	results     []*resultView
	resultIdx   int
	messages    []messageLine
	runErr      string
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

// dbSort and afterValue are tiny value holders the browse effect key needs
// (comparable, copied on the window thread).
type dbSort struct {
	Col  string
	Desc bool
}

type afterValue struct {
	Kind  int64
	I     int64
	F     float64
	S     string
	T     int64 // unix nano
	IsNul bool
}

func newModel() *model {
	dir, _ := profileDir()
	staleTemp()
	// The saved settings drive the language, the plugin paths and everything
	// else; load them once here.
	st := loadSettings()
	// The UI language is process-wide; apply the saved choice before the first
	// paint. An unknown code falls back to the source language (Chinese).
	if st.Language != "" {
		setLanguage(st.Language)
	}
	m := &model{
		profiles:      loadProfiles(),
		editing:       connProfile{Kind: builtInKind},
		editIndex:     -1,
		settings:      st,
		conns:         map[string]*dbConn{},
		sessionScopes: newSessionRegistry(),
		pluginErrs:    plugins.loadWith(st.PluginPaths),
		history:       newHistory(dir),
		paramValues:   map[string]string{},
		vFks:          loadVirtualFKs(),
		// The export queue runs off the window thread, so a large export does
		// not freeze the UI.
		exportQueue: newExportQueue(),
		// Completions the user actually picks float to the top of their kind.
		completeMRU: newCompletionMRU(20),
		aiHist:      newAIHistory(20),
		aiAudit:     newAIAudit(20),
	}
	// The export queue wakes the window when a task starts or finishes so the
	// task panel repaints while it is open.
	m.exportQueue.onChange = m.requestRepaint
	// The user's SQL snippets join the built-ins before the first paint, so
	// both the picker and the prefix expansion at the caret see them.
	m.refreshTemplates()
	// The window's initial arrangement: a 240px navigator, an editor that
	// takes a third of the workbench. Ratio keeps it across a resize.
	m.splitSide.Pos = 240
	m.splitSide.Ratio = 0.2
	m.splitEditor.Pos = 220
	m.splitEditor.Ratio = 0.32
	// The tree describes its own rows (Viva requires Node); the model keeps
	// the structure, so the tree can be rebuilt when the catalog changes.
	m.treeUI.Node = m.treeNode
	m.treeUI.Indent = 14
	m.treeUI.RowHeight = 24
	// The page-size Select starts at the current (or default) page size.
	m.pageSizeChoice = strconv.Itoa(m.pageSize())
	// One console to start with (DBeaver opens "SQL1"); Ctrl+T adds more.
	// A persisted editor session replaces the empty console with the last
	// run's tabs and active one.
	m.consoles = []sqlConsole{m.newConsoleState("")}
	// The editor behind the query field: binding it gives the model the
	// caret and the selection, which the find bar and the templates need.
	m.queryEditor = text.NewEditor("")
	m.query.Bind(m.queryEditor)
	// The editor paints its own rows, with the SQL coloured in place: the
	// framework asks for each row and the runs are laid out on its grid.
	m.query.PaintLine = m.sqlEditorPaintLine
	// The editor's code mode: a new line keeps the indent of the line above,
	// brackets pair themselves, and Tab indents.
	m.enableSQLCodeMode()
	if saved := m.settings.EditorSession.Texts; len(saved) > 0 {
		m.consoles = make([]sqlConsole, len(saved))
		for i, text := range saved {
			m.consoles[i] = m.newConsoleState(text)
		}
		m.consoleIdx = m.settings.EditorSession.Active
		if m.consoleIdx < 0 || m.consoleIdx >= len(m.consoles) {
			m.consoleIdx = 0
		}
		// The Field starts empty; seed it with the restored active console.
		m.setEditorText(m.consoles[m.consoleIdx].Text)
	}
	m.history.load()
	// The highlight view's default comes from settings (the toolbar still
	// flips it per session).
	m.highlightSQL = m.settings.HighlightDefault
	// The editor's colouring follows the setting: with it on, the rows are
	// painted with the SQL's own colours.
	m.applyHighlightSetting()
	// Every run reads only its key: values captured on the window thread.
	// Each run is wrapped in a panic guard: a plugin or driver panic happens
	// in the effect's own goroutine, where Viva cannot catch it — an uncaught
	// panic there kills the whole process (the reported "闪退"). Turning it
	// into an error keeps the window alive and leaves a log trace.
	m.connect = ui.NewEffectKeyed(func(ctx context.Context, k connectKey) (c *dbConn, err error) {
		defer guardEffect("connect", &err)
		return openConnection(ctx, k.profile, k.password, k.sshPassword, k.proxyPassword)
	})
	m.load = ui.NewEffectKeyed(func(ctx context.Context, k loadKey) (s []schemaNode, err error) {
		defer guardEffect("catalog", &err)
		return k.conn.listSchemas(WithExecContext(ctx, appExec(purposeCatalog)))
	})
	runQueryFn := func(ctx context.Context, k queryKey) (o execOutcome, err error) {
		defer guardEffect("query", &err)
		ctx = WithExecContext(ctx, k.ec)
		// First runtime consumer of ExecContextFrom: report what kind of
		// statement is actually in flight (user query vs internal import…).
		m.setRunPurpose(ExecContextFrom(ctx).Purpose)
		// Register this run's cancel under its generation so cancelQuery can
		// abort the exact in-flight statement without touching the connection
		// scope (which would also abort a sibling query or a catalog read).
		runCtx, unregister := m.registerCancel(ctx, k.gen, queryCancelEntry{
			ConsoleID: k.consoleID, Kind: "query",
		})
		defer unregister()
		ctx = runCtx
		o.consoleID = k.consoleID
		conn := k.conn
		if k.openSession {
			// Multi-mode console opening its own independent session:
			// never block the UI thread on the login handshake.
			c, serr := openSessionConn(ctx, conn)
			if serr != nil {
				return o, serr
			}
			defer func() {
				if o.session == nil {
					c.Close() // failed/cancelled run: don't leak the session
				}
			}()
			o.session = c
			conn = c
		}
		if k.explain {
			// The plan path: wrap in the engine's EXPLAIN, then run that.
			view, err := conn.explain(ctx, k.sql)
			if view != nil && view.Note == "" {
				view.Note = "执行计划"
			}
			var views []*resultView
			if view != nil {
				views = append(views, view)
			}
			return execOutcome{Views: views, consoleID: k.consoleID, session: o.session}, err
		}
		if k.params != "" {
			// Named parameters: bind, never splice. Each statement rewrites
			// its own :name tokens and carries its own argument order.
			views, msgs, err := conn.runScriptParams(ctx, k.sql, decodeParamValues(k.params))
			return execOutcome{Views: views, Messages: msgs, consoleID: k.consoleID, session: o.session}, err
		}
		if k.bound != "" {
			// The grid's row-level DML: statements built together with their
			// values, executed as parameters (铁律二). The sql field is only
			// the display form; nothing user-typed is spliced in here.
			views, msgs, err := conn.runScriptBound(ctx, decodeBound(k.bound))
			return execOutcome{Views: views, Messages: msgs, consoleID: k.consoleID, session: o.session}, err
		}
		views, msgs, err := conn.runScriptViews(ctx, k.sql)
		return execOutcome{Views: views, Messages: msgs, consoleID: k.consoleID, session: o.session}, err
	}
	m.exec = ui.NewEffectKeyed(runQueryFn)
	m.consoleExecRun = runQueryFn
	m.browse = ui.NewEffectKeyed(func(ctx context.Context, k browseKey) (v *resultView, err error) {
		defer guardEffect("browse", &err)
		ctx = WithExecContext(ctx, appExec(purposeBrowse))
		m.setRunPurpose(ExecContextFrom(ctx).Purpose)
		browseCtx, unregister := m.registerCancel(ctx, k.gen, queryCancelEntry{Kind: "browse"})
		defer unregister()
		ctx = browseCtx
		var sort *dbSort
		var after []afterValue
		if k.sortCol != "" {
			sort = &dbSort{Col: k.sortCol, Desc: k.sortDesc}
			after = m.browseAfter
		}
		var filters []dbcore.FilterExpr
		if k.filterCol != "" && k.filterValue != "" {
			// One column, one LIKE: the value the user typed matches as a
			// substring (DBeaver's column filter semantics). The kernel
			// renders and parameterizes it per dialect.
			filters = []dbcore.FilterExpr{{
				Column: k.filterCol,
				Op:     dbcore.FilterLike,
				Value:  dbcore.ValueOf(k.filterValue),
			}}
		}
		return k.conn.browseRows(ctx, k.schema, k.table, k.page, k.pageSize, sort, after, filters)
	})
	m.struct_ = ui.NewEffectKeyed(func(ctx context.Context, k detailKey) (d *tableDetail, err error) {
		defer guardEffect("describe", &err)
		return k.conn.describeTable(WithExecContext(ctx, appExec(purposeCatalog)), k.schema, k.table)
	})
	m.cols = ui.NewEffectKeyed(func(ctx context.Context, k colsKey) (o colsOutcome, err error) {
		defer guardEffect("columns", &err)
		d, err := k.conn.describeTable(WithExecContext(ctx, appExec(purposeCatalog)), k.schema, k.table)
		if d != nil {
			// The whole lazy fetch travels together: the tree's index,
			// foreign-key and trigger groups ride the same expansion as
			// the columns (one round trip, one expansion).
			return colsOutcome{
				Schema: k.schema, Table: k.table, Columns: d.Columns,
				Indexes: d.Indexes, Foreigns: d.Foreigns, Triggers: d.Triggers,
				Checks: d.Checks, Partitions: d.Partitions,
			}, err
		}
		return o, err
	})
	// The manual transaction's commit/rollback: a network round trip, so it
	// rides an effect like every other statement. The outcome is a message,
	// not a result set — the status bar's transaction state reads the
	// connection directly.
	m.tx = ui.NewEffectKeyed(func(ctx context.Context, k txKey) (o txOutcome, err error) {
		defer guardEffect("tx", &err)
		ctx = WithExecContext(ctx, appExec(purposeTx))
		if k.op == "commit" {
			err = k.conn.CommitManualTx(ctx)
		} else {
			err = k.conn.RollbackManualTx(ctx)
		}
		return o, err
	})
	m.importTarget = ui.NewEffectKeyed(func(ctx context.Context, k importTargetKey) (o []string, err error) {
		defer guardEffect("importTargetCols", &err)
		cols, exists := k.conn.tableColumns(ctx, k.schema, k.table)
		if !exists {
			return nil, nil // table does not exist yet: mapping not needed
		}
		names := make([]string, 0, len(cols))
		for _, col := range cols {
			names = append(names, col.Name)
		}
		return names, nil
	})
	// One schema's extra metadata: sequences and routines, in one pass. An
	// engine without the concept answers ErrNotSupported — recorded as
	// Supported=false, so the tree hides the groups and never re-asks.
	m.meta = ui.NewEffectKeyed(func(ctx context.Context, k metaKey) (o metaOutcome, err error) {
		defer guardEffect("meta", &err)
		seqs, seqErr := k.conn.listSequences(ctx, k.schema)
		routines, routineErr := k.conn.listRoutines(ctx, k.schema)
		enums, enumErr := k.conn.listEnumTypes(ctx, k.schema)
		// The Oracle-family families: each answers ErrNotSupported on the
		// engines that do not have it, which is not an error — the tree just
		// shows no such group.
		pkgs, pkgErr := k.conn.listPackages(ctx, k.schema)
		jobs, jobErr := k.conn.listJobs(ctx, k.schema)
		syns, synErr := k.conn.listSynonyms(ctx, k.schema)
		notSupported := func(e error) bool {
			var de *dbcore.Error
			return errors.As(e, &de) && de.Code == dbcore.ErrCodeNotSupported
		}
		if notSupported(seqErr) && notSupported(routineErr) && notSupported(enumErr) &&
			notSupported(pkgErr) && notSupported(jobErr) && notSupported(synErr) {
			return metaOutcome{Schema: k.schema, Supported: false}, nil
		}
		// A real failure from the shared families is fatal for the pass; the
		// Oracle-family errors only lose their own group, because an engine
		// that reports sequences fine may still be unable to read jobs.
		for _, e := range []error{seqErr, routineErr, enumErr} {
			if e != nil && !notSupported(e) {
				return o, e
			}
		}
		if pkgErr != nil && !notSupported(pkgErr) {
			pkgs = nil
		}
		if jobErr != nil && !notSupported(jobErr) {
			jobs = nil
		}
		if synErr != nil && !notSupported(synErr) {
			syns = nil
		}
		return metaOutcome{
			Schema: k.schema, Sequences: seqs, Routines: routines, EnumTypes: enums,
			Packages: pkgs, Jobs: jobs, Synonyms: syns, Supported: true,
		}, nil
	})
	// One object's source text (trigger/routine/view DDL), fetched for the
	// tree's 查看源码. The result lands in a NEW console (adopt), leaving the
	// console being typed into alone.
	m.src = ui.NewEffectKeyed(func(ctx context.Context, k srcKey) (s string, err error) {
		defer guardEffect("source", &err)
		switch k.kind {
		case "trigger":
			return k.conn.triggerDefinition(ctx, k.schema, k.name)
		case "routine":
			return k.conn.routineDefinition(ctx, k.schema, k.name)
		case "package":
			return k.conn.packageDefinition(ctx, k.schema, k.name)
		default:
			return k.conn.viewDefinition(ctx, k.schema, k.name)
		}
	})
	// The data import (CSV / XLSX / JSON / XML by extension): parse the file,
	// create the table when absent, insert in chunks — all inside ONE
	// transaction, so a failed import leaves the table exactly as it was
	// (DBeaver's import is atomic; a half-imported file is worse than an error).
	m.imp = ui.NewEffectKeyed(func(ctx context.Context, k importKey) (o importOutcome, err error) {
		defer guardEffect("import", &err)
		ctx = WithExecContext(withTaskProgress(ctx, &m.importProgress), appExec(purposeImport))
		rows, headers, err := parseImportFile(k.path, k.header)
		if err != nil {
			return o, err
		}
		if len(rows) == 0 {
			return o, errors.New(tr("文件没有数据行"))
		}
		setProgressTotal(ctx, len(rows))
		mapping := decodeIntList(k.mapping)
		inserted, _, err := k.conn.transferRows(ctx, k.table, headers, rows, mapping)
		if err != nil {
			return o, err
		}
		return importOutcome{Rows: inserted, Table: k.table}, nil
	})
	// The KV browser's three surfaces: keyspace pages, one key's bounded
	// value, and the key admin operations (delete/rename/TTL).
	m.kvScan = ui.NewEffectKeyed(func(ctx context.Context, k kvScanKey) (o kvScanOutcome, err error) {
		defer guardEffect("kvscan", &err)
		page, err := k.conn.kvScanPage(ctx, k.pattern, k.cursor, k.count)
		if err != nil {
			return o, err
		}
		return kvScanOutcome{Cursor: page.Cursor, Keys: page.Keys}, nil
	})
	m.kvValueState = ui.NewEffectKeyed(func(ctx context.Context, k kvValueKey) (v dbcore.BoundedRedisValue, err error) {
		defer guardEffect("kvvalue", &err)
		return k.conn.kvValue(ctx, k.key, dbcore.RedisValueLimit{MaxStringBytes: 256 << 10, MaxEntries: 1000})
	})
	m.kvAdminState = ui.NewEffectKeyed(func(ctx context.Context, k kvAdminKey) (s string, err error) {
		defer guardEffect("kvadmin", &err)
		if err := k.conn.refuseKVWriteOnReadOnly(); err != nil {
			return "", err
		}
		ka, err := k.conn.kvAdmin(ctx)
		if err != nil {
			return "", err
		}
		switch k.op {
		case "delete":
			err = ka.DeleteKeys(ctx, k.key)
		case "rename":
			err = ka.RenameKey(ctx, k.key, k.arg)
		case "ttl":
			n, perr := strconv.Atoi(k.arg)
			if perr != nil {
				return "", errors.New(tr("TTL 必须是整数秒"))
			}
			err = ka.SetTTL(ctx, k.key, time.Duration(n)*time.Second) // <=0 = 持久化
		default:
			return "", fmt.Errorf("unknown kv op %q", k.op)
		}
		if err != nil {
			return "", err
		}
		return k.op, nil
	})
	// The element-level operations: overwrite / delete / append through the
	// kernel's capability interfaces; the stream append carries parsed fields.
	m.kvElem = ui.NewEffectKeyed(func(ctx context.Context, k kvElemKey) (s string, err error) {
		defer guardEffect("kvelem", &err)
		if err := k.conn.refuseKVWriteOnReadOnly(); err != nil {
			return "", err
		}
		switch k.op {
		case "set":
			ew, werr := k.conn.kvElementWriter(ctx)
			if werr != nil {
				return "", werr
			}
			err = ew.SetElement(ctx, dbcore.RedisElement{
				Key: k.key, Identity: k.identity, ID: k.id, Column: k.column, Value: k.value,
			})
		case "delete":
			ed, derr := k.conn.kvElementDeleter(ctx)
			if derr != nil {
				return "", derr
			}
			err = ed.DeleteElement(ctx, dbcore.RedisElement{
				Key: k.key, Identity: k.identity, ID: k.id,
			})
		case "append":
			ra, aerr := k.conn.kvRowAppender(ctx)
			if aerr != nil {
				return "", aerr
			}
			row := dbcore.RedisRow{Key: k.key, Kind: dbcore.RedisKeyType(k.rowKind), Member: k.id, ID: k.id}
			if k.rowKind == string(dbcore.RedisStream) {
				row.Fields = parseStreamFields(k.fields)
			}
			_, err = ra.AppendRow(ctx, row)
		default:
			return "", fmt.Errorf("unknown kv element op %q", k.op)
		}
		if err != nil {
			return "", err
		}
		return k.op, nil
	})
	// The Redis command console: run one raw command and return its reply.
	// The command line is tokenized here (quote-aware), not by the driver.
	m.kvCmd = ui.NewEffectKeyed(func(ctx context.Context, k kvCmdKey) (o kvCmdOutcome, err error) {
		defer guardEffect("kvcmd", &err)
		kv, ok := k.conn.Driver.AsKV()
		if !ok {
			return o, fmt.Errorf("%s 当前连接没有 KV 能力", k.conn.Profile.Kind)
		}
		args := tokenizeCommand(k.cmd)
		if len(args) == 0 {
			return o, errors.New(tr("命令为空"))
		}
		if err := k.conn.refuseKVCommandOnReadOnly(args); err != nil {
			return o, err
		}
		reply, err := kv.ExecCommand(ctx, args)
		if err != nil {
			return o, err
		}
		o.Reply = reply.Raw
		return o, nil
	})
	// The whole-catalog DDL dump: one background pass reads every table's
	// CREATE statement through the kernel and assembles the script. A table
	// the engine cannot describe is recorded as skipped, not as a gap.
	m.ddl = ui.NewEffectKeyed(func(ctx context.Context, k ddlKey) (s ddlScript, err error) {
		defer guardEffect("ddl", &err)
		sqlD, ok := k.conn.Driver.AsSQL()
		if !ok {
			return s, errors.New(tr("KV 引擎没有关系目录"))
		}
		var statements []ddlStatement
		for _, pair := range strings.Split(k.tables, "\x01") {
			if pair == "" {
				continue
			}
			schema, table, _ := strings.Cut(pair, "\x00")
			ddl, derr := sqlD.CreateTableSQL(ctx, schema, table)
			if derr != nil || strings.TrimSpace(ddl) == "" {
				reason := tr("该引擎无法生成 DDL")
				if derr != nil {
					reason = firstLine(derr.Error())
				}
				statements = append(statements, ddlStatement{
					Schema: schema, Table: table, Skipped: true, Reason: reason,
				})
				continue
			}
			statements = append(statements, ddlStatement{Schema: schema, Table: table, SQL: ddl})
		}
		return generateCatalogDDL(statements), nil
	})
	// The batch column edit: run the generated PK-keyed UPDATE statements in
	// order; a failed one stops the batch and reports.
	m.batch = ui.NewEffectKeyed(func(ctx context.Context, k batchKey) (o batchOutcome, err error) {
		defer guardEffect("batchedit", &err)
		for _, stmt := range decodeBound(k.bound) {
			if strings.TrimSpace(stmt.SQL) == "" {
				continue
			}
			if _, e := k.conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); e != nil {
				return o, e
			}
			o.Count++
		}
		return o, nil
	})
	// The transfer wizard: read the source table (paged, capped) and write it
	// into a target table on the chosen connection — the same transactional
	// worker the file import uses.
	m.xfer = ui.NewEffectKeyed(func(ctx context.Context, k xferKey) (o xferOutcome, err error) {
		defer guardEffect("transfer", &err)
		ctx = WithExecContext(withTaskProgress(ctx, &m.xferProgress), appExec(purposeSync))
		rows, headers, err := k.src.readTableRows(ctx, k.srcSchema, k.srcTable, k.limit)
		if err != nil {
			return o, err
		}
		setProgressTotal(ctx, len(rows))
		inserted, created, err := k.dst.transferRows(ctx, k.dstTable, headers, rows, nil)
		if err != nil {
			return o, err
		}
		return xferOutcome{Rows: inserted, Created: created}, nil
	})
	// The whole-database sync: create the missing tables with the source's real
	// types and copy rows, skipping keys the target already holds. It runs on
	// this worker so the window keeps painting and Cancel reaches the driver.
	m.syncState = ui.NewEffectKeyed(func(ctx context.Context, k syncKey) (o syncOutcome, err error) {
		defer guardEffect("sync", &err)
		return runSync(WithExecContext(withTaskProgress(ctx, &m.syncProgress), appExec(purposeSync)), k)
	})
	// The structured execution plan: run the engine's EXPLAIN recipe and parse
	// the payload into a tree. A JSON parse failure keeps the raw text so the
	// user still sees the plan rather than an empty panel.
	m.plan = ui.NewEffectKeyed(func(ctx context.Context, k planKey) (o planOutcome, err error) {
		defer guardEffect("plan", &err)
		ctx = WithExecContext(ctx, appExec(purposePlan))
		raw, format, ok, err := k.conn.explainStructured(ctx, k.sql)
		if err != nil {
			return planOutcome{Err: firstLine(err.Error())}, nil
		}
		if !ok {
			// Engines without a structured plan fall back to the human-readable
			// EXPLAIN grid. Oracle's DBMS_XPLAN output is a stable table, so
			// parse it into a tree too (live-verified 2026-11); other engines
			// keep the plain text grid.
			view, e := k.conn.explain(ctx, k.sql)
			if e != nil {
				return planOutcome{Err: firstLine(e.Error())}, nil
			}
			var b strings.Builder
			for _, row := range view.Rows {
				b.WriteString(strings.Join(row, " | "))
				b.WriteByte('\n')
			}
			o := planOutcome{Raw: b.String(), Format: "text"}
			if kernelKind(k.conn.Profile.Kind) == "oracle" {
				if root, pe := parseOraclePlan(b.String()); pe == nil {
					o.Root = root
				} else {
					o.Err = "Oracle 计划解析失败：" + firstLine(pe.Error())
				}
			}
			return o, nil
		}
		o.Raw, o.Format = raw, string(format)
		if format == sqltext.FormatJSON {
			if root, pe := parseExplainJSON(raw); pe == nil {
				o.Root = root
			} else {
				o.Err = "JSON 计划解析失败：" + firstLine(pe.Error())
			}
		}
		return o, nil
	})
	// The plan comparison: both statements' plans through the same recipe as
	// the single plan, so the two trees are directly comparable.
	m.planCmpEffect = ui.NewEffectKeyed(func(ctx context.Context, k planCmpKey) (o planCmpOutcome, err error) {
		defer guardEffect("planCmp", &err)
		rawL, _, okL, err := k.conn.explainStructured(ctx, k.left)
		if err != nil {
			return planCmpOutcome{Err: firstLine(err.Error())}, nil
		}
		rawR, _, okR, err := k.conn.explainStructured(ctx, k.right)
		if err != nil {
			return planCmpOutcome{Err: firstLine(err.Error())}, nil
		}
		o.LeftRaw, o.RightRaw = rawL, rawR
		if okL {
			if root, pe := parseExplainJSON(rawL); pe == nil {
				o.Left = root
			}
		}
		if okR {
			if root, pe := parseExplainJSON(rawR); pe == nil {
				o.Right = root
			}
		}
		return o, nil
	})
	// The full-text search: for every table with searchable columns, run a
	// parameterized UNION query binding the term, then merge the hits. Reads
	// and network work stay on the effect worker.
	m.search = ui.NewEffectKeyed(func(ctx context.Context, k searchKey) (sr searchResult, err error) {
		defer guardEffect("search", &err)
		ctx = WithExecContext(ctx, appExec(purposeSearch))
		dialect := ""
		if c := k.conn; c != nil {
			dialect = c.Profile.Kind
		}
		pattern := "%" + k.term + "%"
		var results []searchResult
		limit := k.limit
		if limit <= 0 {
			limit = 200
		}
		for _, packed := range strings.Split(k.tables, "\x01") {
			if packed == "" {
				continue
			}
			parts := strings.Split(packed, "\x00")
			if len(parts) != 3 {
				continue
			}
			schema, table, colText := parts[0], parts[1], parts[2]
			var cols []dbcore.ColumnInfo
			for _, name := range strings.Split(colText, ",") {
				if name != "" {
					cols = append(cols, dbcore.ColumnInfo{Name: name, Type: "TEXT"})
				}
			}
			if len(cols) == 0 {
				continue
			}
			sql := searchSQL(schema, table, cols, k.term, dialect, limit)
			args := make([]dbcore.Value, len(cols))
			for i := range args {
				args[i] = dbcore.Value{Kind: dbcore.ValText, S: pattern}
			}
			view, e := k.conn.execParams(ctx, sql, args...)
			if e != nil {
				results = append(results, searchResult{Errs: []string{table + "：" + firstLine(e.Error())}})
				continue
			}
			r := searchResult{Scanned: 1}
			for _, row := range view.Rows {
				if len(row) < 3 {
					continue
				}
				r.Hits = append(r.Hits, searchHit{Schema: schema, Table: table, Column: row[0], Value: row[2]})
			}
			results = append(results, r)
		}
		merged := mergeSearchHits(results, 500)
		return merged, nil
	})
	// The table designer's execution: run the generated statements in order on
	// the effect worker. A failed statement stops the batch and reports; the
	// caller refreshes the structure afterwards.
	m.designApply = ui.NewEffectKeyed(func(ctx context.Context, k designApplyKey) (o designApplyOutcome, err error) {
		defer guardEffect("designer", &err)
		ctx = WithExecContext(ctx, appExec(purposeDesign))
		for _, stmt := range strings.Split(k.stmts, "\x01") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, e := k.conn.execOne(ctx, stmt); e != nil {
				return o, e
			}
			o.Count++
		}
		return o, nil
	})
	// The index and foreign-key editor's apply: one DDL statement, sent like
	// any other, and the table's detail re-read when it lands.
	m.idxApply = ui.NewEffectKeyed(func(ctx context.Context, k idxApplyKey) (o int, err error) {
		defer guardEffect("indexfk", &err)
		if _, err := k.conn.execOne(ctx, k.stmt); err != nil {
			return 0, err
		}
		return 1, nil
	})
	// The CHECK-constraint editor's apply: one DDL statement, sent like any
	// other.
	m.chk = ui.NewEffectKeyed(func(ctx context.Context, k chkKey) (o int, err error) {
		defer guardEffect("checkfk", &err)
		if _, err := k.conn.execOne(ctx, k.stmt); err != nil {
			return 0, err
		}
		return 1, nil
	})
	// The comment editor's statement: one DDL, sent like any other.
	m.cmt = ui.NewEffectKeyed(func(ctx context.Context, k cmtKey) (o int, err error) {
		defer guardEffect("comment", &err)
		if _, err := k.conn.execOne(ctx, k.stmt); err != nil {
			return 0, err
		}
		return 1, nil
	})
	// The monitoring panel: the server's own variables (the counters). An
	// engine without the concept answers ErrNotSupported; the panel says so
	// instead of showing an empty table.
	m.mon = ui.NewEffectKeyed(func(ctx context.Context, k monKey) (out []dbcore.ServerVariable, err error) {
		defer guardEffect("monitor", &err)
		return k.conn.serverVariables(WithExecContext(ctx, appExec(purposeMonitor)))
	})
	// The session manager: list the live connection's other sessions (engine
	// specific SQL), and kill one on the pane's confirmation.
	m.sessList = ui.NewEffectKeyed(func(ctx context.Context, k sessKey) (out []sessionInfo, err error) {
		defer guardEffect("sessions", &err)
		ctx = WithExecContext(ctx, appExec(purposeSession))
		sql, ok := sessionListSQL(k.conn.Profile.Kind)
		if !ok {
			return nil, errSessionsUnsupported
		}
		view, err := k.conn.metaExecute(ctx, sql)
		if err != nil {
			return nil, err
		}
		out = make([]sessionInfo, 0, len(view.Rows))
		for _, row := range view.Rows {
			out = append(out, mapSessionRow(k.conn.Profile.Kind, view.Columns, row))
		}
		return out, nil
	})
	m.sessKill = ui.NewEffectKeyed(func(ctx context.Context, k sessKillKey) (s string, err error) {
		defer guardEffect("killsession", &err)
		ctx = WithExecContext(ctx, appExec(purposeSession))
		if _, err = k.conn.execOne(ctx, k.sql); err != nil {
			return "", err
		}
		return k.sql, nil
	})
	// The lock monitor: read the engine's lock/blocking view (same shape as
	// the session list; the kill reuses the session-kill statement).
	m.lockList = ui.NewEffectKeyed(func(ctx context.Context, k lockKey) (out []lockInfo, err error) {
		defer guardEffect("locks", &err)
		ctx = WithExecContext(ctx, appExec(purposeSession))
		sql, ok := lockListSQL(k.conn.Profile.Kind)
		if !ok {
			return nil, errLocksUnsupported
		}
		view, err := k.conn.metaExecute(ctx, sql)
		if err != nil {
			return nil, err
		}
		out = make([]lockInfo, 0, len(view.Rows))
		for _, row := range view.Rows {
			out = append(out, mapLockRow(k.conn.Profile.Kind, view.Columns, row))
		}
		return out, nil
	})
	// The database browser: list the databases the server hosts (engine
	// specific SQL, like the session and lock panels).
	m.dbListState = ui.NewEffectKeyed(func(ctx context.Context, k dbKey) (out []databaseInfo, err error) {
		defer guardEffect("databases", &err)
		ctx = WithExecContext(ctx, appExec(purposeCatalog))
		sql, ok := databaseListSQL(k.conn.Profile.Kind)
		if !ok {
			return nil, errDatabasesUnsupported
		}
		view, err := k.conn.metaExecute(ctx, sql)
		if err != nil {
			return nil, err
		}
		return parseDatabaseRows(view.Rows), nil
	})
	// The navigator's per-connection database list: it opens its own
	// connection, reads the list and closes it, so expanding a node never
	// disturbs the connection the user is working in.
	m.connDBsState = ui.NewEffectKeyed(func(ctx context.Context, k connDBsKey) (out []string, err error) {
		defer guardEffect("conndatabases", &err)
		sql, ok := databaseListSQL(k.profile.Kind)
		if !ok {
			return nil, errDatabasesUnsupported
		}
		conn, err := openConnection(ctx, k.profile, loadStoredSecret(k.profile.Name),
			loadStoredSSHSecret(k.profile.Name), loadStoredProxySecret(k.profile.Name))
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		view, err := conn.execOne(ctx, sql)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(view.Rows))
		for _, row := range view.Rows {
			if len(row) > 0 && row[0] != "" {
				names = append(names, row[0])
			}
		}
		return names, nil
	})
	// The plugin manager: read the catalog, then download one verified build.
	// 一次目录读取带回两半（M13）。此前 plugCat/plugExt 是两个 effect，同一
	// URL 各发一次 GET；现在一个 effect、一次请求，两半在同一个结果里落地。
	// 插件按平台过滤（不列装不上的构建），扩展全量列出（随宿主编译，不挑平台）。
	m.plugCat = ui.NewEffectKeyed(func(ctx context.Context, k plugCatKey) (out catalogLanding, err error) {
		defer guardEffect("plugincatalog", &err)
		entries, comps, err := fetchPluginCatalog(ctx, nil, k.url, k.requireSig)
		if err != nil {
			return catalogLanding{}, err
		}
		out.plugins = catalogForPlatform(entries, runtime.GOOS, runtime.GOARCH)
		out.extensions = make([]catalogComponent, 0, len(comps))
		for _, c := range comps {
			if c.Kind == marketKindExtension {
				out.extensions = append(out.extensions, c)
			}
		}
		return out, nil
	})
	m.plugDl = ui.NewEffectKeyed(func(ctx context.Context, k plugDlKey) (path string, err error) {
		defer guardEffect("plugindownload", &err)
		dir, err := pluginInstallDir()
		if err != nil {
			return "", err
		}
		// v4 #13：信任包随 key 进来（k.entry() 携带），worker 不再读模型字段。
		entry := k.entry()
		return downloadPlugin(ctx, nil, entry, dir, k.trust)
	})
	// The row-level data comparison: read both sides (paged, capped), derive
	// the key columns from the left table's primary key, and diff.
	m.cmp = ui.NewEffectKeyed(func(ctx context.Context, k cmpKey) (o rowDiffReport, err error) {
		defer guardEffect("datadiff", &err)
		leftRows, leftCols, err := k.left.readTableRows(ctx, k.schema, k.leftTable, k.limit)
		if err != nil {
			return o, fmt.Errorf("左：%w", err)
		}
		rightRows, rightCols, err := k.right.readTableRows(ctx, k.schema, k.rightTable, k.limit)
		if err != nil {
			return o, fmt.Errorf("右：%w", err)
		}
		keyCols := primaryKeyOf(ctx, k.left, k.schema, k.leftTable)
		return diffRowsetsReport(rowset{Columns: leftCols, Rows: leftRows}, rowset{Columns: rightCols, Rows: rightRows}, keyCols, 500), nil
	})
	// The multi-table export: read each chosen table to the export's own row
	// bound and write one file per table into the chosen directory. File I/O
	// and catalog reads stay off the window thread; the outcome lands as a
	// toast and a status line.
	m.multi = ui.NewEffectKeyed(func(ctx context.Context, k multiExportKey) (o multiExportOutcome, err error) {
		defer guardEffect("multiexport", &err)
		o, fatal := runMultiExport(WithExecContext(withTaskProgress(ctx, &m.multiProgress), appExec(purposeExport)), k)
		if fatal != "" {
			o.Err = fatal
		}
		return o, nil
	})
	// AI generation runs off the window thread. The key carries everything
	// needed for the request — including the API key from the secret store,
	// which never touches a settings file — and the effect's context cancels
	// an in-flight request when a new one starts.
	m.aiGen = ui.NewEffectKeyed(func(ctx context.Context, k aiGenKey) (out aiGenerateResult, err error) {
		defer guardEffect("aigenerate", &err)
		out, err = aiGenerateWithRetry(ctx, k, 120*time.Second)
		return out, err
	})
	// The dialog's 测试连接: open, then immediately close — the probe only
	// answers "these parameters work". It runs the same openConnection the
	// real connect runs, so a pass here means 保存并连接 will too.
	m.testConnState = ui.NewEffectKeyed(func(ctx context.Context, k connectKey) (*dbConn, error) {
		conn, err := openConnection(ctx, k.profile, k.password, k.sshPassword, k.proxyPassword)
		if err != nil {
			return nil, err
		}
		conn.Close()
		return nil, nil
	})
	return m
}

// guardEffect converts a panic in an effect goroutine into an error. A plugin
// or driver panic there would otherwise kill the whole process uncaught (the
// reported crash during MySQL connect). The stack is logged for diagnosis.
func guardEffect(where string, errOut *error) {
	if r := recover(); r != nil {
		stack := debug.Stack()
		log.Printf("[effect:%s] PANIC: %v\n%s", where, r, stack)
		*errOut = fmt.Errorf(tr("%s 内部错误：%v"), where, r)
	}
}

// requestRepaint asks for one more paint. Calls made before the window binds
// the invalidator are dropped, which is fine: before the first paint no key
// can be pending.
func (m *model) requestRepaint() { m.inv.Invalidate() }

// --- derived-view caches ----------------------------------------------------

// refreshDerivedViews re-derives the caches the panes read every paint: the
// history display view (version-gated), the sorted connection-name list, and
// the header status line. All are cheap to maintain on change and wrong to
// recompute per frame.
func (m *model) refreshDerivedViews() {
	// The history view refreshes when the log moved OR the pane's filter
	// changed (the filter is UI state; the version gate cannot see it).
	if v := m.history.Version(); v != m.historyVersion || v != m.historyViewVersion {
		m.historyVersion = v
		m.historyViewVersion = v
		m.historyView = m.history.filterRecent(100, m.historyConn)
	}
	names := make([]string, 0, len(m.conns))
	for name := range m.conns {
		names = append(names, name)
	}
	sort.Strings(names)
	m.connNamesCache = names
	m.refreshStatusCache()
	title := strings.TrimPrefix(m.browseSchema+"·", "·") + m.browseTable
	m.browseTitleCache = title
}

// browseTitle returns the data pane's heading (cached; the pane renders it
// every frame while the tab is visible).
func (m *model) browseTitle() string { return m.browseTitleCache }

// adopt adopts finished effects on the window thread, in declaration order.
func (m *model) adopt() {
	if c, err, ok := m.connect.Take(); ok {
		if err != nil {
			msg := connectFailureMessage(err, m.connectKey.profile.Kind)
			m.connectErr = msg
			log.Printf("[connect] failed: %v", err)
			// The toast leads with the ACTION, not the raw driver text: a user
			// can fix a wrong port from the hint, not from "connection refused".
			m.toast.Show(tr("连接失败"), diagnoseConnectError(err, m.connectKey.profile.Kind).Hint, ui.ToastError)
		} else if c != nil {
			log.Printf("[connect] ok: %s (%s)", c.Profile.Name, c.Profile.Kind)
			m.connectErr = ""
			// The streamed result's bound comes from the settings: the grid
			// holds what an export would write.
			c.exportCap = m.exportCap()
			// Carry the active catalog generation to a newly opened connection
			// so its metadata slot opens with the right version.
			c.setCatalogVersion(m.catalogGeneration)
			m.conns[c.Profile.Name] = c
			m.activeKey = c.Profile.Name
			// A pending database-browser read waits for this connect: now
			// that the connection is live, the list can be armed.
			if m.dbListOpen && m.dbListSrc == c.Profile.Name {
				m.startDatabases()
			}
			m.schemas, m.schemaErr = nil, ""
			m.result, m.messages, m.runErr, m.running = nil, nil, "", false
			m.results, m.resultIdx = nil, 0
			m.browseData, m.browseErr, m.browsing = nil, "", false
			m.browsePage = 1
			m.browseSort = nil
			m.browseAfter = nil
			m.detail, m.detailErr = nil, ""
			// A KV connection (Redis) has no relational catalog: its tab is
			// the keyspace browser, seeded for a fresh SCAN.
			if c.isKVOnly() {
				m.tab = tabKV
				m.kvPattern, m.kvCursor, m.kvNextCursor = "*", 0, 0
				m.kvPrevCursor, m.kvKeys, m.kvSel = nil, nil, ""
				m.kvValue = dbcore.BoundedRedisValue{}
			} else {
				m.tab = tabQuery
				// Seed the navigator from the last catalog snapshot (P2-14): the
				// tree paints immediately, then startLoad refreshes from the server.
				if cached := cachedSchemas(c.Profile); len(cached) > 0 {
					m.schemas = cached
					m.catalogGeneration = catalogGenerationFor(c.Profile)
					c.setCatalogVersion(m.catalogGeneration)
					m.catalogVersion++
					m.tree.rebuild(m.schemas, m.catalogVersion)
				}
				m.startLoad()
			}
			m.persistLastConnect(c.Profile.Name)
			m.toast.Show(tr("已连接"), fmt.Sprintf("%s · %s", engineLabel(c.Profile.Kind), c.Profile.Name), ui.ToastSuccess)
			// The context menu's 打开数据: re-open this connection's last
			// browsed table once its catalog lands (the browse needs the
			// live conn, which exists already; the catalog is for the tree).
			if m.pendingOpen.table != "" && c.Profile.Name == m.activeKey {
				open := m.pendingOpen
				m.pendingOpen = lastTable{}
				m.deferredOpen = open
			}
		}
	}
	if schemas, err, ok := m.load.Take(); ok {
		// The loadKey's conn is the connection whose catalog was read, so
		// the generation stamp lands even if the user switched tabs meanwhile.
		k := m.loadKey
		if err != nil {
			m.schemaErr = err.Error()
			m.toast.Show(tr("目录读取失败"), err.Error(), ui.ToastError)
		} else {
			m.schemas, m.schemaErr = schemas, ""
			// Generation is content-derived: "" means unknown (older cache or
			// no cached entry), which is treated as changed so the tree paints
			// the fresh snapshot. An unchanged generation still updates the
			// cached timestamp without rebuilding the tree.
			gen := catalogGeneration(schemas)
			changed := gen == "" || m.catalogGeneration == "" || m.catalogGeneration != gen
			m.catalogGeneration = gen
			// Stage 2.2: hand the content-derived catalog generation to the
			// connection so a stale metadata slot is retired before the next
			// catalog/monitor read. Credentials are never part of this stamp.
			if k.conn != nil {
				k.conn.setCatalogVersion(gen)
			}
			// Persist the fresh catalog for the next launch (P2-14). Cache
			// writes are best-effort: a read-only profile dir must never break
			// a successful connection.
			if conn := m.activeConn(); conn != nil {
				_ = rememberSchemas(conn.Profile, cloneSchemas(schemas))
			}
			if changed {
				// The catalog changed: re-derive the tree's rows (the tree owns
				// the structure; the catalog is only its source).
				m.catalogVersion++
				m.tree.rebuild(m.schemas, m.catalogVersion)
			}
			// A pending 打开数据: the connection and its catalog are in.
			if m.deferredOpen.table != "" {
				open := m.deferredOpen
				m.deferredOpen = lastTable{}
				m.openTable(open.schema, open.table)
			}
		}
	}
	if out, runErr, ok := m.exec.Take(); ok {
		m.applyRunOutcome(out, runErr)
		if conn := m.activeConn(); conn != nil && conn.Dead() {
			m.refreshDerivedViews()
		}
	}
	// Per-console editor runs land on the console that launched them, never
	// overwriting a result another console is displaying.
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.exec == nil {
			continue
		}
		if out, runErr, ok := con.exec.Take(); ok {
			con.running = false
			if out.session != nil {
				if con.sessionConn != nil && con.sessionConn != out.session {
					con.sessionConn.Close()
				}
				con.sessionConn = out.session
				con.pinnedTo = out.session.Profile.Name
				con.sessionConn.inheritSessionSettings(m.conns[out.session.Profile.Name])
			}
			if i == m.consoleIdx {
				m.applyRunOutcome(out, runErr)
				m.running = con.running
			} else {
				m.adoptConsoleOutcome(con, out, runErr)
			}
		}
	}
	if res, err, ok := m.browse.Take(); ok {
		m.browsing = false
		if err != nil {
			m.browseErr = err.Error()
		} else {
			m.browseData, m.browseErr = res, ""
			m.captureAfter(res)
			m.noteBrowse(m.browseSchema, m.browseTable)
		}
	}
	if d, err, ok := m.struct_.Take(); ok {
		m.detailLoading = false
		if err != nil {
			m.detailErr = err.Error()
		} else {
			m.detail, m.detailErr = d, ""
		}
	}
	if o, err, ok := m.cols.Take(); ok {
		m.colsLoading = false
		if err != nil {
			// A failed fetch closes the branch and surfaces the reason in the
			// navigator: the tree must not loop asking a broken server.
			m.tree.tablesOpen[o.Schema+"\x00"+o.Table] = false
			m.treeErr = firstLine(err.Error())
		} else {
			m.tree.setTableDetail(m.schemas, o.Schema, o.Table, o, m.catalogVersion)
			m.treeErr = ""
		}
	}
	// The whole-catalog DDL dump lands: open it in a new console, the way
	// Generate SQL does — the console being typed into stays untouched.
	if script, err, ok := m.ddl.Take(); ok {
		m.ddlRunning = false
		if err != nil {
			m.ddlErr = firstLine(err.Error())
			m.requestRepaint()
		} else {
			m.ddlErr = ""
			m.ddlScript = script
			text := renderDDLScript(script)
			m.tab = tabQuery
			m.newConsole()
			m.activeConsole().Text = text
			m.setEditorText(text)
			m.requestRepaint()
		}
	}
	// One schema's extra metadata (sequences, routines) lands: store it on
	// the node (Supported=false records "asked, nothing here") and re-derive.
	if mo, err, ok := m.meta.Take(); ok {
		if err == nil {
			for si := range m.schemas {
				if m.schemas[si].Name == mo.Schema {
					m.schemas[si].Sequences = mo.Sequences
					m.schemas[si].Routines = mo.Routines
					m.schemas[si].EnumTypes = mo.EnumTypes
					m.schemas[si].Packages = mo.Packages
					m.schemas[si].Jobs = mo.Jobs
					m.schemas[si].Synonyms = mo.Synonyms
					m.schemas[si].ExtraLoaded = true
					break
				}
			}
			m.catalogVersion++
			m.tree.rebuild(m.schemas, m.catalogVersion)
		}
		// An error leaves ExtraLoaded false: the next expansion retries, and
		// a transient failure does not permanently hide the objects.
	}
	// An object's source text lands: open it in a new console, the way
	// Generate SQL does — the console being typed into stays untouched.
	if src, err, ok := m.src.Take(); ok {
		m.tab = tabQuery
		if err != nil {
			m.newConsole()
			m.activeConsole().Text = "-- 源码读取失败：" + firstLine(err.Error())
			m.setEditorText(m.activeConsole().Text)
		} else {
			m.newConsole()
			m.activeConsole().Text = src
			m.setEditorText(src)
		}
		m.requestRepaint()
	}
	// The target table's columns land: the mapping UI can render now.
	if cols, err, ok := m.importTarget.Take(); ok {
		if err != nil {
			m.importTargetCols = nil
			m.importErr = firstLine(err.Error())
		} else {
			m.importTargetCols = cols
		}
		m.syncImportMapSel()
		m.requestRepaint()
	}
	// The CSV import lands: the toast reports the row count, the dialog
	// closes and the browsed table refreshes (the import may have created
	// the table this page is showing).
	if out, err, ok := m.imp.Take(); ok {
		m.importing = false
		if err != nil {
			m.importErr = firstLine(err.Error())
			m.toast.Show(tr("导入失败"), m.importErr, ui.ToastError)
		} else {
			m.importOpen = false
			m.toast.Show(tr("导入完成"), fmt.Sprintf(tr("%d 行 → %s"), out.Rows, out.Table), ui.ToastSuccess)
			if m.browseTable == out.Table {
				m.startBrowse(m.browseSchema, m.browseTable, 1)
			} else {
				// A new table appeared: the catalog needs a reload.
				m.startLoad()
			}
		}
		m.requestRepaint()
	}
	// The manual transaction's outcome: a toast with the result, and the
	// status bar's transaction badge follows the connection's live state.
	if out, err, ok := m.tx.Take(); ok {
		if err != nil {
			m.txMsg = ""
			m.toast.Show(tr("事务")+txOpLabel(out.Op)+"失败", firstLine(err.Error()), ui.ToastError)
		} else {
			m.txMsg = ""
			m.toast.Show(tr("事务已")+txOpLabel(out.Op), "", ui.ToastSuccess)
		}
	}
	// Full-text search lands.
	if out, err, ok := m.search.Take(); ok {
		m.searchRunning = false
		if err != nil {
			m.searchErr = firstLine(err.Error())
		} else {
			m.searchErr = ""
			m.searchResult = out
		}
		m.requestRepaint()
	}
	// The designer's DDL execution lands: report, close, refresh the structure.
	if out, err, ok := m.designApply.Take(); ok {
		m.designApplying = false
		if err != nil {
			m.designErr = firstLine(err.Error())
			m.toast.Show(tr("DDL 执行失败"), m.designErr, ui.ToastError)
		} else {
			m.designErr = ""
			m.toast.Show(tr("DDL 已执行"), fmt.Sprintf(tr("%d 条语句"), out.Count), ui.ToastSuccess)
			m.designOpen = false
			m.startDetail(m.designSchema, m.designTable)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The index or foreign-key DDL lands: report, close, refresh the table.
	if out, err, ok := m.idxApply.Take(); ok {
		if err != nil {
			m.idxErr = firstLine(err.Error())
			m.toast.Show(tr("DDL 执行失败"), m.idxErr, ui.ToastError)
		} else {
			m.idxErr = ""
			m.toast.Show(tr("DDL 已执行"), fmt.Sprintf(tr("%d 条语句"), out), ui.ToastSuccess)
			m.idxOpen = false
			m.idxPending = ""
			m.startDetail(m.browseSchema, m.detailTable)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The CHECK-constraint statement lands: report and refresh the structure.
	if out, err, ok := m.chk.Take(); ok {
		if err != nil {
			m.chkErr = firstLine(err.Error())
			m.toast.Show(tr("DDL 执行失败"), m.chkErr, ui.ToastError)
		} else {
			m.chkErr = ""
			m.toast.Show(tr("DDL 已执行"), fmt.Sprintf(tr("%d 条语句"), out), ui.ToastSuccess)
			m.chkOpen = false
			m.chkPending = ""
			m.startDetail(m.browseSchema, m.detailTable)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The comment statement lands: report and refresh the catalog so the new
	// comment shows in the tree.
	if out, err, ok := m.cmt.Take(); ok {
		if err != nil {
			m.cmtErr = firstLine(err.Error())
			m.toast.Show(tr("注释写入失败"), m.cmtErr, ui.ToastError)
		} else {
			m.cmtErr = ""
			m.cmtOpen = false
			m.toast.Show(tr("注释已更新"), fmt.Sprintf(tr("%d 条语句"), out), ui.ToastSuccess)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The monitoring read lands: the variables are shown, or the reason they
	// could not be read.
	if vars, err, ok := m.mon.Take(); ok {
		m.monLoading = false
		if err != nil {
			m.monErr = firstLine(err.Error())
			m.monVars = nil
		} else {
			m.monErr = ""
			m.monVars = monitorVariableList(vars)
		}
		m.requestRepaint()
	}
	// The session list lands: show it or the reason it could not be read.
	if rows, err, ok := m.sessList.Take(); ok {
		m.sessLoading = false
		if err != nil {
			m.sessErr = firstLine(err.Error())
		} else {
			m.sessRows, m.sessErr = rows, ""
		}
		m.requestRepaint()
	}
	// The lock list lands: show it or the reason it could not be read.
	if rows, err, ok := m.lockList.Take(); ok {
		m.lockLoading = false
		if err != nil {
			m.sessErr = firstLine(err.Error())
		} else {
			m.lockRows, m.sessErr = rows, ""
		}
		m.requestRepaint()
	}
	// The navigator's database list lands: cache it under the connection that
	// asked. The key carries the profile, so the name comes from it rather
	// than being tracked separately.
	if names, err, ok := m.connDBsState.Take(); ok {
		name := m.connDBsKey.profile.Name
		if err != nil {
			m.setConnDatabases(name, nil, firstLine(err.Error()))
		} else {
			m.setConnDatabases(name, names, "")
		}
		m.requestRepaint()
	}
	// The database list lands: show it or the reason it could not be read.
	if items, err, ok := m.dbListState.Take(); ok {
		m.dbListLoading = false
		if err != nil {
			m.dbListErr = firstLine(err.Error())
		} else {
			m.dbListItems, m.dbListErr = items, ""
		}
		m.requestRepaint()
	}
	// The plugin catalog lands: both halves arrive together (M13), so the
	// plugin list and the extension list can never be half-updated.
	if landed, err, ok := m.plugCat.Take(); ok {
		m.plugLoading = false
		if err != nil {
			m.plugErr = firstLine(err.Error())
		} else {
			m.plugEntries, m.plugExts, m.plugErr = landed.plugins, landed.extensions, ""
		}
		m.requestRepaint()
	}
	// A downloaded plugin lands: register it, or say why it was refused.
	if path, err, ok := m.plugDl.Take(); ok {
		engine := m.plugDlKey.engine
		m.plugInstalling = ""
		if err != nil {
			m.plugErr = firstLine(err.Error())
		} else {
			m.registerDownloadedPlugin(engine, path, m.plugDlKey.argsJSON)
		}
		m.requestRepaint()
	}
	// A session kill lands: report and re-read the list.
	if _, err, ok := m.sessKill.Take(); ok {
		if err != nil {
			m.toast.Show(tr("结束会话失败"), firstLine(err.Error()), ui.ToastError)
		} else {
			m.sessKillPending = ""
			m.toast.Show(tr("会话已结束"), "", ui.ToastSuccess)
			if m.sessMode == "locks" {
				m.startLocks()
			} else {
				m.startSessions()
			}
		}
		m.requestRepaint()
	}
	// The structured plan lands: switch to the plan tab and show the tree.
	if out, err, ok := m.plan.Take(); ok {
		if err != nil {
			m.planOutcome = planOutcome{Err: firstLine(err.Error())}
		} else {
			m.planOutcome = out
		}
		m.tab = tabPlan
		m.requestRepaint()
	}
	// The plan comparison lands: fill the dialog's report.
	if out, err, ok := m.planCmpEffect.Take(); ok {
		if err != nil {
			m.planCmpOut = planCmpOutcome{Err: firstLine(err.Error())}
		} else {
			m.planCmpOut = out
		}
		m.planCmp.Done = true
		m.planCmp.Left = m.planCmpOut.Left
		m.planCmp.Right = m.planCmpOut.Right
		m.planCmp.Rows = diffPlanTrees(m.planCmpOut.Left, m.planCmpOut.Right)
		m.planCmp.Err = m.planCmpOut.Err
		m.requestRepaint()
	}
	// The element operation lands: report and re-read the selected key.
	if op, err, ok := m.kvElem.Take(); ok {
		m.kvElemApplying = false
		switch op {
		case "set":
			note := ""
			if err == nil {
				note = m.kvSel
			}
			if err != nil {
				m.toast.Show(tr("元素写入失败"), firstLine(err.Error()), ui.ToastError)
			} else {
				m.toast.Show(tr("元素已更新"), note, ui.ToastSuccess)
			}
		case "delete":
			if err != nil {
				m.toast.Show(tr("元素删除失败"), firstLine(err.Error()), ui.ToastError)
			} else {
				m.toast.Show(tr("元素已删除"), m.kvSel, ui.ToastSuccess)
			}
		case "append":
			if err != nil {
				m.toast.Show(tr("添加失败"), firstLine(err.Error()), ui.ToastError)
			} else {
				m.toast.Show(tr("已添加"), m.kvSel, ui.ToastSuccess)
			}
		}
		if err == nil {
			m.kvSelectKey(m.kvSel) // the value pane re-reads and shows the change
		}
		m.requestRepaint()
	}
	// The command console lands: append the command + reply (or error) to the
	// history and stop the running marker.
	if out, err, ok := m.kvCmd.Take(); ok {
		m.kvCmdRunning = false
		cmd := m.kvCmdKey.cmd
		if err != nil {
			m.kvCmdErr = firstLine(err.Error())
			m.kvCmdHistory = append(m.kvCmdHistory, kvCmdEntry{Cmd: cmd, Reply: m.kvCmdErr, IsErr: true})
		} else {
			m.kvCmdErr = ""
			m.kvCmdHistory = append(m.kvCmdHistory, kvCmdEntry{Cmd: cmd, Reply: out.Reply})
		}
		m.requestRepaint()
	}
	// The KV scan lands: adopt the page and drop the selection (a stale key
	// from another page would read against the wrong keyspace state).
	if out, err, ok := m.kvScan.Take(); ok {
		m.kvLoading = false
		if err != nil {
			m.kvErr = firstLine(err.Error())
		} else {
			m.kvErr = ""
			m.kvNextCursor = out.Cursor
			m.kvKeys = out.Keys
			m.kvSel = ""
			m.kvValue = dbcore.BoundedRedisValue{}
		}
		m.requestRepaint()
	}
	// The KV value lands.
	if v, err, ok := m.kvValueState.Take(); ok {
		m.kvValueLoading = false
		if err != nil {
			m.kvErr = firstLine(err.Error())
		} else {
			m.kvErr = ""
			m.kvValue = v
			m.kvSelKind = v.Value.Type
		}
		m.requestRepaint()
	}
	// The KV admin op lands: report it and refresh the current page.
	if op, err, ok := m.kvAdminState.Take(); ok {
		if err != nil {
			m.toast.Show(tr("键操作失败"), firstLine(err.Error()), ui.ToastError)
		} else {
			switch op {
			case "delete":
				m.toast.Show(tr("键已删除"), m.kvSel, ui.ToastSuccess)
				m.kvSel = ""
			case "rename":
				m.toast.Show(tr("键已重命名"), m.kvSel+" → "+m.kvRenameText, ui.ToastSuccess)
				m.kvSel = m.kvRenameText
			case "ttl":
				m.toast.Show(tr("TTL 已更新"), m.kvSel, ui.ToastSuccess)
			}
			m.startKVScan(m.kvCursor, false)
		}
		m.requestRepaint()
	}
	// The batch edit lands: report and refresh the browsed page.
	if out, err, ok := m.batch.Take(); ok {
		m.batchApplying = false
		if err != nil {
			m.batchErr = firstLine(err.Error())
			m.toast.Show(tr("批量编辑失败"), m.batchErr, ui.ToastError)
		} else {
			m.batchOpen = false
			m.toast.Show(tr("批量编辑完成"), fmt.Sprintf(tr("%d 条 UPDATE"), out.Count), ui.ToastSuccess)
			m.startBrowse(m.browseSchema, m.browseTable, 1)
		}
		m.requestRepaint()
	}
	// The data comparison lands: keep the report or the reason it failed.
	if rep, err, ok := m.cmp.Take(); ok {
		m.cmpRunning = false
		if err != nil {
			m.cmpErr = firstLine(err.Error())
		} else {
			m.cmpErr = ""
			m.rowDiffReport = rep
		}
		m.requestRepaint()
	}
	// The transfer lands: report and refresh the catalog when a table was created.
	if out, err, ok := m.xfer.Take(); ok {
		m.xferRunning = false
		if err != nil {
			m.xferErr = firstLine(err.Error())
			m.toast.Show(tr("数据传输失败"), m.xferErr, ui.ToastError)
		} else {
			m.xferOpen = false
			note := fmt.Sprintf(tr("%d 行 → %s.%s"), out.Rows, m.xferDstConn, m.xferDstTable)
			if out.Created {
				note += tr("（已建表）")
			}
			m.toast.Show(tr("传输完成"), note, ui.ToastSuccess)
			if m.xferDstConn == m.activeKey && out.Created {
				m.startLoad()
			}
		}
		m.requestRepaint()
	}
	// The whole-database sync lands: report per table, and reload the target's
	// catalog when it is the connection now displayed.
	if out, err, ok := m.syncState.Take(); ok {
		m.syncLanding(out, err)
		m.requestRepaint()
	}
	// The multi-table export lands: report files written, name any table
	// whose rows did not all fit the bound, close the wizard.
	if out, err, ok := m.multi.Take(); ok {
		m.multiRunning = false
		if err != nil || out.Err != "" {
			msg := out.Err
			if err != nil {
				msg = firstLine(err.Error())
			}
			m.multiErr = msg
			m.toast.Show(tr("多表导出出错"), msg, ui.ToastError)
		} else {
			m.multiOpen = false
			m.multiDone = fmt.Sprintf(tr("已导出 %d 个文件"), out.Files)
			// A short file that says nothing is the failure this line
			// prevents: the user cannot tell a full export from a
			// truncated one by looking at the file.
			if len(out.Dropped) > 0 {
				m.multiDropped = out.Dropped
				multiCap := resolveExportCap(m.settings.ExportRowLimit)
				m.multiDone += " · " + fmt.Sprintf(tr("%d 张表达到导出上限"), len(out.Dropped))
				m.toast.Show(tr("部分表被截断"),
					fmt.Sprintf(tr("%d 张表达到上限 %s 行，其余行未导出"), len(out.Dropped), formatThousands(multiCap)),
					ui.ToastWarning)
			} else {
				m.multiDropped = nil
				m.toast.Show(tr("多表导出完成"), m.multiDone, ui.ToastSuccess)
			}
		}
		m.requestRepaint()
	}
	// The AI generation lands. Only the answer is shown: a model that wraps
	// SQL in prose is normal, and the raw text stays available for review.
	if out, err, ok := m.aiGen.Take(); ok {
		m.aiBusy = false
		// A comparison owns the answer: it records the result per model and
		// starts the next one, instead of filling the single-answer fields.
		if m.aiCompareRunning() {
			m.aiCompareLanding(out, err)
			m.requestRepaint()
			return
		}
		turn := aiTurn{
			Question: m.aiGenKey.question,
			Provider: string(m.aiGenKey.provider),
			Model:    m.aiGenKey.model,
			Usage:    out.Usage,
		}
		m.aiTotalUsage.Add(out.Usage)
		if err != nil {
			turn.Err = firstLine(err.Error())
			m.aiErr = turn.Err
			m.aiSQL = ""
			m.aiRaw = ""
		} else {
			turn.Raw = out.Response
			m.aiRaw = out.Response
			if out.SQL == "" {
				turn.Err = tr("模型没有给出 SQL；看原文自行取用或换个问法。")
				m.aiErr = turn.Err
				m.aiSQL = ""
			} else {
				turn.SQL = out.SQL
				m.aiSQL = out.SQL
				m.aiErr = ""
				m.settings.AIProvider = string(m.aiGenKey.provider)
				m.settings.AIURL = m.aiGenKey.base
				saveSettings(m.settings)
			}
		}
		m.aiHist.add(turn)
		// An "@ai" directive rewrites its own line: the answer was asked for
		// in the editor, so it lands in the editor.
		if m.aiCommandPending != nil {
			m.finishAICommand(turn.SQL)
			m.requestRepaint()
		}
		// An explain-or-fix answer carries something extra: the corrected
		// statement (fix) or the prose (explain), kept separately so the
		// dialog can offer "apply" for one and plain reading for the other.
		if m.aiFixKind == aiFixStatement || m.aiFixKind == aiExplainStatement || m.aiFixKind == aiExplainError {
			m.storeAIFixAnswer(m.aiFixKind, aiGenerateResult{SQL: turn.SQL, Response: turn.Raw})
		}
		m.requestRepaint()
	}
	// The dialog's test probe lands: the result is the dialog's message.
	if _, err, ok := m.testConnState.Take(); ok && m.testGen != 0 {
		m.testing = false
		if err != nil {
			m.dialogErr = "测试失败：" + firstLine(err.Error())
		} else {
			m.dialogErr = ""
			m.testOk = "连接成功"
		}
	}
	// The adoption pass may have changed the connection map; the history pane
	// may have a new entry to show. Re-derive the frame's caches once, here.
	m.refreshDerivedViews()
}

// --- keyset paging ----------------------------------------------------------

// captureAfter snapshots the last row's sort-column value for the next page's
// keyset cursor. Called when a browse result lands.
func (m *model) captureAfter(res *resultView) {
	m.browseAfter = nil
	if res == nil || len(res.Rows) == 0 || m.browseSort == nil {
		return
	}
	col := -1
	for i, name := range res.Columns {
		if strings.EqualFold(name, m.browseSort.Col) {
			col = i
			break
		}
	}
	if col < 0 {
		return
	}
	last := res.Rows[len(res.Rows)-1]
	if col >= len(last) {
		return
	}
	text := last[col]
	switch {
	case text == NULLMark:
		m.browseAfter = []afterValue{{Kind: 4}}
	case isNumericText(text):
		if v, err := strconv.ParseInt(text, 10, 64); err == nil {
			m.browseAfter = []afterValue{{Kind: 1, I: v}}
		} else if f, err := strconv.ParseFloat(text, 64); err == nil {
			m.browseAfter = []afterValue{{Kind: 2, F: f}}
		}
	default:
		m.browseAfter = []afterValue{{Kind: 3, S: text}}
	}
}

func isNumericText(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// decodeAfter converts the stored cursor into kernel values.
func decodeAfter(stored []afterValue) []dbcore.Value {
	if len(stored) == 0 {
		return nil
	}
	out := make([]dbcore.Value, 0, len(stored))
	for _, a := range stored {
		switch a.Kind {
		case 1:
			out = append(out, dbcore.Value{Kind: dbcore.ValInt, I: a.I})
		case 2:
			out = append(out, dbcore.Value{Kind: dbcore.ValFloat, F: a.F})
		case 3:
			out = append(out, dbcore.Value{Kind: dbcore.ValText, S: a.S})
		case 4:
			out = append(out, dbcore.Value{Kind: dbcore.ValNull})
		}
	}
	return out
}

// persistLastConnect records the pre-connect name when the setting is on.
func (m *model) persistLastConnect(name string) {
	if m.settings.LastConnect != "" {
		m.settings.LastConnect = name
		saveSettings(m.settings)
	}
}

// statusText is the cached header status line, re-derived in the adopt pass
// (per-frame Sprintf of unchanged text is the hot-path allocation the
// framework's rules call out). Empty means "未连接"; a dead connection says so.
func (m *model) statusText() string { return m.statusCache }

// applyFilter re-derives the grid's filtered rows from the current filter
// text. Called where the field is declared: binding writes happen in the
// declaring paint, so the view follows on the same frame the text changed.
func (m *model) applyFilter() {
	if m.result == nil {
		return
	}
	m.filteredRows = filterRows(m.result.Rows, len(m.result.Columns), m.filter)
}

// selectResult switches the active result tab: m.result follows the chosen
// set and the grid's per-result view state (filter, cell, transpose) resets,
// exactly as a fresh run would.
func (m *model) selectResult(i int) {
	if i < 0 || i >= len(m.results) {
		return
	}
	m.resultIdx = i
	m.result = m.results[i]
	m.filteredRows = nil
	m.applyFilter()
	m.hiddenCols = nil
	m.cellCol = 0
	m.transposed = false
	m.cellDetail = false
	m.multiRows = nil
	m.selectAnchor = 0
	m.queryGrid.ClearSort()
	m.requestRepaint()
}

func (m *model) statusLine() string { return m.statusText() }

func (m *model) refreshStatusCache() {
	conn := m.activeConn()
	switch {
	case conn == nil:
		m.statusCache = ""
	case conn.Dead():
		m.statusCache = fmt.Sprintf(tr("%s · %s · 已断线"), engineLabel(conn.Profile.Kind), conn.Profile.Name)
	default:
		m.statusCache = fmt.Sprintf("%s · %s", engineLabel(conn.Profile.Kind), conn.Profile.Name)
	}
}

// reconnect drops the dead connection and re-arms its profile. The password
// is re-read from the OS store (the model never kept it).
func (m *model) reconnect(name string) {
	m.closeSessionsForContainer(name)
	if conn := m.conns[name]; conn != nil {
		conn.Close()
		delete(m.conns, name)
	}
	m.activeKey = ""
	m.connectSaved(name)
}

// closeAllSessions closes every dedicated session owned by any console.
func (m *model) closeAllSessions() {
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.sessionConn != nil {
			if con.exec != nil && con.running {
				con.exec.Cancel()
			}
			con.running = false
			con.sessionConn.Close()
			con.sessionConn = nil
		}
	}
}

// closeSessionsForContainer rolls back and closes every dedicated session
// bound to the named connection container (or all containers when name=="").
func (m *model) closeSessionsForContainer(name string) {
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.sessionConn == nil {
			continue
		}
		if name == "" || con.pinnedTo == name || (con.pinnedTo == "" && m.activeKey == name) {
			if con.exec != nil {
				con.exec.Cancel()
			}
			con.running = false
			con.sessionConn.Close()
			con.sessionConn = nil
		}
	}
}

func (m *model) activeConn() *dbConn { return m.conns[m.activeKey] }

// switchConnection is the connection picker's reaction: the panes now address
// a different connection. Clear everything owned by the previous one and load
// the new one's catalog, so a tree row never browses on the wrong connection.
func (m *model) switchConnection(name string) {
	if m.activeKey != name {
		return // a newer switch already happened; do not load a stale choice
	}
	conn := m.conns[name]
	if conn == nil {
		return
	}
	m.schemas, m.schemaErr = nil, ""
	m.catalogGeneration = ""
	m.catalogVersion++
	m.tree.rebuild(nil, m.catalogVersion)
	m.result, m.results, m.messages, m.runErr = nil, nil, nil, ""
	m.browseData, m.browseErr, m.browsing = nil, "", false
	m.browseSchema, m.browseTable, m.browsePage = "", "", 1
	m.detail, m.detailErr = nil, ""
	// Seed from this connection's cached catalog so the tree paints at once,
	// then refresh from the server.
	if cached := cachedSchemas(conn.Profile); len(cached) > 0 {
		m.schemas = cached
		m.catalogGeneration = catalogGenerationFor(conn.Profile)
		conn.setCatalogVersion(m.catalogGeneration)
		m.catalogVersion++
		m.tree.rebuild(m.schemas, m.catalogVersion)
	}
	m.startLoad()
	m.requestRepaint()
}

func (m *model) disconnect() {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.closeSessionsForContainer(conn.Profile.Name)
	conn.Close()
	delete(m.conns, conn.Profile.Name)
	// Move to another live connection if there is one.
	for k := range m.conns {
		m.activeKey = k
		break
	}
	if len(m.conns) == 0 {
		m.activeKey = ""
	}
	m.result, m.runErr, m.running = nil, "", false
	m.results, m.resultIdx = nil, 0
	if m.activeKey != "" {
		// Moving to another live connection has the same stale-catalog risk as
		// the picker: reuse the one switch path rather than a partial clear.
		m.switchConnection(m.activeKey)
	} else {
		m.schemas, m.schemaErr = nil, ""
		m.browseData, m.browseErr, m.browsing = nil, "", false
		m.browseSchema, m.browseTable, m.browsePage = "", "", 1
	}
}

func (m *model) startLoadIfConnected() {
	if m.activeConn() != nil {
		m.startLoad()
	} else {
		m.schemas, m.schemaErr = nil, ""
	}
}

// --- actions ---

func (m *model) openDialog() {
	m.editIndex = -1
	m.editing = connProfile{Kind: builtInKind}
	m.portText = ""
	m.password = ""
	m.sshPassword = ""
	m.sshPortText = ""
	m.proxyPortText = ""
	m.proxyPassword = ""
	m.dialogErr = ""
	m.editOpen = true
}

func (m *model) startEdit(i int) {
	if i < 0 || i >= len(m.profiles) {
		return
	}
	p := m.profiles[i]
	m.editIndex = i
	m.editing = p
	m.portText = ""
	if p.Port > 0 {
		m.portText = strconv.Itoa(p.Port)
	}
	m.password = loadStoredSecret(p.Name)
	m.sshPassword = loadStoredSSHSecret(p.Name)
	m.sshPortText = ""
	if p.SSHPort > 0 {
		m.sshPortText = strconv.Itoa(p.SSHPort)
	}
	m.proxyPortText = ""
	if p.ProxyPort > 0 {
		m.proxyPortText = strconv.Itoa(p.ProxyPort)
	}
	if m.editing.SSHAuth == "" {
		m.editing.SSHAuth = "password"
	}
	if m.editing.ProxyType == "" {
		m.editing.ProxyType = proxyTypeSocks5
	}
	m.dialogErr = ""
	m.editOpen = true
}

func (m *model) saveAndConnect() {
	p := m.editing
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		m.dialogErr = "给连接起个名字"
		return
	}
	if p.Kind == builtInKind || p.Kind == "duckdb" {
		// SQLite and DuckDB are embedded: their address is a file path.
		// Blank the network fields so a stale host cannot confuse the UI,
		// but keep File — it is the whole address.
		p.Host, p.Port, p.User, p.Database, p.SSLMode = "", 0, "", "", ""
	} else {
		p.Host = strings.TrimSpace(p.Host)
		if p.Host == "" {
			m.dialogErr = "主机地址必填"
			return
		}
		port := p.Port
		if strings.TrimSpace(m.portText) != "" {
			v, err := strconv.Atoi(strings.TrimSpace(m.portText))
			if err != nil || v < 1 || v > 65535 {
				m.dialogErr = "端口必须是 1..65535 的数字"
				return
			}
			port = v
		}
		if port == 0 {
			port = dbcore.DefaultPort(dbcore.DatabaseKind(p.Kind))
		}
		p.Port = port
		// SSH tunnel fields: validate when enabled (the bastion's port
		// defaults to 22; user and host are required, as in DBeaver).
		if p.SSHEnabled {
			p.SSHHost = strings.TrimSpace(p.SSHHost)
			p.SSHUser = strings.TrimSpace(p.SSHUser)
			if p.SSHHost == "" {
				m.dialogErr = "SSH 主机必填"
				return
			}
			if p.SSHUser == "" {
				m.dialogErr = "SSH 用户必填"
				return
			}
			if p.SSHAuth == "" {
				p.SSHAuth = "password"
			}
			if p.SSHAuth == "key" && strings.TrimSpace(p.SSHKeyPath) == "" {
				m.dialogErr = "SSH 私钥路径必填"
				return
			}
			p.SSHPort = 22
			if strings.TrimSpace(m.sshPortText) != "" {
				v, err := strconv.Atoi(strings.TrimSpace(m.sshPortText))
				if err != nil || v < 1 || v > 65535 {
					m.dialogErr = "SSH 端口必须是 1..65535 的数字"
					return
				}
				p.SSHPort = v
			}
		} else {
			p.SSHHost, p.SSHPort, p.SSHUser, p.SSHAuth, p.SSHKeyPath, p.SSHAgentSocket = "", 0, "", "", "", ""
		}
		// Proxy fields: validated when enabled. The proxy has no default
		// port, so a missing port is a real error, not a fallback.
		if p.ProxyEnabled {
			p.ProxyType = strings.TrimSpace(p.ProxyType)
			if p.ProxyType != proxyTypeSocks5 && p.ProxyType != proxyTypeHTTP {
				m.dialogErr = "代理类型只能是 socks5 或 http"
				return
			}
			p.ProxyHost = strings.TrimSpace(p.ProxyHost)
			if p.ProxyHost == "" {
				m.dialogErr = "代理主机必填"
				return
			}
			if strings.TrimSpace(m.proxyPortText) == "" {
				m.dialogErr = "代理端口必填（无默认值）"
				return
			}
			v, err := strconv.Atoi(strings.TrimSpace(m.proxyPortText))
			if err != nil || v < 1 || v > 65535 {
				m.dialogErr = "代理端口必须是 1..65535 的数字"
				return
			}
			p.ProxyPort = v
		} else {
			p.ProxyType, p.ProxyHost, p.ProxyPort, p.ProxyUser = "", "", 0, ""
		}
	}
	if m.editIndex >= 0 && m.editIndex < len(m.profiles) {
		old := m.profiles[m.editIndex].Name
		if old != p.Name {
			deleteStoredSecret(old)
		}
		m.profiles[m.editIndex] = p
	} else {
		for _, existing := range m.profiles {
			if existing.Name == p.Name {
				m.dialogErr = "同名连接已存在"
				return
			}
		}
		m.profiles = append(m.profiles, p)
	}
	warned := saveProfiles(m.profiles, map[string]string{p.Name: m.password}, map[string]string{p.Name: m.sshPassword}, map[string]string{p.Name: m.proxyPassword})
	// A failure to write connections.json is fatal for this action: the user
	// would otherwise "connect" with no saved profile and lose the config on
	// the next launch. Surface it and keep the dialog open for a retry.
	for _, w := range warned {
		if strings.HasPrefix(w, tr("无法保存连接配置")) {
			m.dialogErr = w
			return
		}
	}
	if len(warned) > 0 {
		m.toast.Show(tr("已保存（无密码）"), tr("系统凭据库拒绝存储，下次会话需重输"), ui.ToastWarning)
	}
	m.dialogErr = ""
	m.editOpen = false
	m.gen++
	m.connectKey = connectKey{profile: p, password: m.password, sshPassword: m.sshPassword, proxyPassword: m.proxyPassword, gen: m.gen}
	m.requestRepaint()
}

func (m *model) deleteProfile() {
	if m.editIndex >= 0 && m.editIndex < len(m.profiles) {
		name := m.profiles[m.editIndex].Name
		deleteStoredSecret(name)
		m.profiles = append(m.profiles[:m.editIndex], m.profiles[m.editIndex+1:]...)
		saveProfiles(m.profiles, nil, nil, nil)
	}
	m.editOpen = false
}

// deleteProfileAt deletes the profile a navigator row named (the context
// menu's action): same store write as the dialog's 删除, minus the dialog.
func (m *model) deleteProfileAt(i int) {
	if i < 0 || i >= len(m.profiles) {
		return
	}
	name := m.profiles[i].Name
	deleteStoredSecret(name)
	m.profiles = append(m.profiles[:i], m.profiles[i+1:]...)
	saveProfiles(m.profiles, nil, nil, nil)
	m.requestRepaint()
}

// reopenLastTable switches to the connection named and re-opens the table it
// last had browsed (the context menu's 打开数据: two clicks instead of
// connect, find the table, click it). The last table lives per profile.
func (m *model) reopenLastTable(profile string) {
	last, ok := m.lastBrowse[profile]
	m.connectSaved(profile)
	if ok && last.table != "" {
		m.gen++
		m.pendingOpen = last
	}
}

// noteBrowse remembers the table a connection last browsed (the adopt pass
// calls it when a browse lands).
func (m *model) noteBrowse(schema, table string) {
	if m.activeKey == "" || table == "" {
		return
	}
	if m.lastBrowse == nil {
		m.lastBrowse = map[string]lastTable{}
	}
	m.lastBrowse[m.activeKey] = lastTable{schema: schema, table: table}
}

// lastTable is a connection's most recently browsed table.
type lastTable struct {
	schema string
	table  string
}

// duplicateProfile opens the connection dialog pre-filled with a copy: the
// name suffixed "副本", everything else identical (DBeaver's "create a copy").
func (m *model) duplicateProfile(i int) {
	if i < 0 || i >= len(m.profiles) {
		return
	}
	m.editing = m.profiles[i]
	m.editing.Name = m.profiles[i].Name + "副本"
	m.editIndex = -1 // a new profile, not an edit
	m.password = loadStoredSecret(m.profiles[i].Name)
	m.dialogErr = ""
	m.editOpen = true
	m.requestRepaint()
}

// testConnection arms the dialog's probe with the form's current parameters
// (DBeaver's "Test Connection"): nothing is saved, the outcome lands back in
// the dialog as a message.
func (m *model) testConnection() {
	if m.testing {
		return
	}
	// The dialog edits the ports as TEXT (m.portText and friends) while the
	// profile keeps numbers. Save normalizes them; the probe must do the same,
	// or "test connection" runs with the port the profile had BEFORE the user
	// typed a new one — which is exactly how a probe fails against a form that
	// looks correct.
	p := m.editing
	m.applyPortFields(&p)
	if strings.TrimSpace(p.Name) == "" {
		p.Name = "probe"
	}
	m.gen++
	m.testGen = m.gen
	m.testConnKey = connectKey{profile: p, password: m.password, sshPassword: m.sshPassword, proxyPassword: m.proxyPassword, gen: m.gen}
	m.testing = true
	m.dialogErr = ""
	m.requestRepaint()
}

// moveCompletion moves the highlighted candidate, wrapping at both ends so
// Up from the first row lands on the last (DBeaver's behaviour).
func (m *model) moveCompletion(delta int) {
	n := len(m.completeOpts)
	if n == 0 {
		return
	}
	cur := m.completeSelected
	if cur < 0 || cur >= n {
		cur = 0
	} else {
		cur = (cur + delta + n) % n
	}
	m.completeSelected = cur
	m.completeList.Select(cur)
	m.requestRepaint()
}

// completionKey handles the arrow keys for the completion popup from the
// editor's own key route. The editor keeps the focus — taking it away would
// make the popup modal — and this hook runs before the TextArea moves its
// caret, so the arrows move the highlighted candidate instead.
func (m *model) completionKey(event gfx.KeyEvent) gfx.EventResult {
	if !m.completeOpen || len(m.completeOpts) == 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEnter:
		if i := m.completeSelected; i >= 0 && i < len(m.completeOpts) {
			m.completeChoose(m.completeOpts[i])
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyUp:
		m.moveCompletion(-1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyDown:
		m.moveCompletion(1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEscape:
		m.completeOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// autocompleteOnEdit fires the completion when the editor's text changed
// since the last paint. It keeps its own snapshot instead of asking the
// framework's Box.Changed: bindings are settled at the END of a paint, so by
// the time the caller reaches the editor the flag has already been consumed.
// A render test drives a real keystroke through the frame to prove this path.
func (m *model) autocompleteOnEdit() {
	text := m.editorText()
	// The first snapshot establishes the baseline and never fires: an empty
	// editor equals an empty baseline, so comparing first would make the very
	// first real edit compare against itself.
	if !m.editorSnapInit {
		m.editorSeen = text
		m.editorSnapInit = true
		return
	}
	if text == m.editorSeen {
		return
	}
	m.editorSeen = text
	if m.completeOpen {
		// The user kept typing while the popup was open. Refresh its
		// candidates and prefix instead of freezing the old list — a popup
		// that ignores further edits feels like a modal that took the input.
		m.refreshCompletion()
		return
	}
	m.autocompleteAfterTyping()
}

// refreshCompletion recomputes the popup from the current caret text while
// it is already open. Unlike openComplete it keeps the highlighted row where
// the user put it with the arrows, and closes the popup if nothing matches —
// a stale empty list is worse than closing.
func (m *model) refreshCompletion() {
	before, after := m.splitAtCaret(m.editorText())
	aliases := aliasContext(before)
	m.completeBefore, m.completeAfter = before, after
	sem := completeAt(before, after, m.catalogNames(), m.catalogColumns(), aliases, 30)
	m.completeOpts, m.completeKinds = rankCandidates(sem.Candidates, sem.Kinds, completionGroup, m.completeMRU)
	m.completeHints = m.hintsFor(m.completeOpts)
	m.completeWord = sem.Prefix
	if len(m.completeOpts) == 0 {
		m.completeOpen = false
		return
	}
	if i := m.completeList.Selected(); i < 0 || i >= len(m.completeOpts) {
		m.completeList.Select(0)
		m.completeSelected = 0
	}
}

// autocompleteAfterTyping opens the completion list after an edit, when the
// caret sits right after a word character. That is the trigger DBeaver uses:
// typing "se" pops the list, typing a space or a newline does not.
//
// It stays quiet when a popup is already open, so it cannot fight the user's
// Ctrl+Space or reopen a list they just dismissed by choosing. Two characters
// are the minimum prefix: opening on the first keystroke of a word would flash
// the list constantly.
func (m *model) autocompleteAfterTyping() {
	before := m.textBeforeCaret()
	runes := []rune(before)
	if len(runes) == 0 {
		return
	}
	// Only right after a word character: a space, a quote, a paren or a dot
	// means the user is between tokens (the dot has its own trigger).
	if !isIdentRune(runes[len(runes)-1]) {
		return
	}
	if len(trailingWord(before)) < 2 {
		return
	}
	m.openComplete()
}

// applyPortFields copies the dialog's text ports into the profile. An
// unparseable value is left as-is: save reports the error properly, and the
// probe then fails on the real connection rather than on a parse the user
// cannot see.
//
// It also normalizes the disabled-tunnel fields. The dialog keeps a default
// proxy TYPE selected even when the checkbox is off; save clears it, but a
// probe that skips that normalization would try to open a proxy with no host
// and report "代理主机未填" for a connection with no proxy at all.
func (m *model) applyPortFields(p *connProfile) {
	if v := strings.TrimSpace(m.portText); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			p.Port = n
		}
	}
	if p.Port == 0 {
		p.Port = dbcore.DefaultPort(dbcore.DatabaseKind(p.Kind))
	}
	if !p.SSHEnabled {
		p.SSHHost, p.SSHPort, p.SSHUser = "", 0, ""
	} else if v := strings.TrimSpace(m.sshPortText); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			p.SSHPort = n
		}
	}
	if !p.ProxyEnabled {
		p.ProxyType, p.ProxyHost, p.ProxyPort, p.ProxyUser = "", "", 0, ""
	} else if v := strings.TrimSpace(m.proxyPortText); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			p.ProxyPort = n
		}
	}
}

// validateForm is the connection dialog's live hint: what is wrong with the
// form as typed, before the user reaches for save (DBeaver's inline
// validation). It returns "" when the form would save. This is a hint, not
// the gate — saveAndConnect re-validates and reports into dialogErr.
func (m *model) validateForm() string {
	p := m.editing
	if strings.TrimSpace(p.Name) == "" {
		return "给连接起个名字"
	}
	if p.Kind == builtInKind || p.Kind == "duckdb" {
		// Both embedded engines address a file, not a host. An empty path
		// means an in-memory database and needs no directory check.
		if f := strings.TrimSpace(p.File); f != "" && f != ":memory:" {
			if _, err := os.Stat(filepath.Dir(f)); err != nil {
				return "数据库文件所在目录不存在"
			}
		}
		return ""
	}
	if strings.TrimSpace(p.Host) == "" {
		return "主机地址必填"
	}
	if p.Port < 1 || p.Port > 65535 {
		return "端口必须是 1..65535 的数字"
	}
	if strings.TrimSpace(p.User) == "" {
		return "用户名必填"
	}
	return ""
}

func (m *model) connectSaved(name string) {
	for _, p := range m.profiles {
		if p.Name == name {
			m.gen++
			m.connectKey = connectKey{profile: p, password: loadStoredSecret(name), sshPassword: loadStoredSSHSecret(name), proxyPassword: loadStoredProxySecret(name), gen: m.gen}
			m.requestRepaint()
			return
		}
	}
}

func (m *model) deferConnect(name string) {
	for _, p := range m.profiles {
		if p.Name == name {
			log.Printf("[defer] arming %q gen=%d", name, m.gen+1)
			m.gen++
			m.connectKey = connectKey{profile: p, password: loadStoredSecret(name), sshPassword: loadStoredSSHSecret(name), proxyPassword: loadStoredProxySecret(name), gen: m.gen}
			return
		}
	}
	log.Printf("[defer] profile %q not found (%d profiles)", name, len(m.profiles))
}

func (m *model) startLoad() {
	if m.activeConn() == nil {
		return
	}
	m.gen++
	m.loadKey = loadKey{conn: m.activeConn(), gen: m.gen}
	m.requestRepaint()
}

func (m *model) runEditor() {
	m.runEditorText(m.query.Text(), false)
}

func (m *model) runCurrentStatement() {
	m.runEditorText(currentStatement(m.query.Text()), true)
}

func (m *model) runEditorText(sql string, single bool) {
	container := m.containerForConsole(m.activeConsole())
	if container == nil || m.activeConsole().running {
		return
	}
	if strings.TrimSpace(sql) == "" {
		m.runErr = "先输入一条语句"
		m.requestRepaint()
		return
	}
	guard := writeGuard{Level: m.settings.GuardLevel}
	stmts := splitStatements(sql)
	if single {
		stmts = []string{sql}
	}
	for _, stmt := range stmts {
		q := guard.check(stmt)
		if q != "" {
			if q == "REFUSE" {
				m.runErr = "已拒绝：写语句缺少 WHERE（防护档位：无 WHERE 拒绝）"
				m.requestRepaint()
				return
			}
			m.confirmQuestion = q
			m.confirmStmts = sql
			m.confirmBound = ""
			m.confirmConsole = m.activeConsole().sessionID
			m.confirmOpen = true
			return
		}
	}
	m.executeNow(sql)
}

func (m *model) executeNow(sql string) {
	if m.activeConn() == nil {
		return
	}
	// executeNow comes from the editor and its confirm/DDL paths: route
	// through the console session unless an explicit non-editor caller
	// armed m.confirmConsole/m.paramConsole.
	if names := sqlParamNames(sql); len(names) > 0 {
		m.paramPendingSQL = sql
		m.paramRows = m.paramRowsFor(names)
		m.paramOpen = true
		if m.paramConsole == "" {
			m.paramConsole = m.activeConsole().sessionID
		}
		m.requestRepaint()
		return
	}
	con := m.activeConsole()
	cid := m.confirmConsole
	if m.paramConsole != "" {
		cid = m.paramConsole
	}
	m.confirmConsole, m.paramConsole = "", ""
	if cid != "" {
		if target := m.sessionByID(cid); target != nil {
			m.armConsoleRun(target, sql, "", false)
			return
		}
	}
	m.armConsoleRun(con, sql, "", false)
}

func (m *model) paramRowsFor(names []string) []paramRow {
	rows := make([]paramRow, len(names))
	for i, name := range names {
		rows[i] = paramRow{Name: name, Value: m.paramValues[name]}
	}
	return rows
}

// startRun arms a model-wide run (grid DML / non-console callers).
func (m *model) startRun(sql, params string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.gen++
	m.qKey = queryKey{conn: conn, sql: sql, params: params, ec: userExec(), gen: m.gen}
	m.running = true
	m.beginRun(conn, sql)
	m.runErr = ""
	m.lastExecutedSQL = sql
	m.execRecorder.record(userExec(), historyEntry{
		At: time.Now(), Conn: conn.Profile.Name, SQL: sql,
	})
	m.requestRepaint()
}

// armConsoleRun starts (or queues session opening for) one console run.
func (m *model) armConsoleRun(con *sqlConsole, sql, params string, explain bool) {
	container := m.containerForConsole(con)
	if container == nil || con.running {
		return
	}
	conn := container
	openSession := false
	if con.usesDedicatedSession() && supportsIndependentSessions(container) {
		if con.sessionConn != nil {
			conn = con.sessionConn
		} else {
			openSession = true
		}
	} else if con.usesDedicatedSession() && !supportsIndependentSessions(container) && container.Driver != nil && container.Profile.File != "" {
		// File-backed container that already has a sessionConn: reuse it.
		if con.sessionConn != nil {
			conn = con.sessionConn
		}
	}
	// Containers that share the primary connection run through the
	// model-wide m.exec so m.qKey observes the armed run (grid/tests/pickers).
	if !openSession && con.sessionConn == nil {
		m.gen++
		m.qKey = queryKey{conn: container, sql: sql, params: params, explain: explain, ec: userExec(), gen: m.gen}
		m.running = true
		m.beginRun(conn, sql)
		m.runErr = ""
		m.lastExecutedSQL = sql
		m.execRecorder.record(userExec(), historyEntry{
			At: time.Now(), Conn: conn.Profile.Name, SQL: sql,
		})
		m.requestRepaint()
		return
	}
	m.gen++
	key := queryKey{conn: conn, sql: sql, params: params, explain: explain, ec: userExec(), gen: m.gen, consoleID: con.sessionID, openSession: openSession}
	con.execKey = key
	if con.exec == nil {
		con.exec = ui.NewEffectKeyed(m.consoleExecRun)
	}
	con.running = true
	m.running = true
	m.beginRun(conn, sql)
	m.runErr = ""
	m.lastExecutedSQL = sql
	m.execRecorder.record(userExec(), historyEntry{
		At: time.Now(), Conn: conn.Profile.Name, SQL: sql,
	})
	m.requestRepaint()
}

func (m *model) submitParams() {
	if len(m.paramRows) == 0 || m.paramPendingSQL == "" {
		m.paramOpen = false
		return
	}
	if m.paramValues == nil {
		m.paramValues = map[string]string{}
	}
	for _, r := range m.paramRows {
		m.paramValues[r.Name] = r.Value
	}
	sql := m.paramPendingSQL
	m.paramPendingSQL = ""
	m.paramOpen = false
	params := encodeParamValues(m.paramRows)
	cid := m.paramConsole
	m.paramConsole = ""
	if cid == "" {
		cid = m.activeConsole().sessionID
	}
	if con := m.sessionByID(cid); con != nil {
		m.armConsoleRun(con, sql, params, false)
		return
	}
	m.startRun(sql, params)
}

func (m *model) cancelParams() {
	m.paramOpen = false
	m.paramPendingSQL = ""
	m.paramConsole = ""
	m.requestRepaint()
}

// setRunPurpose / getRunPurpose bridge the effect worker and the UI thread
// without sharing an unsynchronized string field.
func (m *model) setRunPurpose(p execPurpose) {
	m.queryCancelMu.Lock()
	m.runPurpose = p
	m.queryCancelMu.Unlock()
}

func (m *model) getRunPurpose() execPurpose {
	m.queryCancelMu.Lock()
	defer m.queryCancelMu.Unlock()
	return m.runPurpose
}

// beginRun records what is running: the statement, the connection and the
// moment it started. The running-query panel reads them.
func (m *model) beginRun(conn *dbConn, sql string) {
	m.runSQL = sql
	m.runStarted = time.Now()
	m.runCancelled = false
	if conn != nil {
		m.runConn = conn.Profile.Name
	} else {
		m.runConn = ""
	}
}

// endRun clears the running statement when the run lands.
func (m *model) endRun() {
	m.runSQL = ""
	m.runStarted = time.Time{}
	m.runCancelled = false
	m.setRunPurpose("")
}

// queryCancelEntry is one in-flight run's cancel handle. ConsoleID ties a
// query run to the editor tab that started it; browse runs have no console and
// are stopped by the grid's own button.
type queryCancelEntry struct {
	Gen       int
	ConsoleID string
	Kind      string // "query" or "browse"
	Cancel    context.CancelFunc
}

// registerCancel wraps ctx with a cancel that is removed from the registry on
// completion. Called from the effect worker, never from the UI thread.
func (m *model) registerCancel(ctx context.Context, gen int, entry queryCancelEntry) (context.Context, func()) {
	runCtx, cancel := context.WithCancel(ctx)
	entry.Gen = gen
	entry.Cancel = cancel
	m.queryCancelMu.Lock()
	if m.queryCancels == nil {
		m.queryCancels = make(map[int]queryCancelEntry)
	}
	m.queryCancels[gen] = entry
	m.queryCancelMu.Unlock()
	return runCtx, func() {
		m.queryCancelMu.Lock()
		if _, ok := m.queryCancels[gen]; ok {
			delete(m.queryCancels, gen)
		}
		m.queryCancelMu.Unlock()
		cancel()
	}
}

// cancelMatching cancels only the registry entries matching pred, and returns
// how many were cancelled. It never touches the connection scope.
func (m *model) cancelMatching(pred func(queryCancelEntry) bool) int {
	m.queryCancelMu.Lock()
	var cancels []context.CancelFunc
	for _, e := range m.queryCancels {
		if pred(e) && e.Cancel != nil {
			cancels = append(cancels, e.Cancel)
			e.Cancel = nil
			m.queryCancels[e.Gen] = e
		}
	}
	m.queryCancelMu.Unlock()
	for _, cf := range cancels {
		cf()
	}
	return len(cancels)
}

// cancelQuery aborts the statement in flight for the active console only.
func (m *model) cancelQuery() {
	con := m.activeConsole()
	if m.containerForConsole(con) == nil {
		return
	}
	m.runCancelled = true
	if con != nil {
		con.cancelled = true
	}
	cid := ""
	if con != nil {
		cid = con.sessionID
	}
	m.cancelMatching(func(e queryCancelEntry) bool {
		return e.Kind == "query" && e.ConsoleID == cid
	})
	m.requestRepaint()
}

// cancelBrowse aborts the in-flight grid page read without touching any SQL
// console run or the connection scope.
func (m *model) cancelBrowse() {
	m.cancelMatching(func(e queryCancelEntry) bool {
		return e.Kind == "browse"
	})
	m.browsing = false
	m.browseErr = tr("已停止翻页")
	m.requestRepaint()
}

// explainSelection wraps the editor's first statement in the engine's plan
// statement and runs it. A script explains its first statement — the plan of
// a script is ambiguous — and the header note says which one.
func (m *model) explainEditor() {
	con := m.activeConsole()
	if m.containerForConsole(con) == nil || con.running {
		return
	}
	stmts := splitStatements(m.query.Text())
	if len(stmts) == 0 {
		m.runErr = "先输入一条语句"
		m.requestRepaint()
		return
	}
	m.armConsoleRun(con, stmts[0], "", true)
}

// startSearch arms the full-text search across all loaded catalog tables that
// have text columns. Only tables expanded in the navigator carry columns; the
// status line says so when the catalog has none loaded.
func (m *model) startSearch() {
	conn := m.activeConn()
	if conn == nil || m.searchRunning {
		return
	}
	term := strings.TrimSpace(m.searchTerm)
	if term == "" {
		m.searchErr = "先输入要搜索的文本"
		m.requestRepaint()
		return
	}
	cols := searchableColumns(m.schemas)
	var packed []string
	for key, cc := range cols {
		if len(cc) == 0 {
			continue
		}
		parts := strings.Split(key, "\x00")
		schema, table := "", key
		if len(parts) == 2 {
			schema, table = parts[0], parts[1]
		}
		var names []string
		for _, c := range cc {
			names = append(names, c.Name)
		}
		packed = append(packed, schema+"\x00"+table+"\x00"+strings.Join(names, ","))
	}
	if len(packed) == 0 {
		m.searchErr = "没有可搜索的列：请先在对象树里展开表以加载列"
		m.requestRepaint()
		return
	}
	m.gen++
	m.searchKey = searchKey{conn: conn, term: term, tables: strings.Join(packed, "\x01"), gen: m.gen}
	m.searchRunning = true
	m.searchErr = ""
	m.tab = tabSearch
	m.requestRepaint()
}

// primaryKeyOf reads a table's primary-key column names through the kernel
// catalog; a table without one answers nil (the diff falls back to whole-row
// keys).
func primaryKeyOf(ctx context.Context, conn *dbConn, schema, table string) []string {
	cols, ok := conn.tableColumns(ctx, schema, table)
	if !ok {
		return nil
	}
	var pks []string
	for _, c := range cols {
		if c.IsPrimaryKey {
			pks = append(pks, c.Name)
		}
	}
	return pks
}

// armDataCompare validates the data-diff form and arms the comparison effect.
func (m *model) armDataCompare() {
	if m.cmpRunning {
		return
	}
	left := m.activeConn()
	if left == nil {
		m.cmpErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	right := m.conns[m.cmpTargetConn]
	if right == nil {
		m.cmpErr = tr("选择对比目标连接")
		m.requestRepaint()
		return
	}
	table := strings.TrimSpace(m.cmpTable)
	if table == "" {
		table = m.browseTable
	}
	if table == "" {
		m.cmpErr = tr("先选择要对比的表")
		m.requestRepaint()
		return
	}
	m.gen++
	m.cmpKey = cmpKey{
		left: left, right: right,
		schema:     m.browseSchemaOrDefault(),
		leftTable:  table,
		rightTable: table,
		limit:      5000,
		gen:        m.gen,
	}
	m.cmpRunning = true
	m.cmpErr = ""
	m.requestRepaint()
}

// pickColumnFor opens the browse grid's column chooser for one cell action
// (Viva's Table reports row clicks only, so the column is asked explicitly).
func (m *model) pickColumnFor(action string) {
	if m.browseData == nil || len(m.browseData.Columns) == 0 {
		return
	}
	if action == "batch" {
		if n := len(m.selectedRows(&m.browseGrid, len(m.browseData.Rows))); n == 0 {
			m.toast.Show(tr("未选中行"), tr("先在网格里选中要编辑的行"), ui.ToastWarning)
			m.requestRepaint()
			return
		}
	}
	m.colPickFor = action
	m.colPickOpen = true
	m.requestRepaint()
}

// chooseColumn applies the picked column and dispatches the pending action.
func (m *model) chooseColumn(i int) {
	m.colPickOpen = false
	if m.browseData == nil || i < 0 || i >= len(m.browseData.Columns) {
		m.colPickFor = ""
		m.requestRepaint()
		return
	}
	m.editCol = i
	action := m.colPickFor
	m.colPickFor = ""
	switch action {
	case "edit":
		m.editCell()
	case "copy":
		if v, ok := m.browseCellValue(); ok {
			if err := app.SetClipboardText(v); err == nil {
				m.toast.Show(tr("已复制单元格"), firstLine(v), ui.ToastSuccess)
			}
		}
	case "filter":
		m.useBrowseCellInFilter()
	case "view":
		m.openCellViewer()
	case "batch":
		m.batchCol = m.browseData.Columns[i]
		m.batchOpen = true
	case "paste":
		// The column chooser set editCol to the paste anchor.
		m.pasteIntoGrid()
	}
	m.requestRepaint()
}

// openCellViewer opens one browse cell's full text (long text / BLOB-ish
// values read better in the viewer than clipped in a grid column).
func (m *model) openCellViewer() {
	if m.browseData == nil {
		return
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) || m.editCol < 0 || m.editCol >= len(m.browseData.Columns) {
		return
	}
	m.cellViewerCol = m.browseData.Columns[m.editCol]
	m.cellViewerText = m.browseData.Rows[sel][m.editCol]
	m.cellViewerBlob, m.cellViewerIsBlob = blobAt(m.browseData, sel, m.editCol)
	m.cellViewerHex = m.cellViewerIsBlob
	// A stored PNG/JPEG gets an image view for free: the framework's bitmap
	// control renders it, and a non-image BLOB simply leaves this unset.
	m.cellViewerBitmap, m.cellViewerHasImage = gfx.Bitmap{}, false
	m.cellViewerImage = false
	if m.cellViewerIsBlob {
		if bmp, ok := blobBitmap(m.cellViewerBlob); ok {
			m.cellViewerBitmap, m.cellViewerHasImage = bmp, true
			m.cellViewerImage = true
		}
	}
	m.cellViewerOpen = true
	m.requestRepaint()
}

// openBatchEdit seeds the batch editor from the current selection.
func (m *model) openBatchEdit() {
	if m.browseData == nil || m.browseTable == "" {
		return
	}
	m.batchCount = len(m.selectedRows(&m.browseGrid, len(m.browseData.Rows)))
	if m.batchCount == 0 {
		m.toast.Show(tr("未选中行"), tr("先在网格里选中要编辑的行"), ui.ToastWarning)
		return
	}
	m.batchErr = ""
	m.batchValue = ""
	m.batchOpen = true
	m.requestRepaint()
}

// buildBatchStmts generates one PK-keyed UPDATE per selected row setting the
// chosen column to the dialog's value. The value and the key are BOUND
// parameters (铁律二), not literals: the NULL glyph binds NULL, a numeric
// column binds a number, everything else binds as text.
func (m *model) buildBatchStmts() ([]boundStmt, error) {
	pks := m.browsePKColumns()
	if len(pks) == 0 {
		return nil, errors.New(tr("批量编辑需要表有主键，且浏览列包含主键列"))
	}
	conn := m.activeConn()
	if conn == nil {
		return nil, errors.New("未连接")
	}
	dialect := conn.dialectName()
	idx := map[string]int{}
	for i, name := range m.browseData.Columns {
		idx[name] = i
	}
	colPos := make([]int, len(pks))
	for i, pk := range pks {
		p, ok := idx[pk]
		if !ok {
			return nil, fmt.Errorf(tr("浏览列不包含主键列 %s"), pk)
		}
		colPos[i] = p
	}
	rows := m.selectedRows(&m.browseGrid, len(m.browseData.Rows))
	if len(rows) == 0 {
		return nil, errors.New(tr("先选中要编辑的行"))
	}
	// The value's bound type follows the target column's declared type: a
	// numeric column binds a number, everything else text.
	colType := ""
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, c := range cols {
			if strings.EqualFold(c.Name, m.batchCol) {
				colType = c.Type
				break
			}
		}
	}
	// The key columns' types, so a numeric PK binds a number (the old builder
	// forced "int" for keys; the catalog type is the honest source).
	pkTypes := m.browsePKColumnTypes()
	var stmts []boundStmt
	for _, r := range rows {
		keyCells := make([]string, len(pks))
		for i := range pks {
			keyCells[i] = m.browseData.Rows[r][colPos[i]]
		}
		stmts = append(stmts, batchUpdateStmt(m.browseTable, m.batchCol, colType, pkTypes, keyCells, m.batchValue, dialect))
	}
	return stmts, nil
}

// submitBatchEdit validates the dialog and arms the batch effect.
func (m *model) submitBatchEdit() {
	if m.batchApplying {
		return
	}
	if strings.TrimSpace(m.batchCol) == "" {
		m.batchErr = tr("先选择目标列")
		m.requestRepaint()
		return
	}
	stmts, err := m.buildBatchStmts()
	if err != nil {
		m.batchErr = firstLine(err.Error())
		m.requestRepaint()
		return
	}
	conn := m.activeConn()
	if conn == nil {
		m.batchErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	m.gen++
	m.batchKey = batchKey{conn: conn, bound: encodeBound(stmts), gen: m.gen}
	m.batchApplying = true
	m.batchErr = ""
	m.requestRepaint()
}

// startKVScan arms one keyspace page. Forward navigation pushes the current
// cursor onto the back stack; a fresh pattern or a restart resets it.
func (m *model) startKVScan(cursor uint64, push bool) {
	conn := m.activeConn()
	if conn == nil || m.kvLoading {
		return
	}
	if m.kvPattern == "" {
		m.kvPattern = "*"
	}
	if push {
		m.kvPrevCursor = append(m.kvPrevCursor, m.kvCursor)
	}
	m.gen++
	m.kvScanKey = kvScanKey{conn: conn, pattern: m.kvPattern, cursor: cursor, count: 100, gen: m.gen}
	m.kvLoading = true
	m.kvErr = ""
	m.requestRepaint()
}

// kvPrevPage walks back one page (the stack's last cursor), if any.
func (m *model) kvPrevPage() {
	if len(m.kvPrevCursor) == 0 {
		return
	}
	prev := m.kvPrevCursor[len(m.kvPrevCursor)-1]
	m.kvPrevCursor = m.kvPrevCursor[:len(m.kvPrevCursor)-1]
	m.startKVScan(prev, false)
}

// kvSelectKey reads the selected key's bounded value.
func (m *model) kvSelectKey(key string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.kvSel = key
	m.gen++
	m.kvValueKey = kvValueKey{conn: conn, key: key, gen: m.gen}
	m.kvValueLoading = true
	m.requestRepaint()
}

// armKVAdmin validates and arms one key-admin operation.
func (m *model) armKVAdmin(op, key, arg string) {
	conn := m.activeConn()
	if conn == nil || key == "" {
		return
	}
	m.gen++
	m.kvAdminKey = kvAdminKey{conn: conn, op: op, key: key, arg: arg, gen: m.gen}
	m.requestRepaint()
}

// submitKVRename applies the rename dialog.
func (m *model) submitKVRename() {
	target := strings.TrimSpace(m.kvRenameText)
	if target == "" || target == m.kvSel {
		m.kvRenameOpen = false
		return
	}
	m.kvRenameOpen = false
	m.armKVAdmin("rename", m.kvSel, target)
}

// submitKVTTL applies the TTL dialog: a number of seconds, 0 or negative
// persists the key (the driver's SetTTL answers <=0 with PERSIST).
func (m *model) submitKVTTL() {
	m.kvTTLOpen = false
	text := strings.TrimSpace(m.kvTTLText)
	if text == "" {
		return
	}
	m.armKVAdmin("ttl", m.kvSel, text)
}

// parseStreamFields splits a "name=value, name=value" text into stream fields;
// a malformed pair is skipped rather than aborting the append.
func parseStreamFields(text string) []dbcore.RedisField {
	var out []dbcore.RedisField
	for _, pair := range strings.Split(text, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		out = append(out, dbcore.RedisField{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
	}
	return out
}

// armKVElement fires one element-level operation on the worker.
func (m *model) armKVElement(k kvElemKey) {
	conn := m.activeConn()
	if conn == nil || k.key == "" {
		return
	}
	k.conn = conn
	m.gen++
	k.gen = m.gen
	m.kvElemKey = k
	m.kvElemApplying = true
	m.requestRepaint()
}

// submitKVElement applies the element edit/add dialog.
func (m *model) submitKVElement() {
	if m.kvElemApplying {
		return
	}
	if strings.TrimSpace(m.kvElemValue) == "" && m.kvElemOp == "edit" && m.kvSelKind != dbcore.RedisStream {
		m.kvElemErr = tr("值不能为空")
		m.requestRepaint()
		return
	}
	m.kvElemOpen = false
	switch m.kvSelKind {
	case dbcore.RedisStr:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "key", id: m.kvSel, column: "value", value: m.kvElemValue})
	case dbcore.RedisHash:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "field", id: m.kvElemID, column: "value", value: m.kvElemValue})
	case dbcore.RedisList:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "index", id: m.kvElemID, column: "value", value: m.kvElemValue})
	case dbcore.RedisZSet:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "member", id: m.kvElemID, column: "score", value: m.kvElemValue})
	default:
		return
	}
}

// submitKVElementAdd applies the add dialog per key type: hash/zset overwrite
// (SetElement is add-or-update), set/stream append rows (AppendRow).
func (m *model) submitKVElementAdd() {
	if m.kvElemApplying {
		return
	}
	m.kvElemOpen = false
	switch m.kvSelKind {
	case dbcore.RedisSet:
		m.armKVElement(kvElemKey{op: "append", key: m.kvSel, rowKind: string(dbcore.RedisSet), id: strings.TrimSpace(m.kvElemID)})
	case dbcore.RedisStream:
		m.armKVElement(kvElemKey{op: "append", key: m.kvSel, rowKind: string(dbcore.RedisStream), id: strings.TrimSpace(m.kvElemID), fields: m.kvElemFields})
	case dbcore.RedisHash:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "field", id: strings.TrimSpace(m.kvElemID), column: "value", value: m.kvElemValue})
	case dbcore.RedisZSet:
		m.armKVElement(kvElemKey{op: "set", key: m.kvSel, identity: "member", id: strings.TrimSpace(m.kvElemID), column: "score", value: m.kvElemValue})
	}
}

// armKVElementDelete fires the two-step confirmed element delete.
func (m *model) armKVElementDelete(identity, id string) {
	m.kvElemDeletePending = ""
	m.armKVElement(kvElemKey{op: "delete", key: m.kvSel, identity: identity, id: id})
}

// tokenizeCommand splits a Redis command line into args. It is quote-aware:
// a double-quoted or single-quoted run is one arg (quotes stripped); any
// whitespace otherwise separates args. Unterminated quotes take the rest.
func tokenizeCommand(line string) []string {
	var args []string
	var cur strings.Builder
	inDQ, inSQ := false, false
	flush := func() {
		if cur.Len() > 0 {
			args = append(args, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case inDQ:
			if ch == '"' {
				inDQ = false
			} else {
				cur.WriteByte(ch)
			}
		case inSQ:
			if ch == '\'' {
				inSQ = false
			} else {
				cur.WriteByte(ch)
			}
		case ch == '"':
			inDQ = true
		case ch == '\'':
			inSQ = true
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	flush()
	return args
}

// submitKVCommand runs the console input as one raw Redis command.
func (m *model) submitKVCommand() {
	conn := m.activeConn()
	if conn == nil || m.kvCmdRunning {
		return
	}
	line := strings.TrimSpace(m.kvCmdInput)
	if line == "" {
		return
	}
	m.gen++
	m.kvCmdKey = kvCmdKey{conn: conn, cmd: line, gen: m.gen}
	m.kvCmdRunning = true
	m.kvCmdErr = ""
	m.requestRepaint()
}

// startSessions arms the session-list read and switches to its tab.
func (m *model) startSessions() {
	conn := m.activeConn()
	if conn == nil || m.sessLoading {
		return
	}
	m.gen++
	m.sessKey = sessKey{conn: conn, gen: m.gen}
	m.sessLoading = true
	m.sessErr = ""
	m.sessKillPending = ""
	m.sessMode = "sessions"
	m.tab = tabSessions
	m.requestRepaint()
}

// startLocks arms the lock-list read (the tab's 锁 view).
func (m *model) startLocks() {
	conn := m.activeConn()
	if conn == nil || m.lockLoading {
		return
	}
	m.gen++
	m.lockKey = lockKey{conn: conn, gen: m.gen}
	m.lockLoading = true
	m.sessErr = ""
	m.sessKillPending = ""
	m.sessMode = "locks"
	m.tab = tabSessions
	m.requestRepaint()
}

// confirmKillSession validates the pending kill and arms the effect. The
// pane's two-step confirmation has already happened by the time this runs.
// In the tab's 锁 view the same kill statements end a lock-holding session.
func (m *model) confirmKillSession(id string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	var sql string
	if m.sessMode == "locks" {
		var target *lockInfo
		for i := range m.lockRows {
			if m.lockRows[i].ID == id {
				target = &m.lockRows[i]
				break
			}
		}
		if target == nil {
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		s, ok := killSessionSQL(conn.Profile.Kind, sessionInfo{ID: target.ID, Kind: conn.Profile.Kind})
		if !ok {
			m.sessErr = tr("此引擎不支持结束会话")
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		sql = s
	} else {
		var target *sessionInfo
		for i := range m.sessRows {
			if m.sessRows[i].ID == id {
				target = &m.sessRows[i]
				break
			}
		}
		if target == nil {
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		s, ok := killSessionSQL(conn.Profile.Kind, *target)
		if !ok {
			m.sessErr = tr("此引擎不支持结束会话")
			m.sessKillPending = ""
			m.requestRepaint()
			return
		}
		sql = s
	}
	m.gen++
	m.sessKillKey = sessKillKey{conn: conn, sql: sql, gen: m.gen}
	m.sessKillPending = ""
	m.requestRepaint()
}

// planEditor arms the structured-plan effect for the editor's first statement.
// A script explains only its first statement — the plan of a script is ambiguous.
func (m *model) planEditor() {
	conn := m.activeConn()
	if conn == nil || m.running {
		return
	}
	stmts := splitStatements(m.query.Text())
	if len(stmts) == 0 {
		m.runErr = "先输入一条语句"
		m.requestRepaint()
		return
	}
	m.gen++
	m.planKey = planKey{conn: conn, sql: stmts[0], gen: m.gen}
	m.planOutcome = planOutcome{}
	m.requestRepaint()
}

// catalogNames flattens the loaded catalog into qualified candidate names:
// "table" when the schema is the connection's single/default one, otherwise
// "schema.table" — the qualified form is what SQL accepts everywhere.
func (m *model) catalogNames() []string {
	var out []string
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			if len(m.schemas) == 1 {
				out = append(out, t.Name)
			} else {
				out = append(out, s.Name+"."+t.Name)
			}
		}
	}
	return out
}

// catalogColumns flattens the loaded catalog's columns (the tables the
// navigator has expanded carry them): the alias-aware completion's source.
func (m *model) catalogColumns() []columnInfoLite {
	var out []columnInfoLite
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			for _, c := range t.Columns {
				out = append(out, columnInfoLite{
					Name:    c.Name,
					Table:   t.Name,
					Type:    c.Type,
					Comment: c.Comment,
				})
			}
		}
	}
	return out
}

// openComplete arms the popup for the CARET position, with the semantic
// context deciding the candidates.
//
// The caret comes from the bound text.Editor (m.queryEditor.Caret()), which
// the declarative Field does not surface but the client binds itself — so
// completion works anywhere in the statement, not only at its end. The text
// after the caret is kept and restored on insertion.
//
// Two shapes are offered: "alias." (the dot just typed — no trailing word)
// offers that alias's columns, prefixed with the alias; a bare fragment
// offers keywords, tables and unqualified columns.
func (m *model) openComplete() {
	// The field's text is what the user sees; the editor's caret says where
	// in it they are. The two are the framework's binding of one value: the
	// field holds the text, the editor holds the caret.
	text := m.editorText()
	before, after := m.splitAtCaret(text)
	prefix := trailingWord(before)
	aliases := aliasContext(before)

	m.completeBefore, m.completeAfter = before, after

	// The dot trigger: the text ends with "alias." (identifier + dot). The
	// trailing word is empty in that case, but the char before is a dot.
	if prefix == "" && strings.HasSuffix(strings.TrimRight(before, " \t"), ".") {
		dotted := strings.TrimRight(before, " \t")
		alias := trailingWord(dotted[:len(dotted)-1])
		if alias != "" {
			if opts := columnCandidates(alias, aliases, m.catalogColumns()); len(opts) > 0 {
				// All these candidates are columns; the MRU just floats the
				// ones picked before to the front of that single group.
				kinds := make([]completionKind, len(opts))
				m.completeOpts, m.completeKinds = rankCandidates(opts, kinds, completionGroup, m.completeMRU)
				m.completeHints = m.hintsFor(m.completeOpts)
				m.completeWord = "" // insert at the caret, after the dot
				m.completeOpen = true
				m.completeList.Select(0)
				m.completeSelected = 0
				m.requestRepaint()
				return
			}
		}
	}

	// The semantic completion: what can go HERE depends on the clause the
	// caret is in (a table after FROM, a column after WHERE, that alias's
	// columns after "alias."), and the catalog's real names come before the
	// generic keywords.
	sem := completeAt(before, after, m.catalogNames(), m.catalogColumns(), aliases, 30)
	// The MRU reorders WITHIN a group only: a recently-picked keyword cannot
	// jump ahead of a real catalog name, which is what the semantic order
	// exists to guarantee.
	m.completeOpts, m.completeKinds = rankCandidates(sem.Candidates, sem.Kinds, completionGroup, m.completeMRU)
	m.completeHints = m.hintsFor(m.completeOpts)
	m.completeWord = sem.Prefix
	if len(m.completeOpts) == 0 {
		return
	}
	m.completeOpen = true
	m.completeList.Select(0)
	m.completeSelected = 0
	m.requestRepaint()
}

// splitAtCaret splits the text at the editor's caret. Without a caret (a
// model built in a test, or before the editor is bound) the whole text is
// "before" — the trailing-word behaviour, which is still correct at the
// end of a statement.
func (m *model) splitAtCaret(text string) (before, after string) {
	if m.queryEditor == nil {
		return text, ""
	}
	caret := m.queryEditor.Caret()
	runes := []rune(text)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	return string(runes[:caret]), string(runes[caret:])
}

// editorText is the editor's current text, falling back to the field when no
// editor is bound.
func (m *model) editorText() string {
	if m.queryEditor != nil {
		return m.queryEditor.String()
	}
	return m.query.Text()
}

// textBeforeCaret is the part of the editor's text before the caret: what a
// caret-position feature (the signature help) reads.
func (m *model) textBeforeCaret() string {
	if m.queryEditor == nil {
		return m.query.Text()
	}
	runes := []rune(m.queryEditor.String())
	caret := m.queryEditor.Caret()
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	return string(runes[:caret])
}

// completeChoose applies the chosen candidate and closes the popup. The
// splice is pure (applyChoice); SetText hands the whole string back to the
// bound Field, whose editor keeps it undo-able as one replacement. A dot
// trigger ("u." typed) retracts the typed "u." first: the choice carries its
// own alias ("u.id"), so nothing fuses into "u.u.id" or "uu.id".
func (m *model) completeChoose(choice string) {
	m.completeOpen = false
	// A choice the user actually made floats to the front of its kind next
	// time. Recorded BEFORE the edit, so even a cancel-safe completion counts.
	m.completeMRU.record(choice)
	prefix := m.completeWord
	before, after := m.completeBefore, m.completeAfter

	// The dot trigger: the text ends with "alias." (the dot just typed). The
	// choice carries its own alias ("u.id"), so the typed "u." is retracted
	// first — otherwise it would fuse into "u.u.id".
	if prefix == "" && strings.HasSuffix(strings.TrimRight(before, " \t"), ".") {
		dotted := strings.TrimRight(before, " \t")
		alias := trailingWord(dotted[:len(dotted)-1])
		before = before[:len(before)-1-len(alias)]
	}

	newText, caret := applyCompletion(before, after, prefix, choice)
	m.setEditorText(newText)
	// Put the caret after the inserted text, so the user can keep typing.
	if m.queryEditor != nil {
		m.queryEditor.MoveTo(caret, false)
	}
	m.requestRepaint()
}

// openTable switches to the data tab and reads its first page. A new table
// invalidates the keyset cursor: the stored After value belongs to the
// previous table's sort column, and feeding it to the new table's WHERE
// would silently filter rows that never existed there.
func (m *model) openTable(schema, table string) {
	m.tab = tabData
	m.browseSort = nil
	m.browseAfter = nil
	m.startBrowse(schema, table, 1)
	// The structure pane loads on first visit of the table.
	m.tabDetailTable = table
	m.startDetail(schema, table)
}

// pageSizeOptions is the rows-per-page choices (DBeaver's page-size list).
func (m *model) pageSizeOptions() []string {
	return []string{"50", "100", "200", "500", "1000"}
}

// pageSize is the data tab's rows per page, from settings with a sane floor
// and cap (DBeaver's configurable page size).
func (m *model) pageSize() int {
	n := m.settings.PageSize
	if n <= 0 {
		return browsePageSize
	}
	if n > 2000 {
		return 2000
	}
	return n
}

// setPageSize persists a new page size and reloads the open table's page 1
// (a different page size invalidates the current offset/keyset).
func (m *model) setPageSize(n int) {
	if n <= 0 || n > 2000 || n == m.settings.PageSize {
		return
	}
	m.settings.PageSize = n
	saveSettings(m.settings)
	if m.browseTable != "" {
		m.browsing = false
		m.startBrowse(m.browseSchema, m.browseTable, 1)
	}
	m.requestRepaint()
}

// exportCap is the row bound one export writes. It is separate from the
// grid's page size and from the grid's display cap: a file is not a screen,
// and a file that silently inherited the screen's bound dropped rows.
func (m *model) exportCap() int {
	return resolveExportCap(m.settings.ExportRowLimit)
}

// setExportCap persists a new export bound. A nonsense value is ignored
// rather than stored: a bound of zero would export nothing, which is worse
// than keeping the previous one.
func (m *model) setExportCap(n int) {
	if n <= 0 || n == m.settings.ExportRowLimit {
		return
	}
	m.settings.ExportRowLimit = n
	saveSettings(m.settings)
	m.requestRepaint()
}

func (m *model) startBrowse(schema, table string, page int) {
	conn := m.activeConn()
	if conn == nil || m.browsing {
		return
	}
	if page < 1 {
		page = 1
	}
	// A jump to page 1 (sort change, new table, manual restart) also
	// invalidates the cursor: it belongs to the previous page's last row.
	if page == 1 {
		m.browseAfter = nil
	}
	m.gen++
	k := browseKey{conn: conn, schema: schema, table: table, page: page, pageSize: m.pageSize(), gen: m.gen}
	if m.browseSort != nil {
		k.sortCol, k.sortDesc = m.browseSort.Col, m.browseSort.Desc
	}
	if m.browseColFilter != "" {
		k.filterCol, k.filterValue = m.browseColFilter, m.browseColValue
	}
	m.bKey = k
	m.browsePage = page
	m.browseSchema, m.browseTable = schema, table
	m.browsing = true
	m.browseErr = ""
	m.requestRepaint()
}

func (m *model) startDetail(schema, table string) {
	conn := m.activeConn()
	if conn == nil || m.detailLoading {
		return
	}
	m.gen++
	m.dKey = detailKey{conn: conn, schema: schema, table: table, gen: m.gen}
	m.detailTable = table
	m.detailLoading = true
	m.detailErr = ""
	m.requestRepaint()
}

// toggleTableColumns opens or closes a table's column branch in the navigator.
// Opening fires the lazy column fetch unless the columns are already known;
// the rows re-derive when the fetch lands (adopt) — and immediately when the
// columns were cached, so a re-open paints at once.
func (m *model) toggleTableColumns(schema, table string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	needLoad := m.tree.toggleTable(schema, table)
	if needLoad {
		// Already fetched? The catalog node keeps them across toggles.
		for _, s := range m.schemas {
			if s.Name != schema {
				continue
			}
			for _, tb := range s.Tables {
				if tb.Name == table && tb.Columns != nil {
					m.tree.rebuild(m.schemas, m.catalogVersion)
					m.requestRepaint()
					return
				}
			}
		}
		if m.colsLoading {
			return
		}
		m.gen++
		m.cKey = colsKey{conn: conn, schema: schema, table: table, gen: m.gen}
		m.colsLoading = true
	}
	m.tree.rebuild(m.schemas, m.catalogVersion)
	m.requestRepaint()
}

// loadSchemaExtra arms the schema's extra-metadata fetch (sequences,
// routines) when the schema is expanding for the first time. An engine that
// answered ErrNotSupported lands with ExtraLoaded and is never asked again.
func (m *model) loadSchemaExtra(schema string) {
	conn := m.activeConn()
	if conn == nil || schema == "" {
		return
	}
	for _, s := range m.schemas {
		if s.Name == schema && s.ExtraLoaded {
			return // asked once; the answer (possibly "none") stands
		}
	}
	m.gen++
	m.mKey = metaKey{conn: conn, schema: schema, gen: m.gen}
}

// sortByColumn opens a table's data ordered by one of its columns (a column
// press in the navigator: DBeaver's "order by this attribute").
func (m *model) sortByColumn(schema, table, col string) {
	if m.activeConn() == nil {
		return
	}
	m.browseSort = &dbSort{Col: col}
	m.openTable(schema, table)
}

// --- SQL consoles -----------------------------------------------------------

// activeConsole returns the editor tab now showing. The consoles slice always
// holds at least one: closing the last falls back to a fresh one, as DBeaver
// does.
func (m *model) activeConsole() *sqlConsole {
	if len(m.consoles) == 0 {
		m.consoles = []sqlConsole{{Text: ""}}
		m.consoleIdx = 0
	}
	if m.consoleIdx < 0 || m.consoleIdx >= len(m.consoles) {
		m.consoleIdx = 0
	}
	return &m.consoles[m.consoleIdx]
}

// syncConsole writes the editor's live text back into the active console.
// Called on switch/new/close: the Field is the single bound control, the
// consoles are its saved states.
func (m *model) syncConsole() {
	if m.consoleIdx < 0 || m.consoleIdx >= len(m.consoles) {
		return
	}
	// The editor is the source of truth when it is bound: its text is what
	// the user sees and what the undo history tracks.
	if m.queryEditor != nil {
		m.consoles[m.consoleIdx].Text = m.queryEditor.String()
	} else {
		m.consoles[m.consoleIdx].Text = m.query.Text()
	}
	m.saveConsoleView(&m.consoles[m.consoleIdx])
}

// saveConsoleView snapshots the shared result/message pane onto a console
// before another console takes over the pane.
func (m *model) saveConsoleView(con *sqlConsole) {
	if con == nil {
		return
	}
	con.result, con.results, con.resultIdx = m.result, m.results, m.resultIdx
	con.messages, con.runErr = m.messages, m.runErr
}

func (m *model) restoreConsoleView(con *sqlConsole) {
	m.result, m.results, m.resultIdx = con.result, con.results, con.resultIdx
	m.messages, m.runErr = con.messages, con.runErr
	m.hiddenCols, m.multiRows = nil, nil
	m.transposed, m.cellDetail = false, false
	m.applyFilter()
}

func (m *model) newConsoleState(text string) sqlConsole {
	m.nextSessionSeq++
	id := fmt.Sprintf("console-%d", m.nextSessionSeq)
	mode := sessionModeMulti
	if m.sessionModeDefault() == sessionModeSingle {
		mode = sessionModeSingle
	}
	if m.sessionScopes != nil {
		m.sessionScopes.register(sessionScope{ID: id, ConnName: m.activeKey, Mode: mode})
	}
	return sqlConsole{Text: text, sessionID: id, sessionMode: mode}
}

func (m *model) sessionModeDefault() string {
	if m.settings.SessionMode == sessionModeSingle {
		return sessionModeSingle
	}
	return sessionModeMulti
}

func (m *model) sessionByID(id string) *sqlConsole {
	for i := range m.consoles {
		if m.consoles[i].sessionID == id {
			return &m.consoles[i]
		}
	}
	return nil
}

// containerForConsole returns the connection container this console is
// pinned to, or nil when unpinned with no active connection.
func (m *model) containerForConsole(con *sqlConsole) *dbConn {
	if con == nil {
		return m.activeConn()
	}
	if con.pinnedTo != "" {
		return m.conns[con.pinnedTo]
	}
	return m.activeConn()
}

// queryConn is the dbConn a user's editor statement on the active console
// executes against: the independent session in Multi mode, or the primary
// connection container in Single mode. It returns (nil, false) while a
// Multi-mode session is still being opened; in that case the caller arms an
// openSession run on the container so opening happens off the UI thread.
func (m *model) queryConn() (*dbConn, bool) {
	con := m.activeConsole()
	container := m.containerForConsole(con)
	if container == nil {
		return nil, false
	}
	if con.effectiveMode() == sessionModeSingle {
		return container, true
	}
	if con.sessionConn != nil {
		return con.sessionConn, true
	}
	return container, false // open an independent session in the worker
}

// effectiveMode collapses Dual into Multi for consumers that only distinguish
// "own session" from "shared session" (run routing, cancel scope, tx panel).
func (c *sqlConsole) effectiveMode() string {
	if c.sessionMode == sessionModeSingle {
		return sessionModeSingle
	}
	return sessionModeMulti
}

// usesDedicatedSession reports whether this console owns a separate dbConn.
// Both Multi and Dual do; only Single shares the container's primary conn.
func (c *sqlConsole) usesDedicatedSession() bool {
	return c.sessionMode == sessionModeMulti || c.sessionMode == sessionModeDual
}

// sessionModeLabel is the button text for the three-state toggle.
func sessionModeLabel(mode string) string {
	switch mode {
	case sessionModeSingle:
		return tr("会话: Single")
	case sessionModeDual:
		return tr("会话: Dual")
	default:
		return tr("会话: Multi")
	}
}

// nextSessionMode cycles Multi → Single → Dual → Multi.
func nextSessionMode(mode string) string {
	switch mode {
	case sessionModeSingle:
		return sessionModeDual
	case sessionModeDual:
		return sessionModeMulti
	default:
		return sessionModeSingle
	}
}

// supportsIndependentSessions reports whether a container can open an
// additional real server session for Multi mode. SQLite ":memory:" gives
// each pool its own private empty database, so consoles on ":memory:" must
// share the container; synthetic test drivers (no File/pluginConn) likewise
// run on the container itself.
func supportsIndependentSessions(container *dbConn) bool {
	if container == nil {
		return false
	}
	if container.pluginConn != nil {
		return true
	}
	f := strings.TrimSpace(container.Profile.File)
	return f != "" && !strings.EqualFold(f, ":memory:") && container.Driver != nil
}

// adoptConsoleOutcome stores a background console's result in its own slot.
func (m *model) adoptConsoleOutcome(con *sqlConsole, out execOutcome, runErr error) {
	con.messages = out.Messages
	for _, e := range m.execRecorder.drain() {
		m.history.append(e)
	}
	if con.cancelled {
		con.cancelled = false
		if runErr != nil {
			con.runErr = tr("已取消") + ": " + runErr.Error()
		} else {
			con.runErr = tr("已取消")
		}
		return
	}
	if runErr != nil {
		con.runErr = runErr.Error()
		return
	}
	con.results, con.resultIdx, con.runErr = out.Views, 0, ""
	if len(out.Views) > 0 {
		con.result = out.Views[0]
	} else {
		con.result = nil
	}
}

// applyRunOutcome applies an execOutcome (active console or model-wide).
func (m *model) applyRunOutcome(out execOutcome, runErr error) {
	m.running = false
	cancelled := m.runCancelled
	m.endRun()
	m.messages = out.Messages
	m.locateRunError(out.Messages, runErr)
	if cancelled {
		if runErr != nil {
			m.runErr = tr("已取消") + ": " + runErr.Error()
		} else {
			m.runErr = tr("已取消")
		}
	} else if runErr != nil {
		m.runErr = runErr.Error()
	} else {
		m.results, m.resultIdx = out.Views, 0
		if len(out.Views) > 0 {
			m.result = out.Views[0]
		} else {
			m.result = nil
		}
		m.runErr = ""
		m.applyFilter()
		m.hiddenCols = nil
		m.cellCol = 0
		m.transposed = false
		m.cellDetail = false
		m.multiRows = nil
		m.selectAnchor = 0
	}
	for _, e := range m.execRecorder.drain() {
		m.history.append(e)
	}
	m.saveConsoleView(m.activeConsole())
	m.refreshDerivedViews()
}

// loadConsole puts a console's text and result pane into the editor.
func (m *model) loadConsole(i int) {
	if i < 0 || i >= len(m.consoles) {
		return
	}
	m.syncConsole()
	m.consoleIdx = i
	m.setEditorText(m.consoles[i].Text)
	m.restoreConsoleView(&m.consoles[i])
	m.running = m.consoles[i].running
	m.requestRepaint()
}

// newConsole adds an editor tab and switches to it (Ctrl+T).
func (m *model) newConsole() {
	m.syncConsole()
	m.consoles = append(m.consoles, m.newConsoleState(""))
	m.consoleIdx = len(m.consoles) - 1
	m.result, m.results, m.resultIdx, m.messages, m.runErr = nil, nil, 0, nil, ""
	m.running = false
	m.setEditorText("")
	m.requestRepaint()
}

// closeConsole removes the active editor tab (Ctrl+W or the tab's ×). Closing
// the last one leaves one empty console, as DBeaver does. A dedicated
// session's transaction rolls back and its server session closes with the tab.
func (m *model) closeConsole() {
	m.syncConsole()
	i := m.consoleIdx
	removed := m.consoles[i]
	if removed.exec != nil {
		removed.exec.Cancel()
	}
	if removed.sessionConn != nil {
		removed.sessionConn.Close()
	}
	if m.sessionScopes != nil {
		m.sessionScopes.drop(removed.sessionID)
	}
	m.consoles = append(m.consoles[:i], m.consoles[i+1:]...)
	if len(m.consoles) == 0 {
		m.consoles = []sqlConsole{m.newConsoleState("")}
		m.consoleIdx = 0
	} else if m.consoleIdx >= len(m.consoles) {
		m.consoleIdx = len(m.consoles) - 1
	}
	m.setEditorText(m.consoles[m.consoleIdx].Text)
	m.restoreConsoleView(&m.consoles[m.consoleIdx])
	m.running = m.consoles[m.consoleIdx].running
	m.requestRepaint()
}

// nextConsole cycles the editor tabs (Ctrl+Tab forward).
func (m *model) nextConsole() {
	if len(m.consoles) < 2 {
		return
	}
	m.loadConsole((m.consoleIdx + 1) % len(m.consoles))
}

// prevConsole cycles backwards (Ctrl+Shift+Tab).
func (m *model) prevConsole() {
	if len(m.consoles) < 2 {
		return
	}
	m.loadConsole((m.consoleIdx - 1 + len(m.consoles)) % len(m.consoles))
}

// formatEditor reformats the active console's SQL (DBeaver's Ctrl+Shift+F):
// the kernel's sqlformat does the tokenizing, the console keeps the result.
func (m *model) formatEditor() {
	text := strings.TrimSpace(m.query.Text())
	if text == "" {
		return
	}
	formatted := sqlformat.Format(text)
	// The reformat is the user's own edit, so it stays undoable: the editor
	// is changed in place and the history is kept.
	if m.queryEditor != nil {
		m.queryEditor.SetSelection(text2Range(0, m.queryEditor.RuneCount()))
		m.queryEditor.Insert(formatted)
	} else {
		m.setEditorText(formatted)
	}
	m.syncConsole()
	m.requestRepaint()
}

// --- transaction actions ---

// The transaction bar is intentionally absent: the kernel's session
// transaction keeps statements on a dedicated connection the pool-path
// Execute cannot reach, so a UI that began one and then ran statements
// through the ordinary path would run them OUTSIDE it. Transactions in this
// client are SQL-level (BEGIN; … COMMIT; in the editor), which the write
// guard sees statement by statement. txActive only colours the status line
// when a driver reports one of its own.

// --- write guard level ---

func (m *model) setGuard(level int) {
	m.settings.GuardLevel = level
	saveSettings(m.settings)
	m.toast.Show(tr("写防护已调整"), guardLabel(level), ui.ToastInfo)
}

// guardChoices is the write-guard level list (ui.Select binds strings).
func guardChoices() []string {
	return []string{"0", "1", "2", "3"}
}

func guardLabel(level int) string {
	switch level {
	case guardOff:
		return tr("关闭（直接执行写语句）")
	case guardConfirmWrites:
		return tr("所有写语句确认")
	case guardConfirmNoWhere:
		return tr("无 WHERE 的写语句确认")
	default:
		return tr("无 WHERE 的写语句拒绝")
	}
}

// --- history recall ---

// recallPrev fills the editor with the previous history entry (↑ in the
// editor); recallNext goes back down (↓). Only entries without errors
// recall? No: errors recall too — re-editing a failed statement is the most
// common reason to reach for history.
//
// When the current console holds work that is not a recalled entry (the user
// typed something), the recall lands in a NEW console instead of overwriting
// it — DBeaver's "recall keeps your work". The check is "was this text
// produced by a recall"; a plain comparison to the history entries would
// misfire on a re-typed duplicate.
func (m *model) recallPrev() {
	entries := m.history.recent(historyCap)
	if len(entries) == 0 {
		return
	}
	m.recallGuard()
	if m.histUp < len(entries) {
		m.histUp++
	}
	m.setEditorText(entries[m.histUp-1].SQL)
	m.requestRepaint()
}

// recallGuard opens a fresh console when the editor holds un-recalled work,
// so the recalled text never destroys something the user typed.
func (m *model) recallGuard() {
	if m.histUp != 0 || strings.TrimSpace(m.query.Text()) == "" {
		return // already inside a recall, or nothing to lose
	}
	m.syncConsole()
	m.consoles = append(m.consoles, m.newConsoleState(""))
	m.consoleIdx = len(m.consoles) - 1
	m.setEditorText("")
}

func (m *model) recallNext() {
	if m.histUp == 0 {
		return
	}
	entries := m.history.recent(historyCap)
	m.histUp--
	if m.histUp == 0 {
		m.setEditorText(m.lastExecutedSQL)
	} else if m.histUp <= len(entries) {
		m.setEditorText(entries[m.histUp-1].SQL)
	}
	m.requestRepaint()
}

func (m *model) recallReset() { m.histUp = 0 }

// --- export ---

// openExport arms the export dialog for the current result.
func (m *model) openExport(kind string) {
	if m.result == nil || len(m.result.Rows) == 0 {
		m.toast.Show(tr("没有可导出的结果"), tr("先运行一条查询"), ui.ToastWarning)
		return
	}
	m.exportKind = kind
	m.exportPath = ""
	m.exportErr = ""
	// The warning is decided when the dialog opens, not after the file is
	// written: a user who is about to export a capped grid should learn that
	// before choosing a file name, not after.
	if m.result.Trunc {
		m.exportNote = gridTruncationWarning(rowCap)
	} else {
		m.exportNote = ""
	}
	m.exportOpen = true
}

// pickExportPath opens the native save dialog. The synchronous picker runs on
// the window thread (a picker is modal by nature); the write itself happens
// when the user confirms, still on the thread.
func (m *model) pickExportPath() {
	extension := exportExt(m.exportKind)
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            "导出结果",
		SuggestedName:    "result." + extension,
		DefaultExtension: extension,
	})
	if err != nil {
		if err != app.ErrUnsupported {
			m.exportErr = err.Error()
		}
		m.requestRepaint()
		return
	}
	if path == "" {
		return // cancelled
	}
	m.exportPath = path
	m.requestRepaint()
}

// doExport queues the export instead of writing it on the window thread.
// Serializing a hundred thousand rows takes long enough to freeze the UI, and
// a frozen window cannot cancel it. The queue runs the write off-thread, the
// panel shows the progress, and the grid's rowCap warning still applies.
func (m *model) doExport() {
	path := strings.TrimSpace(m.exportPath)
	if path == "" {
		m.exportErr = "先选择目标文件"
		m.requestRepaint()
		return
	}
	src := m.exportResult()
	if src == nil {
		m.exportErr = tr("没有可导出的结果")
		m.requestRepaint()
		return
	}
	// The task captures the result view as it is NOW: a later query in the
	// grid must not change what this file carries.
	m.exportQueue.add(m.exportKind, path, src, m.browseTable)
	m.exportOpen = false
	m.tasksOpen = true
	// The grid's rowCap is a display bound. A file written from a capped
	// grid carries that bound silently — the reader of the file cannot tell
	// a full export from a truncated one — so the export says it out loud.
	if m.result != nil && m.result.Trunc {
		m.exportNote = gridTruncationWarning(rowCap)
		m.toast.Show(tr("导出已截断"), m.exportNote, ui.ToastWarning)
		return
	}
	m.exportNote = ""
	m.toast.Show(tr("已导出"), path, ui.ToastSuccess)
}

// copyResult puts the selection on the clipboard as TSV. Priority: a picked
// cell copies just its value; then a selected row copies that row; then the
// whole grid with its header (DBeaver's semantics).
func (m *model) copyResult() {
	if m.result == nil {
		return
	}
	if v, ok := m.cellValue(); ok {
		if err := app.SetClipboardText(v); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			col := m.gridColumnName()
			if col == "" {
				col = "?"
			}
			m.toast.Show(tr("已复制单元格"), col+" = "+firstLine(v), ui.ToastSuccess)
		}
		return
	}
	var sb strings.Builder
	// A multi-row selection copies every chosen row (in grid order), one
	// line each — the whole grid is the fallback, not a single row.
	//
	// The rows come from the grid's VIEW, not the raw result: a grid row is
	// a position in the view, and once a header sort or a filter has moved
	// things about, the raw row at that index is a different row's data.
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		return
	}
	if rows := m.selectedRows(&m.queryGrid, view.Len()); len(rows) > 1 {
		for _, r := range rows {
			for i, cell := range view.Row(r) {
				if i > 0 {
					sb.WriteByte('\t')
				}
				if cell != NULLMark {
					sb.WriteString(cell)
				}
			}
			sb.WriteByte('\n')
		}
		if err := app.SetClipboardText(sb.String()); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			m.toast.Show(fmt.Sprintf(tr("已复制 %d 行"), len(rows)), "", ui.ToastSuccess)
		}
		return
	}
	// No selection at all: copy the whole grid, header included. Leaving the
	// clipboard alone would be worse — the user would see their OLD content
	// in the target app and think the copy had produced it.
	if len(m.selectedRows(&m.queryGrid, view.Len())) == 0 {
		for i, col := range view.columns {
			if i > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(col)
		}
		sb.WriteByte('\n')
		for r := 0; r < view.Len(); r++ {
			for i, cell := range view.Row(r) {
				if i > 0 {
					sb.WriteByte('\t')
				}
				if cell != NULLMark {
					sb.WriteString(cell)
				}
			}
			sb.WriteByte('\n')
		}
		if err := app.SetClipboardText(sb.String()); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			m.toast.Show(fmt.Sprintf(tr("已复制 %d 行"), view.Len()), "", ui.ToastSuccess)
		}
		return
	}
	if sel := m.queryGrid.Selected(); sel >= 0 && sel < view.Len() {
		cells := view.Row(sel)
		for i, cell := range cells {
			if i > 0 {
				sb.WriteByte('\t')
			}
			if cell != NULLMark {
				sb.WriteString(cell)
			}
		}
		sb.WriteByte('\n')
		if err := app.SetClipboardText(sb.String()); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			m.toast.Show(tr("已复制 1 行"), firstLine(strings.Join(cells, " · ")), ui.ToastSuccess)
		}
		return
	}
	for i, col := range m.result.Columns {
		if i > 0 {
			sb.WriteByte('\t')
		}
		sb.WriteString(col)
	}
	sb.WriteByte('\n')
	for _, row := range m.result.Rows {
		for i, cell := range row {
			if i > 0 {
				sb.WriteByte('\t')
			}
			if cell != NULLMark {
				sb.WriteString(cell)
			}
		}
		sb.WriteByte('\n')
	}
	if err := app.SetClipboardText(sb.String()); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制"), fmt.Sprintf(tr("%d 行 × %d 列"), len(m.result.Rows), len(m.result.Columns)), ui.ToastSuccess)
	}
}

// --- result-grid cell actions ----------------------------------------------

// cellValue is the selected cell's raw text: ok is false when no cell is
// picked (no row, or the column out of range).
//
// It reads through the grid's VIEW, not the raw result: a grid row is a
// position in the view, and once a header sort or a filter has moved things
// about, the source row at that index is a different row's data. The cell
// the user selected is the cell the grid showed, so the copy, the cell
// detail and "use value in filter" all read the same way the grid paints.
func (m *model) cellValue() (string, bool) {
	if m.result == nil {
		return "", false
	}
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		return "", false
	}
	sel := m.queryGrid.Selected()
	if sel < 0 || sel >= view.Len() {
		return "", false
	}
	if m.cellCol < 0 || m.cellCol >= view.columnCount() {
		return "", false
	}
	return view.Cell(sel, m.cellCol), true
}

// editCell opens the data tab's inline cell editor for the selected cell:
// the cell's rect anchors an overlay TextField (DBeaver's in-place edit).
// Editing commits to a parameterized UPDATE through the write guard.
func (m *model) editCell() {
	if m.browseData == nil {
		return
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) || m.editCol < 0 || m.editCol >= len(m.browseData.Columns) {
		return
	}
	m.editRow, m.editOpenCell = sel, true
	m.editValue = m.browseData.Rows[sel][m.editCol]
	m.requestRepaint()
}

// commitCellEdit writes the edited value as one parameterized UPDATE keyed
// by the row's primary key, through the same path the editor uses (the write
// guard sees it, history records it, messages report it). It then re-browses
// so the grid shows the committed value.
func (m *model) commitCellEdit() {
	if !m.editOpenCell {
		return
	}
	m.editOpenCell = false
	sel := m.editRow
	if sel < 0 || sel >= len(m.browseData.Rows) {
		return
	}
	col := m.browseData.Columns[m.editCol]
	newVal := m.editValue
	oldVal := m.browseData.Rows[sel][m.editCol]
	if newVal == oldVal {
		return // nothing changed, nothing to write
	}
	// The key: the browse's primary key column, when the catalog knows it.
	pk, pkIdx, pkType := "", -1, ""
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, c := range cols {
			if c.IsPrimaryKey {
				pk, pkType = c.Name, c.Type
				break
			}
		}
		// Find the key column's position in the browsed columns.
		for i, name := range m.browseData.Columns {
			if name == pk {
				pkIdx = i
				break
			}
		}
	}
	if pk == "" || pkIdx < 0 {
		m.toast.Show(tr("无法定位主键"), tr("行内编辑需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	key := m.browseData.Rows[sel][pkIdx]
	// The new value's bound type follows the target column's declared type.
	colType := ""
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, c := range cols {
			if strings.EqualFold(c.Name, col) {
				colType = c.Type
				break
			}
		}
	}
	conn := m.activeConn()
	if conn == nil {
		m.toast.Show(tr("无法定位主键"), tr("行内编辑需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	m.runGuardedBound([]boundStmt{updateCellStmt(m.browseTable, col, colType, pk, pkType, newVal, key, conn.dialectName())})
	// Refresh the browsed page once the write lands: the adopt pass sees the
	// run finish; the next paint's !m.running re-browses page 1 of the filter.
}

// runGuardedBound is the row-level DML's path (铁律二): the statements are
// already built with their values as parameters, so the guard sees the
// STRUCTURE (table, columns, WHERE) and the run executes the parameters — a
// value never rides the executed text. The confirm dialog shows the filled
// display form so the user reviews what will actually change, and executes
// the bound payload. A REFUSE (missing WHERE) behaves exactly as before.
func (m *model) runGuardedBound(stmts []boundStmt) {
	if len(stmts) == 0 {
		return
	}
	guard := writeGuard{Level: m.settings.GuardLevel}
	for _, s := range stmts {
		if q := guard.check(s.SQL); q != "" {
			if q == "REFUSE" {
				m.runErr = "已拒绝：写语句缺少 WHERE（防护档位：无 WHERE 拒绝）"
				m.requestRepaint()
				return
			}
			m.confirmQuestion = q
			m.confirmStmts = boundDisplayScript(stmts)
			m.confirmBound = encodeBound(stmts)
			m.confirmOpen = true
			return
		}
	}
	m.startBoundRun(stmts)
}

// startBoundRun arms the exec effect with a bound script. sql is the display
// form (history, the running-query panel); the worker runs the parameters.
func (m *model) startBoundRun(stmts []boundStmt) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	display := boundDisplayScript(stmts)
	m.gen++
	m.qKey = queryKey{conn: conn, sql: display, bound: encodeBound(stmts), ec: userExec(), gen: m.gen}
	m.running = true
	m.beginRun(conn, display)
	m.runErr = ""
	m.lastExecutedSQL = display
	m.execRecorder.record(userExec(), historyEntry{
		At: time.Now(), Conn: conn.Profile.Name, SQL: display,
	})
	m.requestRepaint()
}

// browsePKColumns returns the primary-key column names of the browsed table
// (catalog order), or nil when the table has none the tree knows of.
func (m *model) browsePKColumns() []string {
	cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable)
	if !ok {
		return nil
	}
	var pks []string
	for _, c := range cols {
		if c.IsPrimaryKey {
			pks = append(pks, c.Name)
		}
	}
	return pks
}

// browsePKColumnTypes returns the primary-key COLUMNS (name + declared type),
// so a bound DELETE/UPDATE keys on the real type — a numeric PK binds a
// number, a text PK binds text. The old builders forced "int" for every key,
// which mis-bound a text primary key.
func (m *model) browsePKColumnTypes() []dbcore.ColumnInfo {
	cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable)
	if !ok {
		return nil
	}
	var pks []dbcore.ColumnInfo
	for _, c := range cols {
		if c.IsPrimaryKey {
			pks = append(pks, c)
		}
	}
	return pks
}

// openInsertRow prepares the add-row dialog from the browsed columns (the
// same column list the grid shows, in the same order). A table whose columns
// are not yet known loads them first — the tree's lazy cache.
func (m *model) openInsertRow() {
	if m.browseTable == "" {
		return
	}
	cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable)
	if !ok || len(cols) == 0 {
		m.toast.Show(tr("列信息未加载"), tr("先在目录树展开这张表，再添加行"), ui.ToastWarning)
		return
	}
	m.insertCols = cols
	m.insertTexts = make([]string, len(cols))
	m.insertErr = ""
	m.insertOpen = true
}

// commitInsertRow builds the INSERT from the dialog's inputs: an empty text
// omits the column (the engine's default applies), the NULL glyph writes an
// explicit NULL. The statement rides the guarded path, so the confirm dialog
// and the history see it like any editor write.
func (m *model) commitInsertRow() {
	if !m.insertOpen || m.browseTable == "" {
		return
	}
	conn := m.activeConn()
	if conn == nil {
		m.insertErr = "未连接"
		return
	}
	stmt, err := insertRowStmt(m.browseTable, m.insertCols, m.insertTexts, conn.dialectName())
	if err != nil {
		m.insertErr = err.Error()
		return
	}
	m.insertOpen = false
	m.runGuardedBound([]boundStmt{stmt})
}

// deleteSelectedRows builds one DELETE per selected row, keyed by the table's
// primary key as read from the grid (the same values the user sees). A table
// without a usable key refuses up front — a keyless DELETE is how one row
// becomes zero.
func (m *model) deleteSelectedRows() {
	if m.browseTable == "" || m.browseData == nil {
		return
	}
	pks := m.browsePKColumnTypes()
	if len(pks) == 0 {
		m.toast.Show(tr("无法定位主键"), tr("删除行需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	// Locate each PK column's position in the browsed result.
	idx := map[string]int{}
	for i, name := range m.browseData.Columns {
		idx[name] = i
	}
	colPos := make([]int, len(pks))
	for i, pk := range pks {
		p, ok := idx[pk.Name]
		if !ok {
			m.toast.Show(tr("无法定位主键"), tr("浏览列不包含主键列 ")+pk.Name, ui.ToastError)
			return
		}
		colPos[i] = p
	}
	rows := m.selectedRows(&m.browseGrid, len(m.browseData.Rows))
	if len(rows) == 0 {
		m.toast.Show(tr("未选中行"), tr("先在网格里选中要删除的行"), ui.ToastWarning)
		return
	}
	var stmts []boundStmt
	conn := m.activeConn()
	if conn == nil {
		m.toast.Show(tr("无法定位主键"), tr("删除行需要主连接先打开"), ui.ToastError)
		return
	}
	for _, r := range rows {
		keyCells := make([]string, len(pks))
		for i := range pks {
			keyCells[i] = m.browseData.Rows[r][colPos[i]]
		}
		stmts = append(stmts, deleteRowStmt(m.browseTable, pks, keyCells, conn.dialectName()))
	}
	m.runGuardedBound(stmts)
}

// txOpLabel maps the tx effect's op to its Chinese past-participle for the
// toasts ("commit" → 提交).
func txOpLabel(op string) string {
	if op == "commit" {
		return tr("提交")
	}
	return tr("回滚")
}

// viewObjectSource arms the source fetch for one trigger/routine/view; the
// adopt pass writes the text into a new console when it lands.
func (m *model) viewObjectSource(kind, schema, name string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.gen++
	m.sKey = srcKey{conn: conn, kind: kind, schema: schema, name: name, gen: m.gen}
	m.requestRepaint()
}

// viewRoutineSource opens a routine's CREATE text in a new console.
func (m *model) viewRoutineSource(schema, name string) {
	m.viewObjectSource("routine", schema, name)
}

// viewPackageSource opens a package's spec and body in a new console. Both
// halves are rendered as their own CREATE statement; a package with one half
// answers that half.
func (m *model) viewPackageSource(schema, name string) {
	m.viewObjectSource("package", schema, name)
}

// viewEnumTypeSource opens an enum type's CREATE statement in a new console.
// The definition is composed from the type's labels: the kernel reports the
// labels in declaration order, and that is the whole type.
func (m *model) viewEnumTypeSource(schema, name string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	// The labels come from the catalog the tree already holds; a type that
	// is not there cannot be shown.
	for _, s := range m.schemas {
		if s.Name != schema {
			continue
		}
		for _, e := range s.EnumTypes {
			if !strings.EqualFold(e.Name, name) {
				continue
			}
			text := enumTypeDDL(schema, e)
			m.tab = tabQuery
			m.newConsole()
			m.activeConsole().Text = text
			m.setEditorText(text)
			m.requestRepaint()
			return
		}
	}
}

// pickImportFile opens the native picker and previews the chosen file (CSV /
// XLSX / JSON / XML by extension): the header (first row) and the row count,
// so the dialog shows what will land before anything is written.
func (m *model) pickImportFile() {
	files, err := app.OpenFiles(app.OpenFileOptions{
		Title:   tr("选择数据文件"),
		Filters: []app.FileFilter{{Name: tr("数据文件"), Pattern: "*.csv;*.txt;*.xlsx;*.xlsm;*.json;*.xml"}, {Name: tr("所有文件"), Pattern: "*"}},
	})
	if err != nil || len(files) == 0 {
		return
	}
	m.importPath = files[0]
	m.importErr = ""
	rows, headers, err := parseImportFile(m.importPath, true)
	if err != nil {
		m.importErr = firstLine(err.Error())
		m.importCols, m.importRows = nil, 0
		m.requestRepaint()
		return
	}
	m.importCols = headers
	m.importRows = len(rows)
	m.importTargetCols = nil
	m.importMapSel = nil
	m.iTargetKey = importTargetKey{}
	m.syncImportMapSel()
	m.requestRepaint()
}

// armImport starts the import run. The dialog stays open with a spinner
// until the effect lands (adopt shows the toast and closes it).
func (m *model) armImport() {
	conn := m.activeConn()
	if conn == nil {
		m.importErr = "未连接"
		return
	}
	if m.importPath == "" {
		m.importErr = tr("先选择数据文件")
		return
	}
	m.importTable = strings.TrimSpace(m.importTable)
	if m.importTable == "" {
		m.importErr = "给目标表起个名字"
		return
	}
	m.importing = true
	m.importErr = ""
	m.gen++
	m.importProgress.reset(m.requestRepaint)
	mappingJSON, _ := json.Marshal(m.buildImportMapping())
	m.iKey = importKey{conn: conn, schema: m.browseSchemaOrDefault(), path: m.importPath, table: m.importTable, header: m.importHeader, gen: m.gen, mapping: string(mappingJSON)}
	m.requestRepaint()
}

// openTransfer seeds the transfer wizard from the currently browsed table.
func (m *model) openTransfer() {
	conn := m.activeConn()
	if conn == nil || m.browseTable == "" {
		m.toast.Show(tr("没有可传输的表"), tr("先在数据页签打开一张表"), ui.ToastWarning)
		return
	}
	m.xferSrcName = conn.Profile.Name
	m.xferDstConn = ""
	m.xferDstTable = m.browseTable
	m.xferErr = ""
	m.xferOpen = true
	m.requestRepaint()
}

// armTransfer validates the wizard and arms the transfer effect. Same-
// connection transfers are allowed (a table copy inside one database).
func (m *model) armTransfer() {
	if m.xferRunning {
		return
	}
	src := m.activeConn()
	if src == nil {
		m.xferErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	dst := m.conns[m.xferDstConn]
	if dst == nil {
		m.xferErr = tr("选择目标连接")
		m.requestRepaint()
		return
	}
	m.xferDstTable = strings.TrimSpace(m.xferDstTable)
	if m.xferDstTable == "" {
		m.xferErr = tr("给目标表起个名字")
		m.requestRepaint()
		return
	}
	m.gen++
	m.xferProgress.reset(m.requestRepaint)
	m.xferKey = xferKey{
		src: src, dst: dst,
		srcSchema: m.browseSchemaOrDefault(), srcTable: m.browseTable,
		dstTable: m.xferDstTable, limit: 10000, gen: m.gen,
	}
	m.xferRunning = true
	m.xferErr = ""
	m.requestRepaint()
}

// activeTxConn returns the session that owns the active console's manual
// transaction: the dedicated session in Multi mode, the container in Single.
func (m *model) activeTxConn() *dbConn {
	con := m.activeConsole()
	if con != nil && con.effectiveMode() == sessionModeMulti && con.sessionConn != nil {
		return con.sessionConn
	}
	return m.activeConn()
}

func (m *model) toggleManualCommit() {
	conn := m.activeTxConn()
	if conn == nil {
		m.toast.Show(tr("未连接"), tr("先连接一个数据库再切换提交模式"), ui.ToastWarning)
		return
	}
	conn.txmu.Lock()
	conn.manualMode = !conn.manualMode
	on := conn.manualMode
	conn.txmu.Unlock()
	if conn == m.activeConn() || conn == m.activeConsole().sessionConn {
		m.manualCommit = on
	}
	if !on {
		m.gen++
		m.txKey = txKey{conn: conn, op: "rollback", gen: m.gen}
		m.txMsg = ""
		m.toast.Show(tr("已切回自动提交"), tr("打开的事务已回滚"), ui.ToastInfo)
	} else {
		m.toast.Show(tr("手动提交模式"), tr("写语句将打开事务，手动提交或回滚"), ui.ToastInfo)
	}
	m.requestRepaint()
}

func (m *model) commitTx() {
	conn := m.activeTxConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "commit", gen: m.gen}
	m.requestRepaint()
}

func (m *model) rollbackTx() {
	conn := m.activeTxConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "rollback", gen: m.gen}
	m.requestRepaint()
}

// toggleSessionMode cycles the active console through Multi → Single → Dual.
// Multi gives each console an independent session; Single shares the primary
// container session; Dual keeps the console's own session AND the primary
// session's manual transaction live side by side. Switching away from a mode
// with a dedicated session closes it (an uncommitted transaction rolls back,
// never silently commits), so both the console and primary sessions must be
// clear before leaving Dual. The chosen mode persists as the default for new
// consoles.
func (m *model) toggleSessionMode() {
	con := m.activeConsole()
	if con == nil {
		return
	}
	primary := m.activeConn()
	if (m.activeTxConn() != nil && m.activeTxConn().InManualTx()) ||
		(primary != nil && primary.InManualTx()) {
		m.toast.Show(tr("存在未提交事务"), tr("请先提交或回滚当前会话的事务再切换会话模式"), ui.ToastWarning)
		return
	}
	oldMode := con.sessionMode
	if oldMode == "" {
		oldMode = sessionModeMulti
	}
	con.sessionMode = nextSessionMode(oldMode)
	// Leaving a dedicated-session mode closes the console's session; entering
	// Single does not close the primary connection (its tx must be clear).
	if !con.usesDedicatedSession() && con.sessionConn != nil {
		con.sessionConn.Close()
		con.sessionConn = nil
	}
	switch con.sessionMode {
	case sessionModeSingle:
		m.toast.Show(tr("已切换为 Single 共享会话"), tr("此控制台与其它 Single 控制台共用同一事务会话"), ui.ToastInfo)
	case sessionModeDual:
		m.toast.Show(tr("已切换为 Dual 双会话"), tr("此控制台使用独立会话，同时主连接事务保持独立"), ui.ToastInfo)
	default:
		m.toast.Show(tr("已切换为 Multi 独立会话"), tr("此控制台使用独立会话，事务与其它控制台互不干扰"), ui.ToastSuccess)
	}
	if m.sessionScopes != nil {
		m.sessionScopes.register(sessionScope{ID: con.sessionID, ConnName: m.activeKey, Mode: con.sessionMode})
	}
	m.settings.SessionMode = con.sessionMode
	saveSettings(m.settings)
	if con.sessionMode == sessionModeSingle {
		if primary != nil {
			if note := ddlImplicitCommitNote(primary.Profile.Kind); note != "" {
				m.toast.Show(tr("会话模式风险"), note, ui.ToastWarning)
			}
		}
	}
	m.requestRepaint()
}

// commitPrimaryTx / rollbackPrimaryTx act on the primary connection's manual
// transaction, which stays live alongside the console's own session in Dual
// mode. Without these, a primary transaction would be unreachable from the UI.
func (m *model) commitPrimaryTx() {
	conn := m.activeConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "commit", gen: m.gen}
	m.requestRepaint()
}

func (m *model) rollbackPrimaryTx() {
	conn := m.activeConn()
	if conn == nil || !conn.InManualTx() {
		return
	}
	m.gen++
	m.txKey = txKey{conn: conn, op: "rollback", gen: m.gen}
	m.requestRepaint()
}

// The transpose is a view transform, and it is applied by the grid's view
// (gridsource.go): the rows are read column-major instead of being
// materialized. The underlying result is untouched, so export and "copy
// everything" still operate on the original (DBeaver's transpose is a
// presentation toggle).

// selectRows handles a row click with modifiers: Ctrl toggles one row, Shift
// selects the range from the anchor, plain click resets to one (DBeaver's
// grid multi-selection, built on Box.ClickModifiers).
func (m *model) selectRows(mods gfx.Modifiers, row int, state *ui.TableState) {
	if m.multiRows == nil {
		m.multiRows = map[int]bool{}
	}
	if mods&gfx.ModifierControl != 0 {
		if m.multiRows[row] {
			delete(m.multiRows, row)
		} else {
			m.multiRows[row] = true
		}
		state.Select(row)
		m.selectAnchor = row
		return
	}
	if mods&gfx.ModifierShift != 0 {
		lo, hi := m.selectAnchor, row
		if lo > hi {
			lo, hi = hi, lo
		}
		for i := lo; i <= hi; i++ {
			m.multiRows[i] = true
		}
		state.Select(row)
		return
	}
	// Plain click: a fresh single selection — the row IS the set, so a
	// following Ctrl+click accumulates (DBeaver's semantics).
	m.multiRows = map[int]bool{row: true}
	m.selectAnchor = row
	state.Select(row)
}

// selectedRows is the set of rows to copy: the multi-selection when it has
// entries, otherwise the single TableState row (or all rows when none).
func (m *model) selectedRows(state *ui.TableState, total int) []int {
	if m.multiRows != nil {
		out := make([]int, 0, len(m.multiRows))
		for i := range m.multiRows {
			if i >= 0 && i < total {
				out = append(out, i)
			}
		}
		sort.Ints(out)
		return out
	}
	if sel := state.Selected(); sel >= 0 && sel < total {
		return []int{sel}
	}
	return nil
}

// copyTableName puts a table's bare name (or schema-qualified when the
// catalog spans several schemas) on the clipboard — DBeaver's "copy name".
func (m *model) copyTableName(table string) {
	name := table
	if len(m.schemas) > 1 {
		for _, s := range m.schemas {
			for _, t := range s.Tables {
				if t.Name == table && s.Name != "" {
					name = s.Name + "." + t.Name
					break
				}
			}
		}
	}
	if err := app.SetClipboardText(name); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制表名"), name, ui.ToastSuccess)
	}
}

// --- result-grid column chooser ---------------------------------------------

// toggleColumn hides or shows a named result column (DBeaver's column
// chooser). The first column cannot hide — it is the frozen identity column.
func (m *model) toggleColumn(name string, index int) {
	if index == 0 {
		return
	}
	if m.hiddenCols == nil {
		m.hiddenCols = map[string]bool{}
	}
	m.hiddenCols[name] = !m.hiddenCols[name]
	m.requestRepaint()
}

// columnVisible answers whether a result column is showing.
func (m *model) columnVisible(name string, index int) bool {
	if index == 0 {
		return true // the frozen identity column stays
	}
	return !m.hiddenCols[name]
}

// visibleIndices maps the grid's source columns to the visible ones, so the
// view's rows carry only shown cells while sort/select use source indices.
func (m *model) visibleIndices(res *resultView) []int {
	out := make([]int, 0, len(res.Columns))
	for i, c := range res.Columns {
		if m.columnVisible(c, i) {
			out = append(out, i)
		}
	}
	return out
}

// --- persistence ---

// gridColumnName is the header of the grid's column, read through the view
// so a hidden column cannot shift the name. It is "" past the end.
func (m *model) gridColumnName() string {
	if m.result == nil {
		return ""
	}
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		return ""
	}
	return view.columnName(m.cellCol)
}

// cellDetailText returns the full text of the selected cell plus its column
// name (DBeaver's value viewer content). ok is false when no cell is picked.
//
// The column's TYPE and comment ride along when the catalog knows them: a
// value viewer that shows only the text leaves "2026-01-02" ambiguous
// between a date, a string and an epoch.
func (m *model) cellDetailText() (name, value string, ok bool) {
	v, ok := m.cellValue()
	if !ok {
		return "", "", false
	}
	name = m.gridColumnName()
	if name == "" {
		name = "?"
	}
	if v == NULLMark {
		v = "NULL"
	}
	return name, v, true
}

// cellTypeHint describes the selected cell's column: its declared type and
// its comment, when the catalog has them. Empty when it does not — the hint
// never guesses.
func (m *model) cellTypeHint() (detail, note string) {
	name := m.gridColumnName()
	if name == "" {
		return "", ""
	}
	for _, c := range m.catalogColumns() {
		if strings.EqualFold(c.Name, name) {
			return c.Type, c.Comment
		}
	}
	return "", ""
}

// copyCell puts one cell's raw value on the clipboard (DBeaver's copy cell;
// a NULL copies nothing but the empty string).
func (m *model) copyCell() {
	v, ok := m.cellValue()
	if !ok {
		return
	}
	if err := app.SetClipboardText(v); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		col := m.gridColumnName()
		if col == "" {
			col = "?"
		}
		m.toast.Show(tr("已复制单元格"), col+" = "+firstLine(v), ui.ToastSuccess)
	}
}

// useCellInFilter puts the selected cell's column and value into the data
// tab's column filter and opens that tab (DBeaver's "use value in filter").
func (m *model) useCellInFilter() {
	v, ok := m.cellValue()
	if !ok {
		return
	}
	col := m.gridColumnName()
	if col == "" {
		return
	}
	m.browseColFilter = col
	m.browseColValue = v
	m.tab = tabData
	m.requestRepaint()
}

// moveCell moves the cell cursor left or right within the selected row
// (keyboard cell navigation on a row grid).
func (m *model) moveCell(delta int) {
	if m.result == nil || m.queryGrid.Selected() < 0 {
		return
	}
	n := len(m.result.Columns)
	next := m.cellCol + delta
	if next < 0 {
		next = 0
	}
	if next >= n {
		next = n - 1
	}
	m.cellCol = next
	m.requestRepaint()
}

// browseCellValue is the browse grid's picked cell: the selected row, the
// column the last click landed in (the whole row when no column is known).
func (m *model) browseCellValue() (string, bool) {
	if m.browseData == nil {
		return "", false
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) {
		return "", false
	}
	col := m.editCol
	if col < 0 || col >= len(m.browseData.Rows[sel]) {
		return "", false
	}
	return m.browseData.Rows[sel][col], true
}

// useBrowseCellInFilter hands the browse cell's column and value to the data
// tab's column filter.
func (m *model) useBrowseCellInFilter() {
	if m.browseData == nil {
		return
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) || m.editCol >= len(m.browseData.Columns) {
		return
	}
	m.browseColFilter = m.browseData.Columns[m.editCol]
	m.browseColValue = m.browseData.Rows[sel][m.editCol]
	m.startBrowse(m.browseSchema, m.browseTable, 1)
}

// fitColumnsFor measures one grid's columns by content: the widest cell of
// each column (clamped to a sane range) decides its width. Approximate by
// runes — CJK counts one, which under-sells wide glyphs, but the result is
// far better than a fixed 170 and costs one pass over the rows.
func fitColumnsFor(cols []string, rows [][]string) []components.TableColumn {
	out := make([]components.TableColumn, len(cols))
	for i := range cols {
		w := len([]rune(cols[i])) + 2 // the header itself, plus padding
		for _, row := range rows {
			if i < len(row) {
				if n := len([]rune(row[i])); n > w {
					w = n
				}
			}
		}
		if w < 6 {
			w = 6
		}
		if w > 60 {
			w = 60
		}
		out[i] = components.TableColumn{Width: float32(8 * w)}
	}
	return out
}

// toggleTheme flips light/dark in place: the page reads the theme through
// the model's pointer every frame, so the window repaints in the other
// appearance on the next frame (the lastTheme cache follows too, since the
// tree's row content reads it between paints). The choice persists.
func (m *model) toggleTheme() {
	if m.themePtr == nil {
		return
	}
	if m.settings.DarkTheme {
		*m.themePtr = gfx.LightTheme()
		m.settings.DarkTheme = false
	} else {
		*m.themePtr = gfx.DarkTheme()
		m.settings.DarkTheme = true
	}
	// The density is a size choice independent of the light/dark palette;
	// reapply it after either theme swap so toggling the theme keeps the size.
	applyDensity(m.themePtr, m.settings.Density)
	if m.lastTheme != nil {
		t := *m.themePtr
		m.lastTheme = &t
	}
	saveSettings(m.settings)
	m.requestRepaint()
}

// applyDensity puts the persisted size tokens on a theme. The framework
// supplies the three densities; an empty or unknown value leaves the theme's
// own metrics alone.
func applyDensity(theme *gfx.Theme, density string) {
	if theme == nil {
		return
	}
	switch density {
	case "compact":
		theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	case "large":
		theme.Metrics = theme.Metrics.WithDensity(gfx.DensityLarge)
	}
}

// applyStoredTheme puts the persisted choice on the theme pointer before the
// window paints (main, after newTestPage): a saved dark session opens dark.
func (m *model) applyStoredTheme() {
	if m.themePtr == nil {
		return
	}
	if m.settings.DarkTheme {
		*m.themePtr = gfx.DarkTheme()
	} else {
		*m.themePtr = gfx.LightTheme()
	}
	applyDensity(m.themePtr, m.settings.Density)
	if m.lastTheme != nil {
		t := *m.themePtr
		m.lastTheme = &t
	}
}

// toggleLanguage switches between zh and en and persists the choice. The
// translated chrome uses tr(); strings without a translation stay in Chinese.
func (m *model) toggleLanguage() {
	// Cycle through the selectable languages in order, wrapping around. The
	// preferences dialog offers the full list; this toolbar button is the
	// one-click tour through them.
	codes := languageCodes()
	next := codes[0]
	for i, code := range codes {
		if code == uiLang {
			if i+1 < len(codes) {
				next = codes[i+1]
			}
			break
		}
	}
	if setLanguage(next) {
		m.settings.Language = next
		saveSettings(m.settings)
		m.requestRepaint()
	}
}

// generateInsertsFromBrowse writes the browsed page's rows as a full INSERT
// script into a new console (the tree's 生成全部 INSERT): sqlOf serializes
// what the data tab holds — the current page, NULLs as NULL, quotes doubled.
// An empty browse asks for the table first.
func (m *model) generateInsertsFromBrowse(schema, table string) {
	if m.activeConn() == nil {
		return
	}
	if m.browseTable != table || m.browseData == nil || len(m.browseData.Rows) == 0 {
		m.toast.Show(tr("数据未加载"), tr("先在数据页签打开这张表（点目录里的表），再生成含数据的 INSERT"), ui.ToastWarning)
		return
	}
	script := string(sqlOf(m.browseData, table))
	m.tab = tabQuery
	m.newConsole()
	m.activeConsole().Text = script
	m.setEditorText(script)
	m.requestRepaint()
}

// copyResultAs writes the whole result to the clipboard in a chosen format
// (the export menu's "复制为" items): the same serializers the file exports
// use, minus the file. A toast names the shape that landed.
func (m *model) copyResultAs(kind string) {
	if m.result == nil || len(m.result.Rows) == 0 {
		m.toast.Show(tr("没有可复制的结果"), tr("先运行一条查询"), ui.ToastWarning)
		return
	}
	var data []byte
	var label string
	switch kind {
	case "md":
		data, label = markdownOf(m.result), "MD"
	case "tsv":
		// The spreadsheet's own separator: a paste into Excel or a Google
		// Sheet splits the cells instead of folding them into one column.
		data, label = tsvOf(m.result), "TSV"
	case "json":
		data, label = jsonOf(m.result), "JSON"
	case "html":
		data, label = htmlOf(m.result), "HTML"
	case "xml":
		data, label = xmlOf(m.result), "XML"
	case "sql":
		// INSERTs the user can replay; the table name is the browse page's
		// when there is one, "exported" otherwise (sqlOf already handles it).
		data, label = sqlOf(m.result, m.browseTable), "SQL"
	default:
		data, label = csvOf(m.result), "CSV"
	}
	if err := app.SetClipboardText(string(data)); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制"), fmt.Sprintf(tr("%d 行 × %d 列（%s）"), len(m.result.Rows), len(m.result.Columns), label), ui.ToastSuccess)
	}
}

// --- persistence ---

func (m *model) switchConn(name string) {
	if _, ok := m.conns[name]; ok {
		m.activeKey = name
		m.schemas, m.schemaErr = nil, ""
		m.result, m.messages, m.runErr, m.running = nil, nil, "", false
		m.results, m.resultIdx = nil, 0
		m.browseData, m.browseErr, m.browsing = nil, "", false
		m.browseColFilter, m.browseColValue = "", ""
		m.detail, m.detailErr, m.detailLoading = nil, "", false
		m.startLoad()
	}
}

// newTestPage builds the page with the model's invalidator wired, so a key
// armed inside one paint gets its declaring repaint.
func newTestPage(m *model) *ui.Page {
	// The page reads the theme through this pointer every frame, so flipping
	// *m.themePtr in place switches light/dark at runtime (currentTheme
	// notices the value changed and bumps its epoch). The light preset is the
	// default; applyStoredTheme puts a persisted dark choice on it.
	m.themeValue = gfx.LightTheme()
	m.themePtr = &m.themeValue
	// The model owns the identity tree: the drag callbacks decode a source
	// id through it (nameOf) — gfx.Tree.Text renders the Hit's word.
	m.idTree = &gfx.Tree{}
	return ui.NewPage(ui.PageConfig{View: m.page, Invalidator: &m.inv, Theme: m.themePtr, Tree: m.idTree})
}

// --- flags and entry ---

// flagConnect reads -connect from the command line.
func flagConnect() string {
	for i := 1; i < len(os.Args)-1; i++ {
		if os.Args[i] == "-connect" {
			return os.Args[i+1]
		}
	}
	return ""
}

func config() app.Config {
	cfg := app.Config{Title: "VivaStudio", Width: 1120, Height: 720, MinWidth: 820, MinHeight: 560}
	// A generated product icon: a database stack with a query caret. Viva
	// uses it for the taskbar/window on Windows and the Dock outside a bundle.
	cfg.Icon = productWindowIcon()
	// Restore the last session's window frame. A zero frame lets the system
	// place the window; maximized geometry is deliberately not restored — the
	// framework suppresses frame reports while maximized, so the saved frame
	// is the floating one, and reapplying it floating is the honest behavior.
	if m_lastSettings != nil && m_lastSettings.Frame.W > 0 && m_lastSettings.Frame.H > 0 {
		cfg.Origin = &ui.Point{X: m_lastSettings.Frame.X, Y: m_lastSettings.Frame.Y}
		cfg.Width, cfg.Height = int(m_lastSettings.Frame.W), int(m_lastSettings.Frame.H)
	}
	// OnFrameChange records the floating frame; the save is a tiny JSON
	// rename, cheap enough to run on every report.
	cfg.OnFrameChange = func(frame gfx.Rect) {
		if m_lastSettings != nil {
			m_lastSettings.Frame = frameRect{X: frame.X, Y: frame.Y, W: frame.Width, H: frame.Height}
			saveSettings(*m_lastSettings)
		}
	}
	return cfg
}

// m_lastSettings carries the loaded settings into config(); set in main
// before the window opens.
var m_lastSettings *settings

// m_current is the one model of the running window: the drag callbacks in
// layout.go read it (they are declared per paint, but the profile-name decode
// happens outside one). Tests set it through newTestModel's open().
var m_current *model

// saveEditorSession snapshots the console editor into settings before it is
// persisted (window close): the active console's live text is synced first,
// then every console's text and the active index are stored.
func (m *model) saveEditorSession() {
	m.syncConsole()
	texts := make([]string, len(m.consoles))
	for i, con := range m.consoles {
		texts[i] = con.Text
	}
	m.settings.EditorSession = editorSession{Texts: texts, Active: m.consoleIdx}
}

func main() {
	// A native-boundary panic must leave a trace: the user reported a crash
	// during "保存并连接" with MySQL, and a GUI process has no console.
	if dir, err := profileDir(); err == nil {
		_ = os.MkdirAll(dir, 0o700)
		if f, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil {
			log.SetOutput(os.Stderr) // the file could not open: do not lose the trace
		} else {
			// Name the build first: a crash report that cannot be tied to a
			// commit cannot be fixed.
			_, _ = f.WriteString(crashLogHeader())
			log.SetOutput(f)
			defer f.Close()
		}
	}
	app.SetFaultHandler(func(f app.Fault) {
		log.Printf("FAULT where=%s message=%s\n%s", f.Where, f.Message, f.Stack)
	})

	m := newModel()
	m_current = m
	page := newTestPage(m)
	// The persisted appearance lands on the theme pointer before the window
	// paints: a saved dark session opens dark.
	m.applyStoredTheme()

	if name := flagConnect(); name != "" {
		m.deferConnect(name)
	} else if m.settings.LastConnect != "" {
		// Opt-in pre-connect of the last session's connection.
		m.deferConnect(m.settings.LastConnect)
	}

	// Run the model's own page — not ui.Run, which would wrap the view in a
	// fresh Page without the model's Theme pointer, identity tree and
	// invalidator (the runtime theme switch and drag decode hang off those).
	var canvas gfx.Canvas
	if err := app.RunCanvas(page.Config(config()), &canvas); err != nil {
		log.Fatal(err)
	}
	// The editor is session state: persist the consoles before the settings.
	m.saveEditorSession()
	saveSettings(m.settings)
}

// skipValue is the import mapping dropdown's "do not import this column"
// sentinel; it must not collide with a real column name.
const skipValue = "\x00skip"

// syncImportMapSel keeps the per-source dropdown values aligned with the
// parsed source columns; new columns default to name matching.
func (m *model) syncImportMapSel() {
	for len(m.importMapSel) < len(m.importCols) {
		m.importMapSel = append(m.importMapSel, "")
	}
	if len(m.importMapSel) > len(m.importCols) {
		m.importMapSel = m.importMapSel[:len(m.importCols)]
	}
}

// armImportTarget fetches the target table's columns for the mapping UI. The
// key changes with the table name, so editing the target re-fetches once the
// repaint lands.
func (m *model) armImportTarget() {
	conn := m.activeConn()
	table := strings.TrimSpace(m.importTable)
	if conn == nil || table == "" {
		// The target is gone or no connection is active: drop any columns
		// fetched for the previous target so the mapping UI cannot render a
		// mapping against the wrong table.
		if len(m.importTargetCols) > 0 || m.iTargetKey.gen > 0 {
			m.importTargetCols = nil
			m.importMapSel = nil
			m.iTargetKey = importTargetKey{}
		}
		return
	}
	schema := m.browseSchemaOrDefault()
	if m.iTargetKey.conn == conn && m.iTargetKey.schema == schema &&
		m.iTargetKey.table == table && m.iTargetKey.gen > 0 {
		return
	}
	m.iTargetKey = importTargetKey{conn: conn, schema: schema, table: table, gen: m.gen + 1}
	m.importTargetCols = nil
	m.importMapSel = nil // a different target invalidates the old per-column picks
	m.syncImportMapSel()
	m.requestRepaint()
}

// buildImportMapping turns the dialog's per-source selections into the
// explicit mapping consumed by transferRows. With no target columns (the
// table does not exist yet) it returns nil so the create-and-name-match path
// runs.
func (m *model) buildImportMapping() []int {
	if len(m.importTargetCols) == 0 {
		return nil
	}
	mapping := make([]int, len(m.importCols))
	for i := range m.importCols {
		sel := ""
		if i < len(m.importMapSel) {
			sel = m.importMapSel[i]
		}
		if sel == skipValue {
			mapping[i] = -1
			continue
		}
		if sel == "" {
			// Name matching, exactly like the default path.
			want := strings.ToLower(importColumnName(m.importCols[i], i))
			mapping[i] = -1
			for j, tc := range m.importTargetCols {
				if strings.ToLower(tc) == want {
					mapping[i] = j
					break
				}
			}
			continue
		}
		mapping[i] = -1
		for j, tc := range m.importTargetCols {
			if tc == sel {
				mapping[i] = j
				break
			}
		}
	}
	return mapping
}
