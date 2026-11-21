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

// designerIdent quotes an identifier uniformly with dbcore.QuoteDoubleIdent.
func designerIdent(s string) string { return dbcore.QuoteDoubleIdent(s) }

func designerTableName(schema, table string) string {
	if strings.TrimSpace(schema) != "" {
		return designerIdent(schema) + "." + designerIdent(table)
	}
	return designerIdent(table)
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
func designerColumnDef(d colDraft) string {
	parts := []string{designerIdent(d.Name), d.Type}
	if d.IsPrimaryKey {
		parts = append(parts, "PRIMARY KEY")
	}
	if !d.Nullable && !d.IsPrimaryKey {
		parts = append(parts, "NOT NULL")
	}
	if d.Default != "" {
		parts = append(parts, "DEFAULT "+designerLiteral(d.Default))
	} else if d.Nullable {
		parts = append(parts, "DEFAULT NULL")
	}
	return strings.Join(parts, " ")
}

// designerAddDef renders a column for ADD COLUMN / MODIFY COLUMN. Nullability
// and a default are appended only when the draft actually asks for them.
func designerAddDef(d colDraft) string {
	def := designerIdent(d.Name) + " " + d.Type
	if !d.Nullable && !d.IsPrimaryKey {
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

	qtable := designerTableName(schema, table)
	kind := strings.ToLower(strings.TrimSpace(dialect))
	isSQLite := kind == string(dbcore.KindSQLite) // "sqlite"
	isMySQL := kind == string(dbcore.KindMySQL)   // "mysql"
	// Unknown dialects (including "postgresql"/"postgres"/empty) fall back to
	// PostgreSQL-style ALTER COLUMN, which is the ANSI-ish spelling.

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
			cols[i] = "  " + designerColumnDef(d)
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
			if isMySQL {
				lines = append(lines, "ALTER TABLE "+qtable+" MODIFY COLUMN "+designerAddDef(d)+";")
			} else {
				lines = append(lines, "ALTER TABLE "+qtable+" ALTER COLUMN "+designerIdent(d.Name)+" TYPE "+d.Type+";")
			}
		}
		for _, d := range draft[common:] {
			lines = append(lines, "ALTER TABLE "+qtable+" ADD COLUMN "+designerAddDef(d)+";")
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
