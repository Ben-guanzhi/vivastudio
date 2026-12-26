package main

import "fmt"

// sessionInfo is the unified representation of one server session across
// engines. Kind records which engine the row came from (used to build the
// kill SQL). ID/Started are strings for display purposes.
type sessionInfo struct {
	ID      string
	User    string
	Host    string
	DB      string
	State   string
	Query   string
	Started string
	Kind    string
}

// sessionListSQL returns the session-list query for the given engine kind and
// whether the engine supports session management. The column order of each
// SELECT is the mapping contract consumed by sessionColumns/mapSessionRow.
func sessionListSQL(kind string) (string, bool) {
	kind = kernelKind(kind)
	switch kind {
	case "mysql":
		return `SELECT Id, User, Host, COALESCE(db,'') AS DB, Command AS State, COALESCE(Info,'') AS Query, '' AS Started, Time FROM information_schema.processlist WHERE Id <> CONNECTION_ID()`, true
	case "postgres":
		// 2026-12-17 真机（PG 16）实测：pg_stat_activity 同时列出 PG 自己的后台
		// 进程（checkpointer / walwriter / autovacuum launcher …），它们的
		// usename 与 state 本来就是 NULL。原查询全量返回，于是「会话」页被
		// 5 个后台进程占满、用户列与状态列显示成 NULL 标记 ␀ —— 那不是用户
		// 会话，也不该冒充成一条可用 kill 的会话。
		// backend_type = 'client backend' 是唯一代表「真实客户端连接」的取值
		// （实测该列的其余取值为 PG 内部进程）；COALESCE 让仍可能为 NULL 的
		// 列落到 '-'，与其它引擎的占位符一致。
		return `SELECT pid, COALESCE(usename,'-'), COALESCE(client_addr::text,'-') AS host, COALESCE(datname,'-') AS datname, COALESCE(state,'-'), COALESCE(query,''), COALESCE(backend_start::text,'') FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND backend_type = 'client backend'`, true
	case "mssql":
		return `SELECT session_id, login_name, COALESCE(host_name,'-') AS host_name, status, '' AS query, '' AS started FROM sys.dm_exec_sessions WHERE is_user_process = 1`, true
	case "oracle":
		// 2026-12-17 真机（Oracle Free 23）实测：v$session 有 83 行，绝大多数是
		// Oracle 自己的后台会话（USERNAME 为 NULL、TYPE='BACKGROUND'）。
		// 原查询把它们全列出来，用户名显示成 ␀，而对这些会话发
		// ALTER SYSTEM KILL SESSION 只会失败或更糟。TYPE='USER' 才是可
		// kill 的用户会话（实测同库里用户会话只有个位数）。
		return `SELECT sid, serial#, COALESCE(username,'-'), status, COALESCE(machine,'-'), '', TO_CHAR(logon_time,'YYYY-MM-DD HH24:MI:SS') FROM v$session WHERE TYPE = 'USER'`, true
	case "dm":
		// DM8 spells the view v$sessions (plural) — verified on a live
		// 20241022 instance. SESS_ID/SESS_SEQ play the role of Oracle's
		// sid/serial#, so the Oracle column mapping applies unchanged.
		return `SELECT SESS_ID, SESS_SEQ, COALESCE(USER_NAME,'-'), STATE, COALESCE(CLNT_HOST,'-'), COALESCE(SQL_TEXT,''), COALESCE(CREATE_TIME,'') FROM v$sessions`, true
	case "clickhouse":
		// 2026-12-17 真机（ClickHouse 24.8.14.39）实测：session 概念不存在，
		// 但 system.processes 里每条正在执行的查询是一行（query_id 唯一），
		// 这就是 ClickHouse 意义上的「会话」——它没有连接级的空闲会话，
		// 只有正在跑的查询。elapsed 单位是秒，转成 Started 会误导，
		// 所以 Started 列留空，状态由 is_cancelled 体现。
		// address 形如 172.17.0.1:端口，直接作为 Host 显示。
		return `SELECT query_id, COALESCE(user,'-'), COALESCE(address,'-'), currentDatabase(), CASE WHEN is_cancelled THEN 'cancelled' ELSE 'running' END, COALESCE(query,''), '' FROM system.processes`, true
	case "trino":
		// 2026-12-17 真机（Trino 476）实测：system.runtime.queries 列出**全部**
		// 查询（含 FINISHED，实测 52 行），必须按 state 过滤才是「正在跑」，
		// 否则面板里全是历史。Trino 没有连接级会话，kill 的单位是 query_id。
		// source 列实测为 NULL（又是 ␀ 的来源），故 COALESCE。
		return `SELECT query_id, COALESCE("user",'-'), COALESCE(source,'-'), '', state, COALESCE(query,''), COALESCE(TO_ISO8601(created),'') FROM system.runtime.queries WHERE state <> 'FINISHED' AND state <> 'FAILED'`, true
	default:
		// sqlite and unknown engines do not expose session lists here.
		return "", false
	}
}

// sessionColumnMap holds the index of each field within the row returned by
// sessionListSQL for a given engine. A value of -1 means the field is not
// provided by that engine's query.
type sessionColumnMap struct {
	ID      int
	ID2     int // second ID component (oracle serial#); -1 when unused
	User    int
	Host    int
	DB      int
	State   int
	Query   int
	Started int
}

// sessionColumns returns the column-index mapping that strictly corresponds
// to the SELECT column order of sessionListSQL for the same kind.
func sessionColumns(kind string) sessionColumnMap {
	switch kernelKind(kind) {
	case "mysql":
		// Id, User, Host, DB, State(Command), Query(Info), Started(''), Time
		return sessionColumnMap{ID: 0, ID2: -1, User: 1, Host: 2, DB: 3, State: 4, Query: 5, Started: 6}
	case "postgres":
		// pid, usename, host, datname, state, query, backend_start
		return sessionColumnMap{ID: 0, ID2: -1, User: 1, Host: 2, DB: 3, State: 4, Query: 5, Started: 6}
	case "mssql":
		// session_id, login_name, host_name, status, query(''), started('')
		return sessionColumnMap{ID: 0, ID2: -1, User: 1, Host: 2, DB: -1, State: 3, Query: 4, Started: 5}
	case "oracle":
		// sid, serial#, username, status, machine, '', logon_time
		return sessionColumnMap{ID: 0, ID2: 1, User: 2, Host: 4, DB: -1, State: 3, Query: 5, Started: 6}
	case "dm":
		// SESS_ID, SESS_SEQ, USER_NAME, STATE, CLNT_HOST, SQL_TEXT, CREATE_TIME.
		// Only SESS_ID is needed to close a session, so SESS_SEQ stays unmapped.
		return sessionColumnMap{ID: 0, ID2: -1, User: 2, Host: 4, DB: -1, State: 3, Query: 5, Started: 6}
	case "clickhouse":
		// query_id, user, address, database, state, query, ''
		return sessionColumnMap{ID: 0, ID2: -1, User: 1, Host: 2, DB: 3, State: 4, Query: 5, Started: 6}
	case "trino":
		// query_id, user, source, '', state, query, created
		return sessionColumnMap{ID: 0, ID2: -1, User: 1, Host: 2, DB: -1, State: 4, Query: 5, Started: 6}
	default:
		return sessionColumnMap{ID: -1, ID2: -1, User: -1, Host: -1, DB: -1, State: -1, Query: -1, Started: -1}
	}
}

// pick returns the row value at index i. Out-of-range rows and unknown engines
// (index -1) yield the empty string; the caller decides the placeholder.
func pick(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return row[i]
}

// mapSessionRow assembles a sessionInfo from a raw row according to the
// engine's column mapping (sessionColumns(kind); the columns slice holds the
// column names of the query and is not used for positional lookup).
// Fields whose index is -1 or out of range default
// to "-" except Query and Started, which stay empty. When ID2 is set (oracle)
// the ID is synthesized as "<id>,<id2>" (e.g. "sid,serial#").
func mapSessionRow(kind string, columns []string, row []string) sessionInfo {
	info := sessionInfo{Kind: kind}
	m := sessionColumns(kind)

	id := pick(row, m.ID)
	if m.ID2 >= 0 {
		id = fmt.Sprintf("%s,%s", id, pick(row, m.ID2))
	}
	info.ID = firstNonEmpty(id, "-")
	info.User = firstNonEmpty(pick(row, m.User), "-")
	info.Host = firstNonEmpty(pick(row, m.Host), "-")
	info.DB = firstNonEmpty(pick(row, m.DB), "-")
	info.State = firstNonEmpty(pick(row, m.State), "-")
	info.Query = pick(row, m.Query)
	info.Started = pick(row, m.Started)
	return info
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// killSessionSQL returns the statement that terminates the given session on
// the engine it came from, and whether the engine supports killing sessions.
func killSessionSQL(kind string, s sessionInfo) (string, bool) {
	switch kernelKind(kind) {
	case "mysql", "mssql":
		return "KILL " + s.ID, true
	case "postgres":
		return "SELECT pg_terminate_backend(" + s.ID + ")", true
	case "oracle":
		// s.ID is already in "sid,serial#" form.
		return "ALTER SYSTEM KILL SESSION '" + s.ID + "'", true
	case "dm":
		// DM8's system procedure closes a session by SESS_ID. Verified on a
		// live 20241022 instance: the CALL form is valid (ALTER SYSTEM KILL
		// SESSION is not DM syntax).
		return "CALL SP_CLOSE_SESSION(" + s.ID + ")", true
	case "clickhouse":
		// 2026-12-17 真机（24.8）实测：KILL QUERY WHERE query_id = '…' 被接受，
		// 对不存在的 id 返回成功（0 行）而不是报错。SYNC 形式同样被接受，
		// 这里不用它：KILL 应当异步返回，界面不该为别人的查询阻塞。
		return "KILL QUERY WHERE query_id = " + sqlStringLiteral(s.ID), true
	case "trino":
		// 2026-12-17 真机（476）实测：CALL system.runtime.kill_query('…') 被
		// 接受，对不存在的 id 报 "Invalid id"（语法对、目标不存在）。
		return "CALL system.runtime.kill_query(" + sqlStringLiteral(s.ID) + ")", true
	default:
		return "", false
	}
}

// sessionEngineSupported reports whether session management is available for
// the given engine kind. The answer comes from the declarative capability
// table; sessionListSQL remains the per-engine SQL/map contract.
func sessionEngineSupported(kind string) bool {
	return engineSupports(kind, capSession)
}
