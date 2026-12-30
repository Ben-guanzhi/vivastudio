// dispatch.go — server state and wire method dispatch.
//
// Status: stable. Stage: moved verbatim out of main.go on 2026-12-26
// (docs/evolution-plan-2.md C2); no logic changed.

package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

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
		// The v1 ping reply is a Pong object carrying the advertised methods.
		// dbcore's connection-oriented host ignores the payload, but a v1
		// conformance client decodes it as {methods:[...]}. Only advertise
		// methods this binary actually implements — never "execute".
		send(map[string]any{"methods": []string{
			plugindriver.MethodPing, plugindriver.MethodOpen,
			plugindriver.MethodClose, plugindriver.MethodCloseConn,
			plugindriver.MethodConnQuery, plugindriver.MethodConnBrowse,
			plugindriver.MethodListConnTables, plugindriver.MethodListConnColumns,
		}}, "", "")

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
