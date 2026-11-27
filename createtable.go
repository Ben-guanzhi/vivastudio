package main

// createtable.go — the standalone "new table" wizard's pure logic. The
// existing designer edits a table that already exists (it emits ALTERs), so
// a new table needs its own DDL path: CREATE TABLE with the drafted columns.
//
// Composite keys are rendered as a table-level PRIMARY KEY (...) clause —
// writing PRIMARY KEY on every column would be rejected by the server.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// createTableIdent quotes an identifier for the target dialect. MySQL and
// MariaDB use backticks by default and treat double quotes as string literals
// (a CREATE TABLE "t" there is a syntax error); every other engine here
// accepts the ANSI double quote. This is why the dialect parameter is real
// and not just parity with the designer.
func createTableIdent(s, dialect string) string {
	if k := kernelKind(dialect); k == string(dbcore.KindMySQL) {
		return "`" + strings.ReplaceAll(s, "`", "``") + "`"
	}
	return dbcore.QuoteDoubleIdent(s)
}

// createTableDDL renders CREATE TABLE for a set of column drafts. MySQL and
// MariaDB are quoted with backticks; the rest use ANSI double quotes.
func createTableDDL(schema, table string, draft []colDraft, dialect string) (string, error) {
	name := strings.TrimSpace(table)
	if name == "" {
		return "", fmt.Errorf("表名为空")
	}
	if len(draft) == 0 {
		return "", fmt.Errorf("新建表至少需要一列")
	}
	ident := func(s string) string { return createTableIdent(s, dialect) }
	var seen = map[string]bool{}
	var defs []string
	var keys []string
	for _, d := range draft {
		n := strings.TrimSpace(d.Name)
		if n == "" {
			return "", fmt.Errorf("列名为空")
		}
		if strings.TrimSpace(d.Type) == "" {
			return "", fmt.Errorf("列 %q 的类型为空", n)
		}
		if seen[strings.ToLower(n)] {
			return "", fmt.Errorf("列名 %q 重复", n)
		}
		seen[strings.ToLower(n)] = true
		// Render the column with THIS dialect's quoting: designerColumnDef
		// uses designerIdent (double quotes), which MySQL reads as a string.
		parts := []string{ident(n), d.Type}
		if d.IsPrimaryKey {
			// The key moves to a table-level clause below.
			parts = []string{ident(n), d.Type}
			keys = append(keys, ident(n))
		}
		if !d.Nullable && !d.IsPrimaryKey {
			parts = append(parts, "NOT NULL")
		}
		if strings.TrimSpace(d.Default) != "" {
			parts = append(parts, "DEFAULT "+designerLiteral(d.Default))
		} else if d.Nullable {
			parts = append(parts, "DEFAULT NULL")
		}
		defs = append(defs, "  "+strings.Join(parts, " "))
	}
	if len(keys) > 0 {
		defs = append(defs, "  PRIMARY KEY ("+strings.Join(keys, ", ")+")")
	}
	qname := ident(name)
	if strings.TrimSpace(schema) != "" {
		qname = ident(schema) + "." + qname
	}
	return "CREATE TABLE " + qname + " (\n" + strings.Join(defs, ",\n") + "\n);", nil
}
