package main

// lockInfo is the unified representation of one lock/blocking row across
// engines. ID is the session identifier that can be terminated (PG pid,
// MySQL trx_mysql_thread_id, MSSQL session_id, Oracle sid). Granted is the
// textual "yes"/"no". Kind records which engine the row came from.
type lockInfo struct {
	ID       string
	User     string
	LockType string
	Mode     string
	Target   string
	Granted  string
	Query    string
	Kind     string
}

// lockListSQL returns the lock/blocking query for the given engine kind and
// whether the engine supports lock monitoring. The column order of each
// SELECT is the mapping contract consumed by lockColumns/mapLockRow.
func lockListSQL(kind string) (string, bool) {
	kind = kernelKind(kind)
	switch kind {
	case "postgres":
		return `SELECT l.pid, COALESCE(a.usename,'-'), l.locktype, l.mode, CASE WHEN l.granted THEN 'yes' ELSE 'no' END, COALESCE(l.relation::regclass::text,'-'), COALESCE(a.query,'') FROM pg_locks l LEFT JOIN pg_stat_activity a ON a.pid = l.pid ORDER BY l.granted, l.pid`, true
	case "mysql":
		// innodb_trx lists current transactions, i.e. lock holders; the ''
		// and '-' placeholders keep the column positions aligned with
		// lockColumnMap.
		return `SELECT trx_id, COALESCE(trx_mysql_thread_id,''), trx_state, '', '-', COALESCE(trx_tables_in_use,0), COALESCE(trx_query,'') FROM information_schema.innodb_trx`, true
	case "mssql":
		// Only requests that are waiting or blocked: the usual scope of a
		// lock monitor.
		return `SELECT session_id, COALESCE(login_name,'-'), wait_type, COALESCE(wait_resource,'-'), CASE WHEN blocking_session_id <> 0 THEN 'no' ELSE 'yes' END, COALESCE(wait_time,0), '' FROM sys.dm_exec_requests WHERE blocking_session_id <> 0 OR wait_type IS NOT NULL`, true
	case "oracle":
		return `SELECT sid, COALESCE(username,'-'), 'lock', COALESCE(lockwait,'-'), CASE WHEN blocking_session IS NOT NULL THEN 'no' ELSE 'yes' END, '-', '' FROM v$session WHERE blocking_session IS NOT NULL OR lockwait IS NOT NULL`, true
	case "dm":
		// DM8 exposes locks in v$lock (not v$locked_object, which is empty
		// on a live 20241022). BLOCKED=1 means the holder is blocking
		// another transaction. TRX_ID identifies the lock holder.
		return `SELECT TRX_ID, '-', LTYPE, LMODE, CASE WHEN BLOCKED = 1 THEN 'no' ELSE 'yes' END, COALESCE(TABLE_ID,'-'), '' FROM v$lock ORDER BY BLOCKED DESC, TRX_ID`, true
	default:
		// sqlite and unknown engines do not expose lock monitoring here.
		return "", false
	}
}

// lockColumnMap holds the index of each field within the row returned by
// lockListSQL for a given engine. A value of -1 means the field is not
// provided by that engine's query.
type lockColumnMap struct {
	ID       int
	User     int
	LockType int
	Mode     int
	Granted  int
	Target   int
	Query    int
}

// lockColumns returns the column-index mapping that strictly corresponds
// to the SELECT column order of lockListSQL for the same kind.
func lockColumns(kind string) lockColumnMap {
	switch kernelKind(kind) {
	case "postgres":
		// pid, usename, locktype, mode, granted, relation, query
		return lockColumnMap{ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6}
	case "mysql":
		// trx_id, trx_mysql_thread_id, trx_state, '', '-', trx_tables_in_use, trx_query.
		// Granted points at trx_id (numeric text): innodb_trx only lists
		// current transactions (= lock holders), so mapLockRow normalizes
		// any present value to "yes".
		return lockColumnMap{ID: 1, User: -1, LockType: 2, Mode: -1, Granted: 0, Target: 5, Query: 6}
	case "mssql":
		// session_id, login_name, wait_type, wait_resource, granted, wait_time, ''
		return lockColumnMap{ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6}
	case "oracle":
		// sid, username, 'lock', lockwait, granted, '-', ''
		return lockColumnMap{ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6}
	case "dm":
		// TRX_ID, '-', LTYPE, LMODE, granted, TABLE_ID, ''
		return lockColumnMap{ID: 0, User: 1, LockType: 2, Mode: 3, Granted: 4, Target: 5, Query: 6}
	default:
		return lockColumnMap{ID: -1, User: -1, LockType: -1, Mode: -1, Granted: -1, Target: -1, Query: -1}
	}
}

// mapLockRow assembles a lockInfo from a raw row according to the engine's
// column mapping (lockColumns(kind); the columns slice holds the column names
// of the query and is not used for positional lookup). Fields whose index is
// -1 or out of range default to "-" except Query, which stays empty. For
// mysql the Granted index points at numeric text and is normalized to "yes".
func mapLockRow(kind string, columns []string, row []string) lockInfo {
	info := lockInfo{Kind: kind}
	m := lockColumns(kind)

	info.ID = firstNonEmpty(pick(row, m.ID), "-")
	info.User = firstNonEmpty(pick(row, m.User), "-")
	info.LockType = firstNonEmpty(pick(row, m.LockType), "-")
	info.Mode = firstNonEmpty(pick(row, m.Mode), "-")
	info.Target = firstNonEmpty(pick(row, m.Target), "-")
	info.Query = pick(row, m.Query)

	switch granted := pick(row, m.Granted); {
	case m.Granted < 0 || granted == "":
		info.Granted = "-"
	case kind == "mysql":
		info.Granted = "yes"
	default:
		info.Granted = granted
	}
	return info
}

// Ending the session that holds a lock reuses the session-management kill
// SQL from sessions.go instead of duplicating it:
//
//	sql, ok := killSessionSQL(kind, sessionInfo{ID: info.ID, Kind: kind})
//
// lockInfo.ID carries exactly the identifier killSessionSQL expects for the
// engine (PG pid, MySQL trx_mysql_thread_id, MSSQL session_id, Oracle sid).

// lockEngineSupported reports whether lock monitoring is available for the
// given engine kind. The answer comes from the declarative capability table;
// lockListSQL remains the per-engine SQL/map contract.
func lockEngineSupported(kind string) bool {
	return engineSupports(kind, capLocks)
}
