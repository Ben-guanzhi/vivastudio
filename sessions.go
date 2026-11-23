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
		return `SELECT pid, usename, COALESCE(client_addr::text,'-') AS host, COALESCE(datname,'-') AS datname, state, COALESCE(query,''), backend_start::text FROM pg_stat_activity WHERE pid <> pg_backend_pid()`, true
	case "mssql":
		return `SELECT session_id, login_name, COALESCE(host_name,'-') AS host_name, status, '' AS query, '' AS started FROM sys.dm_exec_sessions WHERE is_user_process = 1`, true
	case "oracle":
		return `SELECT sid, serial#, COALESCE(username,'-'), status, COALESCE(machine,'-'), '', logon_time FROM v$session`, true
	case "dm":
		// DM8 spells the view v$sessions (plural) — verified on a live
		// 20241022 instance. SESS_ID/SESS_SEQ play the role of Oracle's
		// sid/serial#, so the Oracle column mapping applies unchanged.
		return `SELECT SESS_ID, SESS_SEQ, COALESCE(USER_NAME,'-'), STATE, COALESCE(CLNT_HOST,'-'), COALESCE(SQL_TEXT,''), COALESCE(CREATE_TIME,'') FROM v$sessions`, true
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
	default:
		return "", false
	}
}

// sessionEngineSupported reports whether session management is available for
// the given engine kind.
func sessionEngineSupported(kind string) bool {
	_, ok := sessionListSQL(kind)
	return ok
}
