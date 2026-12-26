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
	"sort"
	"strings"
)

// capability is one named ability of a database engine.
type capability string

const (
	capSession         capability = "session"         // list/kill server sessions or active queries
	capLocks           capability = "locks"           // lock/blocking monitor
	capMonitor         capability = "monitor"         // server variable metrics
	capIsolation       capability = "isolation"       // set transaction isolation level
	capComment         capability = "comment"         // table/column comment editor
	capCheck           capability = "check"           // CHECK constraint editor
	capPartitionBrowse capability = "partitionBrowse" // reach rows of one partition
	capDatabases       capability = "databases"       // database list
	capGrants          capability = "grants"          // privilege catalog
	capUsers           capability = "users"           // user catalog
	capMaintenance     capability = "maintenance"     // maintenance actions
)

// engineCapabilities holds one engine's entire ability set. Keys are kernelKind
// spellings (mariadb normalizes to mysql, postgresql to postgres).
type engineCapabilities struct {
	Session         bool
	Locks           bool
	Monitor         bool
	Isolation       bool
	Comment         bool
	Check           bool
	PartitionBrowse bool
	Databases       bool
	Grants          bool
	Users           bool
	Maintenance     bool
}

// Has reports whether capability c is supported. Unknown capability names are
// never supported: a typo must fail closed, not accidentally pass.
func (e engineCapabilities) Has(c capability) bool {
	switch c {
	case capSession:
		return e.Session
	case capLocks:
		return e.Locks
	case capMonitor:
		return e.Monitor
	case capIsolation:
		return e.Isolation
	case capComment:
		return e.Comment
	case capCheck:
		return e.Check
	case capPartitionBrowse:
		return e.PartitionBrowse
	case capDatabases:
		return e.Databases
	case capGrants:
		return e.Grants
	case capUsers:
		return e.Users
	case capMaintenance:
		return e.Maintenance
	default:
		return false
	}
}

// capabilityOrder is the display/check order of all named capabilities.
var capabilityOrder = []capability{
	capSession, capLocks, capMonitor, capIsolation, capComment,
	capCheck, capPartitionBrowse, capDatabases, capGrants, capUsers,
	capMaintenance,
}

// engineCapabilityTable is the one source of truth for engine abilities.
// Every true cell must have live or code evidence; adding an engine means
// probing it first and filling in this row (docs/dialect-facts.md).
var engineCapabilityTable = map[string]engineCapabilities{
	"postgres": {
		Session: true, Locks: true, Monitor: true, Isolation: true,
		Comment: true, Check: true, PartitionBrowse: true,
		Databases: true, Grants: true, Users: true, Maintenance: true,
	},
	"mysql": {
		Session: true, Locks: true, Monitor: true, Isolation: true,
		Comment: true, Check: true, PartitionBrowse: true,
		Databases: true, Grants: true, Users: true, Maintenance: true,
	},
	"mssql": {
		Session: true, Locks: true, Monitor: true, Isolation: true,
		Comment: true, Check: true,
		Databases: true, Grants: true, Users: true, Maintenance: true,
	},
	"oracle": {
		// One database per instance: no database list (see conndb_test.go).
		Session: true, Locks: true, Isolation: true,
		Comment: true, Check: true,
		Grants: true, Users: true, Maintenance: true,
	},
	"dm": {
		// One database per instance: no database list (see conndb_test.go).
		Session: true, Locks: true, Monitor: true, Isolation: true,
		Comment: true, Check: true, PartitionBrowse: true,
		Grants: true, Users: true, Maintenance: true,
	},
	"clickhouse": {
		Session: true,
	},
	"trino": {
		Session: true,
	},
	"duckdb": {
		// Embedded file engine, probed 2026-12-26 against a local DuckDB file:
		// COMMENT ON TABLE/COLUMN read back via duckdb_tables()/duckdb_columns();
		// ANALYZE, VACUUM and TRUNCATE TABLE succeeded (count(*) read back 0).
		// CHECK ADD CONSTRAINT and SET TRANSACTION ISOLATION LEVEL are rejected;
		// no session/lock/monitor/partition/grants/users recipes are wired.
		Comment: true, Maintenance: true,
	},
	"sqlite": {
		Maintenance: true,
	},
	"redis": {},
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
	"sqlite":     {UserEmpty: true},
	"duckdb":     {UserEmpty: true},
}

func connFieldsFor(engine string) connFieldCapabilities {
	return connFieldTable[normalizeKind(engine)]
}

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

// visibleTabs returns the tab strip for the active connection, hiding tabs
// that have no capability for that engine ("hide rather than grey out").
// With no connection open, the full strip stays so the panes can explain the
// gesture that fills them; the KV tab is only meaningful for KV-only engines.
func visibleTabs(conn *dbConn) []tabKind {
	if conn == nil {
		return tabValues
	}
	kind := conn.Profile.Kind
	var sessionViews bool
	for _, v := range sessionViewCapabilities {
		if engineSupports(kind, v.Cap) {
			sessionViews = true
			break
		}
	}
	out := make([]tabKind, 0, len(tabValues))
	for _, t := range tabValues {
		switch t {
		case tabSessions:
			if !sessionViews {
				continue
			}
		case tabKV:
			// KV-only is a driver property at runtime; the builtin KV kind
			// names the same engine before a driver is attached.
			if !conn.isKVOnly() && normalizeKind(kind) != builtInKVKind {
				continue
			}
		}
		out = append(out, t)
	}
	return out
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

// capabilityLabel is the human-readable name of a capability, for diagnostics
// and the capability gate test.
func capabilityLabel(c capability) string {
	switch c {
	case capSession:
		return "会话管理"
	case capLocks:
		return "锁监视"
	case capMonitor:
		return "服务器监控"
	case capIsolation:
		return "隔离级别"
	case capComment:
		return "注释编辑"
	case capCheck:
		return "CHECK 约束"
	case capPartitionBrowse:
		return "分区数据浏览"
	case capDatabases:
		return "数据库列表"
	case capGrants:
		return "权限列表"
	case capUsers:
		return "用户列表"
	case capMaintenance:
		return "维护动作"
	default:
		return string(c)
	}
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
