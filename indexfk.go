package main

// indexfk.go — the index and foreign-key editor's DDL.
//
// Creating or dropping an index or a foreign key is a DDL statement, and the
// statement differs per engine: MySQL spells the unique index inline, the
// others use a separate CREATE UNIQUE INDEX, and SQLite cannot ALTER a table
// to add a foreign key at all (the table must be rebuilt).
//
// The statements are generated here, without touching a database, so the UI
// can show exactly what would be sent.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// indexDraft is an editable index: its name, the columns it spans, and
// whether it is unique.
type indexDraft struct {
	Name    string
	Columns []string
	Unique  bool
}

// foreignKeyDraft is an editable foreign key: the local columns, the
// referenced table and columns, and the delete/update actions.
type foreignKeyDraft struct {
	Name       string
	Columns    []string
	RefSchema  string
	RefTable   string
	RefColumns []string
	OnDelete   string
	OnUpdate   string
}

// splitIndexColumns splits a comma-separated column list, dropping the empty
// entries. It is what the editor's "col1, col2" field means. (The virtual
// foreign-key editor's own splitter also splits on spaces; this one keeps a
// name with a space in it together.)
func splitIndexColumns(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// joinColumnList is the inverse: the text the editor shows.
func joinColumnList(cols []string) string {
	return strings.Join(cols, ", ")
}

// createIndexDDL builds the statement that creates one index.
//
// The CREATE INDEX keyword shape is the same across the engines this client
// offers, but the IDENTIFIER QUOTING is not, and that is what makes the dialect
// parameter load-bearing: a live MySQL 8.4 rejected
// CREATE UNIQUE INDEX "mi1_x" ON "mi1" ("grp") with ERROR 1064, because without
// ANSI_QUOTES a double-quoted name is a string. So index creation on MySQL had
// never worked. exportIdent gives MySQL backticks, SQL Server brackets and the
// rest ANSI double quotes — each verified on a live server.
func createIndexDDL(schema, table string, d indexDraft, dialect string) (string, error) {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		return "", fmt.Errorf("索引名为空")
	}
	if len(d.Columns) == 0 {
		return "", fmt.Errorf("索引 %q 没有列", name)
	}
	cols := make([]string, len(d.Columns))
	for i, c := range d.Columns {
		cols[i] = exportIdent(c, dialect)
	}
	qtable := exportTableName(schema, table, dialect)
	unique := ""
	if d.Unique {
		unique = "UNIQUE "
	}
	return fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);",
		unique, exportIdent(name, dialect), qtable, strings.Join(cols, ", ")), nil
}

// dropIndexDDL builds the statement that drops one index.
//
// The engines split into two shapes. MySQL and SQL Server drop an index from
// its table — DROP INDEX idx ON tbl — so the table must be named. PostgreSQL,
// Oracle and SQLite treat an index as an object of its own: the name (with
// the schema's for the first two) is enough.
func dropIndexDDL(schema, table, index string, dialect string) string {
	name := strings.TrimSpace(index)
	if name == "" {
		return ""
	}
	switch kernelKind(dialect) {
	case string(dbcore.KindMySQL), string(dbcore.KindMSSQL):
		// Quoted per engine, as createIndexDDL now does: MySQL reads a
		// double-quoted name as a string (verified on a live 8.4).
		return fmt.Sprintf("DROP INDEX %s ON %s;",
			exportIdent(name, dialect), exportTableName(schema, table, dialect))
	case string(dbcore.KindPostgres), string(dbcore.KindOracle), string(dbcore.KindDM):
		// The standard engines name the schema with the index. DM8 rides
		// here because the kernel treats it as Oracle-shaped for indexes
		// (sqltext's "case Oracle, DM", checked against a live DM8) — the
		// same reason comment.go's COMMENT ON lists it with Oracle.
		if strings.TrimSpace(schema) != "" {
			return fmt.Sprintf("DROP INDEX %s.%s;",
				exportIdent(schema, dialect), exportIdent(name, dialect))
		}
		return fmt.Sprintf("DROP INDEX %s;", exportIdent(name, dialect))
	default:
		// SQLite and the rest: the index stands alone.
		return fmt.Sprintf("DROP INDEX %s;", exportIdent(name, dialect))
	}
}

// createForeignKeyDDL builds the statement that adds one foreign key.
//
// The column lists must line up: as many local columns as referenced ones.
func createForeignKeyDDL(schema, table string, d foreignKeyDraft, dialect string) (string, error) {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		return "", fmt.Errorf("外键名为空")
	}
	if len(d.Columns) == 0 {
		return "", fmt.Errorf("外键 %q 没有本地列", name)
	}
	if strings.TrimSpace(d.RefTable) == "" {
		return "", fmt.Errorf("外键 %q 没有目标表", name)
	}
	if len(d.RefColumns) != len(d.Columns) {
		return "", fmt.Errorf("外键 %q 的列数不匹配（本地 %d，目标 %d）",
			name, len(d.Columns), len(d.RefColumns))
	}
	local := make([]string, len(d.Columns))
	for i, c := range d.Columns {
		local[i] = designerIdent(c, dialect)
	}
	ref := make([]string, len(d.RefColumns))
	for i, c := range d.RefColumns {
		ref[i] = designerIdent(c, dialect)
	}
	qtable := designerTableName(schema, table, dialect)
	refTable := designerIdent(d.RefTable, dialect)
	if strings.TrimSpace(d.RefSchema) != "" {
		refTable = designerTableName(d.RefSchema, d.RefTable, dialect)
	}
	stmt := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s)",
		qtable, designerIdent(name, dialect), strings.Join(local, ", "), refTable, strings.Join(ref, ", "))
	if action := strings.TrimSpace(d.OnDelete); action != "" {
		stmt += " ON DELETE " + action
	}
	if action := strings.TrimSpace(d.OnUpdate); action != "" {
		stmt += " ON UPDATE " + action
	}
	return stmt + ";", nil
}

// dropForeignKeyDDL builds the statement that drops one foreign key.
//
// MySQL and MariaDB drop the constraint by name; the standard engines name
// the table too. SQLite has no such statement — its foreign keys live inside
// the table definition, so dropping one means rebuilding the table (the
// designer's job) — and an empty result says that rather than emitting a
// statement the server would reject.
func dropForeignKeyDDL(schema, table, constraint string, dialect string) string {
	name := strings.TrimSpace(constraint)
	if name == "" {
		return ""
	}
	switch kernelKind(dialect) {
	case string(dbcore.KindSQLite):
		return ""
	case string(dbcore.KindMySQL):
		return fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY %s;",
			designerTableName(schema, table, dialect), designerIdent(name, dialect))
	default:
		return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s;",
			designerTableName(schema, table, dialect), designerIdent(name, dialect))
	}
}

// fkActions are the referential actions the editor offers. They are the SQL
// standard spellings, which the kernel normalizes to.
var fkActions = []string{"", "NO ACTION", "CASCADE", "SET NULL", "SET DEFAULT"}

// indexKindLabel names an index's kind for the editor's list.
func indexKindLabel(idx dbcore.IndexInfo) string {
	switch {
	case idx.Primary:
		return "PRIMARY"
	case idx.Unique:
		return "UNIQUE"
	default:
		return "INDEX"
	}
}

// indexColumnsOf returns the index's key columns, including the expression
// parts the plain Columns list leaves out.
func indexColumnsOf(idx dbcore.IndexInfo) []string {
	if len(idx.Columns) > 0 {
		return idx.Columns
	}
	var out []string
	for _, p := range idx.Parts {
		switch {
		case p.Column != "":
			out = append(out, p.Column)
		case p.Expression != "":
			out = append(out, p.Expression)
		}
	}
	return out
}
