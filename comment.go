package main

// comment.go — the object-comment editor's DDL.
//
// A comment is metadata about an object, and each engine stores it in its
// own way: PostgreSQL, Oracle and DM8 use COMMENT ON, MySQL keeps the table
// comment inside the table definition and the column comment on the column,
// and SQL Server keeps it in an extended property. SQLite has no concept at
// all.
//
// The statements are generated here without touching a database, so the UI
// can show exactly what would be sent — and an engine without the concept
// answers nothing at all rather than a statement that would fail.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// commentTarget is what the comment belongs to.
type commentTarget struct {
	// Kind is "table" or "column".
	Kind string
	// Schema and Name identify the object.
	Schema string
	Name   string
	// Column is the column's name (a column comment only).
	Column string
	// ColumnType is the column's declared type. MySQL's MODIFY needs it to
	// change just the comment without dropping the type.
	ColumnType string
}

// commentSupported reports whether the engine can store a comment at all,
// and for which kinds. A comment is metadata about a relational object, so a
// KV engine has none to store; SQLite cannot either, and MySQL keeps its
// comments inside the table definition (the designer's job, not this
// editor's — setCommentDDL says so).
func commentSupported(kind, target string) bool {
	if target != "table" && target != "column" {
		return false
	}
	return engineSupports(kind, capComment)
}

// setCommentDDL builds the statement that sets (or clears) one comment.
//
// An empty text clears the comment: the engines spell that as an empty
// string, not as NULL.
func setCommentDDL(target commentTarget, text, dialect string) (string, error) {
	if !commentSupported(dialect, target.Kind) {
		return "", fmt.Errorf("%s 不支持注释", engineLabel(dialect))
	}
	if strings.TrimSpace(target.Name) == "" {
		return "", fmt.Errorf("对象名为空")
	}
	if target.Kind == "column" && strings.TrimSpace(target.Column) == "" {
		return "", fmt.Errorf("列名为空")
	}
	literal := commentLiteral(text, dialect)
	engine := kernelKind(dialect)
	switch engine {
	case string(dbcore.KindMySQL):
		// Verified on a live MySQL 8.4: a table's comment is a one-line
		// ALTER that needs no table definition, and a column's comment is
		// ALTER ... MODIFY with the column's OWN type spelled out. The
		// client already has that type from the catalog; without it the
		// statement would silently change the column, so refuse instead
		// of guessing.
		// Quoted for the engine: a live 8.4 rejected
		// ALTER TABLE "mi1" COMMENT = '…' with ERROR 1064, because without
		// ANSI_QUOTES a double-quoted name is a string — so setting a table
		// comment on MySQL had never worked.
		table := sqlTable(target.Schema, target.Name, dialect)
		if target.Kind == "table" {
			return fmt.Sprintf("ALTER TABLE %s COMMENT = %s;", table, literal), nil
		}
		typ := strings.TrimSpace(target.ColumnType)
		if typ == "" {
			return "", fmt.Errorf("MySQL 的列注释需要列类型：请在目录里展开该表的列后再试")
		}
		return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s COMMENT %s;",
			table, sqlIdent(target.Column, dialect), typ, literal), nil
	case string(dbcore.KindPostgres), string(dbcore.KindOracle), string(dbcore.KindDM),
		string(dbcore.KindDuckDB):
		// DuckDB's COMMENT ON TABLE/COLUMN spelling is the same (probed
		// 2026-12-26 against a local file; read back through duckdb_tables()
		// and duckdb_columns()).
		kind := "TABLE"
		if target.Kind == "column" {
			kind = "COLUMN"
		}
		name := sqlTable(target.Schema, target.Name, dialect)
		if target.Kind == "column" {
			name += "." + sqlIdent(target.Column, dialect)
		}
		return fmt.Sprintf("COMMENT ON %s %s IS %s;", kind, name, literal), nil
	case string(dbcore.KindMSSQL):
		// SQL Server keeps it in an extended property: level 0 is the schema,
		// level 1 the object, and level 2 the column — but a TABLE property has
		// NO level 2 at all, and passing one makes the call fail. Verified on a
		// live SQL Server 2022 through the app's own connection.
		//
		// Two more things the live server settled:
		//   - the type names are bare inside N'...' (@level1type = N'TABLE'). The
		//     previous shape wrapped an already-quoted literal in another pair of
		//     quotes and emitted N''TABLE'', which the server reads as an empty
		//     string followed by a bare keyword: "Incorrect syntax near 'TABLE'".
		//     So a table comment on SQL Server had never been settable.
		//   - @value needs the N prefix. Without it the string is stored in the
		//     database's collation and Chinese text arrives as "???" — measured,
		//     with N'...' the same write round-trips intact.
		schema := target.Schema
		if schema == "" {
			schema = "dbo"
		}
		// commentLiteral already carries the quotes, so the N prefix goes in
		// front of them.
		stmt := "EXEC sp_addextendedproperty @name = N'MS_Description', @value = N" +
			literal + ", @level0type = N'SCHEMA', @level0name = " +
			sqlStringLiteral(schema) + ", @level1type = N'TABLE', @level1name = " +
			sqlStringLiteral(target.Name)
		if target.Kind == "column" {
			stmt += ", @level2type = N'COLUMN', @level2name = " + sqlStringLiteral(target.Column)
		}
		return stmt + ";", nil
	default:
		return "", fmt.Errorf("%s 不支持注释", engineLabel(dialect))
	}
}

// clearCommentDDL builds the statement that removes one comment.
//
// The engines spell the removal differently: PostgreSQL and Oracle take an
// empty string, SQL Server drops the extended property.
func clearCommentDDL(target commentTarget, dialect string) (string, error) {
	if !commentSupported(dialect, target.Kind) {
		return "", fmt.Errorf("%s 不支持注释", engineLabel(dialect))
	}
	engine := kernelKind(dialect)
	switch engine {
	case string(dbcore.KindMySQL):
		// Clearing is the same statement with an empty comment.
		return setCommentDDL(target, "", dialect)
	case string(dbcore.KindPostgres), string(dbcore.KindOracle), string(dbcore.KindDM),
		string(dbcore.KindDuckDB):
		kind := "TABLE"
		if target.Kind == "column" {
			kind = "COLUMN"
		}
		name := designerTableName(target.Schema, target.Name, dialect)
		if target.Kind == "column" {
			name += "." + designerIdent(target.Column, dialect)
		}
		return fmt.Sprintf("COMMENT ON %s %s IS '';", kind, name), nil
	case string(dbcore.KindMSSQL):
		schema := target.Schema
		if schema == "" {
			schema = "dbo"
		}
		// The mirror of setCommentDDL's SQL Server branch, including the two
		// shapes verified there: a bare type name inside N'...', and no level 2
		// unless the comment is on a column.
		stmt := "EXEC sp_dropextendedproperty @name = N'MS_Description', @level0type = N'SCHEMA', @level0name = " +
			sqlStringLiteral(schema) + ", @level1type = N'TABLE', @level1name = " +
			sqlStringLiteral(target.Name)
		if target.Kind == "column" {
			stmt += ", @level2type = N'COLUMN', @level2name = " + sqlStringLiteral(target.Column)
		}
		return stmt + ";", nil
	default:
		return "", fmt.Errorf("%s 不支持注释", engineLabel(dialect))
	}
}

// commentLiteral renders a comment's text as a SQL string literal: single quotes
// doubled on every engine, and a backslash doubled only where the engine reads it
// as an escape character.
//
// The backslash half was measured, not assumed. A live MySQL 8.4 stored the
// comment "订单表: it's \ tricky" as "订单表: it's  tricky" — the backslash-space
// pair was consumed as an escape, so the text the user typed is not the text the
// database holds. That is silent corruption of metadata, the same failure mode the
// grid's DML had before it moved to bound parameters. PostgreSQL, Oracle, DM8 and
// SQL Server all store a single backslash as written (each measured), so doubling
// for them would corrupt in the opposite direction.
func commentLiteral(text, dialect string) string {
	q := "'" + strings.ReplaceAll(text, "'", "''") + "'"
	if exportEscapesBackslash(dialect) {
		q = strings.ReplaceAll(q, `\`, `\\`)
	}
	return q
}

// sqlStringLiteral renders a plain identifier as a SQL string literal (the
// extended-property call takes names as strings).
func sqlStringLiteral(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
