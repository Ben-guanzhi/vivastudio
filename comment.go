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
}

// commentSupported reports whether the engine can store a comment at all,
// and for which kinds. SQLite cannot; the others can, for tables and
// columns alike (MySQL's column comment rides the column definition).
func commentSupported(kind, target string) bool {
	engine := commentEngineKind(kind)
	if engine == string(dbcore.KindSQLite) || engine == "" {
		return false
	}
	return target == "table" || target == "column"
}

// commentEngineKind maps an engine name to the kernel's kind, so the
// statement is chosen for the engine and not for the name the user typed.
func commentEngineKind(engine string) string {
	if k, ok := dbcoreKind(engine); ok {
		return string(k)
	}
	return strings.ToLower(strings.TrimSpace(engine))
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
	engine := commentEngineKind(dialect)
	switch engine {
	case string(dbcore.KindMySQL):
		// MySQL keeps the table's comment in the table definition and the
		// column's comment on the column; the plain ALTER for the table
		// comment needs the table's whole definition, so the client
		// offers the column comment (ALTER ... MODIFY) and says the table
		// comment needs the designer.
		if target.Kind == "column" {
			return "", fmt.Errorf("MySQL 的列注释需要表设计器（需重写列定义）")
		}
		return "", fmt.Errorf("MySQL 的表注释需要表设计器（需重写表定义）")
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
	engine := commentEngineKind(dialect)
	switch engine {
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
