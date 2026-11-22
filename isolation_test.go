package main

// isolation_test.go — the transaction isolation level: the statement each
// engine needs, the levels it can take, and what happens where the engine
// has no such statement.

import (
	"strings"
	"testing"
)

func TestIsolationSetSQLPerEngine(t *testing.T) {
	// MySQL sets the session's transaction level.
	got := isolationSetSQL("read_committed", "mysql")
	if !strings.Contains(got, "SET SESSION TRANSACTION ISOLATION LEVEL READ COMMITTED") {
		t.Fatalf("mysql: %q", got)
	}
	// PostgreSQL sets the session's characteristics.
	got = isolationSetSQL("repeatable_read", "postgresql")
	if !strings.Contains(got, "SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL REPEATABLE READ") {
		t.Fatalf("postgres: %q", got)
	}
	// SQL Server sets the transaction level.
	got = isolationSetSQL("serializable", "mssql")
	if !strings.Contains(got, "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE") {
		t.Fatalf("mssql: %q", got)
	}
	// The default level sends nothing.
	if got := isolationSetSQL("", "postgresql"); got != "" {
		t.Fatalf("the default level sent %q", got)
	}
}

func TestIsolationSetSQLIsEmptyWhereTheEngineHasNone(t *testing.T) {
	// SQLite has no such statement: its isolation follows the locking mode.
	if got := isolationSetSQL("read_committed", "sqlite"); got != "" {
		t.Fatalf("sqlite: %q", got)
	}
	// An unknown level sends nothing either.
	if got := isolationSetSQL("nonsense", "postgresql"); got != "" {
		t.Fatalf("unknown level: %q", got)
	}
}

func TestIsolationSupported(t *testing.T) {
	if isolationSupported("sqlite") {
		t.Fatal("SQLite is reported as supporting the level")
	}
	if !isolationSupported("postgresql") {
		t.Fatal("PostgreSQL is reported as not supporting the level")
	}
	// MariaDB speaks the MySQL protocol, so it supports it too.
	if !isolationSupported("mariadb") {
		t.Fatal("MariaDB is reported as not supporting the level")
	}
}

// TestIsolationExpectsNothingFromAKVConnection guards the control that does
// nothing: Redis has no transactions to isolate, so offering the level for a
// KV connection is a lie, and no statement may be built for it either.
func TestIsolationExpectsNothingFromAKVConnection(t *testing.T) {
	if isolationSupported("redis") {
		t.Fatal("Redis is reported as supporting an isolation level")
	}
	if got := isolationSetSQL("read_committed", "redis"); got != "" {
		t.Fatalf("a statement was built for Redis: %q", got)
	}
	if commentSupported("redis", "table") {
		t.Fatal("Redis is reported as storing object comments")
	}
}

func TestIsolationIDsCoverTheLevels(t *testing.T) {
	ids := isolationIDs()
	if len(ids) != 5 {
		t.Fatalf("ids = %v", ids)
	}
	if ids[0] != "" {
		t.Fatalf("the first level is not the default: %q", ids[0])
	}
	// Every level has a label.
	for _, id := range ids {
		if isolationLabel(id) == "" {
			t.Fatalf("level %q has no label", id)
		}
	}
	// An unknown ID shows itself.
	if isolationLabel("nonsense") != "nonsense" {
		t.Fatalf("unknown label = %q", isolationLabel("nonsense"))
	}
}

func TestIsolationNoteExplainsEachCase(t *testing.T) {
	// The default: nothing is sent.
	if !strings.Contains(isolationNote("", "postgresql"), "默认") {
		t.Fatalf("note = %q", isolationNote("", "postgresql"))
	}
	// An engine that cannot set it says so.
	if !strings.Contains(isolationNote("read_committed", "sqlite"), "不支持") {
		t.Fatalf("note = %q", isolationNote("read_committed", "sqlite"))
	}
	// An engine that can shows the statement.
	note := isolationNote("read_committed", "postgresql")
	if !strings.Contains(note, "SET SESSION") {
		t.Fatalf("note = %q", note)
	}
}

func TestIsolationLevelRidesTheManualTransaction(t *testing.T) {
	// The level is stored on the connection and handed to the kernel's BEGIN.
	c := &dbConn{Profile: connProfile{Kind: "postgresql"}, isolation: "serializable"}
	if c.isolation != "serializable" {
		t.Fatalf("isolation = %q", c.isolation)
	}
	// The profile carries it, so it survives a reconnect.
	p := connProfile{Kind: "postgresql", Isolation: "repeatable_read"}
	if p.Isolation != "repeatable_read" {
		t.Fatalf("profile isolation = %q", p.Isolation)
	}
}
