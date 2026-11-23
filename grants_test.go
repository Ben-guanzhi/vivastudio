package main

// grants_test.go — the privilege viewer's recipes and row mapping, pinned to
// the shapes a live DM8 and the standard dictionaries produce.

import (
	"strings"
	"testing"
)

func TestGrantsSQLForVerifiedEngines(t *testing.T) {
	sql, ok := grantsListSQL("dm", "SYSDBA", "Viva_Users")
	if !ok {
		t.Fatal("DM8 has no grants recipe")
	}
	// The dictionary keys are upper-cased and the name is a literal.
	if !strings.Contains(sql, "ALL_TAB_PRIVS") ||
		!strings.Contains(sql, "'VIVA_USERS'") {
		t.Fatalf("dm grants SQL = %q", sql)
	}
	// A quote in a table name stays a literal.
	sql, _ = grantsListSQL("dm", "", "evil'table")
	if !strings.Contains(sql, "'EVIL''TABLE'") {
		t.Fatalf("quote not escaped: %q", sql)
	}
	// Oracle rides the same ALL_TAB_PRIVS shape.
	sql, ok = grantsListSQL("oracle", "app", "users")
	if !ok || !strings.Contains(sql, "ALL_TAB_PRIVS") {
		t.Fatalf("oracle grants SQL = %q ok=%v", sql, ok)
	}
}

func TestGrantsSQLForStandardDictionaries(t *testing.T) {
	cases := map[string]string{
		"postgres": "role_table_grants",
		"mysql":    "TABLE_PRIVILEGES",
		"mssql":    "sys.database_permissions",
	}
	for kind, want := range cases {
		sql, ok := grantsListSQL(kind, "s", "t")
		if !ok || !strings.Contains(sql, want) {
			t.Errorf("%s grants SQL = %q, want it to use %s", kind, sql, want)
		}
	}
}

func TestGrantsUnsupportedEngines(t *testing.T) {
	for _, kind := range []string{"sqlite", "redis", "", "nosuch"} {
		if sql, ok := grantsListSQL(kind, "", ""); ok || sql != "" {
			t.Errorf("%s = (%q, %v), want empty", kind, sql, ok)
		}
	}
}

func TestGrantsColumnsMatchSelect(t *testing.T) {
	// Both recipe families produce the same six-column shape: grantee,
	// privilege, grantable, grantor, owner/schema, object.
	for _, kind := range []string{"dm", "oracle", "postgres", "mysql", "mssql"} {
		sql, ok := grantsListSQL(kind, "s", "t")
		if !ok {
			t.Fatalf("%s unsupported", kind)
		}
		// The SELECT list ends at " FROM ": count top-level commas before it
		// (COALESCE-style commas are inside parens, which the recipes avoid
		// in the SELECT list on purpose).
		head := sql
		if j := strings.Index(strings.ToUpper(sql), " FROM "); j >= 0 {
			head = sql[:j]
		}
		n := strings.Count(head, ",") + 1
		m := grantsColumns(kind)
		if m.Object >= n {
			t.Errorf("%s: Object index %d out of range for %d columns", kind, m.Object, n)
		}
		if m.Grantee != 0 || m.Privilege != 1 || m.Grantable != 2 {
			t.Errorf("%s: head mapping wrong: %+v", kind, m)
		}
	}
}

func TestMapGrantRowDefaults(t *testing.T) {
	row := mapGrantRow("dm", []string{"SYSDBA", "SELECT", "NO", "SYSDBA", "SYS", "users"})
	if row.Grantee != "SYSDBA" || row.Privilege != "SELECT" ||
		row.Grantable != "NO" || row.Owner != "SYS" || row.Object != "users" {
		t.Fatalf("grant row = %+v", row)
	}
	// A short row: dashes, no panic.
	row = mapGrantRow("dm", []string{"who"})
	if row.Grantee != "who" || row.Grantable != "-" || row.Owner != "-" {
		t.Fatalf("short row = %+v", row)
	}
	// An unknown engine: all dashes.
	row = mapGrantRow("nosuch", []string{"a", "b"})
	if row.Grantee != "-" || row.Privilege != "" {
		t.Fatalf("unknown engine row = %+v", row)
	}
}

func TestGrantsAndUsersSupported(t *testing.T) {
	for _, kind := range []string{"dm", "oracle", "postgres", "mysql", "mssql"} {
		if !grantsSupported(kind) || !usersSupported(kind) {
			t.Errorf("%s should support grants and users", kind)
		}
	}
	for _, kind := range []string{"sqlite", "redis", ""} {
		if grantsSupported(kind) || usersSupported(kind) {
			t.Errorf("%s should not support grants", kind)
		}
	}
}

func TestNormalizeGrantable(t *testing.T) {
	cases := map[string]string{
		"YES": "YES", "y": "YES", "W": "YES",
		"NO": "NO", "n": "NO", "": "-",
		"maybe": "-",
	}
	for in, want := range cases {
		if got := normalizeGrantable(in); got != want {
			t.Errorf("normalizeGrantable(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUsersListSQLPerEngine(t *testing.T) {
	cases := map[string]string{
		"dm": "ALL_USERS", "oracle": "ALL_USERS",
		"postgres": "pg_roles", "mysql": "mysql.user",
		"mssql": "sys.server_principals",
	}
	for kind, want := range cases {
		sql, ok := usersListSQL(kind)
		if !ok || !strings.Contains(sql, want) {
			t.Errorf("%s users SQL = %q, want %s", kind, sql, want)
		}
	}
}
