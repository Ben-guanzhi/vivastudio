package main

// app_init.go — construction and derived state: newModel, the effect guard,
// repaint, and the caches re-derived on every adopt pass (derived views, the
// header status line).
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/sqltext"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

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
	// The transaction-state server read-back (docs/design-drafts.md B): runs on
	// the console's own session, off the window thread. A probe failure is a
	// plain observation (unknown + reason), never an effect failure.
	m.txProbeState = ui.NewEffectKeyed(func(ctx context.Context, k txProbeKey) (o txProbeOutcome, err error) {
		defer guardEffect("txProbe", &err)
		ctx = WithExecContext(ctx, appExec(purposeTxProbe))
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		st, perr := probeServerTxState(pctx, k.conn)
		o = txProbeOutcome{conn: k.conn, gen: k.gen, state: st}
		if perr != nil {
			o.reason = firstLine(perr.Error())
		}
		return o, nil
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
			if root, pe := maybeOraclePlan(k.conn.Profile.Kind, b.String()); root != nil || pe != nil {
				o.Root = root
				if pe != nil {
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

// statusText is the cached header status line, re-derived in the adopt pass
// (per-frame Sprintf of unchanged text is the hot-path allocation the
// framework's rules call out). Empty means "未连接"; a dead connection says so.
func (m *model) statusText() string { return m.statusCache }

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
