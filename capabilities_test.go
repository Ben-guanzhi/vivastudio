package main

// capabilities_test.go — the Stage 1 capability gate.
//
// The declarative table in capabilities.go is the single source of truth for
// engine abilities. This test pins it against (a) the live-verified matrix in
// docs/dbeaver-ce-gap-analysis.md §10.2a, (b) every existing per-feature
// predicate and SQL contract, and (c) the "unknown fails closed" rule. A cell
// that changes in one place and not the other fails here.

import "testing"

func TestCapabilityTableMatchesVerifiedMatrix(t *testing.T) {
	// Exact §10.2a matrix (partitionBrowse is "partition data browse").
	cases := []struct {
		engine string
		want   engineCapabilities
	}{
		{"postgresql", engineCapabilities{Session: true, Locks: true, Monitor: true, Isolation: true, Comment: true, Check: true, PartitionBrowse: true, Databases: true, Grants: true, Users: true, Maintenance: true}},
		{"postgres", engineCapabilities{Session: true, Locks: true, Monitor: true, Isolation: true, Comment: true, Check: true, PartitionBrowse: true, Databases: true, Grants: true, Users: true, Maintenance: true}},
		{"mysql", engineCapabilities{Session: true, Locks: true, Monitor: true, Isolation: true, Comment: true, Check: true, PartitionBrowse: true, Databases: true, Grants: true, Users: true, Maintenance: true}},
		{"mariadb", engineCapabilities{Session: true, Locks: true, Monitor: true, Isolation: true, Comment: true, Check: true, PartitionBrowse: true, Databases: true, Grants: true, Users: true, Maintenance: true}},
		{"mssql", engineCapabilities{Session: true, Locks: true, Monitor: true, Isolation: true, Comment: true, Check: true, Databases: true, Grants: true, Users: true, Maintenance: true}},
		{"oracle", engineCapabilities{Session: true, Locks: true, Isolation: true, Comment: true, Check: true, Grants: true, Users: true, Maintenance: true}},
		{"dm", engineCapabilities{Session: true, Locks: true, Monitor: true, Isolation: true, Comment: true, Check: true, PartitionBrowse: true, Grants: true, Users: true, Maintenance: true}},
		{"clickhouse", engineCapabilities{Session: true}},
		{"trino", engineCapabilities{Session: true}},
		{"duckdb", engineCapabilities{Comment: true, Maintenance: true}},
		{"mongo", engineCapabilities{}},
		{"sqlite", engineCapabilities{Maintenance: true}},
		{"redis", engineCapabilities{}},
	}
	// Every registered engine (10 external + 2 builtin) must have a row in
	// the table, not rely on the unknown-engine zero value (stage 1 gate).
	for _, e := range externalEngines {
		if _, ok := engineCapabilityTable[normalizeKind(e.Env)]; !ok {
			t.Errorf("external engine %q has no capability row", e.Env)
		}
	}
	for _, k := range []string{builtInKind, builtInKVKind} {
		if _, ok := engineCapabilityTable[k]; !ok {
			t.Errorf("builtin engine %q has no capability row", k)
		}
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

func TestCapabilityTableFailsClosedForUnknownNames(t *testing.T) {
	for _, name := range []string{"", "unknown", "not-an-engine"} {
		got := capabilitiesFor(name)
		if got != (engineCapabilities{}) {
			t.Errorf("unknown engine %q got %+v, want no capabilities", name, got)
		}
	}
	if engineSupports("sqlite", capability("not-a-capability")) {
		t.Error("unknown capability name must fail closed")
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
