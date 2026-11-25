package main

// conndb_test.go — one connection reaches every database on the server.
// Switching databases reconnects the SAME profile instead of cloning it, so
// the list does not grow a duplicate entry per database visited.

import (
	"strings"
	"testing"
)

func TestConnDatabasesCacheStartsEmpty(t *testing.T) {
	m := newTestModel(t)
	if got := m.databasesFor("nope"); got != nil {
		t.Fatalf("an unknown connection returned %v", got)
	}
}

func TestSetConnDatabasesMarksLoaded(t *testing.T) {
	m := newTestModel(t)
	m.setConnDatabases("c1", []string{"a", "b"}, "")
	if got := m.databasesFor("c1"); len(got) != 2 {
		t.Fatalf("databases = %v", got)
	}
	if !m.connDBs["c1"].Loaded {
		t.Fatal("the list is not marked loaded; the tree would re-ask forever")
	}
}

func TestSetConnDatabasesRecordsTheReason(t *testing.T) {
	m := newTestModel(t)
	// An engine with one database per instance reports a reason, not silence:
	// an empty node with no explanation looks like a bug.
	m.setConnDatabases("c1", nil, "该引擎没有数据库列表")
	if m.connDBs["c1"].Err == "" {
		t.Fatal("the unsupported reason was dropped")
	}
}

func TestUseConnDatabaseSwitchesInPlace(t *testing.T) {
	m := newTestModel(t)
	m.profiles = []connProfile{{Name: "prod", Kind: "postgres", Host: "h", Port: 5432, Database: "one"}}
	m.useConnDatabase("prod", "two")
	// The profile count must not change: switching databases is not cloning.
	if len(m.profiles) != 1 {
		t.Fatalf("switching added a profile: %d", len(m.profiles))
	}
	if m.profiles[0].Database != "two" {
		t.Fatalf("database = %q", m.profiles[0].Database)
	}
}

func TestUseConnDatabaseIgnoresSameDatabase(t *testing.T) {
	m := newTestModel(t)
	m.profiles = []connProfile{{Name: "prod", Kind: "postgres", Database: "one"}}
	// Re-selecting the current database must not reconnect: that would drop
	// the user's session for nothing.
	m.conns["prod"] = nil
	m.useConnDatabase("prod", "ONE")
	if len(m.profiles) != 1 {
		t.Fatal("a no-op switch disturbed the profile list")
	}
}

func TestDatabaseSupportedKinds(t *testing.T) {
	for _, kind := range []string{"postgres", "mysql", "mssql"} {
		if !databaseSupported(kind) {
			t.Errorf("%s should offer a database list", kind)
		}
	}
	for _, kind := range []string{"oracle", "dm"} {
		if databaseSupported(kind) {
			t.Errorf("%s has one database per instance and must not offer a list", kind)
		}
	}
}

func TestConnDatabasesUnsupportedNote(t *testing.T) {
	note := databaseUnsupportedNote("oracle")
	if !strings.Contains(note, "schema") && !strings.Contains(note, "一个数据库") {
		t.Fatalf("note = %q", note)
	}
}
