// Command viva-sqlplugin is the generic SQL engine plugin for VivaStudio.
//
// The host keeps SQLite in-process (its one built-in engine) and delegates
// every other engine to this child process over dbcore's connection-oriented
// plugin protocol. One binary serves all engines; the engine is its first
// argument, so the host registers the same executable under several types:
//
//	vivastudio-sqlplugin.exe mysql
//	vivastudio-sqlplugin.exe postgresql
//	...
//
// The banner's Kind must agree with the argument, which is why the provider
// is resolved before the banner is printed. Each request is served in its own
// goroutine (a long query must not block a later cancel), with a write mutex
// so interleaved replies cannot tear a JSON line.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"

	_ "github.com/Ben-guanzhi/dbcore/clickhouse"
	_ "github.com/Ben-guanzhi/dbcore/dm"
	_ "github.com/Ben-guanzhi/dbcore/duckdb"
	_ "github.com/Ben-guanzhi/dbcore/mongo"
	_ "github.com/Ben-guanzhi/dbcore/mssql"
	_ "github.com/Ben-guanzhi/dbcore/mysql"
	_ "github.com/Ben-guanzhi/dbcore/oracle"
	_ "github.com/Ben-guanzhi/dbcore/postgres"
	_ "github.com/Ben-guanzhi/dbcore/trino"

	// go-ora is the wire driver dbcore/oracle's DSNs are written for; the
	// kernel package does not register it (its factory only renders the DSN),
	// so the plugin must — otherwise sql.Open answers "unknown driver".
	_ "github.com/sijms/go-ora/v2"
)

func main() {
	engine := "mysql"
	if len(os.Args) > 1 {
		engine = strings.ToLower(os.Args[1])
	}
	kind, ok := dbcoreKind(engine)
	if !ok {
		fmt.Fprintf(os.Stderr, "viva-sqlplugin: unknown engine %q (want mysql/mariadb/postgresql/mssql/oracle/dm/mongo/clickhouse/trino/duckdb)\n", engine)
		os.Exit(2)
	}

	out := bufio.NewWriter(os.Stdout)
	banner, _ := json.Marshal(plugindriver.Banner{
		Proto:   plugindriver.ProtocolName,
		Version: plugindriver.ProtocolVersion,
		Kind:    engine, // the host registered this exact spelling
		Name:    "Viva SQL Plugin (" + engine + ")",
	})
	fmt.Fprintln(out, string(banner))
	_ = out.Flush()

	srv := &server{kind: kind, engine: engine, conns: map[string]*dbcore.Driver{}, specs: map[string]dbcore.ConnSpec{}, txs: map[string]*sql.Tx{}, scopes: map[string]string{}, catalogVersions: map[string]string{}, cancels: map[int64]context.CancelFunc{}}
	in := bufio.NewReader(os.Stdin)
	var wmu sync.Mutex
	// Stage 3: bound in-flight requests instead of spawning an unbounded
	// goroutine per wire line. The permits are released when handle returns,
	// so a burst of UI actions queues rather than exhausting the process.
	// A blocked cancel/openSlot still gets a permit because this acquire
	// runs before spawning; request handlers never call acquire recursively.
	sem := make(chan struct{}, 32)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			var req plugindriver.Request
			if json.Unmarshal(line, &req) == nil {
				sem <- struct{}{}
				go func(req plugindriver.Request) {
					defer func() { <-sem }()
					srv.handle(out, &wmu, req)
				}(req)
			}
		}
		if err != nil {
			return
		}
	}
}

// dbcoreKind maps the host's engine spelling onto the kernel's enum.
// "postgresql" (the host's env suffix) is the notable alias for "postgres";
// "mariadb" rides the kernel's MySQL wire driver, which supports MariaDB.
func dbcoreKind(engine string) (dbcore.DatabaseKind, bool) {
	switch engine {
	case "postgresql", "postgres":
		return dbcore.KindPostgres, true
	case "mysql", "mariadb":
		return dbcore.KindMySQL, true
	case "mssql":
		return dbcore.KindMSSQL, true
	case "oracle":
		return dbcore.KindOracle, true
	case "dm":
		return dbcore.KindDM, true
	case "duckdb":
		return dbcore.KindDuckDB, true
	case "trino":
		return dbcore.KindTrino, true
	case "clickhouse":
		return dbcore.KindClickHouse, true
	case "mongo", "mongodb":
		return dbcore.KindMongo, true
	}
	return "", false
}

// Metadata slot wire vocabulary shared with the host (metaslot.go).
const (
	methodOpenSlot  = "viva.openSlot"
	methodCloseSlot = "viva.closeSlot"
	slotSuffix      = ":meta"
)

type server struct {
	mu     sync.Mutex
	kind   dbcore.DatabaseKind
	engine string
	conns  map[string]*dbcore.Driver
	// specs stores the exact ConnSpec each open used, so the Stage 3
	// metadata slot opens a second driver against the same endpoint without
	// re-deriving the DSN or leaking credentials back over the wire.
	specs map[string]dbcore.ConnSpec
	// txs holds one open manual transaction per connection, keyed by conn id.
	// Commit/Rollback remove it; closeConn rolls it back before the driver
	// goes away.
	txs map[string]*sql.Tx
	// scopes is the catalog scope each connection's list queries must name.
	// See catalogScope for why the wire's empty schema is not enough.
	scopes map[string]string
	// catalogVersions is the content-derived catalog generation the host
	// handed to openSlot (Stage 2.2). A slot whose version differs from the
	// primary's is retired and re-opened, so a metadata read never serves a
	// stale snapshot after DDL.
	catalogVersions map[string]string
	// cancels holds the per-request cancel functions of in-flight calls,
	// keyed by wire request ID. Stage 3's bounded concurrency means a
	// cancel notification must find its target rather than rely on a
	// connection-global cancel (which would abort sibling queries too).
	cancels map[int64]context.CancelFunc
}

func (s *server) handle(out *bufio.Writer, wmu *sync.Mutex, req plugindriver.Request) {
	// Each wire request owns its own cancellation scope. An abandoned host
	// call sends "cancel" with the request's ID; only that request aborts.
	reqCtx, cancelReq := context.WithCancel(context.Background())
	defer cancelReq()
	s.mu.Lock()
	s.cancels[req.ID] = cancelReq
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.cancels, req.ID)
		s.mu.Unlock()
	}()
	send := func(result any, errText, code string) {
		payload, _ := json.Marshal(result)
		resp := plugindriver.Response{ID: req.ID, Result: payload, Error: errText, Code: code}
		frame, _ := json.Marshal(resp)
		wmu.Lock()
		fmt.Fprintln(out, string(frame))
		_ = out.Flush()
		wmu.Unlock()
	}
	fail := func(err error) {
		code := "ERR_PLUGIN"
		var de *dbcore.Error
		if errors.As(err, &de) {
			code = de.Code
		}
		send(nil, err.Error(), code)
	}
	// sendStream writes one streamed frame: the host reads several frames
	// under one id until the Done one retires the stream. A non-terminal
	// frame's result is a StreamFrame (the first carries the columns), while
	// the terminal frame's result is a ConnQueryResult (the aggregates).
	sendStream := func(result any, done bool) {
		payload, _ := json.Marshal(result)
		resp := plugindriver.Response{ID: req.ID, Result: payload, Done: done}
		frame, _ := json.Marshal(resp)
		wmu.Lock()
		fmt.Fprintln(out, string(frame))
		_ = out.Flush()
		wmu.Unlock()
	}
	ctx := reqCtx

	switch req.Method {
	case plugindriver.MethodPing:
		send("pong", "", "")

	case plugindriver.MethodOpen:
		var p plugindriver.ConnectParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			send(nil, "bad open params: "+err.Error(), "ERR_INVALID_ARG")
			return
		}
		spec, err := s.connSpec(p)
		if err != nil {
			fail(err)
			return
		}
		drv, err := dbcore.Open(ctx, spec, dbcore.DefaultPoolConfig())
		if err != nil {
			fail(err)
			return
		}
		if err := drv.Ping(ctx); err != nil {
			_ = drv.Close()
			fail(err)
			return
		}
		id := fmt.Sprintf("c%d", time.Now().UnixNano())
		s.mu.Lock()
		s.conns[id] = &drv
		s.specs[id] = spec
		s.scopes[id] = catalogScope(spec)
		s.mu.Unlock()
		send(plugindriver.OpenResult{ConnID: id, Server: "Viva SQL Plugin (" + s.engine + ")"}, "", "")

	// Stage 3: a second, independent driver for metadata/background reads.
	// The primary connID keeps its own dbcore.Driver (with its own bounded
	// pool), so a long user query on the primary cannot starve catalog
	// expansion or session/monitor reads on the slot. Slots are keyed by the
	// primary's connID and closed with it (no extra close path to leak).
	case "viva.openSlot":
		var p struct {
			ConnID  string `json:"connId"`
			Version string `json:"catalogVersion,omitempty"`
		}
		_ = json.Unmarshal(req.Params, &p)
		s.mu.Lock()
		spec, ok := s.specs[p.ConnID]
		scope := s.scopes[p.ConnID]
		slotID := p.ConnID + slotSuffix
		old, exists := s.conns[slotID]
		oldVersion := s.catalogVersions[slotID]
		stale := exists && p.Version != "" && oldVersion != p.Version
		if stale {
			delete(s.conns, slotID)
			delete(s.scopes, slotID)
			delete(s.specs, slotID)
			delete(s.catalogVersions, slotID)
		}
		s.mu.Unlock()
		if !ok {
			send(nil, "unknown connection "+p.ConnID, "ERR_INVALID_ARG")
			return
		}
		if exists && !stale {
			send(plugindriver.OpenResult{ConnID: slotID, Server: "Viva SQL Plugin (metadata)"}, "", "")
			return
		}
		if stale && old != nil {
			_ = (*old).Close()
		}
		drv, err := dbcore.Open(ctx, spec, dbcore.DefaultPoolConfig())
		if err != nil {
			fail(err)
			return
		}
		if err := drv.Ping(ctx); err != nil {
			_ = drv.Close()
			fail(err)
			return
		}
		s.mu.Lock()
		if _, exists := s.conns[slotID]; exists {
			s.mu.Unlock()
			_ = drv.Close()
			send(plugindriver.OpenResult{ConnID: slotID, Server: "Viva SQL Plugin (metadata)"}, "", "")
			return
		}
		s.conns[slotID] = &drv
		s.specs[slotID] = spec
		s.scopes[slotID] = scope
		s.catalogVersions[slotID] = p.Version
		s.mu.Unlock()
		send(plugindriver.OpenResult{ConnID: slotID, Server: "Viva SQL Plugin (metadata)"}, "", "")

	case methodCloseSlot:
		// Retire a stale metadata slot on the host's catalog-version change.
		// Only exact ":meta" slots are allowed: a primary connID is never
		// closed here (defect 6).
		var p plugindriver.ConnRef
		_ = json.Unmarshal(req.Params, &p)
		if !strings.HasSuffix(p.ConnID, slotSuffix) {
			send(nil, "viva.closeSlot only accepts a metadata slot", "ERR_INVALID_ARG")
			return
		}
		s.mu.Lock()
		d, ok := s.conns[p.ConnID]
		if ok {
			delete(s.conns, p.ConnID)
			delete(s.scopes, p.ConnID)
			delete(s.specs, p.ConnID)
			delete(s.catalogVersions, p.ConnID)
		}
		s.mu.Unlock()
		if ok && d != nil {
			_ = (*d).Close()
		}
		send(nil, "", "")

	case plugindriver.MethodClose:
		s.mu.Lock()
		for _, d := range s.conns {
			_ = (*d).Close()
		}
		s.conns = map[string]*dbcore.Driver{}
		s.specs = map[string]dbcore.ConnSpec{}
		s.scopes = map[string]string{}
		s.catalogVersions = map[string]string{}
		s.mu.Unlock()
		send(nil, "", "")
		os.Exit(0)

	case plugindriver.MethodCloseConn:
		var p plugindriver.ConnRef
		_ = json.Unmarshal(req.Params, &p)
		s.closeConn(p.ConnID)
		send(nil, "", "")

	case plugindriver.MethodConnBegin:
		var p plugindriver.ConnRef
		_ = json.Unmarshal(req.Params, &p)
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sqlTx, isTx := (*drv).(dbcore.SQLTxDriver)
		if !isTx {
			send(nil, "engine does not support manual transactions", dbcore.ErrCodeNotSupported)
			return
		}
		s.mu.Lock()
		if _, active := s.txs[p.ConnID]; active {
			s.mu.Unlock()
			send(nil, "transaction already active on this connection", dbcore.ErrCodeTransactionFailed)
			return
		}
		tx, err := sqlTx.Begin(ctx, dbcore.TxMode{})
		if err != nil {
			s.mu.Unlock()
			fail(err)
			return
		}
		s.txs[p.ConnID] = tx
		s.mu.Unlock()
		send(nil, "", "")

	case plugindriver.MethodConnCommit:
		var p plugindriver.ConnRef
		_ = json.Unmarshal(req.Params, &p)
		s.mu.Lock()
		tx, ok := s.txs[p.ConnID]
		delete(s.txs, p.ConnID)
		s.mu.Unlock()
		if !ok {
			send(nil, "no active transaction on this connection", dbcore.ErrCodeTransactionNotFound)
			return
		}
		if err := tx.Commit(); err != nil {
			fail(err)
			return
		}
		send(nil, "", "")

	case plugindriver.MethodConnRollback:
		var p plugindriver.ConnRef
		_ = json.Unmarshal(req.Params, &p)
		s.mu.Lock()
		tx, ok := s.txs[p.ConnID]
		delete(s.txs, p.ConnID)
		s.mu.Unlock()
		if !ok {
			send(nil, "no active transaction on this connection", dbcore.ErrCodeTransactionNotFound)
			return
		}
		if err := tx.Rollback(); err != nil {
			fail(err)
			return
		}
		send(nil, "", "")

	case plugindriver.MethodConnCancel:
		// Stage 3: cancel the exact in-flight wire request named by
		// requestId, so one abandoned call cannot abort a sibling query on
		// the same connection. dbcore's abandonNotify (v0.21.0) sends only
		// connId, so until upstream forwards requestId the cancel is scoped
		// by the host's own per-request context timeout; a bare connId is
		// acknowledged here without touching other in-flight calls.
		var p struct {
			RequestID int64 `json:"requestId"`
		}
		_ = json.Unmarshal(req.Params, &p)
		s.mu.Lock()
		cf, ok := s.cancels[p.RequestID]
		s.mu.Unlock()
		if ok {
			cf()
		}
		send(nil, "", "")

	case plugindriver.MethodListConnTables:
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sqlD, isSQL := (*drv).AsSQL()
		if !isSQL {
			send(nil, "engine has no SQL catalog", dbcore.ErrCodeNotSupported)
			return
		}
		// The tables of the connection's default scope: the database MySQL
		// connected to, the schema PG's current_schema resolves, the MSSQL
		// default. Its bare names are exactly what the browse and query paths
		// can address — a cross-schema flattening would return names the
		// protocol has no way to qualify.
		//
		// The kernel's wire carries no schema, and "" is only a valid spelling of
		// "the default scope" for some drivers; catalogScope substitutes it for the
		// ones where it silently matches nothing (DuckDB, ClickHouse, Trino).
		tables, err := sqlD.ListTables(ctx, s.scopeOf(req))
		if err != nil {
			fail(err)
			return
		}
		var objs []plugindriver.ConnObject
		for _, t := range tables {
			objs = append(objs, plugindriver.ConnObject{
				Name: t.Name, Kind: t.Type, Rows: t.Rows, ApproxRows: t.ApproxRows,
			})
		}
		send(objs, "", "")

	case plugindriver.MethodListConnColumns:
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sqlD, isSQL := (*drv).AsSQL()
		if !isSQL {
			send(nil, "engine has no SQL catalog", dbcore.ErrCodeNotSupported)
			return
		}
		var ref plugindriver.ConnTableRef
		_ = json.Unmarshal(req.Params, &ref)
		cols, err := sqlD.ListColumns(ctx, s.scopeOf(req), ref.Table)
		if err != nil {
			fail(err)
			return
		}
		out := make([]plugindriver.ConnColumn, 0, len(cols))
		for _, c := range cols {
			key := ""
			if c.IsPrimaryKey {
				key = "PK"
			}
			out = append(out, plugindriver.ConnColumn{
				Name: c.Name, Type: c.Type, Nullable: c.Nullable, Key: key,
			})
		}
		send(out, "", "")

	case plugindriver.MethodConnQuery:
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sqlD, isSQL := (*drv).AsSQL()
		if !isSQL {
			send(nil, "engine has no SQL", dbcore.ErrCodeNotSupported)
			return
		}
		var p plugindriver.ConnQueryParams
		_ = json.Unmarshal(req.Params, &p)
		// Bound values travel with the statement as tagged cells (dbcore
		// v0.20.1+). Decode them before executing: passing p.SQL alone would
		// leave placeholders with no values — a silent drop of user data.
		args := make([]dbcore.Value, len(p.Args))
		var err error
		for i, cell := range p.Args {
			var v dbcore.Value
			v, err = plugindriver.DecodeValue(cell)
			if err != nil {
				fail(err)
				return
			}
			args[i] = v
		}
		// 同一连接上已开启的手工事务：语句必须挂在这个事务里，否则
		// BEGIN/COMMIT 就只是形象工程。
		var res *dbcore.QueryResult
		if tx := s.txOf(p.ConnID); tx != nil {
			if txd, isTx := (*drv).(dbcore.SQLTxDriver); isTx {
				res, err = txd.ExecuteIn(tx, ctx, p.SQL, args...)
			} else {
				res, err = sqlD.Execute(ctx, p.SQL, args...)
			}
		} else {
			res, err = sqlD.Execute(ctx, p.SQL, args...)
		}
		if err != nil {
			fail(err)
			return
		}
		send(toConnResult(res), "", "")

	case plugindriver.MethodConnQueryStream:
		// One wire method, many frames: walk the kernel's streaming cursor
		// and hand each batch over as its own frame. The rows are never held
		// whole on the plugin side, which is the point — a big read through
		// a plugin used to be materialized by Execute and cut off at the
		// kernel's 10,000-row cap.
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sq, isStream := (*drv).(dbcore.StreamQuerier)
		if !isStream {
			send(nil, "engine has no streaming query", dbcore.ErrCodeNotSupported)
			return
		}
		var p plugindriver.ConnStreamParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			send(nil, "bad queryStream params: "+err.Error(), "ERR_INVALID_ARG")
			return
		}
		start := time.Now()
		var columns []plugindriver.ColumnPayload
		first := true
		final, err := sq.QueryStream(ctx, p.SQL, p.Batch, func(b dbcore.StreamBatch) (bool, error) {
			f := plugindriver.StreamFrame{}
			if first {
				for _, col := range b.Columns {
					key := ""
					if col.IsPrimaryKey {
						key = "PK"
					}
					columns = append(columns, plugindriver.ColumnPayload{
						Name: col.Name, Type: col.Type, Nullable: col.Nullable, Key: key,
					})
				}
				f.Columns = columns
				first = false
			}
			for _, row := range b.Rows {
				cells := make([]plugindriver.CellPayload, len(row))
				for i, v := range row {
					cells[i] = plugindriver.EncodeValue(v)
				}
				f.Rows = append(f.Rows, cells)
			}
			sendStream(f, false)
			return true, nil
		})
		if err != nil {
			fail(err)
			return
		}
		// The terminal frame carries the aggregates in the shape the host's
		// Conn.QueryStream decodes into ConnQueryResult. Keep the column
		// metadata here too: a read that emitted no batch still names its
		// columns.
		out := &plugindriver.ConnQueryResult{
			RowsAffected: final.AffectedRows,
			DurationMS:   final.DurationMS,
		}
		for _, col := range columns {
			out.Columns = append(out.Columns, plugindriver.ConnColumn{
				Name: col.Name, Type: col.Type, Nullable: col.Nullable, Key: col.Key,
			})
		}
		if out.DurationMS == 0 {
			out.DurationMS = time.Since(start).Milliseconds()
		}
		sendStream(out, true)

	case plugindriver.MethodConnBrowse:
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sqlD, isSQL := (*drv).AsSQL()
		if !isSQL {
			send(nil, "engine has no SQL", dbcore.ErrCodeNotSupported)
			return
		}
		var p plugindriver.ConnBrowseParams
		_ = json.Unmarshal(req.Params, &p)
		limit := p.Limit
		if limit <= 0 {
			limit = 200
		}
		r := &dbcore.TableRowsRequest{Page: 1, PageSize: limit}
		for _, sk := range p.Sort {
			r.Sort = append(r.Sort, dbcore.SortKey{Column: sk.Column, Desc: sk.Desc})
		}
		for _, f := range p.Filter {
			v, err := plugindriver.DecodeValue(f.Value)
			if err != nil {
				fail(err)
				return
			}
			r.Filter = append(r.Filter, dbcore.FilterExpr{Column: f.Column, Op: dbcore.FilterOp(f.Op), Value: v})
		}
		for _, a := range p.After {
			v, err := plugindriver.DecodeValue(a)
			if err != nil {
				fail(err)
				return
			}
			r.After = append(r.After, v)
		}
		// The kernel suppresses OFFSET when a keyset cursor is applicable, so
		// Page=2 with a single After+Sort is exactly the continuation request.
		if len(r.After) > 0 && len(r.Sort) == 1 {
			r.Page = 2
		}
		// The scope rides the connection, not the wire: ConnBrowseParams has no
		// schema field (dbcore/plugindriver/connproto.go), so the host's schema
		// argument never arrives. Pass the connection's own scope instead of "":
		// Trino is the engine that cannot tolerate an empty one — tableRef renders
		// ""."nation" and the parser rejects it with "Zero-length delimited
		// identifier" — so browsing a Trino table failed on every page. The other
		// engines resolve an empty scope themselves, and catalogScope returns ""
		// for them, so this changes nothing where it already worked.
		res, err := sqlD.BrowseRows(ctx, s.scopeOf(req), p.Table, r)
		if err != nil {
			fail(err)
			return
		}
		send(toConnResult(&dbcore.QueryResult{Columns: res.Columns, Rows: res.Rows}), "", "")

	// The extra-metadata family (triggers, routines, sequences, DDL of
	// views/routines/triggers): the host's tree shows them as lazy groups,
	// and an engine without the concept answers ErrNotSupported so the host
	// hides the section instead of surfacing an error. One wire shape —
	// {connID, schema, name} — for the whole family.
	case "viva.browse":
		var p struct {
			ConnID   string                     `json:"connID"`
			Schema   string                     `json:"schema"`
			Table    string                     `json:"table"`
			Page     int                        `json:"page"`
			PageSize int                        `json:"pageSize"`
			Sort     []plugindriver.SortArg     `json:"sort"`
			Filter   []plugindriver.FilterArg   `json:"filter"`
			After    []plugindriver.CellPayload `json:"after"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			fail(err)
			return
		}
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		scope := p.Schema
		if scope == "" {
			scope = s.scopeOf(req)
		}
		res, err := browsePage(ctx, *drv, s.kind, scope, p.Table, browsePageArgs{
			Page: p.Page, PageSize: p.PageSize,
			Sort: p.Sort, Filter: p.Filter, After: p.After,
		})
		if err != nil {
			fail(err)
			return
		}
		send(browseReply{
			Result:     toConnResult(&dbcore.QueryResult{Columns: res.Columns, Rows: res.Rows}),
			Total:      res.Total,
			TotalFound: res.TotalFound,
		}, "", "")

	case "viva.indexes", "viva.foreignkeys":
		var p struct {
			ConnID string `json:"connID"`
			Schema string `json:"schema"`
			Name   string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &p)
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		sqlD, isSQL := (*drv).AsSQL()
		if !isSQL {
			send(nil, "engine is not SQL", dbcore.ErrCodeNotSupported)
			return
		}
		scope := p.Schema
		if scope == "" {
			scope = s.scopeOf(req)
		}
		if req.Method == "viva.indexes" {
			idxs, err := sqlD.ListIndexes(ctx, scope, p.Name)
			if err != nil {
				fail(err)
				return
			}
			if idxs == nil {
				idxs = []dbcore.IndexInfo{}
			}
			send(idxs, "", "")
			return
		}
		fks, err := sqlD.ListForeignKeys(ctx, scope, p.Name)
		if err != nil {
			fail(err)
			return
		}
		if fks == nil {
			fks = []dbcore.ForeignKeyInfo{}
		}
		send(fks, "", "")

	case "viva.triggers", "viva.triggerdef", "viva.routines",
		"viva.routinedef", "viva.sequences", "viva.viewdef",
		"viva.enumtypes", "viva.checks", "viva.partitions",
		"viva.packages", "viva.packagedef", "viva.jobs", "viva.synonyms":
		var p struct {
			ConnID string `json:"connID"`
			Schema string `json:"schema"`
			Name   string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &p)
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		switch req.Method {
		case "viva.triggers":
			if tl, has := dbcore.AsTriggerLister(*drv); has {
				trs, err := tl.Triggers(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(trs, "", "")
				return
			}
		case "viva.triggerdef":
			if tl, has := dbcore.AsTriggerLister(*drv); has {
				def, err := tl.TriggerDefinition(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(def, "", "")
				return
			}
		case "viva.routines":
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				rs, err := em.Routines(ctx, p.Schema)
				if err != nil {
					fail(err)
					return
				}
				send(rs, "", "")
				return
			}
		case "viva.routinedef":
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				def, err := em.RoutineDefinition(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(def, "", "")
				return
			}
		case "viva.sequences":
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				seqs, err := em.Sequences(ctx, p.Schema)
				if err != nil {
					fail(err)
					return
				}
				send(seqs, "", "")
				return
			}
		case "viva.viewdef":
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				def, err := em.ViewDefinition(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(def, "", "")
				return
			}
		case "viva.enumtypes":
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				types, err := em.EnumTypes(ctx, p.Schema)
				if err != nil {
					fail(err)
					return
				}
				send(types, "", "")
				return
			}
		case "viva.checks":
			// DM8 has the Oracle-compatible dictionary views (proved against
			// a live 20241022 instance) but its kernel driver has no
			// ExtraMetadataReader yet. Read the catalog here instead of
			// claiming the capability is absent.
			if (*drv).Kind() == dbcore.KindDM {
				checks, err := dmChecks(ctx, drv, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(checks, "", "")
				return
			}
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				checks, err := em.CheckConstraints(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(checks, "", "")
				return
			}
		case "viva.partitions":
			if (*drv).Kind() == dbcore.KindDM {
				parts, err := dmPartitions(ctx, drv, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(parts, "", "")
				return
			}
			if em, has := dbcore.AsExtraMetadata(*drv); has {
				parts, err := em.Partitions(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(parts, "", "")
				return
			}
		case "viva.packages":
			if pr, has := dbcore.AsPackageReader(*drv); has {
				pkgs, err := pr.Packages(ctx, p.Schema)
				if err != nil {
					fail(err)
					return
				}
				send(pkgs, "", "")
				return
			}
		case "viva.packagedef":
			if pr, has := dbcore.AsPackageReader(*drv); has {
				def, err := pr.PackageDefinition(ctx, p.Schema, p.Name)
				if err != nil {
					fail(err)
					return
				}
				send(def, "", "")
				return
			}
		case "viva.jobs":
			if jr, has := dbcore.AsJobReader(*drv); has {
				jobs, err := jr.Jobs(ctx, p.Schema)
				if err != nil {
					fail(err)
					return
				}
				send(jobs, "", "")
				return
			}
		case "viva.synonyms":
			if sr, has := dbcore.AsSynonymReader(*drv); has {
				syns, err := sr.Synonyms(ctx, p.Schema)
				if err != nil {
					fail(err)
					return
				}
				send(syns, "", "")
				return
			}
		}
		// An engine without the concept answers ErrNotSupported so the host
		// hides the section rather than showing an error.
		fail(dbcore.ErrNotSupported)

	// The server's own variables (the monitoring panel's counters): the
	// kernel's ServerVariablesReader lists them, the engine decides which
	// it has.
	case "viva.servervars":
		drv, ok := s.driverOf(req, send)
		if !ok {
			return
		}
		if (*drv).Kind() == dbcore.KindDM {
			// DM8 has no kernel ServerVariablesReader, but a live 20241022
			// instance exposes v$sysstat (NAME/STAT_VAL) and v$parameter
			// (NAME/VALUE/DEFAULT_VALUE/DESCRIPTION). Read both here so the
			// monitor panel gets real values instead of a blank.
			vars, err := dmServerVariables(ctx, drv)
			if err != nil {
				fail(err)
				return
			}
			send(vars, "", "")
			return
		}
		if vr, has := dbcore.AsServerVariables(*drv); has {
			vars, err := vr.ServerVariables(ctx)
			if err != nil {
				fail(err)
				return
			}
			send(vars, "", "")
			return
		}
		fail(dbcore.ErrNotSupported)

	default:
		send(nil, "unknown method "+req.Method, dbcore.ErrCodeNotSupported)
	}
}

// tableGroup is one schema's table list, tagged with the schema it came
// from (drivers often leave TableInfo.Schema empty).
type tableGroup struct {
	schema string
	tables []dbcore.TableInfo
}

// catalogObjectsTagged flattens per-schema table lists into one deduplicated
// set of bare names, keeping the first occurrence of each.
func catalogObjectsTagged(groups []tableGroup, multiSchema bool) []plugindriver.ConnObject {
	seen := map[string]bool{}
	var out []plugindriver.ConnObject
	for _, g := range groups {
		for _, t := range g.tables {
			// Bare names: the browse and query paths address the table by
			// the connection's own scope, where the bare name is what SQL
			// accepts. A qualified display name would be a name nothing can
			// be queried by.
			if seen[t.Name] {
				continue
			}
			seen[t.Name] = true
			out = append(out, plugindriver.ConnObject{
				Name: t.Name, Kind: t.Type, Rows: t.Rows, ApproxRows: t.ApproxRows,
			})
		}
	}
	return out
}

func (s *server) driverOf(req plugindriver.Request, send func(any, string, string)) (*dbcore.Driver, bool) {
	var p plugindriver.ConnRef
	_ = json.Unmarshal(req.Params, &p)
	s.mu.Lock()
	d, ok := s.conns[p.ConnID]
	s.mu.Unlock()
	if !ok {
		send(nil, "unknown connection "+p.ConnID, "ERR_INVALID_ARG")
		return nil, false
	}
	return d, true
}

func (s *server) closeConn(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tx, ok := s.txs[id]; ok {
		delete(s.txs, id)
		// Roll back with a background context: the connection is being dropped,
		// so there is no caller context left to honor.
		_ = tx.Rollback()
	}
	if d, ok := s.conns[id]; ok {
		_ = (*d).Close()
		delete(s.conns, id)
	}
	delete(s.scopes, id)
	delete(s.specs, id)
	delete(s.catalogVersions, id)
	// A metadata slot belongs to this primary: close it with the primary so
	// no background driver survives a disconnect (defect 6 / Stage 3).
	slotID := id + slotSuffix
	if d, ok := s.conns[slotID]; ok {
		_ = (*d).Close()
		delete(s.conns, slotID)
		delete(s.scopes, slotID)
		delete(s.specs, slotID)
		delete(s.catalogVersions, slotID)
	}
}

func (s *server) txOf(connID string) *sql.Tx {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.txs[connID]
}

// scopeOf reads the connection id out of a request and returns that
// connection's catalog scope ("" for the engines that resolve it themselves).
func (s *server) scopeOf(req plugindriver.Request) string {
	var p plugindriver.ConnRef
	_ = json.Unmarshal(req.Params, &p)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scopes[p.ConnID]
}

// catalogScope is the scope a connection's catalog queries must name explicitly.
//
// The kernel's connection-oriented wire sends NO schema for ListTables and a
// table name only for ListColumns (plugindriver/conndriver.go:387 and :395 —
// ConnRef has just an id, ConnTableRef just table+id). Passing "" down to the
// driver works for the engines whose ListX resolves an empty name to the
// connection's default (PostgreSQL's current_schema, MySQL's current database,
// MSSQL's dbo, Oracle's login schema, DM8's login schema). It does NOT work for
// three engines, measured on live servers 2026-12-16:
//
//   - DuckDB: information_schema.tables filtered on an EMPTY table_schema returns
//     no rows. Its default scope is "main".
//   - ClickHouse: system.tables filtered on an EMPTY database returns no rows. Its
//     scope is the connection's database ("default" here).
//   - Trino: ListTables REQUIRES a catalog ("trino: 需要一个 catalog 名") and
//     builds `catalog.information_schema.columns`, so "" cannot even run.
//
// All three then reported an empty catalog — structure panel, designer draft and
// grid editing all dead — while the same live server plainly had the table. This
// plugin is where the scope is still known (it opened the connection), so it
// substitutes it instead of forwarding the empty name.
//
// Engines not listed here keep "" — changing what they receive would be an
// unmeasured change to paths that already work.
func catalogScope(spec dbcore.ConnSpec) string {
	switch spec.Kind {
	case dbcore.KindDuckDB:
		// DuckDB's default schema. Its catalog has no per-connection schema to
		// resolve, and "main" is where an unqualified CREATE lands.
		return "main"
	case dbcore.KindClickHouse:
		// The database the connection opened (the kernel reads it from the DSN's
		// path); "default" is ClickHouse's own default when the DSN omits it.
		if db := strings.TrimSpace(spec.Database); db != "" {
			return db
		}
		return "default"
	case dbcore.KindTrino:
		// Trino addresses "catalog" or "catalog.schema"; the kernel puts the
		// catalog in Database and the schema in Params["schema"].
		cat := strings.TrimSpace(spec.Database)
		sch := strings.TrimSpace(spec.Params["schema"])
		if cat == "" {
			return "" // nothing to name: let the driver report its own error
		}
		if sch != "" {
			return cat + "." + sch
		}
		return cat
	}
	return ""
}

// connSpec translates the host's connection params into the kernel's spec.
// SSLMode rides separately; the rest go into Params (already escaped by the
// caller, per the ConnSpec contract).
func (s *server) connSpec(p plugindriver.ConnectParams) (dbcore.ConnSpec, error) {
	port := 0
	if strings.TrimSpace(p.Port) != "" {
		v, err := strconv.Atoi(p.Port)
		if err != nil {
			return dbcore.ConnSpec{}, fmt.Errorf("bad port %q: %w", p.Port, err)
		}
		port = v
	}
	params := map[string]string{}
	for k, v := range p.Options {
		if k == "sslmode" {
			continue
		}
		params[k] = v
	}
	// The client-certificate trio rides the Options map too; lift it into
	// the kernel's ConnSpec fields so the engine's DSN builder reads the
	// right place (the Postgres builder looks at sslcert/sslkey/sslrootcert
	// on the ConnSpec, not in the query params). "file" is the embedded
	// engines' address (SQLite/DuckDB): the plugin protocol has no File
	// field, so the host sends it as an option and it must be lifted here.
	file := p.Options["file"]
	delete(params, "file")
	return dbcore.ConnSpec{
		Name:           p.Name,
		Kind:           s.kind,
		Host:           p.Host,
		Port:           port,
		User:           p.User,
		Password:       p.Password,
		Database:       p.Database,
		File:           file,
		SSLMode:        p.Options["sslmode"],
		Params:         params,
		ClientCert:     p.Options["sslcert"],
		ClientKey:      p.Options["sslkey"],
		RootCert:       p.Options["sslrootcert"],
		ConnectTimeout: 10 * time.Second,
	}, nil
}

// toConnResult renders a kernel result in the wire shape. Tagged cells keep
// big integers and exact decimals intact across JSON — the same fidelity the
// built-in SQLite path has, so a plugin connection is not a second-class grid.
func toConnResult(res *dbcore.QueryResult) *plugindriver.ConnQueryResult {
	out := &plugindriver.ConnQueryResult{RowsAffected: res.AffectedRows}
	for _, c := range res.Columns {
		key := ""
		if c.IsPrimaryKey {
			key = "PK"
		}
		out.Columns = append(out.Columns, plugindriver.ConnColumn{
			Name: c.Name, Type: c.Type, Nullable: c.Nullable, Key: key,
		})
	}
	for _, row := range res.Rows {
		cells := make([]any, len(row))
		for i, v := range row {
			cells[i] = plugindriver.EncodeValue(v)
		}
		out.Rows = append(out.Rows, cells)
	}
	return out
}

// dmChecks reads one table's CHECK constraints from DM8's Oracle-compatible
// dictionary. Verified on a live 20241022 instance: CONSTRAINT_NAME and
// SEARCH_CONDITION are present and hold the user's predicate. System-named
// constraints whose predicate is just IS NOT NULL are column nullability,
// not user checks — the same filter Oracle's recipe applies.
func dmChecks(ctx context.Context, drv *dbcore.Driver, schema, table string) ([]dbcore.CheckConstraintInfo, error) {
	sqlD, ok := (*drv).AsSQL()
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	// The names come from the navigator, but a table can legitimately carry
	// a quote in its name: double it so the catalog lookup stays literal.
	owner := "'" + strings.ToUpper(strings.ReplaceAll(schema, "'", "''")) + "'"
	name := "'" + strings.ToUpper(strings.ReplaceAll(table, "'", "''")) + "'"
	q := `SELECT CONSTRAINT_NAME, SEARCH_CONDITION FROM ALL_CONSTRAINTS
		WHERE OWNER = ` + owner + ` AND TABLE_NAME = ` + name + `
		AND CONSTRAINT_TYPE = 'C'
		AND NOT (CONSTRAINT_NAME LIKE 'SYS\_C%' ESCAPE '\' AND SEARCH_CONDITION LIKE '%" IS NOT NULL')
		ORDER BY CONSTRAINT_NAME`
	res, err := sqlD.Execute(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]dbcore.CheckConstraintInfo, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) < 2 {
			continue
		}
		out = append(out, dbcore.CheckConstraintInfo{
			Name: row[0].String(), Expression: row[1].String(),
		})
	}
	return out, nil
}

// dmPartitions reads one table's partitions from DM8's USER_TAB_PARTITIONS.
// The view exists on a live 20241022 instance (a non-partitioned table simply
// returns no rows). The bound is upper-cased like every DM dictionary key.
func dmPartitions(ctx context.Context, drv *dbcore.Driver, schema, table string) ([]dbcore.PartitionInfo, error) {
	sqlD, ok := (*drv).AsSQL()
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	// A quote in a table name is legal; keep it a literal in the catalog query.
	name := "'" + strings.ToUpper(strings.ReplaceAll(table, "'", "''")) + "'"
	q := `SELECT PARTITION_NAME FROM USER_TAB_PARTITIONS
		WHERE TABLE_NAME = ` + name + ` ORDER BY PARTITION_NAME`
	res, err := sqlD.Execute(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]dbcore.PartitionInfo, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) > 0 && row[0].String() != "" {
			out = append(out, dbcore.PartitionInfo{Name: row[0].String()})
		}
	}
	return out, nil
}

// cellText maps one catalog cell to the variable's display value: a NULL is
// empty, everything else is its plain text.
func dmCell(v dbcore.Value) string {
	if v.Kind == dbcore.ValNull {
		return ""
	}
	return v.String()
}

// dmServerVariables reads DM8's two live catalogs the monitor panel needs:
// v$sysstat holds cumulative statistics (NAME/STAT_VAL) and v$parameter the
// server settings (NAME/VALUE/DEFAULT_VALUE/DESCRIPTION). Column names and
// values were confirmed against a live 20241022 instance.
func dmServerVariables(ctx context.Context, drv *dbcore.Driver) ([]dbcore.ServerVariable, error) {
	sqlD, ok := (*drv).AsSQL()
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	var out []dbcore.ServerVariable
	for _, q := range []string{
		`SELECT NAME, STAT_VAL FROM v$sysstat`,
		`SELECT NAME, VALUE, DEFAULT_VALUE, DESCRIPTION FROM v$parameter`,
	} {
		res, err := sqlD.Execute(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, row := range res.Rows {
			if len(row) == 0 || dmCell(row[0]) == "" {
				continue
			}
			v := dbcore.ServerVariable{Name: dmCell(row[0]), Value: dmCell(row[1])}
			if len(row) >= 4 {
				v.Default, v.Desc = dmCell(row[2]), dmCell(row[3])
			}
			out = append(out, v)
		}
	}
	return out, nil
}
