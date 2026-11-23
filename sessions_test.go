package main

import (
	"strings"
	"testing"
)

func TestSessionListSQLSupportedEngines(t *testing.T) {
	cases := []struct {
		kind    string
		wantOK  bool
		mustUse []string // substrings that must appear in the SQL
	}{
		{
			kind:    "mysql",
			wantOK:  true,
			mustUse: []string{"information_schema.processlist", "CONNECTION_ID()"},
		},
		{
			kind:    "postgresql",
			wantOK:  true,
			mustUse: []string{"pg_stat_activity", "pg_backend_pid()"},
		},
		{
			kind:    "mssql",
			wantOK:  true,
			mustUse: []string{"sys.dm_exec_sessions", "is_user_process"},
		},
		{
			kind:    "oracle",
			wantOK:  true,
			mustUse: []string{"v$session", "serial#", "logon_time"},
		},
		{
			kind:    "dm",
			wantOK:  true,
			mustUse: []string{"v$sessions", "SESS_ID", "SESS_SEQ"},
		},
		{kind: "sqlite", wantOK: false},
		{kind: "unknown", wantOK: false},
		{kind: "", wantOK: false},
	}

	for _, tc := range cases {
		sql, ok := sessionListSQL(tc.kind)
		if ok != tc.wantOK {
			t.Errorf("%s: ok = %v, want %v", tc.kind, ok, tc.wantOK)
		}
		if !tc.wantOK {
			if sql != "" {
				t.Errorf("%s: unsupported engine returned non-empty SQL %q", tc.kind, sql)
			}
			continue
		}
		if strings.TrimSpace(sql) == "" {
			t.Errorf("%s: supported engine returned empty SQL", tc.kind)
		}
		for _, frag := range tc.mustUse {
			if !strings.Contains(sql, frag) {
				t.Errorf("%s: SQL %q missing expected fragment %q", tc.kind, sql, frag)
			}
		}
	}
}

func TestSessionEngineSupported(t *testing.T) {
	for _, kind := range []string{"mysql", "postgresql", "mssql", "oracle", "dm"} {
		if !sessionEngineSupported(kind) {
			t.Errorf("%s: expected supported", kind)
		}
	}
	for _, kind := range []string{"sqlite", "nosuch"} {
		if sessionEngineSupported(kind) {
			t.Errorf("%s: expected unsupported", kind)
		}
	}
}

func TestSessionColumnsMatchSQL(t *testing.T) {
	// The column counts declared in sessionColumns must match the number of
	// SELECT expressions in the corresponding SQL (for mapped indices).
	check := func(kind string, sqlColCount int) {
		t.Helper()
		m := sessionColumns(kind)
		for name, idx := range map[string]int{
			"ID": m.ID, "ID2": m.ID2, "User": m.User, "Host": m.Host,
			"DB": m.DB, "State": m.State, "Query": m.Query, "Started": m.Started,
		} {
			if idx != -1 && idx >= sqlColCount {
				t.Errorf("%s: column %s index %d out of range (SQL has %d columns)", kind, name, idx, sqlColCount)
			}
		}
		if m.ID2 != -1 && m.ID == -1 {
			t.Errorf("%s: ID2 set but ID is -1", kind)
		}
	}
	// Column counts match the SELECT lists in sessionListSQL.
	check("mysql", 8)      // Id, User, Host, DB, State, Query, Started, Time
	check("postgresql", 7) // pid, usename, host, datname, state, query, backend_start
	check("mssql", 6)      // session_id, login_name, host_name, status, query, started
	check("oracle", 7)     // sid, serial#, username, status, machine, '', logon_time
	check("dm", 7)         // SESS_ID, SESS_SEQ, USER_NAME, STATE, CLNT_HOST, SQL_TEXT, CREATE_TIME

	// Oracle synthesizes the ID from sid,serial#.
	if m := sessionColumns("oracle"); m.ID != 0 || m.ID2 != 1 {
		t.Errorf("oracle: ID/ID2 = %d/%d, want 0/1", m.ID, m.ID2)
	}
	// DM8 maps SESS_ID directly (SP_CLOSE_SESSION needs only the session id).
	if m := sessionColumns("dm"); m.ID != 0 || m.ID2 != -1 {
		t.Errorf("dm: ID/ID2 = %d/%d, want 0/-1", m.ID, m.ID2)
	}
	// Truly unknown engine: all -1.
	if m := sessionColumns("nosuch"); m.ID != -1 || m.User != -1 || m.Query != -1 {
		t.Errorf("nosuch: expected all -1, got %+v", m)
	}
}

func TestMapSessionRowMySQL(t *testing.T) {
	cols := sessionColumns("mysql")
	row := []string{"42", "root", "10.0.0.5:53100", "viva", "Query", "SELECT 1", "", "120"}
	info := mapSessionRow("mysql", nil, row)
	want := sessionInfo{ID: "42", User: "root", Host: "10.0.0.5:53100", DB: "viva", State: "Query", Query: "SELECT 1", Started: "", Kind: "mysql"}
	if info != want {
		t.Errorf("mysql mapping:\n got %+v\nwant %+v", info, want)
	}
	_ = cols
}

func TestMapSessionRowPostgreSQL(t *testing.T) {
	row := []string{"1234", "alice", "192.168.1.9", "appdb", "active", "DELETE FROM t", "2026-11-22 08:00:00"}
	info := mapSessionRow("postgresql", nil, row)
	want := sessionInfo{ID: "1234", User: "alice", Host: "192.168.1.9", DB: "appdb", State: "active", Query: "DELETE FROM t", Started: "2026-11-22 08:00:00", Kind: "postgresql"}
	if info != want {
		t.Errorf("pg mapping:\n got %+v\nwant %+v", info, want)
	}
	// Empty query -> empty Query field, others still filled.
	row[5] = ""
	if info := mapSessionRow("postgresql", nil, row); info.Query != "" {
		t.Errorf("pg empty query: got %q, want empty", info.Query)
	}
}

func TestMapSessionRowOracleSynthesizesID(t *testing.T) {
	row := []string{"37", "9182", "SCOTT", "ACTIVE", "WORKSTATION1", "", "2026-11-22 07:30:00"}
	info := mapSessionRow("oracle", nil, row)
	if info.ID != "37,9182" {
		t.Errorf("oracle ID: got %q, want %q", info.ID, "37,9182")
	}
	if info.User != "SCOTT" || info.State != "ACTIVE" || info.Host != "WORKSTATION1" {
		t.Errorf("oracle fields: %+v", info)
	}
	if info.DB != "-" {
		t.Errorf("oracle DB (no column): got %q, want %q", info.DB, "-")
	}
	if info.Query != "" || info.Started != "2026-11-22 07:30:00" {
		t.Errorf("oracle Query/Started: got %q/%q", info.Query, info.Started)
	}
	if info.Kind != "oracle" {
		t.Errorf("oracle Kind: got %q", info.Kind)
	}
}

func TestMapSessionRowOutOfBoundsSafe(t *testing.T) {
	// Row far shorter than the declared indices: no panic, defaults applied.
	info := mapSessionRow("mysql", nil, []string{"7"})
	if info.ID != "7" {
		t.Errorf("short row ID: got %q, want 7", info.ID)
	}
	if info.User != "-" || info.Host != "-" || info.DB != "-" || info.State != "-" {
		t.Errorf("short row defaults: %+v", info)
	}
	if info.Query != "" || info.Started != "" {
		t.Errorf("short row Query/Started should be empty: %+v", info)
	}
	// Fully empty row.
	info = mapSessionRow("postgresql", nil, nil)
	if info.ID != "-" || info.User != "-" {
		t.Errorf("empty row defaults: %+v", info)
	}
	// Truly unknown engine: all indices -1, everything defaults.
	info = mapSessionRow("nosuch", nil, []string{"a", "b"})
	if info != (sessionInfo{ID: "-", User: "-", Host: "-", DB: "-", State: "-", Kind: "nosuch"}) {
		t.Errorf("unknown engine defaults: %+v", info)
	}
}

func TestKillSessionSQL(t *testing.T) {
	oracle := sessionInfo{ID: "37,9182", Kind: "oracle"}
	cases := []struct {
		kind string
		s    sessionInfo
		want string
		ok   bool
	}{
		{"mysql", sessionInfo{ID: "42"}, "KILL 42", true},
		{"mssql", sessionInfo{ID: "77"}, "KILL 77", true},
		{"postgresql", sessionInfo{ID: "1234"}, "SELECT pg_terminate_backend(1234)", true},
		{"oracle", oracle, "ALTER SYSTEM KILL SESSION '37,9182'", true},
		{"dm", sessionInfo{ID: "1"}, "CALL SP_CLOSE_SESSION(1)", true},
		{"sqlite", sessionInfo{ID: "1"}, "", false},
		{"unknown", sessionInfo{ID: "1"}, "", false},
	}
	for _, tc := range cases {
		got, ok := killSessionSQL(tc.kind, tc.s)
		if ok != tc.ok {
			t.Errorf("%s: ok = %v, want %v", tc.kind, ok, tc.ok)
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.kind, got, tc.want)
		}
	}
}
