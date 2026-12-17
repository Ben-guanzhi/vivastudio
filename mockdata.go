package main

// mockdata.go — the mock data generator (DBeaver's mock data generator):
// fill a table with plausible fake rows so a development schema has data to
// test against. The generator is pure: a seeded RNG makes the output
// deterministic, so tests can assert exact values and a user regenerating
// with the same seed gets the same rows.
//
// The first version produces an INSERT script into a fresh console instead
// of writing straight to the table: the user reviews it, exactly like the
// "generate INSERTs" action does.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// mockKind is the value family one column's fake data belongs to.
type mockKind int

const (
	mockInt mockKind = iota
	mockFloat
	mockText
	mockDate
	mockBool
	mockBinary
)

// inferMockKind maps a column's declared type onto a value family. The
// match is on the type's first word, upper-cased, so "VARCHAR(64)" and
// "varchar" land the same way; an unknown type falls back to text, which is
// a valid literal for every engine this client speaks.
func inferMockKind(colType string) mockKind {
	word := colType
	if i := strings.IndexAny(word, "( "); i >= 0 {
		word = word[:i]
	}
	switch strings.ToUpper(strings.TrimSpace(word)) {
	case "INT", "INTEGER", "BIGINT", "SMALLINT", "TINYINT", "SERIAL", "BIGSERIAL":
		return mockInt
	case "DECIMAL", "NUMERIC", "FLOAT", "DOUBLE", "REAL", "MONEY":
		return mockFloat
	case "DATE", "TIME", "DATETIME", "TIMESTAMP", "TIMESTAMPTZ":
		return mockDate
	case "BOOL", "BOOLEAN", "BIT":
		return mockBool
	case "BLOB", "BINARY", "VARBINARY", "BYTEA", "IMAGE":
		return mockBinary
	default:
		return mockText
	}
}

// mockPlan is what the dialog collects: how many rows, how sparse the
// nullable columns are, and the seed that makes regeneration reproducible.
type mockPlan struct {
	Rows      int
	NullRatio int // percent 0..100; primary keys ignore it
	Seed      int64
}

// mockRow is one generated row: display values keyed by column name, already
// quoted for the INSERT statement.
type mockRow map[string]string

// generateMockRows produces n rows for the given columns. A primary key
// column is filled with a unique increasing value (row index) rather than a
// random one: a duplicate key would make half the script fail on insert.
func generateMockRows(columns []dbcore.ColumnInfo, plan mockPlan, r *mockRand) []mockRow {
	rows := make([]mockRow, 0, plan.Rows)
	for i := 0; i < plan.Rows; i++ {
		row := mockRow{}
		for _, col := range columns {
			kind := inferMockKind(col.Type)
			isKey := col.IsPrimaryKey
			value := mockValue(kind, col.Name, i, plan, r, isKey)
			row[col.Name] = value
		}
		rows = append(rows, row)
	}
	return rows
}

// mockValue renders one cell. The null check comes before everything except
// a primary key: a key must never be NULL or the insert loses its address.
func mockValue(kind mockKind, name string, row int, plan mockPlan, r *mockRand, isKey bool) string {
	if !isKey && plan.NullRatio > 0 && r.Intn(100) < plan.NullRatio {
		return NULLMark
	}
	switch kind {
	case mockInt:
		if isKey {
			return strconv.Itoa(row + 1)
		}
		return strconv.Itoa(r.Intn(100000))
	case mockFloat:
		if isKey {
			return strconv.FormatFloat(float64(row+1), 'f', 2, 64)
		}
		return strconv.FormatFloat(r.Float64()*10000, 'f', 2, 64)
	case mockBool:
		if isKey {
			return "1"
		}
		if r.Intn(2) == 0 {
			return "1"
		}
		return "0"
	case mockDate:
		// Dates walk forward from 2024-01-01, one day per row, so a range
		// query against generated data has something to find.
		t := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, row%3650)
		return t.Format("2006-01-02")
	case mockBinary:
		if isKey {
			return strconv.Itoa(row + 1)
		}
		return fmt.Sprintf("%08x", r.Uint64())
	default:
		if isKey {
			return name + "-" + strconv.Itoa(row+1)
		}
		return mockTextValue(name, row, r)
	}
}

// mockTextValue picks from a small word pool: readable text beats random
// noise when the generated rows are eyeballed in the grid.
func mockTextValue(name string, row int, r *mockRand) string {
	words := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot",
		"golf", "hotel", "india", "juliet", "kilo", "lima"}
	w := words[r.Intn(len(words))]
	return w + "-" + name + "-" + strconv.Itoa(row%97)
}

// sqlLiteral renders one value as a SQL LITERAL — for generated review text
// only. The NULL glyph becomes NULL, a numeric-looking text on a numeric
// column stays bare, everything else is a quoted string; the column's
// declared type decides the numeric branch (a text column holding "123" must
// stay a string).
//
// It lives beside its only non-test caller because it is NOT the way to write
// a value the user supplied: those bind (see gridbind.go). A literal cannot
// be made safe for every engine — MySQL's default sql_mode treats \ as an
// escape inside quotes, so a value ending in a backslash would swallow the
// closing quote. The mock generator's own pool (words, digits, dates, hex)
// contains no quote or backslash, which is what makes text generation here
// safe; a generator that ever accepts user text must bind instead.
func sqlLiteral(text, colType string) string {
	if text == NULLMark {
		return "NULL"
	}
	t := strings.ToLower(colType)
	numeric := strings.Contains(t, "int") || strings.Contains(t, "real") ||
		strings.Contains(t, "float") || strings.Contains(t, "double") ||
		strings.Contains(t, "decimal") || strings.Contains(t, "numeric") ||
		strings.Contains(t, "number") || strings.Contains(t, "serial")
	if numeric {
		if _, err := strconv.ParseInt(text, 10, 64); err == nil {
			return text
		}
		if _, err := strconv.ParseFloat(text, 64); err == nil {
			return text
		}
	}
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

// mockScript renders the rows as one multi-row INSERT per statement batch.
//
// This is the GENERATE-TEXT path, not an executing one: the script lands in a
// console for the user to review and run (architecture §1 rule 2), so values
// must be literals here — there is no parameter channel in a text file. That
// is safe for THIS generator alone: every value comes from mockValue's own
// pool (words, digits, dates, hex), never from user input, so no value can
// carry a quote or a backslash. sqlLiteral still escapes quotes as it always
// has; a generator that ever accepts user-supplied text must bind instead.
// Batches of 100 keep a 10,000-row generation from becoming one gigantic
// statement the server refuses.
//
// Identifiers are quoted FOR THE ENGINE (exportIdent), not uniformly with ANSI
// double quotes: a live MySQL 8.4 rejected the generated
// INSERT INTO "zz_m" ("id", "name") VALUES (1, 'a') with ERROR 1064, because
// without ANSI_QUOTES a double-quoted name reads as a string. The script lands in
// the editor for the user to run, so its shape has to parse on that engine. An
// empty dialect means the ANSI spelling, which is what the built-in engine wants.
func mockScript(table string, columns []dbcore.ColumnInfo, rows []mockRow, plan mockPlan, dialect string) string {
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = exportIdent(c.Name, dialect)
	}
	var b strings.Builder
	b.WriteString(tr("-- 模拟数据：") + strconv.Itoa(plan.Rows) + tr(" 行，seed ") +
		strconv.FormatInt(plan.Seed, 10) + "\n")
	const batch = 100
	for start := 0; start < len(rows); start += batch {
		end := min(start+batch, len(rows))
		b.WriteString("INSERT INTO " + exportTableName("", table, dialect) +
			" (" + strings.Join(names, ", ") + ") VALUES\n")
		for i := start; i < end; i++ {
			cells := make([]string, len(columns))
			for j, c := range columns {
				cells[j] = sqlLiteral(rows[i][c.Name], c.Type)
			}
			b.WriteString("  (" + strings.Join(cells, ", ") + ")")
			if i < end-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(";\n")
	}
	return b.String()
}

// mockColumnSet decides which columns the generator fills: the catalog's
// view when the tree has expanded the table, otherwise the browsed grid's
// column names with types unknown (they all become text, which every engine
// accepts).
func (m *model) mockColumnSet(schema, table string) ([]dbcore.ColumnInfo, bool) {
	if cols, ok := m.tableColumnsOf(schema, table); ok && len(cols) > 0 {
		return cols, true
	}
	if m.browseData != nil && m.browseTable == table {
		out := make([]dbcore.ColumnInfo, len(m.browseData.Columns))
		for i, name := range m.browseData.Columns {
			out[i] = dbcore.ColumnInfo{Name: name}
		}
		return out, false // typed = false: names only
	}
	return nil, false
}
