package main

// designer.go — pure logic for the table-designer MVP. It never executes SQL:
// it turns a set of editable column drafts into a DDL preview so the UI can
// show exactly what would be sent to the server.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// colDraft is one editable row of the designer grid. Name and Type are raw
// user input (they may have been edited away from the introspected values).
type colDraft struct {
	Name         string
	Type         string
	Nullable     bool
	Default      string
	IsPrimaryKey bool
}

// draftFromColumns seeds a draft from the columns currently in the catalog.
// A nil Default becomes the empty string (the grid's "no default" state).
func draftFromColumns(cols []dbcore.ColumnInfo) []colDraft {
	out := make([]colDraft, len(cols))
	for i, c := range cols {
		d := colDraft{
			Name:         c.Name,
			Type:         c.Type,
			Nullable:     c.Nullable,
			IsPrimaryKey: c.IsPrimaryKey,
		}
		if c.Default != nil {
			d.Default = *c.Default
		}
		out[i] = d
	}
	return out
}

// diffColumns compares original and draft by column name (case-insensitive)
// and reports the names added, edited and removed. It is meant for UI display
// (badges, summaries), not for generating SQL.
func diffColumns(original []dbcore.ColumnInfo, draft []colDraft) (added, changed, removed []string) {
	origByName := make(map[string]dbcore.ColumnInfo, len(original))
	for _, c := range original {
		origByName[strings.ToLower(c.Name)] = c
	}
	draftByName := make(map[string]colDraft, len(draft))
	for _, d := range draft {
		draftByName[strings.ToLower(d.Name)] = d
	}
	for _, d := range draft {
		o, ok := origByName[strings.ToLower(d.Name)]
		if !ok {
			added = append(added, d.Name)
		} else if !sameColumn(o, d) {
			changed = append(changed, d.Name)
		}
	}
	for _, c := range original {
		if _, ok := draftByName[strings.ToLower(c.Name)]; !ok {
			removed = append(removed, c.Name)
		}
	}
	return added, changed, removed
}

// sameColumn reports whether an introspected column and its draft still agree
// on every editable property (type names compare case-insensitively).
func sameColumn(o dbcore.ColumnInfo, d colDraft) bool {
	return strings.EqualFold(o.Type, d.Type) &&
		o.Nullable == d.Nullable &&
		draftDefault(o) == d.Default &&
		o.IsPrimaryKey == d.IsPrimaryKey
}

func draftDefault(c dbcore.ColumnInfo) string {
	if c.Default == nil {
		return ""
	}
	return *c.Default
}

// designerIdent quotes an identifier for one engine, through the app's single
// rule (ident.go's sqlIdent): backticks on MySQL, brackets on SQL Server, ANSI
// double quotes everywhere else.
//
// This used to be a uniform dbcore.QuoteDoubleIdent, which is wrong wherever the
// statement is EXECUTED on MySQL: without ANSI_QUOTES — and this app never sets
// it — a double-quoted name is a string literal, so the whole statement is a
// syntax error (live 8.4: ERROR 1064 on ALTER TABLE "mi1" COMMENT = …, on
// CREATE TABLE "m1", and on CREATE UNIQUE INDEX "mi1_x" ON "mi1"). SQL Server 2022
// accepts doubles through this app's own connection (go-mssqldb logs in with
// OptionFlags2 = fODBC, so the session has QUOTED_IDENTIFIER ON) and brackets
// there are independent of that option — which is what an exported or replayed
// script needs.
func designerIdent(s, dialect string) string { return sqlIdent(s, dialect) }

func designerTableName(schema, table, dialect string) string {
	return sqlTable(schema, table, dialect)
}

// designerAddVerb is how one engine spells "add a column". Measured on live
// servers: SQL Server rejects ADD COLUMN (Error 156 near the keyword 'COLUMN')
// and Oracle rejects it too (ORA-03050: "COLUMN" is a reserved word); both take
// a plain ADD. PostgreSQL, MySQL and DM8 accept ADD COLUMN.
func designerAddVerb(dialect string) string {
	switch kernelKind(dialect) {
	case string(dbcore.KindMSSQL), string(dbcore.KindOracle):
		return "ADD "
	}
	return "ADD COLUMN "
}

// nullableTypeWrapped reports whether the engine expresses NULL-ability as a
// WRAPPER on the type rather than a NOT NULL clause.
//
// ClickHouse is the one measured case: it has no NOT NULL keyword at all — a live
// 24.8 rejected `ADD COLUMN nn String NOT NULL` with a parse error ("Expected one
// of: COLLATE, DEFAULT, …") — and its nullability IS the type: String refuses
// NULL, Nullable(String) accepts it. So a column draft there must say the wrapper,
// never a clause, and stripping/adding the wrapper is how a nullability change is
// expressed (both directions measured).
func nullableTypeWrapped(dialect string) bool {
	return kernelKind(dialect) == string(dbcore.KindClickHouse)
}

// wrapNullable applies or removes the engine's NULL-ability wrapper on a type.
// Only ClickHouse uses wrappers; other engines return the type unchanged.
func wrapNullable(typ string, nullable bool, dialect string) string {
	if !nullableTypeWrapped(dialect) {
		return typ
	}
	base := strings.TrimSpace(typ)
	const wrap = "Nullable("
	if strings.HasPrefix(base, wrap) && strings.HasSuffix(base, ")") {
		inner := base[len(wrap) : len(base)-1]
		// Strip only when the wrapper really is the outermost call: a type like
		// Nullable(Nothing) or a nested Array(Nullable(String)) keeps its text.
		if nullable {
			return base
		}
		return inner
	}
	if !nullable {
		return base
	}
	return wrap + base + ")"
}

// designerModifyStmt renders one column's type change in the shape the target
// engine accepts, INCLUDING its nullability intent — the previewed statement must
// do what the draft says on every engine. The previous code sent PostgreSQL's
// ALTER COLUMN … TYPE to all of them and each rejected the verb (live: SQL
// Server Error 102, Oracle ORA-01735, DM8 Error -2007). The nullability handling
// is asymmetric per engine, measured by changing a NOT NULL column's type and
// reading is_nullable back after each form (2026-12-16), so a clause is emitted
// only where it is both NEEDED (the engine would otherwise ignore the draft) and
// ALLOWED (the engine does not reject the redundant one):
//
//   - SQL Server / MySQL: a bare type change silently MAKES THE COLUMN NULLABLE
//     (measured NOT NULL → is_nullable=1). So an omitted clause always means
//     nullable: NOT NULL is re-stated whenever the draft wants it, even when the
//     original already had it (measured accepted).
//   - Oracle / DM8: a bare change PRESERVES nullability (measured N→N), so the
//     draft's flag rides a clause only when it FLIPS it: "(c TYPE NULL)" to drop,
//     "(c TYPE NOT NULL)" to add (both measured flipping). Redundant clauses are
//     NOT emitted: Oracle rejects NULL on an already-nullable column with
//     ORA-01451 (measured — the live designer test caught exactly this).
//   - PostgreSQL: also preserves (measured NO→NO), so a flip rides a second
//     action of the same ALTER — ", ALTER COLUMN c SET/DROP NOT NULL" (the
//     combined statement was measured flipping both ways, and designerStatements
//     keeps it whole).
//   - Unknown dialects keep the bare PG-style TYPE change: the nullability forms
//     are measured per engine above, and guessing for others would be worse than
//     the honest error the server reports.
//
// The original column is part of the signature because "is the flag actually
// changing?" cannot be answered from the draft alone.
func designerModifyStmt(qtable string, d colDraft, o dbcore.ColumnInfo, dialect string) string {
	id := designerIdent(d.Name, dialect)
	// A primary key is NOT NULL by definition; restating nullability on it either
	// fails or is meaningless, so every clause below skips PK columns.
	wantNull := d.Nullable && !d.IsPrimaryKey
	wantNN := !d.Nullable && !d.IsPrimaryKey
	flipToNull := wantNull && !o.Nullable
	flipToNN := wantNN && o.Nullable && !o.IsPrimaryKey
	switch kernelKind(dialect) {
	case string(dbcore.KindMSSQL):
		clause := ""
		if wantNN {
			clause = " NOT NULL"
		}
		return "ALTER TABLE " + qtable + " ALTER COLUMN " + id + " " + d.Type + clause + ";"
	case string(dbcore.KindOracle):
		clause := ""
		if flipToNull {
			clause = " NULL"
		} else if flipToNN {
			clause = " NOT NULL"
		}
		return "ALTER TABLE " + qtable + " MODIFY (" + id + " " + d.Type + clause + ");"
	case string(dbcore.KindDM):
		clause := ""
		if flipToNull {
			clause = " NULL"
		} else if flipToNN {
			clause = " NOT NULL"
		}
		return "ALTER TABLE " + qtable + " MODIFY " + id + " " + d.Type + clause + ";"
	case string(dbcore.KindMySQL):
		// designerAddDef states NOT NULL exactly when the draft wants it; omitting
		// it is the nullable intent, which a bare MySQL change performs anyway.
		return "ALTER TABLE " + qtable + " MODIFY COLUMN " + designerAddDef(d, dialect) + ";"
	case string(dbcore.KindPostgres):
		extra := ""
		if flipToNull {
			extra = ", ALTER COLUMN " + id + " DROP NOT NULL"
		} else if flipToNN {
			extra = ", ALTER COLUMN " + id + " SET NOT NULL"
		}
		return "ALTER TABLE " + qtable + " ALTER COLUMN " + id + " TYPE " + d.Type + extra + ";"
	case string(dbcore.KindDuckDB):
		// DuckDB is PostgreSQL-flavoured for the TYPE verb but supports only ONE
		// alter action per statement (live: "Parser Error: Only one ALTER command
		// per statement is supported"), so the nullability flip cannot ride the
		// same statement as the combined PG form. DuckDB's SET/DROP NOT NULL work
		// on their own (both measured), so the flip becomes a second statement —
		// and the two are returned joined by a newline, which designerStatements
		// splits back into two for the write guard.
		out := "ALTER TABLE " + qtable + " ALTER COLUMN " + id + " TYPE " + d.Type + ";"
		if flipToNull {
			out += "\nALTER TABLE " + qtable + " ALTER COLUMN " + id + " DROP NOT NULL;"
		} else if flipToNN {
			out += "\nALTER TABLE " + qtable + " ALTER COLUMN " + id + " SET NOT NULL;"
		}
		return out
	case string(dbcore.KindClickHouse):
		// ClickHouse changes a column with MODIFY COLUMN, and nullability is the
		// type wrapper (see nullableTypeWrapped): the draft's flag decides whether
		// the type is wrapped, never a clause.
		return "ALTER TABLE " + qtable + " MODIFY COLUMN " + id + " " +
			wrapNullable(d.Type, d.Nullable, dialect) + ";"
	case string(dbcore.KindTrino):
		// Trino parses only `ALTER COLUMN c SET DATA TYPE t` (a live 476 rejected
		// TYPE/DROP NOT NULL with a ParsingException) and whether the whole thing
		// runs is up to the CONNECTOR: the memory catalog answers "This connector
		// does not support setting column types" (measured). The statement is
		// therefore generated in the form Trino's parser accepts and the server's
		// own refusal is what the user sees — inventing a different form would not
		// make an incapable connector capable.
		out := "ALTER TABLE " + qtable + " ALTER COLUMN " + id + " SET DATA TYPE " + d.Type + ";"
		if flipToNull {
			out += "\nALTER TABLE " + qtable + " ALTER COLUMN " + id + " DROP NOT NULL;"
		} else if flipToNN {
			out += "\nALTER TABLE " + qtable + " ALTER COLUMN " + id + " SET NOT NULL;"
		}
		return out
	}
	return "ALTER TABLE " + qtable + " ALTER COLUMN " + id + " TYPE " + d.Type + ";"
}

// designerLiteral renders a DEFAULT value: non-empty values are single-quoted
// literals (with embedded quotes doubled), the NULL spelling stays a keyword.
func designerLiteral(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), "NULL") {
		return "NULL"
	}
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// designerColumnDef renders a column inside a CREATE TABLE rebuild.
func designerColumnDef(d colDraft, dialect string) string {
	parts := []string{designerIdent(d.Name, dialect), d.Type}
	if d.IsPrimaryKey {
		parts = append(parts, "PRIMARY KEY")
	}
	if !d.Nullable && !d.IsPrimaryKey {
		parts = append(parts, "NOT NULL")
	}
	if d.Default != "" {
		parts = append(parts, "DEFAULT "+designerLiteral(d.Default))
	} else if d.Nullable && !d.IsPrimaryKey {
		// No DEFAULT clause on a key column: MySQL rejects a primary key that
		// carries DEFAULT NULL (Error 1171, measured on a live 8.4).
		parts = append(parts, "DEFAULT NULL")
	}
	return strings.Join(parts, " ")
}

func designerAddDef(d colDraft, dialect string) string {
	// ClickHouse carries NULL-ability in the type wrapper, never a clause (a live
	// 24.8 rejected ADD COLUMN … NOT NULL as a parse error), so the draft's flag
	// goes through wrapNullable instead.
	def := designerIdent(d.Name, dialect) + " " + wrapNullable(d.Type, d.Nullable, dialect)
	if !d.Nullable && !d.IsPrimaryKey && !nullableTypeWrapped(dialect) {
		def += " NOT NULL"
	}
	if d.Default != "" {
		def += " DEFAULT " + designerLiteral(d.Default)
	}
	return def
}

// designerDDL builds the DDL preview. Draft rows correspond positionally to
// the introspected columns: rows beyond len(original) are additions, and
// introspected columns past len(draft) are removals.
func designerDDL(schema, table string, original []dbcore.ColumnInfo, draft []colDraft, dialect string) (string, error) {
	for _, d := range draft {
		if strings.TrimSpace(d.Name) == "" {
			return "", fmt.Errorf("designerDDL: 列名为空")
		}
		if strings.TrimSpace(d.Type) == "" {
			return "", fmt.Errorf("designerDDL: 列 %q 的类型为空", d.Name)
		}
	}

	qtable := designerTableName(schema, table, dialect)
	kind := kernelKind(dialect)
	isSQLite := kind == string(dbcore.KindSQLite) // "sqlite"
	// Unknown dialects (including "postgresql"/"postgres"/empty) fall back to
	// PostgreSQL-style ALTER COLUMN, which is the ANSI-ish spelling. The type
	// change and the add both go through designerModifyStmt / designerAddVerb,
	// which carry each engine's own shape as measured on live servers.

	common := len(draft)
	if len(original) < common {
		common = len(original)
	}
	modified := false
	for i := 0; i < common; i++ {
		if draft[i].Name != original[i].Name ||
			!strings.EqualFold(draft[i].Type, original[i].Type) ||
			draft[i].Nullable != original[i].Nullable ||
			draft[i].IsPrimaryKey != original[i].IsPrimaryKey ||
			draft[i].Default != draftDefault(original[i]) {
			modified = true
			break
		}
	}

	if !modified && len(draft) == len(original) {
		return "-- 没有变更", nil
	}

	var lines []string

	if isSQLite && modified {
		// SQLite has no online type change: show the rebuild recipe instead.
		lines = append(lines, "-- SQLite 不支持在线改列类型：需重建表")
		cols := make([]string, len(draft))
		for i, d := range draft {
			cols[i] = "  " + designerColumnDef(d, dialect)
		}
		lines = append(lines, "CREATE TABLE "+qtable+" (\n"+strings.Join(cols, ",\n")+"\n);")
	} else {
		for i := 0; i < common; i++ {
			d, o := draft[i], original[i]
			if d.Name == o.Name &&
				strings.EqualFold(d.Type, o.Type) &&
				d.Nullable == o.Nullable &&
				d.IsPrimaryKey == o.IsPrimaryKey &&
				d.Default == draftDefault(o) {
				continue
			}
			lines = append(lines, designerModifyStmt(qtable, d, o, dialect))
		}
		for _, d := range draft[common:] {
			lines = append(lines, "ALTER TABLE "+qtable+" "+designerAddVerb(dialect)+designerAddDef(d, dialect)+";")
		}
	}

	if len(original) > len(draft) {
		for _, o := range original[len(draft):] {
			lines = append(lines, "-- 已删除列 "+o.Name+"（不会生成 DROP，避免误删数据）")
		}
	}

	if len(lines) == 0 {
		return "-- 没有变更", nil
	}
	return strings.Join(lines, "\n"), nil
}
