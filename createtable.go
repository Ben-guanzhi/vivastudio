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

// keyClauseSupported reports whether the engine can declare primary-key columns
// at all.
//
// Trino cannot: its grammar has no PRIMARY KEY clause, and a live 476 answered a
// drafted key column with `Unknown type 'KEY("id")'` — the parser reads the
// clause as a column type. ClickHouse also has no PRIMARY KEY clause, but it is
// NOT excluded here: a drafted key becomes the MergeTree ORDER BY, which is what
// the engine actually consumes (see the ClickHouse branch below), so the checkbox
// means something real there.
//
// The wizard hides the checkbox where this returns false rather than collecting
// input it will not honour: a statement the server rejects is worse than an
// absent option (project rule: 跑不了的配方比没有配方更糟).
func keyClauseSupported(dialect string) bool {
	return kernelKind(dialect) != string(dbcore.KindTrino)
}

// explicitNullDefaultSupported reports whether the engine accepts an explicit
// DEFAULT NULL clause on a column.
//
// Trino does not: its grammar takes only a literal or a function there, and a
// live 476 answered a drafted nullable column with
// `ParsingException: mismatched input 'DEFAULT'. Expecting: ')', ','`. The clause
// is redundant anyway — a column with no DEFAULT already defaults to NULL — so
// omitting it on Trino costs nothing and makes the statement run. This was found
// by running a real sync into Trino, where it blocked the table creation even
// after the primary-key clause was dropped.
func explicitNullDefaultSupported(dialect string) bool {
	return kernelKind(dialect) != string(dbcore.KindTrino)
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
	// A key column only means something on an engine that can express one. On
	// Trino the drafted key must NOT leak into the statement: the grammar has no
	// PRIMARY KEY clause (a live 476 read it as a column type and answered
	// `Unknown type 'KEY("id")'`), and the sync path feeds source columns straight
	// into this function, so a key carried over from PostgreSQL/MySQL would make
	// the whole sync fail on a statement the source never asked for. The wizard
	// hides the checkbox for the same reason (keyClauseSupported).
	keysOK := keyClauseSupported(dialect)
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
		if d.IsPrimaryKey && keysOK {
			// The key moves to a table-level clause below.
			parts = []string{ident(n), d.Type}
			keys = append(keys, ident(n))
		}
		// Nullability follows the DRAFT, not the key flag, when the engine cannot
		// express a key: a dropped key column must not silently become nullable
		// just because the key clause could not be written.
		// Engines that carry nullability in the type wrapper never get the clause
		// (see the branch below): it does not exist there, and the bare type is
		// already the NOT NULL form.
		if !d.Nullable && !(d.IsPrimaryKey && keysOK) && !nullableTypeWrapped(dialect) {
			parts = append(parts, "NOT NULL")
		}
		if strings.TrimSpace(d.Default) != "" {
			parts = append(parts, "DEFAULT "+designerLiteral(d.Default))
		} else if d.Nullable && !(d.IsPrimaryKey && keysOK) && nullableTypeWrapped(dialect) {
			// ClickHouse states nullability as the type wrapper, the same single
			// path the designer uses (designerAddDef/designerModifyStmt): no NOT
			// NULL keyword exists there at all, and DEFAULT NULL only produces a
			// nullable column by side effect (docs/dialect-facts.md §6.1). Both
			// spellings yielded the same readback on a live 24.8, but relying on
			// the default's side effect was intent-by-accident; the wrapper is the
			// engine's own declaration. wrapNullable is idempotent, so a draft
			// whose type is already wrapped stays wrapped.
			parts = []string{ident(n), wrapNullable(d.Type, d.Nullable, dialect)}
		} else if d.Nullable && !(d.IsPrimaryKey && keysOK) && explicitNullDefaultSupported(dialect) {
			// A primary-key column gets no DEFAULT clause. The source can report
			// its key as nullable — SQLite's INTEGER PRIMARY KEY does exactly that
			// — and MySQL then rejects the table outright: a live 8.4 answered
			// Error 1171 "All parts of a PRIMARY KEY must be NOT NULL" to
			// `id` INTEGER DEFAULT NULL with PRIMARY KEY (`id`). Leaving the clause
			// off is the fix that keeps the nullability the source declared: the
			// same live server stores that column as NOT NULL implicitly, and
			// adding NOT NULL explicitly alongside DEFAULT NULL is a different
			// error (1067, invalid default value).
			parts = append(parts, "DEFAULT NULL")
		}
		defs = append(defs, "  "+strings.Join(parts, " "))
	}
	if len(keys) > 0 {
		if kernelKind(dialect) == string(dbcore.KindClickHouse) {
			// ClickHouse has no PRIMARY KEY clause: a MergeTree table's key is its
			// ORDER BY, and the columns must NOT be declared inline either. The
			// ORDER BY clause is emitted after the engine below.
		} else {
			defs = append(defs, "  PRIMARY KEY ("+strings.Join(keys, ", ")+")")
		}
	}
	qname := ident(name)
	if strings.TrimSpace(schema) != "" {
		// The schema is a dotted PATH where an engine addresses a catalog and a
		// schema together — Trino's "memory.default" — so each part is quoted on its
		// own. Quoting the whole string asked for a single identifier named
		// "memory.default", which a live 476 rejected while a sync into Trino was
		// being proven end to end. A one-part schema is unaffected.
		parts := strings.Split(schema, ".")
		for i, p := range parts {
			parts[i] = ident(strings.TrimSpace(p))
		}
		qname = strings.Join(parts, ".") + "." + qname
	}
	stmt := "CREATE TABLE " + qname + " (\n" + strings.Join(defs, ",\n") + "\n)"
	if kernelKind(dialect) == string(dbcore.KindClickHouse) {
		// A ClickHouse table without an ENGINE is rejected outright: a live 24.8
		// answers Error 42 "ORDER BY or PRIMARY KEY clause is missing … storage
		// MergeTree requires …". So the table wizard's statement could never run
		// on ClickHouse. MergeTree is the engine every CH deployment has, and its
		// ORDER BY is mandatory; the drafted key columns are the honest choice,
		// falling back to tuple() (valid, no ordering) when the draft has none.
		order := "tuple()"
		if len(keys) > 0 {
			order = strings.Join(keys, ", ")
		}
		stmt += "\nENGINE = MergeTree\nORDER BY " + order
	}
	// Trino's statement parser has no use for a terminating semicolon and rejects
	// one outright: a live 476 answered `ParsingException: mismatched input ';'`
	// to a statement that ran fine without it (both shapes measured through the
	// same execOne call a sync uses). Every other engine either requires it or
	// ignores it, so only Trino omits it.
	if !statementSemicolonSupported(dialect) {
		return stmt, nil
	}
	return stmt + ";", nil
}

// statementSemicolonSupported reports whether a single executed statement may end
// with a semicolon. Trino's grammar does not allow one (measured; the engine
// parses the statement as complete at the closing paren), so a caller that sends
// the text as-is — every programmatic path, unlike the editor's statement splitter
// — must omit it.
func statementSemicolonSupported(dialect string) bool {
	return kernelKind(dialect) != string(dbcore.KindTrino)
}
