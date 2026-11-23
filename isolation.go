package main

// isolation.go — the transaction isolation level.
//
// The level is a property of the connection: it decides how strict the
// server is when a transaction reads rows another transaction is changing.
// Two places use it: the manual transaction's BEGIN (the kernel's TxMode
// carries it) and the session statement the engine needs for the
// connections that only honour a SET.

import (
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// isolationLevel is one level, in the kernel's own spelling (the level
// strings TxOptionsFromMode understands).
type isolationLevel struct {
	// ID is the kernel's spelling: read_uncommitted, read_committed,
	// repeatable_read, serializable, or "" for the engine's default.
	ID string
}

// isolationLevels are the levels the editor offers, in increasing strictness.
// The empty ID means "the engine's default": nothing is sent.
var isolationLevels = []isolationLevel{
	{ID: ""},
	{ID: "read_uncommitted"},
	{ID: "read_committed"},
	{ID: "repeatable_read"},
	{ID: "serializable"},
}

// isolationIDs lists the levels' IDs, for the select control.
func isolationIDs() []string {
	out := make([]string, len(isolationLevels))
	for i, l := range isolationLevels {
		out[i] = l.ID
	}
	return out
}

// isolationLabel names a level for the UI.
func isolationLabel(id string) string {
	switch id {
	case "":
		return tr("默认（引擎自带）")
	case "read_uncommitted":
		return tr("READ UNCOMMITTED（读未提交）")
	case "read_committed":
		return tr("READ COMMITTED（读已提交）")
	case "repeatable_read":
		return tr("REPEATABLE READ（可重复读）")
	case "serializable":
		return tr("SERIALIZABLE（可串行化）")
	}
	return id
}

// isolationIndex is the level's position in the list (for a select control).
func isolationIndex(id string) int {
	for i, l := range isolationLevels {
		if l.ID == id {
			return i
		}
	}
	return 0
}

// isolationSetSQL is the statement that sets the level for the session, per
// engine. It is empty when the engine has no such statement (SQLite), and
// also when the level is the engine's default.
//
// The engines differ: PostgreSQL and MySQL spell it SET SESSION ..., SQL
// Server SET TRANSACTION ISOLATION LEVEL ..., Oracle uses SET TRANSACTION
// ISOLATION LEVEL ... too.
func isolationSetSQL(level, dialect string) string {
	if strings.TrimSpace(level) == "" {
		return ""
	}
	spelling := isolationSQLSpelling(level)
	if spelling == "" {
		return ""
	}
	// An engine that cannot set a level gets no statement at all: the
	// caller must not send one it knows the server will reject.
	if !isolationSupported(dialect) {
		return ""
	}
	switch kernelKind(dialect) {
	case string(dbcore.KindMySQL):
		return "SET SESSION TRANSACTION ISOLATION LEVEL " + spelling + ";"
	case string(dbcore.KindPostgres):
		return "SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL " + spelling + ";"
	default:
		// SQL Server and Oracle both spell it the standard way.
		return "SET TRANSACTION ISOLATION LEVEL " + spelling + ";"
	}
}

// isolationSQLSpelling is the level as SQL spells it.
func isolationSQLSpelling(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "read_uncommitted":
		return "READ UNCOMMITTED"
	case "read_committed":
		return "READ COMMITTED"
	case "repeatable_read":
		return "REPEATABLE READ"
	case "serializable":
		return "SERIALIZABLE"
	default:
		return ""
	}
}

// isolationSupported reports whether the engine can set the level at all.
// SQLite cannot: its isolation is decided by the locking mode, not by a
// statement. A KV engine cannot either: it has no transactions to isolate,
// and offering the choice for Redis is a control that does nothing.
//
// The list is deliberately the engines this client has evidence for: an
// unlisted engine does not get a control that would fail at connect time.
func isolationSupported(dialect string) bool {
	switch kernelKind(dialect) {
	// DM8 was checked against a live 20241022 instance: the standard SET
	// TRANSACTION ISOLATION LEVEL statement is accepted, so its Oracle
	// compatibility covers this too.
	case string(dbcore.KindPostgres), string(dbcore.KindMySQL),
		string(dbcore.KindMSSQL), string(dbcore.KindOracle), string(dbcore.KindDM):
		return true
	}
	return false
}

// isolationNote explains what will happen for the engine, for the dialog's
// hint line.
func isolationNote(level, dialect string) string {
	if strings.TrimSpace(level) == "" {
		return tr("使用引擎默认隔离级别。")
	}
	if !isolationSupported(dialect) {
		// The dialog does not offer the choice to these engines at all, so
		// this line is the fallback for any other caller: it says the level
		// is not settable here, naming the common case.
		return tr("此引擎不支持设置隔离级别。")
	}
	if isolationSetSQL(level, dialect) == "" {
		return tr("该级别将在手动事务开始时生效。")
	}
	return tr("将执行：") + isolationSetSQL(level, dialect)
}
