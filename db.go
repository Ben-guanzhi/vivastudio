package main

// db.go — the runtime database layer.
//
// Engines: SQLite in-process (the kernel's sqlite driver, the reference
// dialect); every other engine over a plugin process (plugindriver, one
// process per engine, reference-counted). Both surfaces are dbcore.SQLDriver,
// so everything below is engine-blind.
//
// Connections: one dbConn per open tab/connection, each with its own
// cancellation scope and its own transaction mirror (SessionTx). A new
// connect no longer replaces the old one.

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/dberror"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
	_ "github.com/Ben-guanzhi/dbcore/sqlite"
	// Redis is the second built-in engine (CLAUDE.md §2: 宿主进程直连): the
	// factory registration lives in this package's init, so without the
	// blank import openConnection(kind=redis) fails with "no factory for
	// redis" — the engine was declared built-in but never linked.
	_ "github.com/Ben-guanzhi/dbcore/redis"
	"github.com/Ben-guanzhi/dbcore/sqltext"
)

// messageLine is one line of the run's message panel: statements that returned
// no result set report here (affected rows, errors, duration).
type messageLine struct {
	Kind    string // "ok" | "error" | "info"
	Text    string
	Elapsed time.Duration
	// StmtIndex is the statement this line belongs to (0-based), or -1 when
	// the line does not belong to one (a cancellation notice, say). The
	// editor uses it to place an error where the statement sits.
	StmtIndex int
}

// schemaNode is one schema's table list, read on demand (catalog cache in the
// model, refreshed explicitly — no TTL staleness guessing).
type schemaNode struct {
	Name   string
	Tables []tableNode
	// Sequences/Routines are the schema-level extra objects, loaded lazily
	// on the schema's first expansion (an effect, like the tables' columns).
	// ExtraLoaded separates "not fetched yet" from "fetched, none here" —
	// an engine without the concept fetches once (ErrNotSupported) and the
	// tree then never asks again.
	Sequences []dbcore.SequenceInfo
	Routines  []dbcore.RoutineInfo
	// EnumTypes are the schema's user-defined enum types — the third
	// schema-level object kind (after sequences and routines).
	EnumTypes []dbcore.EnumTypeInfo
	// Packages / Jobs / Synonyms are the Oracle-family object kinds. Each is
	// empty on an engine that does not have it.
	Packages    []dbcore.PackageInfo
	Jobs        []dbcore.JobInfo
	Synonyms    []dbcore.SynonymInfo
	ExtraLoaded bool
}

type tableNode struct {
	Schema string
	Name   string
	Type   string
	Rows   int64
	// RowsText is the pre-formatted row estimate (humanRows computed once at
	// catalog load, not once per frame per visible table).
	RowsText string
	// Comment is the engine's object comment (PostgreSQL's COMMENT ON), empty
	// when the engine has none or reported none.
	Comment string
	// Columns is set when the tree has expanded this table: the navigator
	// loads columns lazily (DBeaver's tree asks the server on first open),
	// not during the catalog pass — a 200-table catalog would be 200 column
	// queries before the window paints.
	Columns []dbcore.ColumnInfo
	// Indexes/Foreigns/Triggers ride the same lazy fetch as the columns
	// (one expansion, one round trip): the table branch shows them as
	// groups, DBeaver's navigator shape.
	Indexes  []dbcore.IndexInfo
	Foreigns []dbcore.ForeignKeyInfo
	Triggers []dbcore.TriggerInfo
	// Checks and Partitions are the table's remaining object kinds: the
	// CHECK constraints and the partition list the engine reports.
	Checks     []dbcore.CheckConstraintInfo
	Partitions []dbcore.PartitionInfo
}

// resultView is a plain-text snapshot of a query result for the grid: the
// impedance-mismatch boundary. dbcore.Value keeps exact decimals and 64-bit
// ints; the conversion happens once on the window thread via Value.String,
// never through float coercion. Rows append over time when streaming.
type resultView struct {
	Columns  []string
	Rows     [][]string
	Affected int64
	Trunc    bool
	Note     string
	Elapsed  time.Duration
	// Blobs keeps the raw bytes of BLOB cells, keyed by row*1000+column.
	// The grid's text form of a BLOB is only "<blob N bytes>"; keeping the
	// bytes here lets the viewer render a real hex dump and a save action
	// write the original value. Engine columns never exceed 1000, so the
	// key is unambiguous.
	Blobs map[int][]byte
	// TotalEst carries the server's COUNT when the browse asked for it (the
	// kernel's TotalFound): the pager shows "共约 N 页" instead of guessing
	// by page fullness. Zero when the count was skipped or refused.
	TotalEst int64
	// Dialect names the engine this result came from, in the kernel's spelling
	// ("" when no connection was involved). The SQL exporter needs it: whether
	// a literal's backslash is an escape, and how an identifier is quoted, are
	// dialect facts — see sqlexport.go.
	Dialect string
	// NoBackslashEscapes is the one engine setting that overrides its dialect's
	// own answer: MySQL's NO_BACKSLASH_ESCAPES makes \ a plain character for that
	// session. It can only ever turn the behaviour OFF, so a view can never claim
	// to escape on an engine that does not. It rides the view rather than the
	// connection because an export task runs after the user may have closed it.
	NoBackslashEscapes bool
}

// rowCap bounds a materialized result so a stray SELECT * cannot exhaust
// memory. It is a DISPLAY bound: the grid stops here, and the export does
// not — an export reads to its own, higher bound (exportlimit.go), because
// a file that quietly inherited this one dropped rows the user asked for.
const rowCap = 5000

// dbConn is one open connection with its cancellation scope, transaction
// mirror and plugin handle (when it lives on one).
type dbConn struct {
	Profile connProfile
	Driver  dbcore.Driver
	// readOnly marks a connection the user declared read-only. It is
	// enforced at the connection's own execution entry points, so it covers
	// every write path — the editor, the designers, the import, the transfer
	// target and the maintenance actions — not just the three places the
	// interactive write guard happens to ask.
	readOnly bool
	// plugin fields: set when the driver is a bound plugin connection; Close
	// releases the shared process's reference.
	pluginPath string
	pluginArgs []string
	pluginConn *plugindriver.Conn
	// pluginHost/pluginID address this connection inside the shared plugin
	// process: the extra-metadata methods (triggers, routines, sequences)
	// ride the raw Call path, which the bound Conn view does not expose.
	pluginHost *plugindriver.ConnDriver
	pluginID   string
	// meta is the optional Stage 3 metadata wire slot (plugin connections
	// only). Schema/table/monitor reads route here so a long user query on
	// the primary connID cannot block catalog expansion.
	meta metaSlotState
	// tunnel is the SSH local forward this connection rides (nil = direct).
	tunnel *sshTunnel
	// proxy is the SOCKS5/HTTP proxy local forward this connection rides
	// (nil = direct). It is closed with the connection like the SSH tunnel.
	proxy *proxyTunnel
	// isolation is the connection's transaction isolation level, in the
	// kernel's spelling ("" = the engine's default). It decides how strict
	// the manual transaction's BEGIN is.
	isolation string
	// exportCap is how many rows a streamed result may hold (0 = the
	// default). It comes from the settings when the connection opens.
	exportCap int
	// noBackslashEscapes is MySQL's NO_BACKSLASH_ESCAPES for this session, read
	// at connect time and stamped onto every view this connection produces. Only
	// MySQL can flip its dialect's default, so only MySQL is asked; the rest are
	// constants of their dialect (sqlexport.go).
	noBackslashEscapes bool

	mu   sync.Mutex
	ctx  context.Context
	cf   context.CancelFunc
	dead bool // a statement failed with a broken-connection error

	// Manual-transaction state (DBeaver's manual commit mode). Exactly one
	// engine shape is live at a time: SQLite holds a *sql.Tx from the
	// kernel's SQLTxDriver (statements route through it in execOne); a
	// plugin connection flags manualTx — its BeginTx/Execute/Commit all ride
	// the same wire connection, so plain Execute is already inside the
	// transaction.
	txmu     sync.Mutex
	sqliteTx *sql.Tx
	manualTx bool
	// manualMode is the connection's commit mode (DBeaver's toggle): when
	// true, the first statement opens a transaction that only an explicit
	// commit/rollback ends. execOne opens it in the effect goroutine.
	manualMode bool
}

// openConnection dials in the caller's goroutine (an Effect), never on the
// window thread. SQLite and Redis open in-process (their drivers are linked
// into the binary); every other engine starts or joins the engine's plugin
// process and opens a connection on it. When the profile asks for SSH or a
// proxy, the transport comes up first and the engine dials its local end.
func openConnection(ctx context.Context, p connProfile, password, sshPassword, proxyPassword string) (*dbConn, error) {
	var c *dbConn
	var err error
	if p.Kind == builtInKind || p.Kind == builtInKVKind {
		c, err = openBuiltin(ctx, p, password)
	} else {
		spec, ok := pluginFor(p.Kind)
		if !ok {
			return nil, fmt.Errorf("%s 没有插件：设置 %s=/path/to/plugin[;arg] 后重启", engineLabel(p.Kind), engineEnvKey(p.Kind))
		}
		c, err = openPlugin(ctx, p, password, sshPassword, proxyPassword, spec)
	}
	if err != nil {
		return nil, err
	}
	// The isolation level is the connection's own: the statement sets the
	// session, and the manual transaction's BEGIN carries it too. A failure
	// here is not fatal — the engine may not support the statement, and the
	// level still rides the transaction.
	c.readOnly = p.ReadOnly
	c.isolation = p.Isolation
	if stmt := isolationSetSQL(p.Isolation, p.Kind); stmt != "" {
		if _, serr := c.execOne(ctx, stmt); serr != nil {
			log.Printf("[connect] isolation level not applied: %v", serr)
		}
	}
	// MySQL is the one engine whose session can override its dialect's answer:
	// NO_BACKSLASH_ESCAPES makes \ a plain character. So it is the one engine
	// asked. A wrong guess here silently changes the bytes an exported file
	// stores (sqlexport.go), which is why the setting is read rather than
	// assumed. If the read fails the field stays false, leaving MySQL on its
	// dialect default — escaping on, verified on a default 8.4 instance.
	// The probe statement and whether the engine needs it are a dialect fact
	// (sqlexport.go owns them); the common layer only runs the statement.
	if probe, ok := noBackslashEscapesProbeSQL(p.Kind); ok {
		if v, merr := c.execOne(ctx, probe); merr == nil && len(v.Rows) > 0 && len(v.Rows[0]) > 0 {
			c.noBackslashEscapes = strings.Contains(strings.ToUpper(v.Rows[0][0]), "NO_BACKSLASH_ESCAPES")
		} else if merr != nil {
			log.Printf("[connect] sql_mode not read, export escaping uses the MySQL default: %v", merr)
		}
	}
	return c, nil
}

// openSessionConn opens an independent server session for a SQL console on
// the same connection profile. Unlike openMetaSlot this is a full read/write
// session with its own BeginTx/CommitTx/RollbackTx state, so two Multi-mode
// consoles can hold two independent transactions on one connection container.
func openSessionConn(ctx context.Context, base *dbConn) (*dbConn, error) {
	if base == nil {
		return nil, errors.New("会话所属连接不存在")
	}
	p := base.Profile
	// openPlugin rewrote Profile.Host/Port to the base tunnel/proxy's local
	// endpoint. Reuse that local endpoint rather than opening a second tunnel
	// chain (or trying to tunnel to 127.0.0.1 from inside the bastion).
	p.SSHEnabled = false
	p.ProxyType = ""
	name := base.Profile.Name
	c, err := openConnection(ctx, p, loadStoredSecret(name), loadStoredSSHSecret(name), loadStoredProxySecret(name))
	if err != nil {
		return nil, err
	}
	c.inheritSessionSettings(base)
	return c, nil
}

// inheritSessionSettings copies the commit mode and isolation level from the
// connection container onto an independent session.
func (c *dbConn) inheritSessionSettings(base *dbConn) {
	if c == nil || base == nil || c == base {
		return
	}
	base.txmu.Lock()
	mode, iso := base.manualMode, base.isolation
	base.txmu.Unlock()
	c.txmu.Lock()
	c.manualMode, c.isolation = mode, iso
	c.txmu.Unlock()
	c.exportCap = base.exportCap
}

// setManualMode flips commit mode for this session. Switching back to auto
// with a transaction open rolls it back (same rule as toggleManualCommit).
func (c *dbConn) setManualMode(on bool) {
	c.txmu.Lock()
	c.manualMode = on
	c.txmu.Unlock()
}

// openBuiltin dials the in-process SQLite driver.
func openBuiltin(ctx context.Context, p connProfile, password string) (*dbConn, error) {
	spec := specFor(p, password)
	spec.ConnectTimeout = 10 * time.Second
	if spec.Kind == dbcore.KindSQLite && spec.File == "" && strings.TrimSpace(spec.File) == "" {
		return nil, errors.New("choose a database file (or use :memory:)")
	}
	d, err := dbcore.Open(ctx, spec, dbcore.DefaultPoolConfig())
	if err != nil {
		return nil, err
	}
	if err := d.Ping(ctx); err != nil {
		_ = d.Close()
		return nil, err
	}
	c := &dbConn{Profile: p, Driver: d}
	c.resetScope()
	return c, nil
}

// openPlugin starts (or joins) the engine's plugin process and opens one
// connection on it. The process is shared per engine, so a second connection
// of the same engine does not spawn a second child. When the profile asks for
// SSH, the tunnel comes up first: the plugin then dials the tunnel's local
// end, and the tunnel closes with the connection.
func openPlugin(ctx context.Context, p connProfile, password, sshPassword, proxyPassword string, spec pluginSpec) (*dbConn, error) {
	var tunnel *sshTunnel
	var proxy *proxyTunnel
	// The SSH tunnel comes up first when asked, redirecting the profile's
	// host/port at the tunnel's local end. Then, if a proxy is asked for, it
	// is the OUTER hop: the local proxy CONNECTs through the proxy to the
	// address the SSH tunnel (or the raw database) is listening on. The chain
	// is plugin → proxy local → proxy → ssh local → ssh → database, so the
	// plugin always dials the proxy's local end.
	if p.SSHEnabled {
		t, err := startSSHTunnel(ctx, sshConfigOf(p, sshPassword))
		if err != nil {
			return nil, err
		}
		tunnel = t
		// Redirect the engine at the tunnel's local end: the wire address
		// the bastion forwards to is the profile's own host/port (kept in
		// Profile for display; the redirect lives only in this copy).
		p.Host, p.Port = tunnel.localAddr, mustPortOf(tunnel.localAddr)
	}
	if p.ProxyType != "" {
		cfg := proxyTunnelConfig{
			Type:       p.ProxyType,
			Host:       p.ProxyHost,
			Port:       p.ProxyPort,
			User:       p.ProxyUser,
			Pass:       proxyPassword,
			RemoteHost: p.Host,
			RemotePort: p.Port,
		}
		pr, err := startProxyTunnel(ctx, cfg)
		if err != nil {
			if tunnel != nil {
				tunnel.Close()
			}
			return nil, err
		}
		proxy = pr
		p.Host, p.Port = proxy.localAddr, mustPortOf(proxy.localAddr)
	}
	host, err := pluginHosts.acquireHost(ctx, spec.Path, spec.Args)
	if err != nil {
		if tunnel != nil {
			tunnel.Close()
		}
		if proxy != nil {
			proxy.Close()
		}
		return nil, fmt.Errorf("启动插件 %s：%w", spec.Path, err)
	}
	connID, _, err := host.Open(ctx, plugindriverConnectParams(p, password))
	if err != nil {
		pluginHosts.releaseHost(spec.Path, spec.Args)
		if tunnel != nil {
			tunnel.Close()
		}
		if proxy != nil {
			proxy.Close()
		}
		return nil, err
	}
	bound := host.Bind(connID, p.Database)
	connView, _ := bound.AsSQL() // Bind hands back the *Conn view as SQLDriver
	pc, isConn := connView.(*plugindriver.Conn)
	c := &dbConn{
		Profile:    p,
		Driver:     bound,
		pluginPath: spec.Path,
		pluginArgs: spec.Args,
		pluginHost: host,
		pluginID:   connID,
		tunnel:     tunnel,
		proxy:      proxy,
	}
	if isConn {
		c.pluginConn = pc
	}
	c.resetScope()
	return c, nil
}

const slotOpenTimeout = 10 * time.Second

// metaSQL returns the SQLDriver to use for read-only metadata/background
// work: the independent wire slot on plugin connections, or the in-process
// driver for builtins. It never returns a handle that carries a manual
// transaction, so catalog reads cannot land inside the user's BEGIN.
func (c *dbConn) metaSQL(ctx context.Context) (dbcore.SQLDriver, error) {
	if slot, err := c.metadata(); err != nil {
		return nil, err
	} else if slot != nil {
		return slot, nil
	}
	sqlD, ok := c.Driver.AsSQL()
	if !ok {
		return nil, errors.New("KV engine: no relational catalog")
	}
	return sqlD, nil
}

// metaCallID returns the connID to pass to plugin viva.* metadata methods.
// The slot has its own scope copied from the primary at open time, so the
// wire's extra-metadata family can also run off the primary session.
func (c *dbConn) metaCallID(ctx context.Context) (string, error) {
	slot, err := c.metadata()
	if err != nil {
		return "", err
	}
	if slot != nil {
		return slot.connID, nil
	}
	return c.pluginID, nil
}

// metaConnID resolves the connID for a viva.* metadata call. If the slot
// cannot be opened, the error is returned explicitly rather than silently
// falling back to the primary (which would defeat the split).
func (c *dbConn) metaConnID(ctx context.Context) (string, error) {
	return c.metaCallID(ctx)
}

// metaExecute runs a read-only catalog/monitor statement through the
// metadata driver, never through the primary's manual-transaction path.
// Callers must pass a read-only SQL string (no user input interpolated).
func (c *dbConn) metaExecute(ctx context.Context, sql string) (*resultView, error) {
	sqlD, err := c.metaSQL(ctx)
	if err != nil {
		return nil, err
	}
	res, err := sqlD.Execute(ctx, sql)
	if err != nil {
		return nil, err
	}
	return c.stampDialect(viewOf(res)), nil
}

// mustPortOf reads the port out of a "host:port" address the tunnel just
// reported. The listener always answers a numeric port; a parse failure is a
// programming error, so the zero is unreachable in practice.
func mustPortOf(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	v, _ := strconv.Atoi(port)
	return v
}

// resetScope starts a fresh cancellation scope for the connection's next
// statement.
func (c *dbConn) resetScope() {
	c.mu.Lock()
	c.ctx, c.cf = context.WithCancel(context.Background())
	c.mu.Unlock()
}

// cancel aborts the statement currently running for this connection.
func (c *dbConn) cancel() {
	c.mu.Lock()
	cf := c.cf
	c.mu.Unlock()
	if cf != nil {
		cf()
	}
}

func (c *dbConn) Close() {
	c.cancel()
	c.rollbackManualTxQuietly()
	// Plugin connections MUST be closed by calling the wire method closeConn
	// DIRECTLY — never via pluginConn.Close(), Driver.Close(), or even
	// ConnDriver.CloseConn: callConn (conndriver.go) tries the fynequery name
	// "close" FIRST, and our plugin recognises "close" as process-wide shutdown
	// (closes every connection and os.Exit(0)), so CloseConn's fallback to
	// "closeConn" never fires. Closing one tab would kill every tab on the same
	// engine (upstream-dbcore-issues.md defect 6). Releasing the pluginHosts
	// reference afterwards stops the child once the last connection closes.
	if c.pluginConn != nil {
		// Close the optional metadata slot first (viva.closeSlot accepts only
		// ":meta" IDs), then the primary via closeConn. The plugin also tears
		// the slot down when the primary closes, so third-party plugins that
		// do not implement viva.closeSlot still clean up.
		c.meta.mu.Lock()
		slot := c.meta.slot
		c.meta.slot, c.meta.err = nil, nil
		c.meta.mu.Unlock()
		if slot != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.pluginHost.Call(ctx, methodCloseSlot, plugindriver.ConnRef{ConnID: slot.connID}, nil)
			cancel()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.pluginHost.Call(ctx, plugindriver.MethodCloseConn, plugindriver.ConnRef{ConnID: c.pluginID}, nil)
		cancel()
		if c.pluginPath != "" {
			pluginHosts.releaseHost(c.pluginPath, c.pluginArgs)
		}
	}
	if c.tunnel != nil {
		c.tunnel.Close()
	}
	if c.proxy != nil {
		c.proxy.Close()
	}
	if c.Driver != nil && c.pluginConn == nil {
		_ = c.Driver.Close()
	}
}

// runScript splits the editor's text into statements (strings and comments
// protected), runs them in order, and returns the last result set plus every
// message line. This is what makes a 5-statement script show 5 outcomes
// instead of only the last one.
func (c *dbConn) runScript(ctx context.Context, sqlText string) (*resultView, []messageLine, error) {
	views, messages, err := c.runScriptViews(ctx, sqlText)
	var last *resultView
	if len(views) > 0 {
		last = views[len(views)-1]
	}
	return last, messages, err
}

// runScriptWith is the script loop both entry points share: it splits the
// text, runs each statement through exec (the caller picks plain or bound
// execution), collects every result set and reports one message per statement.
func (c *dbConn) runScriptWith(ctx context.Context, sqlText string, exec func(context.Context, string) (*resultView, error)) ([]*resultView, []messageLine, error) {
	var messages []messageLine
	var views []*resultView
	stmts := splitStatements(sqlText)
	if len(stmts) == 0 {
		return nil, nil, errors.New("没有可执行的语句")
	}
	start := time.Now()
	for i, stmt := range stmts {
		if ctx.Err() != nil {
			messages = append(messages, messageLine{Kind: "error", Text: "已取消", Elapsed: time.Since(start)})
			return views, messages, ctx.Err()
		}
		oneStart := time.Now()
		res, err := exec(ctx, stmt)
		switch {
		case err != nil:
			messages = append(messages, messageLine{
				Kind: "error", Text: fmt.Sprintf("#%d %v", i+1, err), Elapsed: time.Since(oneStart),
				StmtIndex: i,
			})
			return views, messages, err
		case len(res.Columns) == 0:
			messages = append(messages, messageLine{
				Kind:      "ok",
				Text:      fmt.Sprintf("#%d OK，%d 行受影响", i+1, res.Affected),
				Elapsed:   time.Since(oneStart),
				StmtIndex: i,
			})
		default:
			messages = append(messages, messageLine{
				Kind:      "ok",
				Text:      fmt.Sprintf("#%d %d 行", i+1, len(res.Rows)),
				Elapsed:   time.Since(oneStart),
				StmtIndex: i,
			})
			views = append(views, res)
		}
	}
	return views, messages, nil
}

// runScriptViews is runScript that keeps EVERY statement's result set (not just
// the last): a five-statement script yields up to five grids, which the UI
// errReadOnly is the connection-level refusal: the user chose a read-only
// connection, so no statement that writes may reach the server.
var errReadOnly = errors.New(tr("此连接是只读的，写语句被拒绝"))

// runScriptBound runs a list of pre-built statements, each with its own bound
// values — the grid's row-level DML (add/delete/batch/cell/paste). Unlike the
// editor's :name path, the statements are already shaped (the caller built the
// SQL and the args together), so no splitting or scanning happens here: a
// value like ":x" or ";" is data, never structure. execOneArgs binds each and
// rewrites its `?` to the target dialect's marker.
func (c *dbConn) runScriptBound(ctx context.Context, stmts []boundStmt) ([]*resultView, []messageLine, error) {
	var messages []messageLine
	var views []*resultView
	if len(stmts) == 0 {
		return nil, nil, errors.New("没有可执行的语句")
	}
	start := time.Now()
	for i, s := range stmts {
		if ctx.Err() != nil {
			messages = append(messages, messageLine{Kind: "error", Text: "已取消", Elapsed: time.Since(start)})
			return views, messages, ctx.Err()
		}
		oneStart := time.Now()
		res, err := c.execOneArgs(ctx, s.SQL, s.Args...)
		switch {
		case err != nil:
			messages = append(messages, messageLine{
				Kind: "error", Text: fmt.Sprintf("#%d %v", i+1, err), Elapsed: time.Since(oneStart),
				StmtIndex: i,
			})
			return views, messages, err
		case len(res.Columns) == 0:
			messages = append(messages, messageLine{
				Kind:      "ok",
				Text:      fmt.Sprintf("#%d OK，%d 行受影响", i+1, res.Affected),
				Elapsed:   time.Since(oneStart),
				StmtIndex: i,
			})
		default:
			messages = append(messages, messageLine{
				Kind:      "ok",
				Text:      fmt.Sprintf("#%d %d 行", i+1, len(res.Rows)),
				Elapsed:   time.Since(oneStart),
				StmtIndex: i,
			})
			views = append(views, res)
		}
	}
	return views, messages, nil
}

// refuseWriteOnReadOnly returns errReadOnly when this connection is
// read-only and the statement is a write. Read statements pass unchanged.
func (c *dbConn) refuseWriteOnReadOnly(sql string) error {
	if c.readOnly {
		if isWrite, _ := (writeGuard{}).classify(sql); isWrite {
			return errReadOnly
		}
	}
	return nil
}

// refuseKVWriteOnReadOnly is the KV half of the read-only guard: Redis and
// friends write through capability methods, never through execOneArgs, so
// the SQL check alone would leave their write paths open.
func (c *dbConn) refuseKVWriteOnReadOnly() error {
	if c.readOnly {
		return errReadOnly
	}
	return nil
}

// kvReadOnlyCommands is the set of Redis commands that cannot change data
// or state. In a read-only connection the command console offers only these;
// everything else — including commands the list has not classified — is
// refused, because guessing that an unknown command is harmless is how a
// read-only promise gets broken.
var kvReadOnlyCommands = map[string]bool{
	"GET": true, "MGET": true, "EXISTS": true, "TYPE": true,
	"TTL": true, "PTTL": true, "KEYS": true, "SCAN": true,
	"HGET": true, "HMGET": true, "HGETALL": true, "HKEYS": true,
	"HVALS": true, "HLEN": true, "HEXISTS": true,
	"LRANGE": true, "LLEN": true, "LINDEX": true,
	"SMEMBERS": true, "SCARD": true, "SISMEMBER": true,
	"ZRANGE": true, "ZCARD": true, "ZSCORE": true, "ZRANK": true,
	"INFO": true, "DBSIZE": true, "PING": true, "ECHO": true,
	"GETRANGE": true, "STRLEN": true, "MULTI": true, "EXEC": true,
}

// refuseKVCommandOnReadOnly checks one raw command against a read-only
// connection.
func (c *dbConn) refuseKVCommandOnReadOnly(args []string) error {
	if !c.readOnly || len(args) == 0 {
		return nil
	}
	if !kvReadOnlyCommands[strings.ToUpper(args[0])] {
		return errReadOnly
	}
	return nil
}

// shows as result tabs. Statements without columns (DML/DDL) still report a
// message line but produce no grid.
func (c *dbConn) runScriptViews(ctx context.Context, sqlText string) ([]*resultView, []messageLine, error) {
	return c.runScriptWith(ctx, sqlText, c.execOne)
}

// runScriptParams executes a script whose `:name` parameters are bound from
// values (never spliced into the text). Each statement rewrites its own
// parameters to positional `?` placeholders and carries its own argument list,
// in that statement's appearance order.
func (c *dbConn) runScriptParams(ctx context.Context, sqlText string, values map[string]string) ([]*resultView, []messageLine, error) {
	return c.runScriptWith(ctx, sqlText, func(ctx context.Context, stmt string) (*resultView, error) {
		bound, args := rewriteSQLParams(stmt, values)
		return c.execOneArgs(ctx, bound, args...)
	})
}

// execOneArgs runs one statement through the kernel under both cancellation
// scopes (the caller's ctx and the connection's scope), with bound parameters.
// A scope a previous Cancel aborted is re-armed here: cancel is per-statement,
// not per-connection — the next statement must run.
//
// A broken-connection error marks the connection dead: every later statement
// would fail the same way, so the status line says so and the header offers
// one-click reconnect instead of a wall of identical errors.
func (c *dbConn) execOneArgs(ctx context.Context, sql string, args ...dbcore.Value) (*resultView, error) {
	if err := c.refuseWriteOnReadOnly(sql); err != nil {
		return nil, err
	}
	c.mu.Lock()
	scope := c.ctx
	c.mu.Unlock()
	if scope == nil || scope.Err() != nil {
		// A never-scoped or aborted connection re-arms here: cancel is
		// per-statement, not per-connection.
		c.resetScope()
		c.mu.Lock()
		scope = c.ctx
		c.mu.Unlock()
	}
	sqlD, ok := c.Driver.AsSQL()
	if !ok {
		return nil, fmt.Errorf("%s 当前连接没有 SQL 能力", c.Profile.Kind)
	}
	merged, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(scope, cancel)
	defer stop()
	// Manual commit mode: the first statement opens the transaction (here,
	// in the effect goroutine — a network Begin must not ride the window
	// thread). The Begin uses a background context, NOT the merged one: a
	// *sql.Tx whose context is canceled is rolled back by database/sql, and
	// merged ends with this statement — the transaction must outlive it.
	// Best-effort: a failed Begin surfaces on the statement itself.
	c.txmu.Lock()
	manual := c.manualMode
	c.txmu.Unlock()
	if manual && !c.InManualTx() {
		if err := c.BeginManualTx(context.WithoutCancel(ctx)); err != nil {
			return nil, fmt.Errorf("开启事务失败：%w", err)
		}
	}
	// The manual transaction routes the statement through the held *sql.Tx
	// (SQLite's pool would otherwise run it outside the transaction — see
	// BeginManualTx). Plugin connections ride their own wire, already inside.
	c.txmu.Lock()
	tx := c.sqliteTx
	c.txmu.Unlock()
	// A read on a driver that can stream is read as a STREAM: the kernel's
	// QueryStream walks the cursor row by row and hands the rows over in
	// batches, so a big result never has to exist in memory all at once. The
	// plain Execute path materializes the whole result and the kernel's
	// materialization cap (10000 rows) cuts it off — so the streaming path
	// is not an optimization here, it is the difference between a large
	// table and a truncated one.
	//
	// A write has nothing to stream, a manual transaction holds a
	// transaction the stream would route around, and the stream takes no
	// arguments — so a parameterized read keeps the plain path.
	//
	// The plugin process answers the protocol's streaming method now, so a
	// plugin connection streams too. An older plugin that predates the
	// method answers "unknown method" and the kernel's wire fallback retries
	// the kernel spelling before giving up — the read still works either
	// way.
	if tx == nil && len(args) == 0 && dbcore.IsReadQuery(sql) {
		if _, ok := c.Driver.(dbcore.StreamQuerier); ok {
			return c.streamQuery(ctx, sql, nil)
		}
	}
	// The kernel's Execute does NOT translate placeholder markers: a `?`
	// reaches PostgreSQL as a literal question mark (pgx wants `$n`), SQL
	// Server and Oracle/DM likewise reject it. The host owns this one dialect
	// fact so EVERY bound path — grid DML, CSV import, database sync, search —
	// speaks the target's native marker instead of assuming SQLite/MySQL's `?`.
	if len(args) > 0 {
		sql = bindPlaceholders(sql, c.dialectName())
	}
	var res *dbcore.QueryResult
	var err error
	if tx != nil {
		if txd, ok := c.Driver.(dbcore.SQLTxDriver); ok {
			res, err = txd.ExecuteIn(tx, merged, sql, args...)
		} else {
			err = errors.New("此引擎不支持手动事务")
		}
	} else {
		res, err = sqlD.Execute(merged, sql, args...)
	}
	if err != nil {
		if dberror.IsConnectionBroken(err) || isDeadConn(err) {
			c.mu.Lock()
			c.dead = true
			c.mu.Unlock()
		}
		return nil, err
	}
	return c.stampDialect(viewOf(res)), nil
}

// bindPlaceholders rewrites a statement's `?` markers into the target
// dialect's native placeholder, for a statement that carries bound values.
//
// The kernel's Execute passes the text to the driver unchanged, and the
// drivers disagree: SQLite and MySQL bind `?`, PostgreSQL wants `$n`, SQL
// Server wants `@pn`, Oracle/DM want `:n`. Building every statement with `?`
// and rewriting here keeps one shape at the call sites while each engine gets
// the marker it accepts — otherwise a bound write silently fails on the
// non-`?` engines (the host's own syncdb path had exactly this hole).
//
// A dialect whose marker already is `?` returns the text untouched, so the
// common case pays nothing. Quoted text and comments are not rewritten: the
// kernel's extractor skips them, so a `?` inside a string literal stays data.
func bindPlaceholders(sql, dialect string) string {
	if sqltext.Placeholder(dialect, 1) == "?" {
		return sql
	}
	return sqltext.RewritePlaceholders(sql, sqltext.ExtractParams(sql), dialect)
}

// execOne runs one unparameterized statement (the editor path's default).
func (c *dbConn) execOne(ctx context.Context, sql string) (*resultView, error) {
	return c.execOneArgs(ctx, sql)
}

// execParams runs one parameterized statement under the connection's scope
// (the full-text search binds the term as a Value, never as SQL text).
func (c *dbConn) execParams(ctx context.Context, sql string, args ...dbcore.Value) (*resultView, error) {
	return c.execOneArgs(ctx, sql, args...)
}

// isDeadConn catches the shapes the kernel's classifier cannot name: a
// driver or plugin answering "connection closed / bad connection / broken
// pipe" in its own words. Checking text is the honest fallback — an
// unclassified dead connection is how one failure becomes ten.
func isDeadConn(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, marker := range []string{
		"connection closed", "broken pipe", "bad connection", "driver: bad connection",
		"connection refused", "no route to host", "EOF", "插件进程已退出",
	} {
		if strings.Contains(strings.ToLower(msg), marker) {
			return true
		}
	}
	return false
}

// Dead reports whether a statement failed with a broken-connection error.
// The status line and the header's reconnect button read this.
func (c *dbConn) Dead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dead
}

// streamQuery runs one read statement, appending rows to the grid until the
// cap or the caller stops it, and returns how many rows arrived. The stream
// rides the kernel's StreamQuerier when the driver has one (SQLite and
// session-shaped plugins do).
//
// emit may be nil: a caller that only wants the finished result (the editor
// path) passes none, and the rows accumulate without a paint per batch.
func (c *dbConn) streamQuery(ctx context.Context, sql string, emit func(*resultView, bool)) (*resultView, error) {
	c.mu.Lock()
	scope := c.ctx
	c.mu.Unlock()
	if scope.Err() != nil {
		c.resetScope()
		c.mu.Lock()
		scope = c.ctx
		c.mu.Unlock()
	}
	merged, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(scope, cancel)
	defer stop()

	sq, ok := c.Driver.(dbcore.StreamQuerier)
	if !ok {
		// No streaming: materialize under the cap like a plain run.
		res, err := c.execOne(ctx, sql)
		if err != nil {
			return nil, err
		}
		if emit != nil {
			emit(res, true)
		}
		return res, nil
	}
	v := &resultView{}
	start := time.Now()
	// The engine's own facts ride the view from the first batch: an export may
	// run after this connection is closed, and the literal form depends on them.
	v.Dialect = c.dialectName()
	v.NoBackslashEscapes = c.noBackslashEscapes
	// Only a plugin can fail before the first batch: its process predates
	// the wire protocol's streaming method and answers "unknown method".
	// The kernel's fallback retries one spelling, but an old enough plugin
	// knows neither, so the stream fails here — before any row was handed
	// over. That is safe to retry as a plain Execute. Once a batch has
	// arrived there is no going back: the rows are already in the view, and
	// replaying them through Execute would double them.
	batches := 0
	// The streamed result may hold more rows than the grid's display cap: the
	// stream reads the cursor row by row, so the kernel's materialization
	// limit does not apply, and the rows that do not fit the screen are
	// still there to page through. The bound is the export's — the same
	// number the wizard writes — so "what the grid holds" and "what an
	// export writes" agree.
	limit := c.exportLimit()
	final, err := sq.QueryStream(merged, sql, 500, func(b dbcore.StreamBatch) (bool, error) {
		if v.Columns == nil {
			for _, col := range b.Columns {
				name := col.Name
				if name == "" {
					name = "?"
				}
				v.Columns = append(v.Columns, name)
			}
		}
		for _, row := range b.Rows {
			if len(v.Rows) >= limit {
				v.Trunc = true
				return false, nil // stop the stream at the bound
			}
			cells := make([]string, len(row))
			for j, cell := range row {
				// cellText, not cell.String: the grid marks a NULL with
				// its own glyph (␀) so a copy out of it can tell a NULL
				// from the four letters N-U-L-L. The plain String would
				// render both the same way.
				cells[j], _ = cellText(cell)
				// The bytes behind a BLOB cell are kept exactly as viewOf does:
				// without this a streamed result shows the grid its label but
				// hands the exporter nothing to write, and a SQL export of a
				// BLOB column would then carry a sentence instead of data.
				if b, ok := dbcore.TryGetBlob(cell); ok {
					if v.Blobs == nil {
						v.Blobs = map[int][]byte{}
					}
					v.Blobs[len(v.Rows)*1000+j] = append([]byte(nil), b...)
				}
			}
			v.Rows = append(v.Rows, cells)
		}
		if emit != nil {
			emit(v, false)
		}
		batches++
		return true, nil
	})
	v.Elapsed = time.Since(start)
	if err != nil {
		if c.pluginConn != nil && batches == 0 {
			// An older plugin knows neither streaming spelling. Nothing was
			// emitted yet, so a plain read is a clean retry — this is what
			// keeps a plugin written before this method existed working.
			sqlD, ok := c.Driver.AsSQL()
			if !ok {
				return v, err
			}
			res, execErr := sqlD.Execute(ctx, sql)
			if execErr != nil {
				return v, execErr
			}
			return c.stampDialect(viewOf(res)), nil
		}
		return v, err
	}
	if final != nil && final.AffectedRows > 0 {
		v.Affected = final.AffectedRows
	}
	if len(v.Columns) == 0 {
		v.Note = "OK"
	}
	if emit != nil {
		emit(v, true)
	}
	return v, nil
}

// Manual transactions (DBeaver's commit mode) — the dbConn owns one. The two
// engine shapes differ:
//
//   - A plugin connection is ONE wire connection: BeginTx marks it, every
//     plain Execute rides inside the transaction, CommitTx/RollbackTx ends
//     it. Nothing else to route.
//   - SQLite's driver is a pool (database/sql): its Execute would land on
//     whatever connection is free, outside the transaction. So Begin holds
//     the *sql.Tx and execOne routes every statement through ExecuteIn while
//     it is open — the exact hazard the old "no transaction panel" comment
//     warned about, now closed by construction.
//
// A manual transaction that is abandoned (disconnect, new connect) rolls
// back: holding locks across a UI state change is how a demo becomes an
// outage.
func (c *dbConn) BeginManualTx(ctx context.Context) error {
	c.txmu.Lock()
	defer c.txmu.Unlock()
	if c.sqliteTx != nil || c.manualTx {
		return nil // already open; idempotent like DBeaver's mode switch
	}
	if c.pluginConn != nil {
		if err := c.pluginConn.BeginTx(ctx); err != nil {
			return err
		}
		c.manualTx = true
		return nil
	}
	txd, ok := c.Driver.(dbcore.SQLTxDriver)
	if !ok {
		return errors.New("此引擎不支持手动事务")
	}
	// The isolation level rides the BEGIN: the kernel maps it to the
	// engine's dialect (TxOptionsFromMode).
	tx, err := txd.Begin(ctx, dbcore.TxMode{IsolationLevel: c.isolation})
	if err != nil {
		return err
	}
	c.sqliteTx = tx
	return nil
}

func (c *dbConn) CommitManualTx(ctx context.Context) error {
	c.txmu.Lock()
	tx, manual := c.sqliteTx, c.manualTx
	c.sqliteTx, c.manualTx = nil, false
	c.txmu.Unlock()
	switch {
	case tx != nil:
		return tx.Commit()
	case manual && c.pluginConn != nil:
		return c.pluginConn.CommitTx(ctx)
	}
	return nil
}

func (c *dbConn) RollbackManualTx(ctx context.Context) error {
	c.txmu.Lock()
	tx, manual := c.sqliteTx, c.manualTx
	c.sqliteTx, c.manualTx = nil, false
	c.txmu.Unlock()
	switch {
	case tx != nil:
		return tx.Rollback()
	case manual && c.pluginConn != nil:
		return c.pluginConn.RollbackTx(ctx)
	}
	return nil
}

// InManualTx reports whether a manual transaction is open. The status bar
// and the commit/rollback buttons read it.
func (c *dbConn) InManualTx() bool {
	c.txmu.Lock()
	defer c.txmu.Unlock()
	return c.sqliteTx != nil || c.manualTx
}

// rollbackManualTxQuietly is the disconnect path: a transaction that outlives
// its UI rolls back best-effort, never blocking the close.
func (c *dbConn) rollbackManualTxQuietly() {
	if c.InManualTx() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = c.RollbackManualTx(ctx)
	}
}

// ---- CSV import ----
//
// The import is one transaction: parse, create-if-absent, insert in chunks,
// commit — or roll back and leave the table exactly as it was. Chunked
// multi-row INSERTs keep each statement small; the transaction keeps the
// whole run atomic, which is what makes a failed import merely an error.

// parseCSVFile reads one CSV file: the optional header row, then the data
// rows. A UTF-8 BOM is tolerated (the same rule the profile store applies);
// short rows are padded to the header's width so a ragged file imports
// instead of dying on row 8,000.
func parseCSVFile(path string, header bool) (rows [][]string, headers []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	reader := csv.NewReader(strings.NewReader(text))
	// Variable-width records: a ragged file imports (rows pad below) instead
	// of dying on the first row that dares to have a different shape.
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("CSV 解析失败：%w", err)
	}
	if len(records) == 0 {
		return nil, nil, errors.New("文件是空的")
	}
	width := 0
	for _, r := range records {
		if len(r) > width {
			width = len(r)
		}
	}
	if header {
		headers = padRow(records[0], width)
		records = records[1:]
	} else {
		for i := 0; i < width; i++ {
			headers = append(headers, fmt.Sprintf("col%d", i+1))
		}
	}
	for _, r := range records {
		rows = append(rows, padRow(r, width))
	}
	return rows, headers, nil
}

func padRow(row []string, width int) []string {
	if len(row) >= width {
		return row
	}
	out := make([]string, width)
	copy(out, row)
	return out
}

// tableColumns reports one table's columns through the kernel catalog;
// exists is false when the table is not in the list (the import then creates
// it).
func (c *dbConn) tableColumns(ctx context.Context, schema, table string) ([]dbcore.ColumnInfo, bool) {
	sqlD, ok := c.Driver.AsSQL()
	if !ok {
		return nil, false
	}
	tables, err := sqlD.ListTables(ctx, schema)
	if err != nil {
		return nil, false
	}
	for _, t := range tables {
		if strings.EqualFold(t.Name, table) {
			cols, err := sqlD.ListColumns(ctx, schema, table)
			if err != nil {
				return nil, true
			}
			return cols, true
		}
	}
	return nil, false
}

// textColumnsOf builds the column shapes a freshly created import table has:
// every column TEXT (the CSV's own typing comes later, if ever).
func textColumnsOf(headers []string) []dbcore.ColumnInfo {
	out := make([]dbcore.ColumnInfo, len(headers))
	for i, h := range headers {
		out[i] = dbcore.ColumnInfo{Name: h, Type: "TEXT"}
	}
	return out
}

// createTableForImport creates the target table with every column TEXT. The
// header names are sanitized into identifiers (a CSV header like "金额（元）"
// still becomes a legal, quoted column name).
func (c *dbConn) createTableForImport(ctx context.Context, table string, headers []string) error {
	dialect := c.dialectName()
	// The generic TEXT becomes the target's own text type: on SQL Server TEXT is
	// the deprecated NON-Unicode LOB that stored 中文 as "?? ?" (measured), and on
	// Oracle TEXT is not a type at all (ORA-00902). syncTargetType carries the
	// measured mapping; using it here keeps the import path from creating a table
	// that corrupts or cannot exist.
	textType := syncTargetType("TEXT", dialect)
	cols := make([]string, len(headers))
	for i, h := range headers {
		cols[i] = sqlIdent(importColumnName(h, i), dialect) + " " + textType
	}
	stmt := "CREATE TABLE " + sqlIdent(table, dialect) + " (" + strings.Join(cols, ", ") + ")"
	_, err := c.execOne(ctx, stmt)
	return err
}

// importColumnName sanitizes one CSV header into a column name: empty or
// duplicate names get a positional suffix, control characters are dropped.
func importColumnName(h string, i int) string {
	var b strings.Builder
	for _, r := range h {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" {
		name = fmt.Sprintf("col%d", i+1)
	}
	return name
}

// importChunkRows is how many data rows one multi-row INSERT carries. A
// chunk of 200 keeps the statement (and its undo log) small for a file of
// any size.
const importChunkRows = 200

// insertCSVRows inserts the parsed rows in chunks of multi-row INSERTs,
// mapping CSV columns onto the table's columns by NAME (a CSV whose columns
// are a subset or a permutation of the table's still lands correctly).
// headers is the CSV's own column-name row (positional names when the file
// had no header).
//
// The VALUES bind as parameters (铁律二): a CSV cell is entirely untrusted
// text, and the old literal path broke on a value ending in a backslash (MySQL
// default sql_mode treats \ as an escape, so the closing quote was swallowed
// and the next statement merged into the value). Column names come from
// importColumnName's sanitized output, never from a cell.
func (c *dbConn) insertCSVRows(ctx context.Context, table string, cols []dbcore.ColumnInfo, headers []string, rows [][]string, mapping []int) (int, error) {
	colIndex := map[string]int{}
	colTypes := map[string]string{}
	for i, col := range cols {
		colIndex[strings.ToLower(col.Name)] = i
		colTypes[strings.ToLower(col.Name)] = col.Type
	}
	// The CSV.s usable columns: those the table actually has.
	var names []string
	var quoteNames []string
	var positions []int
	if len(mapping) > 0 {
		// Explicit mapping: source column i -> target column mapping[i].
		for i := range headers {
			if i >= len(mapping) {
				break
			}
			ti := mapping[i]
			if ti < 0 || ti >= len(cols) {
				continue // skip this source column
			}
			tgt := cols[ti]
			names = append(names, tgt.Name)
			quoteNames = append(quoteNames, sqlIdent(tgt.Name, c.dialectName()))
			positions = append(positions, i)
		}
	} else {
		for i, h := range headers {
			name := importColumnName(h, i)
			if _, ok := colIndex[strings.ToLower(name)]; ok {
				names = append(names, name)
				quoteNames = append(quoteNames, sqlIdent(name, c.dialectName()))
				positions = append(positions, i)
			}
		}
	}
	if len(names) == 0 {
		return 0, errors.New("CSV 列与表列没有交集，无法按列名匹配")
	}
	// One row template: (?,?, …) for the matched columns.
	holders := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ") + ")"
	inserted := 0
	for start := 0; start < len(rows); start += importChunkRows {
		end := start + importChunkRows
		if end > len(rows) {
			end = len(rows)
		}
		var tuple []string
		var args []dbcore.Value
		for _, row := range rows[start:end] {
			tuple = append(tuple, holders)
			for j, p := range positions {
				text := ""
				if p < len(row) {
					text = row[p]
				}
				// An empty CSV field is NULL (a CSV cannot distinguish empty
				// from null, and NULL is the useful reading) — the same rule
				// the literal path had, now as a bound NULL.
				if text == "" || text == NULLMark {
					args = append(args, dbcore.Value{Kind: dbcore.ValNull})
					continue
				}
				args = append(args, bindValue(text, colTypes[strings.ToLower(names[j])]))
			}
		}
		if ctx.Err() != nil {
			return inserted, ctx.Err()
		}
		stmt := "INSERT INTO " + sqlIdent(table, c.dialectName()) +
			" (" + strings.Join(quoteNames, ", ") + ") VALUES " + strings.Join(tuple, ", ")
		if _, err := c.execOneArgs(ctx, stmt, args...); err != nil {
			return inserted, fmt.Errorf("第 %d 行附近：%w", start+1, err)
		}
		inserted += end - start
		addProgress(ctx, end-start)
	}
	return inserted, nil
}

// ---- table-to-table transfer ----
//
// The write half is the SAME worker the file import uses: create-if-absent
// (every column TEXT), name-mapped chunked INSERTs, one transaction — a
// failed transfer leaves the target table exactly as it was. The read half
// walks the kernel's browse path page by page up to a cap.

// readTableRows reads up to limit rows of one table through the browse path,
// flattening pages — the source half of a table-to-table transfer.
func (c *dbConn) readTableRows(ctx context.Context, schema, table string, limit int) ([][]string, []string, error) {
	rows, headers, _, err := c.readTableRowsView(ctx, schema, table, limit, false)
	return rows, headers, err
}

// readTableRowsView is the same read, optionally keeping the result views so a
// caller can reach the raw BLOB bytes. The SQL export needs them: the grid's
// text form of a BLOB is "<blob N bytes>", and writing that sentence into an
// export file would replace the value with a description of it.
//
// keepViews costs one view per page, so a transfer that only wants strings does
// not pay it.
func (c *dbConn) readTableRowsView(ctx context.Context, schema, table string, limit int, keepViews bool) ([][]string, []string, []*resultView, error) {
	if limit <= 0 {
		limit = 10000
	}
	const pageSize = 1000
	var rows [][]string
	var headers []string
	var views []*resultView
	for page := 1; len(rows) < limit; page++ {
		res, err := c.browseRows(ctx, schema, table, page, pageSize, nil, nil, nil)
		if err != nil {
			return nil, nil, nil, err
		}
		if headers == nil {
			headers = res.Columns
		}
		if keepViews {
			views = append(views, res)
		}
		rows = append(rows, res.Rows...)
		if len(res.Rows) < pageSize {
			break // last page
		}
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, headers, views, nil
}

// transferRows writes rows/headers into one target table inside ONE
// transaction: create-if-absent, name-mapped chunked INSERTs, commit — or a
// full rollback on any failure. created reports whether the target table had
// to be created. Shared by the file import and the transfer wizard.
func (c *dbConn) transferRows(ctx context.Context, table string, headers []string, rows [][]string, mapping []int) (inserted int, created bool, err error) {
	if len(rows) == 0 {
		return 0, false, errors.New(tr("没有可写入的数据行"))
	}
	cols, exists := c.tableColumns(ctx, "", table)
	if !exists {
		if err = c.createTableForImport(ctx, table, headers); err != nil {
			return 0, false, err
		}
		cols = textColumnsOf(headers)
		created = true
	}
	if err = c.BeginManualTx(ctx); err != nil {
		return 0, created, fmt.Errorf(tr("开启导入事务：%w"), err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = c.RollbackManualTx(context.WithoutCancel(ctx))
		}
	}()
	if inserted, err = c.insertCSVRows(ctx, table, cols, headers, rows, mapping); err != nil {
		return inserted, created, err
	}
	if err = c.CommitManualTx(ctx); err != nil {
		return inserted, created, err
	}
	committed = true
	return inserted, created, nil
}

// ---- KV (Redis) surface ----
//
// Redis is a KV engine: no SQL, no relational catalog. The browser pane walks
// the keyspace with SCAN, reads one key's value bounded, and administers keys
// through the kernel's optional KV capability interfaces.

// isKVOnly reports whether this connection has no SQL surface at all — the
// SQL-shaped panes defer to the KV browser. Nil-safe: a half-built connection
// (a test's placeholder conn) is not a KV connection.
func (c *dbConn) isKVOnly() bool {
	if c == nil || c.Driver == nil {
		return false
	}
	_, ok := c.Driver.AsSQL()
	return !ok
}

// boundedValueReader is a driver that can read one key's value under a limit.
type boundedValueReader interface {
	GetValueBounded(ctx context.Context, key string, limit dbcore.RedisValueLimit) (dbcore.BoundedRedisValue, error)
}

// kvScanPage walks the keyspace one page, preferring the driver's fused
// enriched scan (type + TTL in one call) and falling back to SCAN + TYPE.
func (c *dbConn) kvScanPage(ctx context.Context, pattern string, cursor uint64, count int) (*dbcore.EnrichedScanPage, error) {
	kv, ok := c.Driver.AsKV()
	if !ok {
		return nil, fmt.Errorf("%s 当前连接没有 KV 能力", c.Profile.Kind)
	}
	if ks, ok := kv.(dbcore.KeyScanner); ok {
		return ks.ScanKeysEnriched(ctx, cursor, pattern, count)
	}
	page, err := kv.ScanKeys(ctx, cursor, pattern, count)
	if err != nil {
		return nil, err
	}
	out := &dbcore.EnrichedScanPage{Cursor: page.Cursor}
	for _, key := range page.Keys {
		kind, terr := kv.KeyType(ctx, key)
		if terr != nil {
			kind = dbcore.RedisNone
		}
		out.Keys = append(out.Keys, dbcore.RedisKeyEntry{Key: key, Kind: kind})
	}
	return out, nil
}

// kvValue reads one key's value bounded (string bytes / collection entries).
func (c *dbConn) kvValue(ctx context.Context, key string, limit dbcore.RedisValueLimit) (dbcore.BoundedRedisValue, error) {
	kv, ok := c.Driver.AsKV()
	if !ok {
		return dbcore.BoundedRedisValue{}, fmt.Errorf("%s 当前连接没有 KV 能力", c.Profile.Kind)
	}
	if br, ok := kv.(boundedValueReader); ok {
		return br.GetValueBounded(ctx, key, limit)
	}
	v, err := kv.GetValue(ctx, key)
	if err != nil {
		return dbcore.BoundedRedisValue{}, err
	}
	return dbcore.BoundedRedisValue{Value: v}, nil
}

// kvAdmin is the key-administration capability (delete/rename/TTL); a driver
// without it answers a clear error instead of a silent no-op.
func (c *dbConn) kvAdmin(ctx context.Context) (dbcore.KeyAdmin, error) {
	kv, ok := c.Driver.AsKV()
	if !ok {
		return nil, fmt.Errorf("%s 当前连接没有 KV 能力", c.Profile.Kind)
	}
	ka, ok := kv.(dbcore.KeyAdmin)
	if !ok {
		return nil, errors.New(tr("此驱动不支持键管理"))
	}
	return ka, nil
}

// The element-level capabilities: overwrite one cell (hash field, list index,
// set/zset member, stream entry id or the whole string value), remove one
// element, and append rows to keys whose elements have no writable value
// (set member, stream entry). Each answers a clear error when the driver
// lacks the capability.
func (c *dbConn) kvElementWriter(ctx context.Context) (dbcore.ElementWriter, error) {
	kv, ok := c.Driver.AsKV()
	if !ok {
		return nil, fmt.Errorf("%s 当前连接没有 KV 能力", c.Profile.Kind)
	}
	ew, ok := kv.(dbcore.ElementWriter)
	if !ok {
		return nil, errors.New(tr("此驱动不支持元素写入"))
	}
	return ew, nil
}

func (c *dbConn) kvElementDeleter(ctx context.Context) (dbcore.ElementDeleter, error) {
	kv, ok := c.Driver.AsKV()
	if !ok {
		return nil, fmt.Errorf("%s 当前连接没有 KV 能力", c.Profile.Kind)
	}
	ed, ok := kv.(dbcore.ElementDeleter)
	if !ok {
		return nil, errors.New(tr("此驱动不支持元素删除"))
	}
	return ed, nil
}

func (c *dbConn) kvRowAppender(ctx context.Context) (dbcore.RowAppender, error) {
	kv, ok := c.Driver.AsKV()
	if !ok {
		return nil, fmt.Errorf("%s 当前连接没有 KV 能力", c.Profile.Kind)
	}
	ra, ok := kv.(dbcore.RowAppender)
	if !ok {
		return nil, errors.New(tr("此驱动不支持追加元素"))
	}
	return ra, nil
}

// ---- extra metadata: triggers, routines, sequences, definitions ----
//
// Two carriers, one surface: the built-in drivers answer through the kernel's
// capability interfaces (AsTriggerLister / AsExtraMetadata); a plugin
// connection rides the same named methods over the raw Call path (the plugin
// implements them with the same kernel interfaces on its side). An engine
// without the concept answers ErrNotSupported, and the tree hides the
// section — "not applicable" stays distinguishable from "failed".

// pluginMeta is the wire shape of the viva.* metadata methods.
type pluginMeta struct {
	ConnID string `json:"connID"`
	Schema string `json:"schema,omitempty"`
	Name   string `json:"name,omitempty"`
}

func (c *dbConn) listTriggers(ctx context.Context, schema, table string) ([]dbcore.TriggerInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.TriggerInfo
		err = c.pluginHost.Call(ctx, "viva.triggers", pluginMeta{ConnID: cid, Schema: schema, Name: table}, &out)
		return out, err
	}
	if tl, ok := dbcore.AsTriggerLister(c.Driver); ok {
		return tl.Triggers(ctx, schema, table)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) triggerDefinition(ctx context.Context, schema, trigger string) (string, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return "", err
		}
		var out string
		err = c.pluginHost.Call(ctx, "viva.triggerdef", pluginMeta{ConnID: cid, Schema: schema, Name: trigger}, &out)
		return out, err
	}
	if tl, ok := dbcore.AsTriggerLister(c.Driver); ok {
		return tl.TriggerDefinition(ctx, schema, trigger)
	}
	return "", dbcore.ErrNotSupported
}

func (c *dbConn) listRoutines(ctx context.Context, schema string) ([]dbcore.RoutineInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.RoutineInfo
		err = c.pluginHost.Call(ctx, "viva.routines", pluginMeta{ConnID: cid, Schema: schema}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.Routines(ctx, schema)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) routineDefinition(ctx context.Context, schema, name string) (string, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return "", err
		}
		var out string
		err = c.pluginHost.Call(ctx, "viva.routinedef", pluginMeta{ConnID: cid, Schema: schema, Name: name}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.RoutineDefinition(ctx, schema, name)
	}
	return "", dbcore.ErrNotSupported
}

func (c *dbConn) listSequences(ctx context.Context, schema string) ([]dbcore.SequenceInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.SequenceInfo
		err = c.pluginHost.Call(ctx, "viva.sequences", pluginMeta{ConnID: cid, Schema: schema}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.Sequences(ctx, schema)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) viewDefinition(ctx context.Context, schema, view string) (string, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return "", err
		}
		var out string
		err = c.pluginHost.Call(ctx, "viva.viewdef", pluginMeta{ConnID: cid, Schema: schema, Name: view}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.ViewDefinition(ctx, schema, view)
	}
	return "", dbcore.ErrNotSupported
}

// serverVariables lists the server's own variables — the monitoring panel's
// counters. An engine without the concept answers ErrNotSupported, so the
// panel hides itself instead of showing an error.
func (c *dbConn) serverVariables(ctx context.Context) ([]dbcore.ServerVariable, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.ServerVariable
		err = c.pluginHost.Call(ctx, "viva.servervars", pluginMeta{ConnID: cid}, &out)
		return out, err
	}
	if vr, ok := dbcore.AsServerVariables(c.Driver); ok {
		return vr.ServerVariables(ctx)
	}
	return nil, dbcore.ErrNotSupported
}

// exportLimit is how many rows a streamed result may hold. It is the
// export's bound, so the grid holds what an export would write.
func (c *dbConn) exportLimit() int {
	return resolveExportCap(c.exportCap)
}

// The three remaining object kinds the navigator did not show yet: user-defined
// enum types (PostgreSQL), CHECK constraints and table partitions. Each reads
// through the extra-metadata capability; an engine without the concept answers
// ErrNotSupported, which the tree treats as "this group does not exist here".
func (c *dbConn) listEnumTypes(ctx context.Context, schema string) ([]dbcore.EnumTypeInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.EnumTypeInfo
		err = c.pluginHost.Call(ctx, "viva.enumtypes", pluginMeta{ConnID: cid, Schema: schema}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.EnumTypes(ctx, schema)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) listCheckConstraints(ctx context.Context, schema, table string) ([]dbcore.CheckConstraintInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.CheckConstraintInfo
		err = c.pluginHost.Call(ctx, "viva.checks", pluginMeta{ConnID: cid, Schema: schema, Name: table}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.CheckConstraints(ctx, schema, table)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) listPartitions(ctx context.Context, schema, table string) ([]dbcore.PartitionInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.PartitionInfo
		err = c.pluginHost.Call(ctx, "viva.partitions", pluginMeta{ConnID: cid, Schema: schema, Name: table}, &out)
		return out, err
	}
	if em, ok := dbcore.AsExtraMetadata(c.Driver); ok {
		return em.Partitions(ctx, schema, table)
	}
	return nil, dbcore.ErrNotSupported
}

// The Oracle-family object families: PL/SQL packages, scheduled jobs and
// synonyms. Each has its own kernel capability, so an engine without the
// concept answers ErrNotSupported and the tree hides the group.
func (c *dbConn) listPackages(ctx context.Context, schema string) ([]dbcore.PackageInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.PackageInfo
		err = c.pluginHost.Call(ctx, "viva.packages", pluginMeta{ConnID: cid, Schema: schema}, &out)
		return out, err
	}
	if pr, ok := dbcore.AsPackageReader(c.Driver); ok {
		return pr.Packages(ctx, schema)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) packageDefinition(ctx context.Context, schema, name string) (string, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return "", err
		}
		var out string
		err = c.pluginHost.Call(ctx, "viva.packagedef", pluginMeta{ConnID: cid, Schema: schema, Name: name}, &out)
		return out, err
	}
	if pr, ok := dbcore.AsPackageReader(c.Driver); ok {
		return pr.PackageDefinition(ctx, schema, name)
	}
	return "", dbcore.ErrNotSupported
}

func (c *dbConn) listJobs(ctx context.Context, schema string) ([]dbcore.JobInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.JobInfo
		err = c.pluginHost.Call(ctx, "viva.jobs", pluginMeta{ConnID: cid, Schema: schema}, &out)
		return out, err
	}
	if jr, ok := dbcore.AsJobReader(c.Driver); ok {
		return jr.Jobs(ctx, schema)
	}
	return nil, dbcore.ErrNotSupported
}

func (c *dbConn) listSynonyms(ctx context.Context, schema string) ([]dbcore.SynonymInfo, error) {
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.SynonymInfo
		err = c.pluginHost.Call(ctx, "viva.synonyms", pluginMeta{ConnID: cid, Schema: schema}, &out)
		return out, err
	}
	if sr, ok := dbcore.AsSynonymReader(c.Driver); ok {
		return sr.Synonyms(ctx, schema)
	}
	return nil, dbcore.ErrNotSupported
}

// catalog reads schemas and tables in one pass (the sidebar's tree).
func (c *dbConn) listSchemas(ctx context.Context) ([]schemaNode, error) {
	sqlD, err := c.metaSQL(ctx)
	if err != nil {
		return nil, err
	}
	schemas, err := sqlD.ListSchemas(ctx)
	if err != nil {
		return nil, err
	}
	// A plugin connection addresses one scope (the database it opened); its
	// ListTables answers the same default-scope list for every schema name.
	// Asking once and assigning to the first schema keeps the tree honest —
	// a per-schema loop would repeat the list under every schema.
	_, isPlugin := c.Driver.(*plugindriver.Conn)
	var out []schemaNode
	for i, s := range schemas {
		node := schemaNode{Name: s.Name}
		if isPlugin && i > 0 {
			out = append(out, node)
			continue
		}
		tables, err := sqlD.ListTables(ctx, s.Name)
		if err == nil {
			for _, t := range tables {
				node.Tables = append(node.Tables, tableNode{
					Schema: t.Schema, Name: t.Name, Type: t.Type, Rows: t.Rows,
					RowsText: humanRows(t.Rows), Comment: t.Comment,
				})
			}
		}
		out = append(out, node)
	}
	return out, nil
}

// tableDetail is the structure panel's payload: one table's columns, indexes,
// foreign keys, triggers and DDL, read in one go.
type tableDetail struct {
	Columns    []dbcore.ColumnInfo
	Indexes    []dbcore.IndexInfo
	Foreigns   []dbcore.ForeignKeyInfo
	Triggers   []dbcore.TriggerInfo
	Checks     []dbcore.CheckConstraintInfo
	Partitions []dbcore.PartitionInfo
	// Grants is the table's privilege list (who can do what), and Users the
	// connection's user/role catalog — the privilege viewer's two halves.
	// Both are best-effort: an engine without the concept leaves them nil
	// and the tab hides.
	Grants []grantInfo
	Users  []userInfo
	DDL    string
}

// describeTable reads one table's structure. Missing capability (a plugin
// without indexes) degrades to what the engine does report, never an error
// dialog for half a panel.
func (c *dbConn) describeTable(ctx context.Context, schema, table string) (*tableDetail, error) {
	sqlD, err := c.metaSQL(ctx)
	if err != nil {
		return nil, err
	}
	d := &tableDetail{}
	if cols, err := sqlD.ListColumns(ctx, schema, table); err == nil {
		d.Columns = cols
	} else {
		return nil, err
	}
	if idxs, err := c.listIndexes(ctx, schema, table); err == nil {
		d.Indexes = idxs
	}
	if fks, err := c.listForeignKeys(ctx, schema, table); err == nil {
		d.Foreigns = fks
	}
	if trs, err := c.listTriggers(ctx, schema, table); err == nil {
		d.Triggers = trs
	}
	if checks, err := c.listCheckConstraints(ctx, schema, table); err == nil {
		d.Checks = checks
	}
	if parts, err := c.listPartitions(ctx, schema, table); err == nil {
		d.Partitions = parts
	}
	if ddl, err := sqlD.CreateTableSQL(ctx, schema, table); err == nil {
		d.DDL = ddl
	}
	if grants, err := c.listGrants(ctx, schema, table); err == nil {
		d.Grants = grants
	}
	if users, err := c.listUsers(ctx); err == nil {
		d.Users = users
	}
	return d, nil
}

// listIndexes and listForeignKeys read structure metadata. Plugin connections
// route through the plugin's own driver methods via the viva.indexes /
// viva.foreignkeys channels: the kernel's plugindriver.Conn stubs both out as
// ErrNotSupported although every SQL driver in the plugin implements them
// (upstream-dbcore-issues.md defect 3). A plugin that does not answer the
// channel (an older binary) falls back to sqlD.ListIndexes / ListForeignKeys.
func (c *dbConn) listIndexes(ctx context.Context, schema, table string) ([]dbcore.IndexInfo, error) {
	sqlD, err := c.metaSQL(ctx)
	if err != nil {
		return nil, err
	}
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.IndexInfo
		err = c.pluginHost.Call(ctx, "viva.indexes", pluginMeta{ConnID: cid, Schema: schema, Name: table}, &out)
		if err == nil || !isUnknownWireMethod(err) {
			return out, err
		}
	}
	return sqlD.ListIndexes(ctx, schema, table)
}

func (c *dbConn) listForeignKeys(ctx context.Context, schema, table string) ([]dbcore.ForeignKeyInfo, error) {
	sqlD, err := c.metaSQL(ctx)
	if err != nil {
		return nil, err
	}
	if c.pluginHost != nil {
		cid, err := c.metaConnID(ctx)
		if err != nil {
			return nil, err
		}
		var out []dbcore.ForeignKeyInfo
		err = c.pluginHost.Call(ctx, "viva.foreignkeys", pluginMeta{ConnID: cid, Schema: schema, Name: table}, &out)
		if err == nil || !isUnknownWireMethod(err) {
			return out, err
		}
	}
	return sqlD.ListForeignKeys(ctx, schema, table)
}

// isUnknownWireMethod reports the plugin's "unknown method" answer, so an
// older plugin binary can still fall back to the kernel's metadata methods
// while any real error is surfaced.
func isUnknownWireMethod(err error) bool {
	return err != nil && strings.Contains(err.Error(), "unknown method")
}

// listGrants reads one table's privilege rows through the engine's own
// dictionary query. It runs on the metadata slot (Stage 3) so a long user
// query cannot block the privilege pane; the row mapping is this file's.
func (c *dbConn) listGrants(ctx context.Context, schema, table string) ([]grantInfo, error) {
	sql, ok := grantsListSQL(c.Profile.Kind, schema, table)
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	view, err := c.metaExecute(ctx, sql)
	if err != nil {
		return nil, err
	}
	out := make([]grantInfo, 0, len(view.Rows))
	for _, row := range view.Rows {
		out = append(out, mapGrantRow(c.Profile.Kind, row))
	}
	return out, nil
}

// listUsers reads the connection's user/role catalog.
func (c *dbConn) listUsers(ctx context.Context) ([]userInfo, error) {
	sql, ok := usersListSQL(c.Profile.Kind)
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	view, err := c.metaExecute(ctx, sql)
	if err != nil {
		return nil, err
	}
	out := make([]userInfo, 0, len(view.Rows))
	for _, row := range view.Rows {
		u := userInfo{}
		if len(row) > 0 {
			u.Name = row[0]
		}
		if len(row) > 1 {
			u.Detail = row[1]
		}
		out = append(out, u)
	}
	return out, nil
}

// browseRows pages one table's rows through the kernel's BrowseRows. When the
// sort is one key over a column, the request opts into keyset continuation
// (After) once the page > 1: deep OFFSET pages rescan everything before them,
// where the keyset seeks. The kernel falls back to OFFSET for multi-key or
// no-PK shapes.
func (c *dbConn) browseRows(ctx context.Context, schema, table string, page, pageSize int, sort *dbSort, after []afterValue, filters []dbcore.FilterExpr) (*resultView, error) {
	sqlD, ok := c.Driver.AsSQL()
	if !ok {
		return nil, errors.New("KV engine: no row browsing")
	}
	c.mu.Lock()
	scope := c.ctx
	c.mu.Unlock()
	if scope.Err() != nil {
		c.resetScope()
		c.mu.Lock()
		scope = c.ctx
		c.mu.Unlock()
	}
	req := &dbcore.TableRowsRequest{Page: page, PageSize: pageSize}
	if sort != nil {
		req.Sort = []dbcore.SortKey{{Column: sort.Col, Desc: sort.Desc}}
		if page > 1 && len(after) > 0 {
			req.After = decodeAfter(after)
		}
	}
	// Column filters ride to the server: the WHERE lands in the kernel's
	// browse query (DBeaver's column filter), so paging stays honest — page 2
	// continues the filtered set, not the unfiltered one.
	req.Filter = filters
	merged, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(scope, cancel)
	defer stop()
	if c.pluginHost != nil {
		var out pluginBrowseResult
		err := c.pluginHost.Call(merged, "viva.browse", pluginBrowseParams{
			ConnID: c.pluginID, Schema: schema, Table: table,
			Page: page, PageSize: pageSize,
			Sort: sortArgsOf(req.Sort), Filter: filterArgsOf(req.Filter), After: afterPayloads(req.After),
		}, &out)
		if err == nil {
			raw, merr := json.Marshal(out.Result)
			if merr != nil {
				return nil, merr
			}
			res, derr := plugindriver.DecodeConnQueryResult(raw)
			if derr != nil {
				return nil, derr
			}
			v := c.stampDialect(viewOf(res))
			v.Note = fmt.Sprintf("page %d", page)
			if out.TotalFound {
				v.Note = fmt.Sprintf("page %d · %d rows total", page, out.Total)
				v.TotalEst = int64(out.Total)
			}
			return v, nil
		}
		// Only "unknown method" (an older plugin binary predating viva.browse)
		// falls back to the kernel wire. A real query failure must surface —
		// silently retrying through a page-1-only wire would return wrong rows.
		if !strings.Contains(err.Error(), "unknown method") {
			return nil, err
		}
	}
	res, err := sqlD.BrowseRows(merged, schema, table, req)
	if err != nil {
		return nil, err
	}
	v := c.stampDialect(viewOf(&dbcore.QueryResult{Columns: res.Columns, Rows: res.Rows}))
	v.Note = fmt.Sprintf("page %d", page)
	if res.TotalFound {
		v.Note = fmt.Sprintf("page %d · %d rows total", page, res.Total)
		v.TotalEst = int64(res.Total)
	}
	return v, nil
}

// explain wraps the current statement in the engine's plan statement
// (sqltext.ExplainQuery knows every dialect's shape: EXPLAIN QUERY PLAN for
// SQLite, EXPLAIN for PG/MySQL, SET SHOWPLAN_XML for MSSQL, EXPLAIN PLAN FOR
// + DBMS_XPLAN for Oracle). Single-statement only: a plan of a script is
// ambiguous, so the caller passes one statement.
func (c *dbConn) explain(ctx context.Context, stmt string) (*resultView, error) {
	plan, err := sqltext.ExplainQuery(c.Profile.Kind, stmt)
	if err != nil {
		return nil, err
	}
	return c.execOne(ctx, plan.Query)
}

// explainStructured runs the engine's structured-plan recipe and returns the
// raw payload plus its format. Unlike explain (a human-readable text grid),
// this is what the graphical plan parser consumes: JSON for PG/MySQL, a four-
// column row set for SQLite, XML for SQL Server. Prepare/Cleanup bracket the
// query on the same connection for engines that need session state.
func (c *dbConn) explainStructured(ctx context.Context, stmt string) (string, sqltext.ExplainPlanFormat, bool, error) {
	plan, format, ok, err := sqltext.ExplainPlanStructured(c.Profile.Kind, stmt)
	if err != nil {
		return "", "", false, err
	}
	if !ok {
		return "", "", false, nil
	}
	if plan.Prepare != "" {
		if _, err := c.execOne(ctx, plan.Prepare); err != nil {
			return "", "", false, err
		}
		defer func() { _, _ = c.execOne(context.WithoutCancel(ctx), plan.Cleanup) }()
	}
	res, err := c.execOne(ctx, plan.Query)
	if err != nil {
		return "", "", false, err
	}
	if format == sqltext.FormatJSON {
		// A JSON plan comes back as one row / one column (or a jsonb cell).
		var b strings.Builder
		for _, row := range res.Rows {
			for _, cell := range row {
				b.WriteString(cell)
			}
		}
		return b.String(), format, true, nil
	}
	if format == sqltext.FormatXML {
		// SQL Server's SHOWPLAN_XML is an XML document, not a grid. The server
		// returns the plan as result rows; gather the plan text so it can be
		// parsed into the same planNode tree the pane renders.
		var b strings.Builder
		for _, row := range res.Rows {
			for _, cell := range row {
				b.WriteString(cell)
			}
		}
		if _, err := parsePlanXML(b.String()); err != nil {
			// Honest fallback: show the raw XML and name the failure, rather
			// than presenting a tree the user cannot inspect.
			return b.String(), format, true, fmt.Errorf("%v；已保留原始 XML，可逐字查看", err.Error())
		}
		return b.String(), format, true, nil
	}
	// Row/XML formats: render the grid to plain text lines. For SQLite the
	// four columns are id|parent|notused|detail, which the UI turns into a tree.
	var b strings.Builder
	for _, row := range res.Rows {
		b.WriteString(strings.Join(row, "|"))
		b.WriteByte('\n')
	}
	return b.String(), format, true, nil
}

// viewOf converts a kernel result into the display grid under the row cap.
func viewOf(res *dbcore.QueryResult) *resultView {
	v := &resultView{Affected: res.AffectedRows, Trunc: res.Truncated}
	for _, col := range res.Columns {
		name := col.Name
		if name == "" {
			name = "?"
		}
		v.Columns = append(v.Columns, name)
	}
	if len(v.Columns) == 0 {
		v.Note = fmt.Sprintf("OK, %d row(s) affected", res.AffectedRows)
		return v
	}
	for i, row := range res.Rows {
		if i >= rowCap {
			v.Trunc = true
			break
		}
		cells := make([]string, len(v.Columns))
		for j := range v.Columns {
			if j < len(row) {
				cells[j], _ = cellText(row[j])
				if b, ok := dbcore.TryGetBlob(row[j]); ok {
					if v.Blobs == nil {
						v.Blobs = map[int][]byte{}
					}
					v.Blobs[i*1000+j] = append([]byte(nil), b...)
				}
			}
		}
		v.Rows = append(v.Rows, cells)
	}
	if v.Trunc {
		v.Note = fmt.Sprintf("first %d rows shown", rowCap)
	}
	return v
}

// stampDialect records which engine a result came from so the SQL exporter can
// render literals that engine reads back unchanged (sqlexport.go). It is a
// separate step rather than part of viewOf because viewOf is the kernel-result
// converter and has callers with no connection to ask.
func (c *dbConn) stampDialect(v *resultView) *resultView {
	if v != nil {
		v.Dialect = c.dialectName()
		v.NoBackslashEscapes = c.noBackslashEscapes
	}
	return v
}

// NULLMark is how a NULL cell renders in the grid: distinct from the literal
// string "NULL", so a copy out of the grid can round-trip the difference.
const NULLMark = "␀"

// cellText renders one cell for display, marking NULL explicitly. A NULL in
// the grid is a faint glyph, never the four letters N-U-L-L: an inserted
// 'NULL' string is data, a missing value is not.
func cellText(v dbcore.Value) (string, bool) {
	if v.Kind == dbcore.ValNull {
		return NULLMark, true
	}
	return v.String(), false
}

// splitStatements cuts a script into statements. Semicolons inside single
// quotes, double quotes, backticks, bracket identifiers and comments do not
// split; a statement that is only comments/whitespace is dropped. Ported
// from the workspace's tested importer splitter (TableProGo import_sql.go).
func splitStatements(sqlText string) []string {
	text := strings.ReplaceAll(sqlText, "\r\n", "\n")
	var out []string
	var cur strings.Builder
	inSingle, inDouble, inBacktick, inBracket, inLine, inBlock := false, false, false, false, false, false
	i := 0
	for i < len(text) {
		ch := text[i]
		switch {
		case inLine:
			if ch == '\n' {
				inLine = false
				cur.WriteByte(ch)
			} else {
				cur.WriteByte(ch)
			}
			i++
		case inBlock:
			if ch == '*' && i+1 < len(text) && text[i+1] == '/' {
				inBlock = false
				cur.WriteString("*/")
				i += 2
			} else {
				cur.WriteByte(ch)
				i++
			}
		case inSingle:
			if ch == '\'' {
				if i+1 < len(text) && text[i+1] == '\'' {
					cur.WriteString("''")
					i += 2
					continue
				}
				inSingle = false
			}
			cur.WriteByte(ch)
			i++
		case inDouble:
			if ch == '"' {
				if i+1 < len(text) && text[i+1] == '"' {
					cur.WriteString(`""`)
					i += 2
					continue
				}
				inDouble = false
			}
			cur.WriteByte(ch)
			i++
		case inBacktick:
			if ch == '`' {
				inBacktick = false
			}
			cur.WriteByte(ch)
			i++
		case inBracket:
			if ch == ']' {
				inBracket = false
			}
			cur.WriteByte(ch)
			i++
		case ch == '-' && i+1 < len(text) && text[i+1] == '-':
			inLine = true
			cur.WriteByte(ch)
			i++
		case ch == '/' && i+1 < len(text) && text[i+1] == '*':
			inBlock = true
			cur.WriteString("/*")
			i += 2
		case ch == '\'':
			inSingle = true
			cur.WriteByte(ch)
			i++
		case ch == '"':
			inDouble = true
			cur.WriteByte(ch)
			i++
		case ch == '`':
			inBacktick = true
			cur.WriteByte(ch)
			i++
		case ch == '[':
			inBracket = true
			cur.WriteByte(ch)
			i++
		case ch == ';':
			if stmt := strings.TrimSpace(cur.String()); stmt != "" {
				out = append(out, stmt)
			}
			cur.Reset()
			i++
		default:
			cur.WriteByte(ch)
			i++
		}
	}
	if stmt := strings.TrimSpace(cur.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}

// writeGuard classifies one statement against the Safe Mode level.
//
//	0 off        run everything
//	1 all writes confirm every write
//	2 no-where   confirm writes without a WHERE; run the rest
//	3 refuse     refuse writes without a WHERE outright
//
// Ported from the workspace's classifier (safemode.go): literals, quoted
// identifiers and comments are skipped when hunting for WHERE, so
// WHERE-ish text inside a string does not fool it.
type writeGuard struct {
	Level int
}

const (
	guardOff = iota
	guardConfirmWrites
	guardConfirmNoWhere
	guardRefuseNoWhere
)

// classify returns (isWrite, hasWhere).
func (g writeGuard) classify(stmt string) (bool, bool) {
	words := splitSQLWords(stmt)
	if len(words) == 0 {
		return false, false
	}
	first := words[0]
	isWrite := first == "INSERT" || first == "UPDATE" || first == "DELETE" ||
		first == "DROP" || first == "TRUNCATE" || first == "ALTER" ||
		first == "CREATE" || first == "REPLACE" || first == "MERGE" || first == "GRANT" || first == "REVOKE"
	if !isWrite {
		return false, true
	}
	for _, w := range words {
		if w == "WHERE" {
			return isWrite, true
		}
	}
	return isWrite, false
}

// check runs one statement through the guard, returning the user-facing
// question ("" = run freely).
func (g writeGuard) check(stmt string) string {
	isWrite, hasWhere := g.classify(stmt)
	if !isWrite {
		return ""
	}
	switch g.Level {
	case guardOff:
		return ""
	case guardConfirmWrites:
		return "这是一条写语句，确认执行？"
	case guardConfirmNoWhere:
		if hasWhere {
			return ""
		}
		return "这条写语句没有 WHERE，确认执行？"
	default: // guardRefuseNoWhere
		if hasWhere {
			return ""
		}
		return "REFUSE"
	}
}

// splitSQLWords splits into upper-cased word tokens, skipping string
// literals, quoted identifiers and comments — the shape the classifier
// needs to not be fooled by 'WHERE' inside a value.
func splitSQLWords(stmt string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, strings.ToUpper(cur.String()))
			cur.Reset()
		}
	}
	inSingle, inDouble, inBacktick, inBracket, inLine, inBlock := false, false, false, false, false, false
	i := 0
	for i < len(stmt) {
		ch := stmt[i]
		switch {
		case inLine:
			if ch == '\n' {
				inLine = false
			}
			i++
		case inBlock:
			if ch == '*' && i+1 < len(stmt) && stmt[i+1] == '/' {
				inBlock = false
				i += 2
				continue
			}
			i++
		case inSingle:
			if ch == '\'' {
				if i+1 < len(stmt) && stmt[i+1] == '\'' {
					i += 2
					continue
				}
				inSingle = false
			}
			i++
		case inDouble:
			if ch == '"' {
				if i+1 < len(stmt) && stmt[i+1] == '"' {
					i += 2
					continue
				}
				inDouble = false
			}
			i++
		case inBacktick:
			if ch == '`' {
				inBacktick = false
			}
			i++
		case inBracket:
			if ch == ']' {
				inBracket = false
			}
			i++
		case ch == '-' && i+1 < len(stmt) && stmt[i+1] == '-':
			inLine = true
			i++
		case ch == '/' && i+1 < len(stmt) && stmt[i+1] == '*':
			inBlock = true
			i += 2
		case ch == '\'':
			inSingle = true
			i++
		case ch == '"':
			inDouble = true
			i++
		case ch == '`':
			inBacktick = true
			i++
		case ch == '[':
			inBracket = true
			i++
		case isWordByte(ch):
			cur.WriteByte(ch)
			i++
		default:
			flush()
			i++
		}
	}
	flush()
	return words
}

func isWordByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// portDefault returns the engine's default port as text ("" for none), for
// the dialog's placeholder. Aliased engine kinds (MariaDB → the kernel's MySQL
// kind) resolve through the host's mapping first.
func portDefault(kind string) string {
	if k, ok := dbcoreKind(kind); ok {
		if p := dbcore.DefaultPort(k); p > 0 {
			return strconv.Itoa(p)
		}
	}
	if p := dbcore.DefaultPort(dbcore.DatabaseKind(kind)); p > 0 {
		return strconv.Itoa(p)
	}
	return ""
}
