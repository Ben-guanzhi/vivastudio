package main

// app_model.go — the model: the single struct the page is a pure function
// of, plus the small state types that hang off it.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"context"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// model is everything the window shows. The page reads it; clicks and bound
// controls write into it where they are declared.
type model struct {
	settings    settings
	profiles    []connProfile
	pluginErrs  []string
	editIndex   int         // -1 = new profile
	editing     connProfile // the connection dialog's fields
	dlgKindPrev string      // last-rendered engine kind, so switching kind resets an invalid SSL mode

	portText string // dialog port, edited as text
	editOpen bool
	password string // dialog password field (string-bound)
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
	// sshPendingHostKey holds a first-use SSH host key awaiting user approval.
	sshPendingHostKey *sshPendingHostKey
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
	plugConfirmU   string // engine awaiting the uninstall confirmation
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
	txProbeKey  txProbeKey
	txProbeSeq  uint64
	txObs       map[*dbConn]txObservation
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
	txProbeState *ui.EffectState[txProbeOutcome, txProbeKey]
	importTarget *ui.EffectState[[]string, importTargetKey]

	// manualCommit mirrors the active connection's mode for the effect
	// plumbing; the toolbar reads the connection directly (per-connection
	// mode, DBeaver's semantics). txMsg carries the last action's note.
	manualCommit bool
	txMsg        string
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

// dbSort and afterValue are tiny value holders the browse effect key needs
// (comparable, copied on the window thread).
type dbSort struct {
	Col  string
	Desc bool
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
