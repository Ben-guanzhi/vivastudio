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
	switch kernelKind(kind) {
	case string(dbcore.KindPostgres), string(dbcore.KindMySQL),
		string(dbcore.KindMSSQL), string(dbcore.KindOracle), string(dbcore.KindDM):
		return true
	}
	return false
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
	literal := commentLiteral(text)
	engine := kernelKind(dialect)
	switch engine {
	case string(dbcore.KindMySQL):
		// Verified on a live MySQL 8.4: a table's comment is a one-line
		// ALTER that needs no table definition, and a column's comment is
		// ALTER ... MODIFY with the column's OWN type spelled out. The
		// client already has that type from the catalog; without it the
		// statement would silently change the column, so refuse instead
		// of guessing.
		table := designerTableName(target.Schema, target.Name)
		if target.Kind == "table" {
			return fmt.Sprintf("ALTER TABLE %s COMMENT = %s;", table, literal), nil
		}
		typ := strings.TrimSpace(target.ColumnType)
		if typ == "" {
			return "", fmt.Errorf("MySQL 的列注释需要列类型：请在目录里展开该表的列后再试")
		}
		return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s COMMENT %s;",
			table, designerIdent(target.Column), typ, literal), nil
	case string(dbcore.KindPostgres), string(dbcore.KindOracle), string(dbcore.KindDM):
		kind := "TABLE"
		if target.Kind == "column" {
			kind = "COLUMN"
		}
		name := designerTableName(target.Schema, target.Name)
		if target.Kind == "column" {
			name += "." + designerIdent(target.Column)
		}
		return fmt.Sprintf("COMMENT ON %s %s IS %s;", kind, name, literal), nil
	case string(dbcore.KindMSSQL):
		// SQL Server keeps it in an extended property: level 0 is the
		// schema, level 1 the object, level 2 the column.
		schema := target.Schema
		if schema == "" {
			schema = "dbo"
		}
		return fmt.Sprintf("EXEC sp_addextendedproperty @name = N'MS_Description', @value = %s, @level0type = N'SCHEMA', @level0name = %s, @level1type = N'%s', @level1name = %s, @level2type = N'%s', @level2name = %s;",
			literal, sqlStringLiteral(schema),
			sqlStringLiteral(strings.ToUpper(target.Kind)), sqlStringLiteral(target.Name),
			sqlStringLiteral(strings.ToUpper(target.Kind)), sqlStringLiteral(target.Column)), nil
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
	case string(dbcore.KindPostgres), string(dbcore.KindOracle), string(dbcore.KindDM):
		kind := "TABLE"
		if target.Kind == "column" {
			kind = "COLUMN"
		}
		name := designerTableName(target.Schema, target.Name)
		if target.Kind == "column" {
			name += "." + designerIdent(target.Column)
		}
		return fmt.Sprintf("COMMENT ON %s %s IS '';", kind, name), nil
	case string(dbcore.KindMSSQL):
		schema := target.Schema
		if schema == "" {
			schema = "dbo"
		}
		return fmt.Sprintf("EXEC sp_dropextendedproperty @name = N'MS_Description', @level0type = N'SCHEMA', @level0name = %s, @level1type = N'%s', @level1name = %s, @level2type = N'%s', @level2name = %s;",
			sqlStringLiteral(schema),
			sqlStringLiteral(strings.ToUpper(target.Kind)), sqlStringLiteral(target.Name),
			sqlStringLiteral(strings.ToUpper(target.Kind)), sqlStringLiteral(target.Column)), nil
	default:
		return "", fmt.Errorf("%s 不支持注释", engineLabel(dialect))
	}
}

// commentLiteral renders a comment's text as a SQL string literal: single
// quotes doubled, nothing else escaped.
func commentLiteral(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

// sqlStringLiteral renders a plain identifier as a SQL string literal (the
// extended-property call takes names as strings).
func sqlStringLiteral(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
