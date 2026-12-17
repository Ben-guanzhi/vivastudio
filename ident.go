package main

// ident.go — the app's ONE rule for quoting an identifier for an engine.
//
// Every statement this client builds — executed writes, generated scripts, DDL
// previews, migration files — goes through sqlIdent/sqlTable. That matters
// because the rule is not cosmetic: getting it wrong makes the statement fail on
// the server, or (worse) succeed and do something else.
//
// Verified on live servers, each by running the quoted form:
//
//   - MySQL 8.4 / MariaDB — backticks. Without ANSI_QUOTES a double-quoted name
//     is a STRING literal, so ALTER TABLE "mi1" COMMENT = … and
//     CREATE UNIQUE INDEX "mi1_x" ON "mi1" ("grp") both died with ERROR 1064.
//     The app never sets ANSI_QUOTES, so this is the behaviour on every MySQL
//     connection it makes.
//   - SQL Server 2022 — brackets. go-mssqldb logs in with OptionFlags2 = fODBC,
//     and the session then reports QUOTED_IDENTIFIER = ON, so double quotes DO
//     work through this app's own connection (measured). Brackets are used
//     anyway: they are independent of that session option, which is what the
//     engine's own driver emits for identifiers (go-mssqldb quoter.go), and an
//     exported .sql file may be replayed through a client that leaves the option
//     off — sqlcmd's own default — where "order" is a syntax error.
//   - PostgreSQL 16, Oracle 23, DM8 20241022, SQLite, ClickHouse 24.8 — ANSI
//     double quotes, all measured to accept them for tables and columns.
//
// Quoting is unconditional. The alternative, quoting only names that look
// reserved, needs a complete reserved-word list and the app does not have one:
// complete.go was checked and lacks USER, DESC, ASC, RANGE, INTERVAL, DEFAULT
// and CHECK — all common column names. Quoting the catalog's own spelling cannot
// get that wrong, and it also preserves the case the engine actually stored.

import (
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// sqlIdent quotes one identifier for one dialect.
func sqlIdent(s, dialect string) string {
	switch kernelKind(dialect) {
	case string(dbcore.KindMySQL):
		return "`" + strings.ReplaceAll(s, "`", "``") + "`"
	case string(dbcore.KindMSSQL):
		return "[" + strings.ReplaceAll(s, "]", "]]") + "]"
	default:
		return dbcore.QuoteDoubleIdent(s)
	}
}

// sqlTable qualifies a table, quoting each part the way the engine spells names.
func sqlTable(schema, table, dialect string) string {
	if strings.TrimSpace(schema) != "" {
		return sqlIdent(schema, dialect) + "." + sqlIdent(table, dialect)
	}
	return sqlIdent(table, dialect)
}
