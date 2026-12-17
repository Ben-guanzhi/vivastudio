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

// TestSessionListExcludesServerBackgroundProcesses 钉住 2026-12-17 真机探针
// 查出的缺陷：PG 与 Oracle 的会话视图**同时列出服务器自己的后台进程**，
// 它们的用户/状态列本来就是 NULL，于是「会话」页被这些进程占满、显示成
// NULL 标记 ␀，而且对它们执行 kill 只会失败或更糟。
//
// 证据（真机，2026-12-17）：
//   - PG 16：pg_stat_activity 里 checkpointer / walwriter / autovacuum launcher
//     的 usename 与 state 均为 NULL；backend_type='client backend' 才是真实连接。
//   - Oracle Free 23：v$session 共 83 行，绝大多数 TYPE='BACKGROUND'、
//     USERNAME 为 NULL；TYPE='USER' 才是可 kill 的用户会话。
//
// 这条测试盯的是「过滤条件还在」，避免以后有人把 WHERE 子句顺手删掉。
func TestSessionListExcludesServerBackgroundProcesses(t *testing.T) {
	pg, ok := sessionListSQL("postgresql")
	if !ok {
		t.Fatal("postgresql: not supported")
	}
	if !strings.Contains(pg, "backend_type = 'client backend'") {
		t.Errorf("PG 会话查询没有排除服务端后台进程（会显示 ␀ 且不可 kill）：%s", pg)
	}
	// 后台进程的 usename/state 是 NULL：不 COALESCE 就会把 ␀ 显示给用户。
	if !strings.Contains(pg, "COALESCE(usename,") || !strings.Contains(pg, "COALESCE(state,") {
		t.Errorf("PG 会话查询没有为可能为 NULL 的列兜底：%s", pg)
	}

	ora, ok := sessionListSQL("oracle")
	if !ok {
		t.Fatal("oracle: not supported")
	}
	if !strings.Contains(ora, "TYPE = 'USER'") {
		t.Errorf("Oracle 会话查询没有排除后台会话（83 行里绝大多数是 BACKGROUND）：%s", ora)
	}
	if !strings.Contains(ora, "TO_CHAR(logon_time") {
		t.Errorf("Oracle 的 logon_time 应格式化为字符串，否则中文/英文区域设置下显示不一致：%s", ora)
	}
}

func TestSessionEngineSupported(t *testing.T) {
	// 2026-12-17：ClickHouse 与 Trino 经真机探测后接入（见 dialect-facts §7）。
	for _, kind := range []string{"mysql", "postgresql", "mssql", "oracle", "dm", "clickhouse", "trino"} {
		if !sessionEngineSupported(kind) {
			t.Errorf("%s: expected supported", kind)
		}
	}
	// SQLite 无会话；Redis 是 KV 无 SQL 会话；Mongo 与 DuckDB 也未接入。
	for _, kind := range []string{"sqlite", "redis", "mongo", "duckdb", "nosuch"} {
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
	check("clickhouse", 7) // query_id, user, address, currentDatabase(), state, query, ''
	check("trino", 7)      // query_id, user, source, '', state, query, created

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

// TestSessionListClickHouseAndTrino 钉住 2026-12-17 真机探测到的两处语义：
//   - ClickHouse 24.8：没有连接级会话，只有 system.processes 里正在跑的查询
//     （实测该表只有 1 行，就是探针自己那条）。
//   - Trino 476：system.runtime.queries 会列出**全部历史**（实测 52 行，含
//     FINISHED），不过滤 state 会话页就全是历史；source 列实测为 NULL。
func TestSessionListClickHouseAndTrino(t *testing.T) {
	ch, ok := sessionListSQL("clickhouse")
	if !ok {
		t.Fatal("clickhouse: not supported")
	}
	if !strings.Contains(ch, "system.processes") {
		t.Errorf("ClickHouse 会话视图应为 system.processes：%s", ch)
	}
	// elapsed 是秒数，被误当 Started 会显示成无意义的数字。
	if strings.Contains(ch, "elapsed") {
		t.Errorf("ClickHouse 不应把 elapsed 当作 Started：%s", ch)
	}

	tr, ok := sessionListSQL("trino")
	if !ok {
		t.Fatal("trino: not supported")
	}
	if !strings.Contains(tr, "system.runtime.queries") {
		t.Errorf("Trino 会话视图应为 system.runtime.queries：%s", tr)
	}
	if !strings.Contains(tr, "state <> 'FINISHED'") {
		t.Errorf("Trino 会话查询没有排除已结束的查询（会把历史当会话）：%s", tr)
	}
	if !strings.Contains(tr, "COALESCE(source,'-')") {
		t.Errorf("Trino 的 source 列需要 COALESCE 兜底：%s", tr)
	}
}

// TestKillSessionSQLClickHouseAndTrino 钉住真机接受的 kill 形状：
// ClickHouse 是 KILL QUERY WHERE query_id = '…'（对不存在 id 返回成功），
// Trino 是 CALL system.runtime.kill_query('…')（对不存在 id 报 Invalid id）。
func TestKillSessionSQLClickHouseAndTrino(t *testing.T) {
	ch, ok := killSessionSQL("clickhouse", sessionInfo{ID: "abc-123"})
	if !ok || ch != "KILL QUERY WHERE query_id = 'abc-123'" {
		t.Errorf("clickhouse kill = %q, ok=%v", ch, ok)
	}
	// query_id 来自服务器，仍要按字符串字面量转义（单引号双写）。
	ch, _ = killSessionSQL("clickhouse", sessionInfo{ID: "a'b"})
	if ch != "KILL QUERY WHERE query_id = 'a''b'" {
		t.Errorf("clickhouse kill 未转义单引号：%q", ch)
	}
	tr, ok := killSessionSQL("trino", sessionInfo{ID: "q-1"})
	if !ok || tr != "CALL system.runtime.kill_query('q-1')" {
		t.Errorf("trino kill = %q, ok=%v", tr, ok)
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
