package main

// capabilities_test.go — the Stage 1 capability gate.
//
// The declarative table in capabilities.go is the single source of truth for
// engine abilities. This test pins it against (a) the live-verified matrix in
// docs/dbeaver-ce-gap-analysis.md §10.2a, (b) every existing per-feature
// predicate and SQL contract, and (c) the "unknown fails closed" rule. A cell
// that changes in one place and not the other fails here.

import (
	"strings"
	"testing"
)

// capabilitySet builds a table row from the capabilities it grants, so the
// matrix cases below stay readable after the struct became an indexed array.
func capabilitySet(cs ...capability) engineCapabilities {
	var e engineCapabilities
	for _, c := range cs {
		e[c] = true
	}
	return e
}

func TestCapabilityTableMatchesVerifiedMatrix(t *testing.T) {
	// Exact §10.2a matrix (partitionBrowse is "partition data browse").
	cases := []struct {
		engine string
		want   engineCapabilities
	}{
		{"postgresql", capabilitySet(capSession, capLocks, capMonitor, capIsolation, capComment, capCheck, capPartitionBrowse, capDatabases, capGrants, capUsers, capMaintenance)},
		{"postgres", capabilitySet(capSession, capLocks, capMonitor, capIsolation, capComment, capCheck, capPartitionBrowse, capDatabases, capGrants, capUsers, capMaintenance)},
		{"mysql", capabilitySet(capSession, capLocks, capMonitor, capIsolation, capComment, capCheck, capPartitionBrowse, capDatabases, capGrants, capUsers, capMaintenance)},
		{"mariadb", capabilitySet(capSession, capLocks, capMonitor, capIsolation, capComment, capCheck, capPartitionBrowse, capDatabases, capGrants, capUsers, capMaintenance)},
		{"mssql", capabilitySet(capSession, capLocks, capMonitor, capIsolation, capComment, capCheck, capDatabases, capGrants, capUsers, capMaintenance)},
		{"oracle", capabilitySet(capSession, capLocks, capIsolation, capComment, capCheck, capGrants, capUsers, capMaintenance)},
		{"dm", capabilitySet(capSession, capLocks, capMonitor, capIsolation, capComment, capCheck, capPartitionBrowse, capGrants, capUsers, capMaintenance)},
		{"clickhouse", capabilitySet(capSession)},
		{"trino", capabilitySet(capSession)},
		{"duckdb", capabilitySet(capComment, capMaintenance)},
		{"mongo", capabilitySet()},
		{"sqlite", capabilitySet(capMaintenance)},
		{"redis", capabilitySet(capKV)},
	}
	for _, c := range cases {
		got := capabilitiesFor(c.engine)
		if got != c.want {
			t.Errorf("capabilitiesFor(%q) = %+v, want %+v", c.engine, got, c.want)
		}
	}
	// Case/whitespace normalization must not change the answer.
	if capabilitiesFor("  DM8 ") != capabilitiesFor("dm") {
		t.Error("capabilitiesFor did not normalize DM8 alias")
	}
	if capabilitiesFor("  PostgreSQL ") != capabilitiesFor("postgres") {
		t.Error("capabilitiesFor did not normalize PostgreSQL alias")
	}
	if capabilitiesFor("MariaDB") != capabilitiesFor("mysql") {
		t.Error("capabilitiesFor did not normalize MariaDB alias")
	}
}

// TestCapabilityTablesCoverEveryEngineKind requires both declarative tables
// to have an explicit row for every registered engine, not rely on the
// unknown-engine zero value (stage 1 gate).
func TestCapabilityTablesCoverEveryEngineKind(t *testing.T) {
	for _, e := range externalEngines {
		kind := normalizeKind(e.Env)
		if _, ok := engineCapabilityTable[kind]; !ok {
			t.Errorf("external engine %q has no capability row", e.Env)
		}
		if _, ok := connFieldTable[kind]; !ok {
			t.Errorf("external engine %q has no connection-field row", e.Env)
		}
	}
	for _, k := range []string{builtInKind, builtInKVKind} {
		if _, ok := engineCapabilityTable[k]; !ok {
			t.Errorf("builtin engine %q has no capability row", k)
		}
		if _, ok := connFieldTable[k]; !ok {
			t.Errorf("builtin engine %q has no connection-field row", k)
		}
	}
}

func TestCapabilityTableFailsClosedForUnknownNames(t *testing.T) {
	for _, name := range []string{"", "unknown", "not-an-engine"} {
		got := capabilitiesFor(name)
		if got != (engineCapabilities{}) {
			t.Errorf("unknown engine %q got %+v, want no capabilities", name, got)
		}
		cf := connFieldsFor(name)
		if cf.SSL || cf.SSLCert || cf.Database || cf.UserEmpty || cf.Tunnel || cf.File ||
			len(cf.SSLModes) != 0 || cf.FileHint != "" {
			t.Errorf("unknown engine %q got connection fields %+v, want zero", name, cf)
		}
	}
	if engineSupports("sqlite", capability(capCount+5)) {
		t.Error("out-of-range capability must fail closed")
	}
}

// TestEveryCapabilityHasLabel makes the capabilityLabel array exhaustive: a
// new capability constant with no label fails here instead of printing a
// placeholder in diagnostics.
func TestEveryCapabilityHasLabel(t *testing.T) {
	for i := 0; i < int(capCount); i++ {
		c := capability(i)
		if capabilityLabels[c] == "" {
			t.Errorf("capability %d has no label in capabilityLabels", i)
		}
		if got := capabilityLabel(c); got == "" || strings.HasPrefix(got, "capability(") {
			t.Errorf("capabilityLabel(%d) = %q, want a human label", i, got)
		}
	}
	if got := capabilityLabel(capCount); !strings.HasPrefix(got, "capability(") {
		t.Errorf("out-of-range label = %q, want capability(n) placeholder", got)
	}
}

// TestCapabilityTableAgreesWithExistingPredicates is the cutover proof: the
// declarative table must give the same answer as every legacy predicate and
// SQL contract for all known kernels. Any drift is a bug, not a new feature.
func TestCapabilityTableAgreesWithExistingPredicates(t *testing.T) {
	for _, kind := range knownEngineKinds() {
		if got, want := engineSupports(kind, capSession), sessionEngineSupported(kind); got != want {
			t.Errorf("%s session: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capLocks), lockEngineSupported(kind); got != want {
			t.Errorf("%s locks: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capMonitor), monitorSupported(kind); got != want {
			t.Errorf("%s monitor: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capIsolation), isolationSupported(kind); got != want {
			t.Errorf("%s isolation: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capComment), commentSupported(kind, "table"); got != want {
			t.Errorf("%s comment: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capCheck), checkSupported(kind); got != want {
			t.Errorf("%s check: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capPartitionBrowse),
			planPartitionBrowse("s", "t", "p", "", kind).Kind != partitionBrowseUnsupported; got != want {
			t.Errorf("%s partitionBrowse: table=%v planner=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capDatabases), databaseSupported(kind); got != want {
			t.Errorf("%s databases: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capGrants), grantsSupported(kind); got != want {
			t.Errorf("%s grants: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capUsers), usersSupported(kind); got != want {
			t.Errorf("%s users: table=%v predicate=%v", kind, got, want)
		}
		if got, want := engineSupports(kind, capMaintenance), maintenanceSupported(kind); got != want {
			t.Errorf("%s maintenance: table=%v predicate=%v", kind, got, want)
		}
	}
}

func TestCapabilityTableAgreesWithSQLContracts(t *testing.T) {
	// Every SQL contract resolves its argument through kernelKind and switches
	// on the canonical kind. dm8/clickhouse/trino/mongo are kernel kinds with
	// no catalog SQL, so their zero rows agree with the table's zero cells.
	for _, kind := range knownEngineKinds() {
		_, sessionSQL := sessionListSQL(kind)
		if engineSupports(kind, capSession) != sessionSQL {
			t.Errorf("%s sessionListSQL disagrees with capability table", kind)
		}
		_, lockSQL := lockListSQL(kind)
		if engineSupports(kind, capLocks) != lockSQL {
			t.Errorf("%s lockListSQL disagrees with capability table", kind)
		}
		_, databaseSQL := databaseListSQL(kind)
		if engineSupports(kind, capDatabases) != databaseSQL {
			t.Errorf("%s databaseListSQL disagrees with capability table", kind)
		}
		_, grantsSQL := grantsListSQL(kind, "", "")
		if engineSupports(kind, capGrants) != grantsSQL {
			t.Errorf("%s grantsListSQL disagrees with capability table", kind)
		}
		_, usersSQL := usersListSQL(kind)
		if engineSupports(kind, capUsers) != usersSQL {
			t.Errorf("%s usersListSQL disagrees with capability table", kind)
		}
		if engineSupports(kind, capMaintenance) != (len(maintenanceActions(kind)) > 0) {
			t.Errorf("%s maintenanceActions disagrees with capability table", kind)
		}
		if engineSupports(kind, capMonitor) != (len(monitorMetrics(kernelKind(kind))) > 0) {
			t.Errorf("%s monitorMetrics disagrees with capability table", kind)
		}
	}
}

// TestFileEngineMatchesConnFieldTable pins the file-backed-engine gate that
// replaced the engine-name comparisons in connection_dialog.go / app_connect.go.
func TestFileEngineMatchesConnFieldTable(t *testing.T) {
	for _, kind := range []string{"sqlite", "duckdb"} {
		if !fileEngine(kind) {
			t.Errorf("%s must be a file engine", kind)
		}
		if connFieldsFor(kind).FileHint == "" {
			t.Errorf("%s has no file hint", kind)
		}
	}
	for _, kind := range knownEngineKinds() {
		if kind != "sqlite" && kind != "duckdb" && fileEngine(kind) {
			t.Errorf("%s must not be a file engine", kind)
		}
	}
	if fileEngine("unknown-db") {
		t.Error("unknown engine must not be a file engine")
	}
	// The hints exist as translation keys (capabilities.go is in the i18n
	// coverage list, so a CJK literal without an entry fails
	// TestTranslationCoverage; this assertion pins the wording is filled).
	for _, kind := range []string{"sqlite", "duckdb"} {
		if _, ok := translations[connFieldsFor(kind).FileHint]; !ok {
			t.Errorf("%s FileHint %q has no translation entry", kind, connFieldsFor(kind).FileHint)
		}
	}
}
