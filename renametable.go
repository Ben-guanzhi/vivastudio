package main

// renametable.go — the DDL for renaming a table, by dialect.
//
// A rename is a schema change with a nasty failure mode: some engines accept
// the statement and silently ignore part of it (SQLite ignores the schema
// qualifier on ALTER TABLE RENAME TO), and a client that reports success
// while the table kept its old name has told the user a lie. The DDL is kept
// to one statement per engine, in the spelling that engine actually honours.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// renameTableDDL renders the statement that renames old to new.
//
// Engines:
//
//	PostgreSQL/MySQL/MariaDB/SQLite/DuckDB: ALTER TABLE <q> RENAME TO <new>
//	SQL Server:         EXEC sp_rename '<q>', '<new>'
//	Oracle/DM8:         ALTER TABLE <q> RENAME TO <new>   (bare names)
//
// Oracle and DM8 do not accept a schema-qualified target in a rename — the
// object is renamed in its own schema — so the target is a bare quoted name
// there, while the source stays qualified.
func renameTableDDL(schema, oldName, newName, dialect string) (string, error) {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return "", fmt.Errorf("表名不能为空")
	}
	if strings.EqualFold(oldName, newName) {
		return "", fmt.Errorf("新旧表名相同")
	}
	kind := kernelKind(dialect)
	source := designerTableName(schema, oldName, dialect)
	target := designerIdent(newName, dialect)

	switch kind {
	case string(dbcore.KindMSSQL):
		// sp_rename takes both names as string literals, not SQL identifiers.
		qualified := oldName
		if strings.TrimSpace(schema) != "" {
			qualified = schema + "." + oldName
		}
		return fmt.Sprintf("EXEC sp_rename %s, %s;",
			sqlStringLiteral(qualified), sqlStringLiteral(newName)), nil
	case string(dbcore.KindOracle), string(dbcore.KindDM):
		// The target is always bare: an ALTER TABLE ... RENAME TO with a
		// qualified target is rejected by both engines.
		return fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", source, target), nil
	case string(dbcore.KindPostgres), string(dbcore.KindSQLite), string(dbcore.KindDuckDB):
		return fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", source, target), nil
	case string(dbcore.KindMySQL):
		// MySQL defaults to treating a double-quoted token as a STRING
		// literal, so the rename must use backticks or it fails (or worse,
		// renames to the text inside the quotes).
		source = mysqlQuoteQualified(schema, oldName)
		target = "`" + strings.ReplaceAll(newName, "`", "``") + "`"
		return fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", source, target), nil
	default:
		return "", fmt.Errorf("%s 不支持表重命名", engineLabel(dialect))
	}
}

// mysqlQuoteQualified renders schema.table in MySQL backticks, escaping an
// embedded backtick the way MySQL documents it (doubling).
func mysqlQuoteQualified(schema, table string) string {
	q := func(s string) string {
		return "`" + strings.ReplaceAll(strings.TrimSpace(s), "`", "``") + "`"
	}
	if strings.TrimSpace(schema) == "" {
		return q(table)
	}
	return q(schema) + "." + q(table)
}
