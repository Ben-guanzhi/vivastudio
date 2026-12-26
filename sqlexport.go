package main

// sqlexport.go — the SQL-text exporter (导出为 SQL / 生成全部 INSERT / 复制为
// SQL / 多表导出). These paths have no parameter channel: the output is a file
// or a console buffer the user replays later. So a value has to be rendered as
// a literal, and whether a literal is correct is a dialect fact.
//
// Verified on live servers (each probe delivered as a FILE through docker cp, so
// no shell quoting layer could alter the bytes the parser saw):
//
//	mysql 8.4        'tail\'  -> ERROR 1064 (unterminated string)
//	                 'tail\\' -> stored tail\  (CHAR_LENGTH 5)
//	clickhouse 24.8  'tail\'  -> SYNTAX_ERROR (Single quoted string is not closed)
//	                 'tail\\' -> stored tail\  (length 5, hex 7461696C5C)
//	postgres 16      standard_conforming_strings = on
//	                 'tail\'  -> stored tail\  (length 5)
//	                 'tail\\' -> stored tail\\ (length 6)   <- doubling CORRUPTS
//	oracle 23        'tail\'  -> DUMP 116,97,105,108,92 (length 5)
//	                 'tail\\' -> length 6                   <- doubling CORRUPTS
//	mssql 2022       N'tail\' -> chars 5
//	                 N'tail\\'-> chars 6                    <- doubling CORRUPTS
//	sqlite (builtin) 'tail\'  -> len 5
//	                 'tail\\' -> len 6                      <- doubling CORRUPTS
//
// Exactly two families read \ inside a quoted string as an escape: MySQL and
// ClickHouse. Doubling unconditionally — the obvious fix — silently changes the
// stored bytes on the other five, so the exporter must know the engine it is
// writing for. That is why the dialect rides the result view (db.go) instead of
// being passed by every caller: an export task runs later, possibly after the
// user closed the connection it came from.
//
// Binary values are the second reason. The grid shows a BLOB as
// "<blob 11 bytes>" (the kernel's display form); writing that label into an
// export file puts a sentence where the bytes belong. The raw bytes are
// available (resultView.Blobs), and each engine has a literal form that lands
// them intact — verified: X'..' on MySQL/ClickHouse/SQLite, '\x..' on
// PostgreSQL, 0x.. on MSSQL, HEXTORAW('..') on Oracle.

import (
	"fmt"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// exportEscapesBackslash reports whether one dialect reads \ inside a
// single-quoted literal as an escape character, so the exporter must double it.
//
// Only the two engines verified above answer yes. Everything else rides the
// ANSI reading, which is also the safe default: doubling on an ANSI engine
// changes the stored data, while not doubling on an unknown engine only fails
// loudly when the file is replayed.
// noBackslashEscapesProbeSQL returns the statement that reads the session
// flag overriding the dialect's backslash-escape default, and whether the
// engine has such a flag at all. Only MySQL can flip it (exportEscapesBackslash
// above), so only MySQL is asked. It lives here because this file owns the
// escape rules; the connection layer just runs the statement.
func noBackslashEscapesProbeSQL(kind string) (string, bool) {
	if kernelKind(kind) == string(dbcore.KindMySQL) {
		return "SELECT @@sql_mode", true
	}
	return "", false
}

func exportEscapesBackslash(dialect string) bool {
	switch kernelKind(dialect) {
	case string(dbcore.KindMySQL), "clickhouse":
		return true
	default:
		return false
	}
}

// exportIdent and exportTableName are the exporter's view of the app's one
// identifier rule (ident.go's sqlIdent/sqlTable), kept under these names because
// the exporter's own tests and comments speak of them. The rule, the engines it
// was verified on, and why quoting is unconditional are all documented there.
func exportIdent(s, dialect string) string { return sqlIdent(s, dialect) }

func exportTableName(schema, table, dialect string) string {
	return sqlTable(schema, table, dialect)
}

// exportBlobLiteral renders raw bytes as a literal that lands them unchanged.
func exportBlobLiteral(b []byte, dialect string) string {
	up := strings.ToUpper(fmt.Sprintf("%X", b))
	switch kernelKind(dialect) {
	case "postgres":
		// bytea takes the \x spelling inside an ordinary string literal
		// (verified: octet_length 5).
		return "'\\x" + strings.ToLower(fmt.Sprintf("%x", b)) + "'"
	case "mssql":
		// 0x is the binary literal (verified: DATALENGTH 5).
		return "0x" + up
	case "oracle":
		// A BLOB column needs the conversion (verified on Oracle 23: 5 bytes).
		return "HEXTORAW('" + up + "')"
	case "dm":
		// DM8 is Oracle-family: HEXTORAW verified live on dm8 (2026-12-25,
		// TestPluginLiveSQLExportReplayMSSQLOracleDM8 round-trips 6 bytes
		// 00 01 41 27 5C FF through a BLOB column and back via Blobs).
		return "HEXTORAW('" + up + "')"
	default:
		// MySQL, ClickHouse, SQLite and the ANSI engines: X'hex' (verified on
		// all three; DuckDB and Trino follow the standard spelling).
		return "X'" + up + "'"
	}
}

// blobLabelPrefix and blobLabelSuffix split the kernel's BLOB display form
// ("<blob 11 bytes>", dbcore.Value.String) so the exporter can recognise it.
const (
	blobLabelPrefix = "<blob "
	blobLabelSuffix = " bytes>"
)

// looksLikeBlobLabel reports whether a cell holds the display label of a BLOB
// rather than data. Such a cell carries no value unless the view kept its bytes.
func looksLikeBlobLabel(text string) bool {
	// The length guard is not paranoia: "<blob bytes>" carries both the prefix
	// and the suffix, and they OVERLAP there, so slicing between them would
	// panic on a reversed range. A real label has digits in the middle.
	if len(text) < len(blobLabelPrefix)+len(blobLabelSuffix) {
		return false
	}
	if !strings.HasPrefix(text, blobLabelPrefix) || !strings.HasSuffix(text, blobLabelSuffix) {
		return false
	}
	digits := text[len(blobLabelPrefix) : len(text)-len(blobLabelSuffix)]
	if digits == "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// exportViewEscapes decides whether one view's values need their backslashes
// doubled: the dialect's own rule, minus a session that switched it off. The
// override only ever removes escaping, so a view can never ask for doubling on
// an engine that reads \ literally — the combination that would corrupt data.
func exportViewEscapes(res *resultView) bool {
	return exportEscapesBackslash(res.Dialect) && !res.NoBackslashEscapes
}

// exportLiteral renders one cell as a SQL literal for one dialect.
//
// The NULL glyph becomes NULL; a retained BLOB becomes a binary literal;
// anything else is a quoted string. The quote doubles on every engine, and the
// backslash doubles only where the engine reads it as an escape.
//
// Numbers stay quoted, as they were: PostgreSQL coerces a quoted number into a
// numeric column on insert (verified: '7' landed as 7 and i+1 gave 8), and
// MSSQL/Oracle do the same, so quoting is portable where a bare value from a
// text column would not be.
func exportLiteral(text string, blob []byte, hasBlob bool, dialect string, escapes bool) string {
	if hasBlob {
		return exportBlobLiteral(blob, dialect)
	}
	if text == NULLMark {
		return "NULL"
	}
	q := "'" + strings.ReplaceAll(text, "'", "''") + "'"
	if escapes {
		q = strings.ReplaceAll(q, `\`, `\\`)
	}
	if kernelKind(dialect) == "mssql" {
		// Without N, SQL Server parses the literal in the database's default
		// collation code page and turns characters outside it into '?'
		// (verified live: '多字节 ✓' landed as '??? ?').
		q = "N" + q
	}
	return q
}

// sqlOf renders a result as INSERT statements (round-trippable data export).
//
// The engine's own facts ride the result view: Dialect picks the identifier
// style and the binary literal form, EscapesBackslash decides the backslash. A
// view built without a connection (a test, or a hand-made result) gets the ANSI
// reading, which is correct for SQLite — the built-in engine.
func sqlOf(res *resultView, table string) []byte {
	if res == nil {
		return nil
	}
	dialect := res.Dialect
	escapes := exportViewEscapes(res)
	var sb strings.Builder
	t := table
	if t == "" {
		t = "exported"
	}
	qt := exportIdent(t, dialect)
	for i, row := range res.Rows {
		sb.WriteString("INSERT INTO " + qt + " (")
		for j, col := range res.Columns {
			if j > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(exportIdent(col, dialect))
		}
		sb.WriteString(") VALUES (")
		for j := range res.Columns {
			if j > 0 {
				sb.WriteString(", ")
			}
			text := ""
			if j < len(row) {
				text = row[j]
			}
			blob, hasBlob := res.Blobs[i*1000+j]
			if !hasBlob && looksLikeBlobLabel(text) {
				// A BLOB label with no bytes behind it: writing the label would
				// export a sentence in place of the value, and writing NULL
				// would drop data the user asked for. Say so in the file
				// instead (铁律一) — the reader sees exactly which cell is
				// unavailable rather than getting a plausible wrong value.
				sb.WriteString("'" + tr("«BLOB 字节未保留，无法导出»") + "'")
				continue
			}
			sb.WriteString(exportLiteral(text, blob, hasBlob, dialect, escapes))
		}
		sb.WriteString(");\n")
	}
	return []byte(sb.String())
}
