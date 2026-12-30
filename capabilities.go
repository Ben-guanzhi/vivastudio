package main

// capabilities.go — the single declarative engine capability table.
//
// Stage 1 of docs/evolution-plan.md. Beekeeper's CLIENTS.disabledFeatures,
// RustGrid's "hide rather than grey out", and DBeaver's FEATURE_*/visibleIf all
// make the same point: which abilities an engine has is data, not a scattering
// of if-branches in each dialog. One table answers the question for UI gating,
// for the capability audit in docs/dbeaver-ce-gap-analysis.md §10.2a, and for
// the existing per-feature predicates that still own SQL generation.
//
// The values are the engines this client has evidence for, recorded in
// docs/dialect-facts.md and verified against live servers (PG 16, MySQL 8.4,
// MariaDB, MSSQL, Oracle Free 23, DM8 20241022, ClickHouse 24.8.14.39,
// Trino 476, SQLite, Redis) plus a local DuckDB file (2026-12-26 probe:
// COMMENT ON and ANALYZE/VACUUM/TRUNCATE read back; ADD CONSTRAINT CHECK and
// SET TRANSACTION ISOLATION LEVEL rejected). MongoDB is a document engine
// whose catalog is read-only here (dialect-facts.md:177,225). Unknown /
// unlisted engines get no capability: an unproven ability must not turn into
// a control that fails at connect time.
//
// "Not supported" is explicit (false / "unsupported"), never an empty list
// masquerading as "there are none" (CLAUDE.md iron rule 2).

import (
	"fmt"
	"sort"
	"strings"
)

// capability is one named ability of a database engine. It is an index into
// engineCapabilities ([capCount]bool) rather than a free-form string: the
// sentinel capCount makes "added the constant but forgot the label/table
// wiring" a test-time failure instead of a silent false.
type capability uint8

const (
	capSession         capability = iota // list/kill server sessions or active queries
	capLocks                             // lock/blocking monitor
	capMonitor                           // server variable metrics
	capIsolation                         // set transaction isolation level
	capComment                           // table/column comment editor
	capCheck                             // CHECK constraint editor
	capPartitionBrowse                   // reach rows of one partition
	capDatabases                         // database list
	capGrants                            // privilege catalog
	capUsers                             // user catalog
	capMaintenance                       // maintenance actions
	capKV                                // key-value browser tab (redis)
	capCount                             // sentinel: always last; only append before it
)

// engineCapabilities holds one engine's entire ability set. Keys are kernelKind
// spellings (mariadb normalizes to mysql, postgresql to postgres).
type engineCapabilities [capCount]bool

// Has reports whether capability c is supported. Unknown/out-of-range
// capabilities are never supported: a typo must fail closed, not accidentally
// pass.
func (e engineCapabilities) Has(c capability) bool { return c < capCount && e[c] }

// capabilityLabels is the human-readable name of every capability, indexed by
// capability. TestEveryCapabilityHasLabel requires every slot to be non-empty;
// a new capability missing its label fails the test instead of rendering a
// placeholder.
var capabilityLabels = [capCount]string{
	capSession:         "会话管理",
	capLocks:           "锁监视",
	capMonitor:         "服务器监控",
	capIsolation:       "隔离级别",
	capComment:         "注释编辑",
	capCheck:           "CHECK 约束",
	capPartitionBrowse: "分区数据浏览",
	capDatabases:       "数据库列表",
	capGrants:          "权限列表",
	capUsers:           "用户列表",
	capMaintenance:     "维护动作",
	capKV:              "键值浏览",
}

// capabilityLabel is the human-readable name of a capability, for diagnostics
// and the capability gate test. An out-of-range value prints its index instead
// of pretending to be a known capability.
func capabilityLabel(c capability) string {
	if c < capCount && capabilityLabels[c] != "" {
		return capabilityLabels[c]
	}
	return fmt.Sprintf("capability(%d)", int(c))
}

// capabilityOrder is the display/check order of all named capabilities,
// derived from the sentinel so there is no second hand-written list to drift.
var capabilityOrder = func() []capability {
	out := make([]capability, capCount)
	for c := capability(0); c < capCount; c++ {
		out[c] = c
	}
	return out
}()

// engineCapabilityTable is the one source of truth for engine abilities.
// Every true cell must have live or code evidence; adding an engine means
// probing it first and filling in this row (docs/dialect-facts.md).
var engineCapabilityTable = map[string]engineCapabilities{
	"postgres": {
		capSession: true, capLocks: true, capMonitor: true, capIsolation: true,
		capComment: true, capCheck: true, capPartitionBrowse: true,
		capDatabases: true, capGrants: true, capUsers: true, capMaintenance: true,
	},
	"mysql": {
		capSession: true, capLocks: true, capMonitor: true, capIsolation: true,
		capComment: true, capCheck: true, capPartitionBrowse: true,
		capDatabases: true, capGrants: true, capUsers: true, capMaintenance: true,
	},
	"mssql": {
		capSession: true, capLocks: true, capMonitor: true, capIsolation: true,
		capComment: true, capCheck: true,
		capDatabases: true, capGrants: true, capUsers: true, capMaintenance: true,
	},
	"oracle": {
		// One database per instance: no database list (see conndb_test.go).
		capSession: true, capLocks: true, capIsolation: true,
		capComment: true, capCheck: true,
		capGrants: true, capUsers: true, capMaintenance: true,
	},
	"dm": {
		// One database per instance: no database list (see conndb_test.go).
		capSession: true, capLocks: true, capMonitor: true, capIsolation: true,
		capComment: true, capCheck: true, capPartitionBrowse: true,
		capGrants: true, capUsers: true, capMaintenance: true,
	},
	"clickhouse": {
		capSession: true,
	},
	"trino": {
		capSession: true,
	},
	"duckdb": {
		// Embedded file engine, probed 2026-12-26 against a local DuckDB file:
		// COMMENT ON TABLE/COLUMN read back via duckdb_tables()/duckdb_columns();
		// ANALYZE, VACUUM and TRUNCATE TABLE succeeded (count(*) read back 0).
		// CHECK ADD CONSTRAINT and SET TRANSACTION ISOLATION LEVEL are rejected;
		// no session/lock/monitor/partition/grants/users recipes are wired.
		capComment: true, capMaintenance: true,
	},
	"sqlite": {
		capMaintenance: true,
	},
	"redis": {
		capKV: true,
	},
	"mongo": {},
}

// normalizeKind is the same normalization dbcoreKind/kernelKind applies to
// profile spellings: trim, lower-case, then collapse aliases to one kind.
// The capability table is only ever queried with a normalized kind.
func normalizeKind(engine string) string {
	k := kernelKind(engine)
	switch k {
	case "postgresql":
		return "postgres"
	case "mariadb":
		return "mysql"
	case "dm8":
		return "dm"
	case "mongodb":
		return "mongo"
	default:
		return k
	}
}

// capabilitiesFor resolves an engine spelling through normalizeKind and
// returns its declarative ability set. An unknown engine gets the zero value:
// no capability is assumed without evidence.
func capabilitiesFor(engine string) engineCapabilities {
	return engineCapabilityTable[normalizeKind(engine)]
}

// connFieldCapabilities describes which connection-dialog fields a driver
// actually consumes, and which SSL modes it accepts. Values come from
// dbcore's DSN builders and option builders, not from a global list:
//   - SSL: DM's normalizeSSLMode is dead code and its DSN never reads SSLMode;
//     ClickHouse, Trino, Mongo and Redis collapse every non-"disable" value
//     to TLS on; MySQL only registers "preferred" (not "prefer") as a named
//     TLS mode; Oracle's oracledsn only checks require / verify-full.
//   - SSLCert: only postgres/spec.go (sslcert/sslkey/sslrootcert) and
//     mysql/tls.go read the client-certificate trio.
//   - Database: the profile's Database field reaches the DSN (or the
//     native db index for Redis via specFor). For Redis the driver reads
//     Params["db"] and ignores ConnSpec.Database unless specFor bridges it.
//
// Unknown engines get the zero value: no field is offered without evidence.
type connFieldCapabilities struct {
	SSL       bool
	SSLModes  []string // explicit modes besides "" (driver default)
	SSLCert   bool
	Database  bool
	UserEmpty bool // an empty username is valid (e.g. Redis's default ACL user)
	// Tunnel is true when openPlugin's SSH/proxy chain wraps the dial.
	// Builtin Redis opens via openBuiltin -> dbcore.Open, which never reads
	// SSHEnabled or ProxyType.
	Tunnel bool
	// File is true when the engine's address is a local database file
	// (SQLite, DuckDB) rather than host/port. The UI and the save path read
	// this instead of comparing the engine name to "sqlite"/"duckdb".
	File bool
	// FileHint is the file field's placeholder (a translation key; the caller
	// renders it through tr).
	FileHint string
}

var connFieldTable = map[string]connFieldCapabilities{
	"postgres":   {SSL: true, SSLModes: []string{"disable", "prefer", "require", "verify-ca", "verify-full"}, SSLCert: true, Database: true, Tunnel: true},
	"mysql":      {SSL: true, SSLModes: []string{"disable", "require", "verify-ca", "verify-full"}, SSLCert: true, Database: true, Tunnel: true},
	"mssql":      {SSL: true, SSLModes: []string{"disable", "require", "verify-ca", "verify-full"}, Database: true, Tunnel: true},
	"oracle":     {SSL: true, SSLModes: []string{"disable", "require", "verify-full"}, Database: true, Tunnel: true},
	"clickhouse": {SSL: true, SSLModes: []string{"disable", "require"}, Database: true, UserEmpty: true, Tunnel: true},
	"trino":      {SSL: true, SSLModes: []string{"disable", "require"}, Database: true, UserEmpty: true, Tunnel: true},
	"mongo":      {SSL: true, SSLModes: []string{"disable", "require"}, Database: true, UserEmpty: true, Tunnel: true},
	"redis":      {SSL: true, SSLModes: []string{"disable", "require", "verify-ca", "verify-full"}, Database: true, UserEmpty: true},
	"dm":         {Database: true, Tunnel: true},
	"sqlite":     {UserEmpty: true, File: true, FileHint: "C:\\data\\app.db（空 = :memory:）"},
	"duckdb":     {UserEmpty: true, File: true, FileHint: "C:\\data\\app.duckdb（空 = 内存数据库）"},
}

func connFieldsFor(engine string) connFieldCapabilities {
	return connFieldTable[normalizeKind(engine)]
}

// fileEngine reports whether the engine's address is a local file path.
// Unknown engines get false: no field is offered without evidence.
func fileEngine(kind string) bool { return connFieldsFor(kind).File }

// sslModesFor returns the SSL mode choices for the dialog's dropdown. An
// engine without SSL returns nil so the caller hides the row entirely.
func sslModesFor(engine string) []string {
	cf := connFieldsFor(engine)
	if !cf.SSL {
		return nil
	}
	out := make([]string, 0, len(cf.SSLModes)+1)
	out = append(out, "")
	return append(out, cf.SSLModes...)
}

// sslModeAllowed reports whether mode (or driver default "") is one the
// engine's driver consumes. A hidden SSL row (DM) accepts only "" so a stale
// mode saved before the switch cannot silently ride along.
func sslModeAllowed(engine, mode string) bool {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return true // driver default is always allowed
	}
	for _, m := range sslModesFor(engine) {
		if m == mode {
			return true
		}
	}
	return false
}

// certFieldVisible reports whether the client-certificate row belongs on
// screen: the driver must read certificates and TLS must not be off.
func certFieldVisible(engine, sslMode string) bool {
	cf := connFieldsFor(engine)
	if !cf.SSLCert {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(sslMode)) {
	case "disable", "false", "off":
		return false
	default:
		return true
	}
}

// engineSupports reports whether the engine resolved from kind supports c.
func engineSupports(kind string, c capability) bool {
	return capabilitiesFor(kind).Has(c)
}

// sessionViewCapabilities lists the three views owned by the 会话 tab, in
// display order, paired with the capability that gates each view.
var sessionViewCapabilities = []struct {
	Mode string
	Cap  capability
}{
	{"sessions", capSession},
	{"locks", capLocks},
	{"monitor", capMonitor},
}

// tabGateTable says when a tab is shown. A tab is visible when its row is
// empty (always) or the engine supports at least one of the capabilities in
// its row. A tab with no row is hidden: an unlisted tab fails closed instead
// of silently appearing.
//
// tabKV's declarative capability is capKV; the runtime isKVOnly() fallback in
// tabVisible covers a KV driver whose engine spelling has no table row (a
// third-party KV plugin), preserving the pre-table behaviour.
var tabGateTable = map[tabKind][]capability{
	tabQuery:     nil,
	tabData:      nil,
	tabStructure: nil,
	tabER:        nil,
	tabPlan:      nil,
	tabSearch:    nil,
	tabScripts:   nil,
	tabDiff:      nil,
	tabSessions:  {capSession, capLocks, capMonitor},
	tabKV:        {capKV},
	tabHistory:   nil,
	tabAbout:     nil,
}

// visibleTabs returns the tab strip for the active connection, hiding tabs
// that have no capability for that engine ("hide rather than grey out").
// With no connection open, the full strip stays so the panes can explain the
// gesture that fills them.
func visibleTabs(conn *dbConn) []tabKind {
	if conn == nil {
		return tabValues
	}
	out := make([]tabKind, 0, len(tabValues))
	for _, t := range tabValues {
		if tabVisible(t, conn) {
			out = append(out, t)
		}
	}
	return out
}

// tabVisible applies the declarative gate: empty capability list = always
// visible, otherwise any-of. A tab with no row fails closed.
func tabVisible(t tabKind, conn *dbConn) bool {
	caps, ok := tabGateTable[t]
	if !ok {
		return false
	}
	if len(caps) == 0 {
		return true
	}
	for _, c := range caps {
		if engineSupports(conn.Profile.Kind, c) {
			return true
		}
	}
	// The table says no; a runtime driver that self-identifies as KV-only
	// (no SQL surface) still gets the keyspace browser.
	return t == tabKV && conn.isKVOnly()
}

// visibleSessionView reports whether one sub-view of the 会话 tab is available
// for this engine. The pane hides unsupported view buttons instead of showing
// a control that only produces an error.
func visibleSessionView(kind, mode string) bool {
	for _, v := range sessionViewCapabilities {
		if v.Mode == mode {
			return engineSupports(kind, v.Cap)
		}
	}
	return false
}

// defaultSessionView returns the first supported view for an engine, or "" if
// none is available.
func defaultSessionView(kind string) string {
	for _, v := range sessionViewCapabilities {
		if engineSupports(kind, v.Cap) {
			return v.Mode
		}
	}
	return ""
}

// knownEngineKinds lists the normalized engine kinds in the capability table
// in deterministic order, for the capability audit test.
func knownEngineKinds() []string {
	out := make([]string, 0, len(engineCapabilityTable))
	for k := range engineCapabilityTable {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
