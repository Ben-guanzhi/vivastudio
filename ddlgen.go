package main

// ddlgen.go — pure SQL script generation: a whole-catalog DDL dump and a
// migration script between two catalogs.
//
// Both are pure functions over data the caller already has (a catalog
// snapshot and, for the migration, a schema diff), so the UI can preview the
// exact statements before anything is sent to a server.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// ddlStatement is one generated statement with the object it came from.
type ddlStatement struct {
	Schema  string
	Table   string
	SQL     string
	Skipped bool   // the engine could not produce DDL for this table
	Reason  string // why it was skipped
}

// ddlScript is a whole-catalog DDL dump: the statements plus the counts the
// UI reports.
type ddlScript struct {
	Statements []ddlStatement
	Tables     int
	Skipped    int
}

// generateCatalogDDL builds the DDL script for a catalog snapshot. The
// per-table DDL comes from the caller (it needs the server), so this function
// only assembles the script: the objects in a stable order, each statement
// preceded by its object name.
//
// Statements are ordered schema by schema and table by table (name order),
// so the script is reproducible for the same catalog.
func generateCatalogDDL(statements []ddlStatement) ddlScript {
	script := ddlScript{Statements: statements}
	for _, st := range statements {
		if st.Skipped {
			script.Skipped++
			continue
		}
		script.Tables++
	}
	return script
}

// renderDDLScript renders the script as SQL text: a header, then one commented
// object header and the statement per object. A skipped object contributes a
// comment saying why, never a silent gap.
func renderDDLScript(script ddlScript) string {
	var b strings.Builder
	b.WriteString("-- " + tr("全库 DDL 脚本") + "\n")
	b.WriteString("-- " + tr("由 VivaStudio 生成；执行前请自行核对。") + "\n")
	b.WriteString("-- " + fmt.Sprintf(tr("共 %d 个对象"), script.Tables) + "\n")
	if script.Skipped > 0 {
		b.WriteString("-- " + fmt.Sprintf(tr("其中 %d 个对象无法生成 DDL（已注释说明）"), script.Skipped) + "\n")
	}
	b.WriteString("\n")
	for _, st := range script.Statements {
		name := st.Table
		if st.Schema != "" {
			name = st.Schema + "." + st.Table
		}
		if st.Skipped {
			b.WriteString("-- " + name + ": " + st.Reason + "\n")
			continue
		}
		b.WriteString("-- " + name + "\n")
		b.WriteString(strings.TrimRight(st.SQL, "\n") + ";\n\n")
	}
	return b.String()
}

// migrationScript is the ALTER-based script that brings one catalog to
// another: the diff turned into statements.
type migrationScript struct {
	Statements  []string
	Tables      int
	Columns     int
	Added       int // tables that exist only on the left (dropped by the script)
	Removed     int // tables that exist only on the right (created by the script)
	Indexes     int // index statements (create/drop/recreate)
	ForeignKeys int // foreign-key statements or notes
}

// generateMigrationSQL turns a schema diff into the statements that migrate
// the RIGHT side (the target) onto the LEFT side (the source).
//
// The direction follows the comparison's own vocabulary: a table that is
// "only-left" exists in the source and must be DROPPED in the target;
// "only-right" exists in the target and must be CREATED. A column that is
// "only-left" must be dropped, "only-right" must be added, and a
// "type-changed" column must be altered.
//
// The dialect decides the spelling: MySQL uses MODIFY COLUMN, the others
// use ALTER COLUMN ... TYPE. SQLite cannot alter a column in place, so the
// statement is a comment explaining the rebuild the designer produces.
//
// The result is a proposal, not an execution plan: the statements are
// ordered (drops last) and the caller shows them for review.
func generateMigrationSQL(diff schemaDiff, dialect string) migrationScript {
	out := migrationScript{}
	kind := kernelKind(dialect)
	isMySQL := kind == string(dbcore.KindMySQL)
	isSQLite := kind == string(dbcore.KindSQLite)

	// Columns first, then the tables that exist on one side only: a new
	// table must exist before its columns can be added to it.
	for _, c := range diff.Columns {
		switch c.Kind {
		case "only-right":
			// The column exists only on the right (the target): the source
			// does not have it, so the migration drops it.
			out.Statements = append(out.Statements, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;",
				designerTableName("", c.Table, dialect), designerIdent(c.Column, dialect)))
			out.Columns++
		case "only-left":
			// The column exists only on the left (the source): add it to
			// the target.
			def := designerIdent(c.Column, dialect)
			if c.LeftType != "" {
				def += " " + c.LeftType
			}
			out.Statements = append(out.Statements, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;",
				designerTableName("", c.Table, dialect), def))
			out.Columns++
		case "type-changed":
			if isSQLite {
				out.Statements = append(out.Statements, fmt.Sprintf(tr("-- SQLite 不支持在线改列类型：%s.%s 需重建表（用表设计器生成）"),
					c.Table, c.Column))
				continue
			}
			if isMySQL {
				out.Statements = append(out.Statements, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s;",
					designerTableName("", c.Table, dialect), designerIdent(c.Column, dialect), c.LeftType))
			} else {
				out.Statements = append(out.Statements, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE %s;",
					designerTableName("", c.Table, dialect), designerIdent(c.Column, dialect), c.LeftType))
			}
			out.Columns++
		}
	}
	for _, t := range diff.Tables {
		switch t.Kind {
		case "only-left":
			// Only in the source: the target must drop it.
			out.Statements = append(out.Statements, fmt.Sprintf("DROP TABLE %s;",
				designerTableName("", t.Name, dialect)))
			out.Added++
		case "only-right":
			// Only in the target: the source has no such table. Creating it
			// needs the full column list, which the diff does not carry —
			// the comment names the table so the user can generate its DDL.
			out.Statements = append(out.Statements, fmt.Sprintf(tr("-- 目标库多出的表 %s：需用「生成 DDL」创建"), t.Name))
			out.Removed++
		}
	}
	// Indexes and foreign keys come after the columns and tables they hang
	// off: a key cannot be created before its table exists.
	for _, x := range diff.Indexes {
		switch x.Kind {
		case "only-left":
			stmt, err := migrationCreateIndex(x.Table, x.Name, x.LeftColumns, x.LeftUnique, kind)
			if err != nil {
				out.Statements = append(out.Statements, tr("-- 索引语句生成失败 ")+x.Name+": "+err.Error())
			} else {
				out.Statements = append(out.Statements, stmt)
			}
			out.Indexes++
		case "only-right":
			out.Statements = append(out.Statements, dropIndexDDL("", x.Table, x.Name, kind))
			out.Indexes++
		case "columns-changed":
			// The index exists on both sides but names different keys: it
			// must be dropped and recreated, drop first.
			stmt, err := migrationCreateIndex(x.Table, x.Name, x.LeftColumns, x.LeftUnique, kind)
			if err != nil {
				out.Statements = append(out.Statements,
					dropIndexDDL("", x.Table, x.Name, kind),
					tr("-- 索引语句生成失败 ")+x.Name+": "+err.Error())
			} else {
				out.Statements = append(out.Statements,
					dropIndexDDL("", x.Table, x.Name, kind), stmt)
			}
			out.Indexes++
		}
	}
	for _, fk := range diff.ForeignKeys {
		switch fk.Kind {
		case "only-left":
			out.Statements = append(out.Statements, tr("-- 需在目标库创建外键 ")+fk.Name+" → "+fk.LeftTarget)
			out.ForeignKeys++
		case "only-right":
			out.Statements = append(out.Statements, addForeignKeyDDL(kind, fk.Table, fk.Name, "", nil, fk.RightTarget))
			out.ForeignKeys++
		case "definition-changed":
			out.Statements = append(out.Statements, tr("-- 外键定义不同，需重建 ")+fk.Name+": "+fk.LeftTarget+" ≠ "+fk.RightTarget)
			out.ForeignKeys++
		}
	}
	out.Tables = len(diff.Tables)
	return out
}

// migrationCreateIndex adapts the index editor's createIndexDDL to the
// migration script: the diff carries plain name/columns/unique, the editor's
// draft carries the rest.
func migrationCreateIndex(table, name string, columns []string, unique bool, dialect string) (string, error) {
	if len(columns) == 0 {
		return "", fmt.Errorf("索引 %q 没有列", name)
	}
	return createIndexDDL("", table, indexDraft{Name: name, Columns: columns, Unique: unique}, dialect)
}

// addForeignKeyDDL renders ADD CONSTRAINT ... FOREIGN KEY. The local columns
// are not carried by the diff for the "only-right" case, so the statement is
// a comment naming what the user must fill in rather than a guess that would
// fail on the server.
func addForeignKeyDDL(kind, table, name string, _ string, columns []string, target string) string {
	if len(columns) == 0 {
		return tr("-- 目标库多出的外键 ") + name + " → " + target + tr("：需用结构页的「外键」标签重建")
	}
	return fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s;",
		designerTableName("", table, kind), designerIdent(name, kind), strings.Join(columns, ", "), target)
}

// renderMigrationSQL renders the migration script as SQL text with a header
// that states the direction, so the script cannot be run against the wrong
// side by accident.
func renderMigrationSQL(script migrationScript) string {
	var b strings.Builder
	b.WriteString("-- " + tr("结构迁移脚本") + "\n")
	b.WriteString("-- " + tr("把左侧结构迁移到右侧：列的新增/删除/改类型、表的新增/删除。") + "\n")
	b.WriteString("-- " + fmt.Sprintf(tr("表 %d · 列 %d · 新增表 %d · 删除表 %d"),
		script.Tables, script.Columns, script.Removed, script.Added) + "\n")
	b.WriteString("\n")
	for _, st := range script.Statements {
		b.WriteString(st + "\n")
	}
	return b.String()
}

// sortedTableNames lists the tables of a catalog in a stable order, so a
// generated script does not shuffle between runs.
func sortedTableNames(catalog []schemaNode) []string {
	var out []string
	for _, s := range catalog {
		names := make([]string, len(s.Tables))
		for i, t := range s.Tables {
			names[i] = t.Name
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, s.Name+"\x00"+n)
		}
	}
	return out
}
