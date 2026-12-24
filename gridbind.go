package main

// gridbind.go — the grid's row-level DML as BOUND statements (铁律二).
//
// Every value the user typed into the grid, pasted from the clipboard, or read
// out of a CSV file rides a dbcore.Value parameter. The statement text carries
// only structure: the table and column names come from the live catalog, never
// from user bytes. That is the whole point — a value can no longer end a
// literal and merge the next statement, because no value is inside a literal.
//
// Why not keep escaping literals: MySQL (default sql_mode) and ClickHouse treat
// \ inside a quoted string as an escape character, so a value ending in one
// swallows the closing quote. Verified on live MySQL 8.4 and ClickHouse 24.8.
// PostgreSQL, Oracle, DM and SQLite treat \ as a plain character — verified on
// live PG 16 and Oracle 23 — so doubling it there would CHANGE the stored data.
// No single escaping rule is correct for every engine; binding needs none.
//
// The display form (boundDisplay) exists because the confirm dialog, the history
// pane and the running-query panel show SQL a human reads. It renders the same
// text the old literal builders produced, so nothing about the review UX
// changed — only what actually reaches the server did.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// boundStmt is one statement with its parameters. SQL carries `?` markers in
// argument order; the target engine's real marker is produced at execution
// (db.go's bindPlaceholders), because the kernel does not translate them.
//
// The tags are the effect-key wire format (encodeBound): short keys, because a
// batch over a thousand selected rows packs a thousand of these into one
// string that the page compares on every repaint.
type boundStmt struct {
	SQL  string         `json:"sql"`
	Args []dbcore.Value `json:"args"`
}

// bindValue turns one grid text into a bound value. The column's declared type
// decides the branch — a text column holding "123" stays text, exactly as the
// old literal renderer did. The NULL glyph binds NULL.
//
// An exact-numeric column (DECIMAL/NUMERIC/NUMBER) binds ValDecimal, whose
// digits ARE the value: float64 would silently round a money column, and the
// literal path this replaces passed the digits through untouched.
func bindValue(text, colType string) dbcore.Value {
	if text == NULLMark {
		return dbcore.Value{Kind: dbcore.ValNull}
	}
	t := strings.ToLower(colType)
	exact := strings.Contains(t, "decimal") || strings.Contains(t, "numeric") ||
		strings.Contains(t, "number")
	numeric := strings.Contains(t, "int") || strings.Contains(t, "real") ||
		strings.Contains(t, "float") || strings.Contains(t, "double") ||
		exact || strings.Contains(t, "serial")
	if numeric {
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return dbcore.Value{Kind: dbcore.ValInt, I: n}
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			// Digits that parse as a number but not as an int64: an exact
			// column keeps the text (ValDecimal's digits ARE the value), a
			// floating column takes the float. Anything that is not a number
			// falls through to text and lets the server report it honestly.
			if exact {
				return dbcore.Value{Kind: dbcore.ValDecimal, S: text}
			}
			return dbcore.Value{Kind: dbcore.ValFloat, F: f}
		}
	}
	return dbcore.Value{Kind: dbcore.ValText, S: text}
}

// boundDisplay renders one bound value for the confirm/history text. It mirrors
// what the old literal builders emitted: NULL for the glyph, bare digits for a
// number, a single-quoted string with doubled quotes otherwise. This text is
// never executed — it is what the user reads before approving.
//
// Every kind the kernel has gets an honest rendering, so a value type added to
// bindValue later cannot fall through to an empty string and hide what the
// user is about to approve (铁律一).
func boundDisplay(v dbcore.Value) string {
	switch v.Kind {
	case dbcore.ValNull:
		return "NULL"
	case dbcore.ValInt, dbcore.ValFloat, dbcore.ValDecimal, dbcore.ValBool:
		return v.String()
	case dbcore.ValBlob:
		return fmt.Sprintf("X'%x'", v.B)
	default:
		// Text and time: quoted. String() is the cell's own text for ValText
		// and RFC3339Nano for ValTime, so the doubling applies to both.
		return "'" + strings.ReplaceAll(v.String(), "'", "''") + "'"
	}
}

// display fills the statement's markers with their values for review. The
// substitution splits on "?" and interleaves rather than calling
// strings.Replace: a value that itself contains a "?" must not shift the rest
// of the statement (a Replace would keep replacing into the filled text).
func (b boundStmt) display() string {
	parts := strings.Split(b.SQL, "?")
	if len(parts) != len(b.Args)+1 {
		// A statement whose marker count and argument count disagree cannot be
		// shown honestly; the template is still the truthful answer.
		return b.SQL
	}
	var sb strings.Builder
	for i, p := range parts {
		sb.WriteString(p)
		if i < len(b.Args) {
			sb.WriteString(boundDisplay(b.Args[i]))
		}
	}
	return sb.String()
}

// boundDisplayScript is the review text for a whole batch: one statement per
// line, semicolon-terminated, the shape the confirm dialog and history show.
func boundDisplayScript(stmts []boundStmt) string {
	var sb strings.Builder
	for _, s := range stmts {
		sb.WriteString(s.display())
		sb.WriteString(";\n")
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// encodeBound packs statements for an effect key. A key must be comparable, so
// the slice becomes JSON; each statement carries its OWN arguments (a flat
// argument list would lose which value belongs to which statement).
func encodeBound(stmts []boundStmt) string {
	if len(stmts) == 0 {
		return ""
	}
	b, err := json.Marshal(stmts)
	if err != nil {
		// Unreachable for these shapes (strings, numbers, byte slices). If it
		// ever fired, an empty payload means "no bound run" — the guarded path
		// then refuses rather than executing a half-built statement.
		return ""
	}
	return string(b)
}

// decodeBound unpacks what encodeBound packed. "" decodes to nil so a key
// armed before this feature (or an unbound run) stays unbound.
func decodeBound(payload string) []boundStmt {
	if payload == "" {
		return nil
	}
	var out []boundStmt
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		return nil
	}
	return out
}

// insertRowStmt builds the add-row INSERT. An empty text omits the column so
// the engine's default applies; the NULL glyph writes an explicit NULL. Names
// come from the catalog. Identifiers are left exactly as the old builder left
// them — the grid browses what the catalog reported.
func insertRowStmt(table string, cols []dbcore.ColumnInfo, texts []string, dialect string) (boundStmt, error) {
	if table == "" {
		// Defensive: every caller checks the browsed table first, so this is
		// unreachable from the UI. Kept in English for the same reason — it is
		// a programmer-error string, not user-facing copy that belongs in tr().
		return boundStmt{}, errors.New("insertRowStmt: no table")
	}
	var quoted []string
	var args []dbcore.Value
	for i, c := range cols {
		if i >= len(texts) {
			break
		}
		text := texts[i]
		if text == "" {
			continue // default value
		}
		quoted = append(quoted, sqlIdent(c.Name, dialect))
		args = append(args, bindValue(text, c.Type))
	}
	if len(quoted) == 0 {
		return boundStmt{}, errors.New("至少填写一列（空文本 = 用默认值，␀ = NULL）")
	}
	holders := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(quoted)), ", ") + ")"
	sql := "INSERT INTO " + sqlIdent(table, dialect) + " (" + strings.Join(quoted, ", ") + ") VALUES " + holders
	return boundStmt{SQL: sql, Args: args}, nil
}

// deleteRowStmt builds one DELETE keyed by the table's primary key. The key
// cells are the values the grid shows; they bind by the catalog's declared type
// (the old builder forced "int", which breaks on a TEXT key holding digits).
func deleteRowStmt(table string, pks []dbcore.ColumnInfo, keyCells []string, dialect string) boundStmt {
	var preds []string
	args := make([]dbcore.Value, 0, len(pks))
	for i, pk := range pks {
		cell := ""
		if i < len(keyCells) {
			cell = keyCells[i]
		}
		preds = append(preds, sqlIdent(pk.Name, dialect)+" = ?")
		args = append(args, bindValue(cell, pk.Type))
	}
	sql := "DELETE FROM " + sqlIdent(table, dialect)
	if len(preds) > 0 {
		sql += " WHERE " + strings.Join(preds, " AND ")
	}
	return boundStmt{SQL: sql, Args: args}
}

// updateCellStmt builds the in-place edit of one cell: set one column, key on
// one column, both values bound.
func updateCellStmt(table, column, colType, keyColumn, keyType, newValue, keyValue string, dialect string) boundStmt {
	return boundStmt{
		SQL:  "UPDATE " + sqlIdent(table, dialect) + " SET " + sqlIdent(column, dialect) + " = ? WHERE " + sqlIdent(keyColumn, dialect) + " = ?",
		Args: []dbcore.Value{bindValue(newValue, colType), bindValue(keyValue, keyType)},
	}
}

// batchUpdateStmt builds one row of a batch edit: the same new value, keyed to
// one row by the full primary key. A composite key ANDs every column, so one
// statement can never touch a sibling row that shares part of the key.
func batchUpdateStmt(table, column, colType string, pks []dbcore.ColumnInfo, keyCells []string, newValue string, dialect string) boundStmt {
	var preds []string
	args := make([]dbcore.Value, 0, 1+len(pks))
	args = append(args, bindValue(newValue, colType))
	for i, pk := range pks {
		cell := ""
		if i < len(keyCells) {
			cell = keyCells[i]
		}
		preds = append(preds, sqlIdent(pk.Name, dialect)+" = ?")
		args = append(args, bindValue(cell, pk.Type))
	}
	sql := "UPDATE " + sqlIdent(table, dialect) + " SET " + sqlIdent(column, dialect) + " = ?"
	if len(preds) > 0 {
		sql += " WHERE " + strings.Join(preds, " AND ")
	}
	return boundStmt{SQL: sql, Args: args}
}
