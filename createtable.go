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
)

// createTableDDL renders CREATE TABLE for a set of column drafts. The
// dialect is accepted for parity with the designer; every engine here spells
// CREATE TABLE with the same quoted column list.
func createTableDDL(schema, table string, draft []colDraft, dialect string) (string, error) {
	name := strings.TrimSpace(table)
	if name == "" {
		return "", fmt.Errorf("表名为空")
	}
	if len(draft) == 0 {
		return "", fmt.Errorf("新建表至少需要一列")
	}
	seen := map[string]bool{}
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
		// The key moves to a table-level clause below; keep the column's
		// nullability and default here.
		col := d
		col.IsPrimaryKey = false
		defs = append(defs, "  "+designerColumnDef(col))
		if d.IsPrimaryKey {
			keys = append(keys, designerIdent(n))
		}
	}
	if len(keys) > 0 {
		defs = append(defs, "  PRIMARY KEY ("+strings.Join(keys, ", ")+")")
	}
	return "CREATE TABLE " + designerTableName(schema, name) +
		" (\n" + strings.Join(defs, ",\n") + "\n);", nil
}
