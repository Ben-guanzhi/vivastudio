package main

// sessionscope.go — Stage 4: window/console-level session isolation.
//
// PL/SQL Developer §19 separates a connection container (the saved profile)
// from a window's session (the live server connection that owns a
// transaction). Previously every SQL console shared m.activeConn(), so
// two consoles could never hold two independent transactions.
//
// Session modes (PL/SQL Developer §19's three modes):
//   - "single": the console shares the primary dbConn of its pinned
//     connection container (uncommitted work is shared with every other
//     Single console on that connection).
//   - "multi" (default): the console opens its own independent dbConn
//     (its own server session, its own tunnel when configured, its own
//     manual transaction). A console is pinned to one connection name for
//     the lifetime of its dedicated session: switching the connection
//     container re-pins the console to a fresh session on the new target.
//   - "dual": the console has its own independent session AND the primary
//     connection container's manual transaction stays live alongside it.
//     Both transactions can be inspected, committed and rolled back
//     independently; switching away requires neither to be uncommitted.
//
// Honest transaction read-back (RustGrip tx.rs + 铁律二):
//   - Local manual-tx state (c.InManualTx()) is known because the host
//     opened/committed/rolled it back on this exact dbConn.
//   - Server-side transaction state without a verified engine probe is
//     reported as txUnknown, NEVER as "idle". In particular PostgreSQL's
//     pg_stat_activity.state == 'active' also occurs during a plain
//     autocommit SELECT, so it is NOT evidence of an open transaction.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// sessionModeSingle shares the connection container's primary dbConn.
// sessionModeMulti opens an independent dbConn per console.
// sessionModeDual gives the console its own session while keeping the
// container's primary session transaction alive alongside it.
const (
	sessionModeMulti  = "multi"
	sessionModeSingle = "single"
	sessionModeDual   = "dual"
)

// txState is a read-back observation of a session's transaction state.
// txUnknown is distinct from txIdle: "unsupported or unverified" is never
// reported as "no active transaction".
type txState string

const (
	txIdle    txState = "idle"
	txActive  txState = "active"
	txUnknown txState = "unknown"
)

// sessionScope is the registry's record of which connection container a
// console/session handle is pinned to. The live session itself (and its
// per-console effect state) lives on sqlConsole so it is serialized nowhere
// and closed when the console closes.
type sessionScope struct {
	ID       string // stable handle for this console
	ConnName string // pinned connection container name
	Mode     string // sessionModeMulti | sessionModeSingle | sessionModeDual
}

type sessionRegistry struct {
	mu     sync.RWMutex
	scopes map[string]sessionScope
}

func newSessionRegistry() *sessionRegistry {
	return &sessionRegistry{scopes: map[string]sessionScope{}}
}

func (r *sessionRegistry) register(s sessionScope) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.Mode == "" {
		s.Mode = sessionModeMulti
	}
	r.scopes[s.ID] = s
}

func (r *sessionRegistry) get(id string) (sessionScope, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.scopes[id]
	return s, ok
}

func (r *sessionRegistry) drop(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.scopes, id)
}

// sessionProbe is a verified server-side transaction-state read-back. Only
// engines whose probe has been verified belong in sessionProbes; unverified
// engines return txUnknown with an explanatory error (铁律二).
type sessionProbe func(ctx context.Context, c *dbConn) (txState, error)

// txProbeTable maps a profile's engine spelling to a verified server-side
// transaction-state read-back (铁律四). It is deliberately keyed by spelling,
// NOT by normalizeKind: normalizeKind("mariadb") == "mysql" would make MariaDB
// inherit the MySQL probe, which has never been live-verified on MariaDB.
// MariaDB stays absent -> txProbeFor returns false -> txUnknown.
//
// The probe runs through c.execProbe, which rides the same *sql.Tx / plugin
// s.txs[connID] as the manual transaction, so it reads the transaction's own
// backend rather than a pooled sibling connection, and never auto-begins a
// transaction in manual mode.
//
// Verified 2026-12-26 via docker exec:
//   - PostgreSQL 16.15: pg_current_xact_id_if_assigned() returns an xid after
//     BEGIN + INSERT (808) and NULL after COMMIT; pg_stat_activity.state stays
//     'active' throughout and is NOT usable evidence.
//   - MySQL 8.4: performance_schema.events_transactions_current +
//     PS_CURRENT_THREAD_ID() + STATE='ACTIVE' returns 1 after START TRANSACTION
//     and 0 after COMMIT; @@in_transaction does not exist and innodb_trx stays
//     0 for a transaction with no writes, so neither is usable.
//   - Oracle 26ai (FREE): self-join v$transaction to v$session by ses_addr and
//     SYS_CONTEXT('USERENV','SESSIONID') returns 0 idle / 1 after INSERT (as
//     the ordinary SYSTEM user, not just SYSDBA), 0 after ROLLBACK.
//   - SQL Server 2022: @@TRANCOUNT returns 0 idle / 1 after BEGIN TRAN / 0
//     after COMMIT.
//
// SQLite's bundled modernc driver has no sqlite3_get_autocommit(), and
// PRAGMA transaction_list reads a pooled connection; its state comes from
// c.InManualTx(). Unverified plugin engines report txUnknown.
var txProbeTable = map[string]sessionProbe{
	"postgres":   probePostgresTx,
	"postgresql": probePostgresTx,
	"mysql":      probeMySQLTx,
	"oracle":     probeOracleTx,
	"mssql":      probeMSSQLTx,
	"sqlserver":  probeMSSQLTx,
}

// txProbeFor resolves a profile's engine spelling to a verified probe.
func txProbeFor(engine string) (sessionProbe, bool) {
	p, ok := txProbeTable[strings.ToLower(strings.TrimSpace(engine))]
	return p, ok
}

// noAutoBeginKey marks a context whose statement must not auto-begin a manual
// transaction: the transaction-state probe observes, never opens.
type noAutoBeginKey struct{}

func skipAutoBegin(ctx context.Context) bool {
	v, _ := ctx.Value(noAutoBeginKey{}).(bool)
	return v
}

// execProbe runs one read-only observation without the manual-mode auto-BEGIN:
// a probe must observe the session, never open a transaction as a side effect.
func (c *dbConn) execProbe(ctx context.Context, sql string) (*resultView, error) {
	return c.execOneArgs(context.WithValue(ctx, noAutoBeginKey{}, true), sql)
}

func probePostgresTx(ctx context.Context, c *dbConn) (txState, error) {
	v, err := c.execProbe(ctx, "SELECT pg_current_xact_id_if_assigned()::text")
	if err != nil {
		return txUnknown, err
	}
	if len(v.Rows) == 0 || len(v.Rows[0]) == 0 {
		return txUnknown, errors.New("postgres tx probe returned no column")
	}
	val := v.Rows[0][0]
	if val == "" || val == NULLMark || val == "<nil>" {
		return txIdle, nil
	}
	return txActive, nil
}

func probeMySQLTx(ctx context.Context, c *dbConn) (txState, error) {
	v, err := c.execProbe(ctx, "SELECT COUNT(*) FROM performance_schema.events_transactions_current WHERE THREAD_ID = PS_CURRENT_THREAD_ID() AND STATE = 'ACTIVE'")
	if err != nil {
		return txUnknown, err
	}
	if len(v.Rows) == 0 || len(v.Rows[0]) == 0 {
		return txUnknown, errors.New("mysql tx probe returned no column")
	}
	if v.Rows[0][0] == "1" {
		return txActive, nil
	}
	if v.Rows[0][0] == "0" {
		return txIdle, nil
	}
	return txUnknown, fmt.Errorf("unexpected mysql tx probe result %q", v.Rows[0][0])
}

func probeOracleTx(ctx context.Context, c *dbConn) (txState, error) {
	v, err := c.execProbe(ctx, "SELECT COUNT(*) FROM v$transaction t JOIN v$session s ON t.ses_addr = s.saddr WHERE s.audsid = SYS_CONTEXT('USERENV','SESSIONID')")
	if err != nil {
		return txUnknown, err
	}
	if len(v.Rows) == 0 || len(v.Rows[0]) == 0 {
		return txUnknown, errors.New("oracle tx probe returned no column")
	}
	if v.Rows[0][0] == "1" {
		return txActive, nil
	}
	if v.Rows[0][0] == "0" {
		return txIdle, nil
	}
	return txUnknown, fmt.Errorf("unexpected oracle tx probe result %q", v.Rows[0][0])
}

func probeMSSQLTx(ctx context.Context, c *dbConn) (txState, error) {
	v, err := c.execProbe(ctx, "SELECT @@TRANCOUNT")
	if err != nil {
		return txUnknown, err
	}
	if len(v.Rows) == 0 || len(v.Rows[0]) == 0 {
		return txUnknown, errors.New("mssql tx probe returned no column")
	}
	val := v.Rows[0][0]
	if val == "0" || val == "" || val == NULLMark {
		return txIdle, nil
	}
	// @@TRANCOUNT is a non-negative integer; any positive value is a live tx.
	for _, ch := range val {
		if ch < '0' || ch > '9' {
			return txUnknown, fmt.Errorf("unexpected mssql tx probe result %q", val)
		}
	}
	return txActive, nil
}

// localTxState is the non-blocking paint-thread view of transaction state.
// It never runs SQL on the window thread.
func localTxState(c *dbConn) txState {
	if c == nil {
		return txUnknown
	}
	if c.InManualTx() {
		return txActive
	}
	if c.pluginConn == nil && normalizeKind(c.Profile.Kind) == "sqlite" {
		return txIdle
	}
	return txUnknown
}

func probeTxState(ctx context.Context, c *dbConn) (txState, error) {
	if c == nil {
		return txUnknown, errors.New("no session connection")
	}
	if c.InManualTx() {
		return txActive, nil
	}
	// Builtin SQLite's only host transaction is sqliteTx (tracked above);
	// outside manual mode its pool is in autocommit state.
	if c.pluginConn == nil && normalizeKind(c.Profile.Kind) == "sqlite" {
		return txIdle, nil
	}
	probe, ok := txProbeFor(c.Profile.Kind)
	if !ok {
		return txUnknown, fmt.Errorf(tr("%s 服务端事务状态未做读回探针，当前为未知"), engineLabel(c.Profile.Kind))
	}
	return probe(ctx, c)
}

// probeServerTxState runs the verified probe regardless of local manual-tx
// state, so "local says active while the server reads idle" (an implicit DDL
// commit) can be observed. Engines without a verified probe return txUnknown
// with an explanatory error (铁律二: unknown is never reported as idle).
func probeServerTxState(ctx context.Context, c *dbConn) (txState, error) {
	if c == nil {
		return txUnknown, errors.New("no session connection")
	}
	probe, ok := txProbeFor(c.Profile.Kind)
	if !ok {
		return txUnknown, fmt.Errorf(tr("%s 服务端事务状态未做读回探针，当前为未知"), engineLabel(c.Profile.Kind))
	}
	return probe(ctx, c)
}

// txObservation is one cached server-side read-back. A zero Gen is "no
// observation"; a Gen that differs from txProbeKey.gen is stale (a later arm,
// invalidate, or run start superseded it) and is not displayed.
type txObservation struct {
	State  txState // idle | active | unknown
	Source string  // "server"
	Reason string  // probe error text when State == unknown
	Gen    uint64  // observation generation
}

// armTxProbe arms one background read-back on conn. Engines without a verified
// probe are invalidated instead (no pointless round trip). A model literal
// with no effects (unit tests) is left alone.
func (m *model) armTxProbe(conn *dbConn) {
	if conn == nil {
		return
	}
	if _, ok := txProbeFor(conn.Profile.Kind); !ok {
		m.invalidateTxProbe(conn)
		return
	}
	if m.txProbeState == nil {
		return
	}
	m.txProbeSeq++
	m.txProbeKey = txProbeKey{conn: conn, gen: m.txProbeSeq}
	m.requestRepaint()
}

// invalidateTxProbe supersedes any in-flight or cached observation for conn:
// a user query may change the transaction state, so the old read-back must not
// be shown while the new one is pending (gen 0 = no effect armed).
func (m *model) invalidateTxProbe(conn *dbConn) {
	if conn == nil {
		return
	}
	m.txProbeSeq++
	m.txProbeKey = txProbeKey{conn: conn}
}

// forgetTxProbe drops the cached read-back for a closed connection.
func (m *model) forgetTxProbe(conn *dbConn) {
	if conn == nil {
		return
	}
	if m.txObs != nil {
		delete(m.txObs, conn)
	}
	if m.txProbeKey.conn == conn {
		m.txProbeSeq++
		m.txProbeKey = txProbeKey{}
	}
}

// txObservationFor reports the cached server read-back for conn when it is
// fresh for the current key (not superseded by a later arm/invalidate).
func (m *model) txObservationFor(conn *dbConn) (txObservation, bool) {
	if conn == nil || m.txObs == nil {
		return txObservation{}, false
	}
	obs, ok := m.txObs[conn]
	if !ok || obs.Gen == 0 || obs.Gen != m.txProbeKey.gen || m.txProbeKey.conn != conn {
		return txObservation{}, false
	}
	return obs, true
}

// adoptTxProbe stores a finished read-back only when it still matches the
// current key; a stale generation is discarded (runID pattern, like
// viva-local/ui/effects.go:217). It returns whether the result was adopted.
func (m *model) adoptTxProbe(out txProbeOutcome) bool {
	if m.txProbeKey.gen == 0 || out.gen != m.txProbeKey.gen || out.conn != m.txProbeKey.conn {
		return false
	}
	if m.txObs == nil {
		m.txObs = map[*dbConn]txObservation{}
	}
	m.txObs[out.conn] = txObservation{State: out.state, Source: "server", Reason: out.reason, Gen: out.gen}
	return true
}

// txBadgeText is the single source for the status bar's transaction wording.
// It returns the label (a translation key; the caller passes it through tr)
// and whether the badge should use the accent colour. An unknown or failed
// read-back never renders as idle. A local idle with no server observation
// keeps the pre-probe behaviour (no badge).
func txBadgeText(local, server txState, hasServer bool) (string, bool) {
	if local == txActive {
		if hasServer && server == txIdle {
			return "未提交事务（服务端读回: 空闲）", true
		}
		return "未提交事务", true
	}
	if hasServer {
		switch server {
		case txActive:
			return "未提交事务（服务端读回）", true
		case txIdle:
			return "事务状态: 空闲（服务端读回）", false
		}
	}
	if local == txIdle {
		return "", false
	}
	return "事务状态: 未知", false
}

// txStateLabel names a read-back state for the diagnostics pane.
func txStateLabel(s txState) string {
	switch s {
	case txActive:
		return tr("有活动事务")
	case txIdle:
		return tr("空闲")
	default:
		return tr("未知")
	}
}

// ddlImplicitCommitNote is the warning PL/SQL Developer §19 attaches to
// session-mode UI: DDL implicitly commits in MySQL/Oracle/DM, so in Single
// mode other consoles sharing the transaction can be committed with it.
// It returns the translated warning ("" = no warning), so the UI has a
// single source of truth for the text instead of a second inline switch.
func ddlImplicitCommitNote(kind string) string {
	switch normalizeKind(kind) {
	case "mysql", "mariadb", "oracle", "dm", "dm8":
		return tr("此引擎 DDL 隐式提交：Single 模式下其它控制台共享的事务可能被一并提交")
	}
	return ""
}
