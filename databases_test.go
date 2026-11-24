package main

// databases_test.go — the database browser's pure logic: the per-engine
// SELECT, the row parsing, and the profile clone that opens one database as
// its own connection.

import (
	"strings"
	"testing"
)

func TestDatabaseListSQL(t *testing.T) {
	cases := map[string]string{
		"postgresql": "pg_database",
		"mysql":      "SCHEMATA",
		"mariadb":    "SCHEMATA", // MariaDB rides the MySQL wire driver
		"mssql":      "sys.databases",
	}
	for kind, want := range cases {
		sql, ok := databaseListSQL(kind)
		if !ok {
			t.Errorf("%s: no database list", kind)
			continue
		}
		if !strings.Contains(sql, want) {
			t.Errorf("%s: SQL %q does not query %q", kind, sql, want)
		}
		// The parse depends on the column order name, owner, extra.
		if !strings.Contains(strings.ToUpper(sql), "SELECT") {
			t.Errorf("%s: not a SELECT: %q", kind, sql)
		}
	}
}

func TestDatabaseListSQLUnsupported(t *testing.T) {
	// Oracle and DM8 present one database per instance; the document and
	// key-value engines have no such concept.
	for _, kind := range []string{"oracle", "dm", builtInKind, builtInKVKind} {
		if sql, ok := databaseListSQL(kind); ok {
			t.Errorf("%s: unexpected database list %q", kind, sql)
		}
		if note := databaseUnsupportedNote(kind); strings.TrimSpace(note) == "" {
			t.Errorf("%s: no explanation for the missing list", kind)
		}
	}
}

func TestParseDatabaseRows(t *testing.T) {
	rows := [][]string{
		{"app", "postgres", "UTF8"},
		{"analytics", "dw", ""},
		{"  spaced  ", "", ""},
		{"", "ignored", ""}, // no name: skipped
		{"short"},           // one cell: owner/extra stay empty
	}
	got := parseDatabaseRows(rows)
	// The nameless row is skipped; the other four are kept and trimmed.
	if len(got) != 4 {
		t.Fatalf("databases = %+v, want 4", got)
	}
	if got[0].Name != "app" || got[0].Owner != "postgres" || got[0].Extra != "UTF8" {
		t.Errorf("row 0 = %+v", got[0])
	}
	if got[1].Extra != "" {
		t.Errorf("row 1 extra = %q", got[1].Extra)
	}
	if got[2].Name != "spaced" {
		t.Errorf("a name should be trimmed: %+v", got[2])
	}
	if got[3].Name != "short" || got[3].Owner != "" || got[3].Extra != "" {
		t.Errorf("short row = %+v", got[3])
	}
}

func TestDatabaseProfileName(t *testing.T) {
	existing := []connProfile{{Name: "prod"}, {Name: "prod · analytics"}}
	// A fresh name is the source plus the database.
	if got := databaseProfileName("prod", "app", existing); got != "prod · app" {
		t.Fatalf("fresh name = %q", got)
	}
	// A taken name gets a counter, so two databases never collide.
	if got := databaseProfileName("prod", "analytics", existing); got != "prod · analytics (2)" {
		t.Fatalf("collision name = %q", got)
	}
	// And a second collision keeps incrementing.
	existing = append(existing, connProfile{Name: "prod · analytics (2)"})
	if got := databaseProfileName("prod", "analytics", existing); got != "prod · analytics (3)" {
		t.Fatalf("second collision = %q", got)
	}
}

func TestCloneProfileForDatabase(t *testing.T) {
	src := connProfile{
		Name: "prod", Kind: "postgresql", Host: "db.local", Port: 5432,
		User: "app", Database: "postgres", SSLMode: "verify-full",
		SSHEnabled: true, SSHHost: "bastion", ReadOnly: true,
	}
	clone := cloneProfileForDatabase(src, "analytics", nil)
	if clone.Name != "prod · analytics" {
		t.Fatalf("name = %q", clone.Name)
	}
	if clone.Database != "analytics" {
		t.Fatalf("database = %q", clone.Database)
	}
	// Everything else carries over: the clone is the same server, one
	// database over.
	if clone.Host != src.Host || clone.Port != src.Port || clone.User != src.User ||
		clone.Kind != src.Kind || clone.SSLMode != src.SSLMode ||
		!clone.SSHEnabled || clone.SSHHost != src.SSHHost || !clone.ReadOnly {
		t.Fatalf("clone lost settings: %+v", clone)
	}
	// The source is untouched.
	if src.Database != "postgres" || src.Name != "prod" {
		t.Fatalf("the source profile was mutated: %+v", src)
	}
}
