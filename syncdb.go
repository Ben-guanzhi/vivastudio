package main

// syncdb.go — whole-database synchronization: clone structure and data from
// one connection to another, skipping rows whose primary key already exists.
//
// The existing table-to-table transfer creates every column as TEXT and caps
// at 10k rows, which is right for a quick copy but wrong for "make local look
// like nw": types must survive, and a re-run must not duplicate rows.
//
// Dedup is keyed on the PRIMARY KEY because that is the only identity the
// schema guarantees. A table without a primary key cannot be deduplicated
// honestly, so it is reported rather than silently appended to or skipped.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// syncTableResult is one table's outcome.
type syncTableResult struct {
	Schema   string
	Table    string
	Rows     int  // source rows read
	Inserted int  // rows written to the target
	Skipped  int  // rows whose primary key already existed
	Created  bool // the target table was created by this run
	// Dedupable is false when the table has no primary key: rows can only be
	// appended, which a "skip duplicates" run must not do silently.
	Dedupable bool
	Err       string
	// TypeFallback notes a target that could not be created with the source's
	// declared types and was retried with portable ones.
	TypeFallback bool
}

// syncOutcome is one synchronization run.
type syncOutcome struct {
	Tables []syncTableResult
	// Dropped lists tables skipped before reading (e.g. engine errors).
	SkippedTables int
}

// Totals summarizes the run for the status line.
func (o syncOutcome) Totals() (rows, inserted, skipped int) {
	for _, t := range o.Tables {
		rows += t.Rows
		inserted += t.Inserted
		skipped += t.Skipped
	}
	return
}

// Summary renders the one-line report. A run that inserted nothing says so
// plainly: "0 rows" with no explanation reads like a failure.
func (o syncOutcome) Summary() string {
	rows, inserted, skipped := o.Totals()
	nopk := 0
	failed := 0
	for _, t := range o.Tables {
		if t.Err != "" {
			failed++
		}
		if !t.Dedupable && t.Rows > 0 {
			nopk++
		}
	}
	line := fmt.Sprintf(tr("%d 张表 · 读取 %d 行 · 写入 %d 行 · 跳过重复 %d 行"),
		len(o.Tables), rows, inserted, skipped)
	if nopk > 0 {
		line += fmt.Sprintf(tr(" · %d 张表无主键未去重"), nopk)
	}
	if failed > 0 {
		line += fmt.Sprintf(tr(" · %d 张表失败"), failed)
	}
	return line
}

// syncPlan is one table decided for synchronization.
type syncPlan struct {
	Schema, Table string
	Columns       []dbcore.ColumnInfo
}

// pkIndexes lists the positions of the primary-key columns, in column order.
// Empty when the table has no primary key.
func pkIndexes(cols []dbcore.ColumnInfo) []int {
	var out []int
	for i, c := range cols {
		if c.IsPrimaryKey {
			out = append(out, i)
		}
	}
	return out
}

// syncTargetType rewrites the few type names a target engine cannot store the
// source's way. It is deliberately narrow: a declared type the target accepts is
// passed through unchanged, because rewriting a name the server was happy with
// loses the width and semantics the source declared (VARCHAR(50) must not become
// an unbounded column just to be safe).
//
// What it does rewrite, and why, was measured on live servers (SQL Server 2022
// CU27, Oracle Free 23, DM8 20241022) by creating the column, writing a bound
// value and reading it back:
//
//   - SQL Server TEXT is the deprecated NON-Unicode large type: 中文 came back as
//     "?? ?" — accepted, then corrupted, the worst possible failure. NVARCHAR is
//     the fix, and nvarchar(max)/nvarchar(50) both round-tripped the value.
//   - SQL Server has no BOOLEAN ("Cannot find data type BOOLEAN") and its
//     TIMESTAMP is a rowversion that refuses an explicit insert, so bit and
//     datetime2 are the spellings that work.
//   - Oracle rejects TEXT outright (ORA-00902), and its text types are
//     VARCHAR2/CLOB; CLOB round-tripped the hostile value. Oracle has no BOOLEAN
//     either, so NUMBER(1) stands in (a bound bool stores as 1).
//   - DM8 rejects BOOLEAN (Error -6119) but stores Unicode in TEXT correctly, so
//     only the boolean spelling changes there.
//
// PostgreSQL, MySQL and SQLite need none of this and are left alone: they were
// already verified to take the names the app emits, and guessing on their behalf
// would be a change without evidence.
func syncTargetType(t, dialect string) string {
	upper := strings.ToUpper(strings.TrimSpace(t))
	// The declared width, when the name carries one: "VARCHAR(50)" -> "(50)".
	width := ""
	if i := strings.IndexByte(upper, '('); i >= 0 && strings.HasSuffix(upper, ")") {
		width = strings.TrimSpace(t[i:])
	}
	// bare is the type name without its width: "VARCHAR(50)" -> "VARCHAR".
	bare := upper
	if i := strings.IndexByte(upper, '('); i >= 0 {
		bare = strings.TrimSpace(upper[:i])
	}
	switch kernelKind(dialect) {
	case string(dbcore.KindMSSQL):
		switch {
		case strings.Contains(bare, "BOOL"):
			return "bit"
		case bare == "TEXT", bare == "NTEXT", bare == "CLOB":
			return "nvarchar(max)"
		case bare == "VARCHAR":
			// Keep the width, change the character set: VARCHAR corrupts
			// non-ASCII, NVARCHAR does not (both measured).
			if width == "" {
				return "nvarchar(max)"
			}
			return "nvarchar" + width
		case bare == "CHAR", bare == "NCHAR":
			// The fixed-width pair: NCHAR keeps the padding semantics.
			if width == "" {
				return "nchar(1)"
			}
			return "nchar" + width
		case bare == "TIMESTAMP":
			// SQL Server's TIMESTAMP is a rowversion, not a point in time.
			return "datetime2"
		}
	case string(dbcore.KindOracle):
		switch {
		case strings.Contains(bare, "BOOL"):
			return "NUMBER(1)"
		case bare == "TEXT", bare == "LONGTEXT", bare == "MEDIUMTEXT":
			return "CLOB"
		case bare == "DOUBLE", bare == "DOUBLE PRECISION":
			// Oracle has DOUBLE PRECISION; a bare DOUBLE is not its name.
			if strings.HasPrefix(bare, "DOUBLE") && !strings.Contains(bare, "PRECISION") {
				return "BINARY_DOUBLE"
			}
		}
	case string(dbcore.KindDM):
		if strings.Contains(bare, "BOOL") {
			return "NUMBER(1)"
		}
	case string(dbcore.KindTrino):
		// Trino has no TEXT type at all: a live 476 answered a SQLite source's
		// TEXT column with `Unknown type 'TEXT' for column "name"`. Its text type
		// is VARCHAR (unbounded when no width is given), and its boolean is a real
		// BOOLEAN, so only the text family is rewritten.
		switch {
		// A WIDTHED text type keeps its width: varchar(80) means 80 characters in
		// Trino just as it does elsewhere.
		case (bare == "NVARCHAR" || bare == "NVARCHAR2" || bare == "CHARACTER VARYING") && width != "":
			return "varchar" + width
		case bare == "TEXT", bare == "NTEXT", bare == "CLOB", bare == "LONGTEXT",
			bare == "MEDIUMTEXT", bare == "TINYTEXT", bare == "STRING",
			bare == "NVARCHAR", bare == "NVARCHAR2", bare == "LONGVARCHAR",
			bare == "CHARACTER VARYING":
			return "varchar"
		}
	}
	return t
}

// portableColumnType maps a source type onto one every supported engine
// accepts. Used only when the target rejects the declared type — the first
// attempt always uses the real type so precision and semantics survive. The
// engine-specific corrections live in syncTargetType, which runs first.
func portableColumnType(t string) string {
	upper := strings.ToUpper(t)
	switch {
	case strings.Contains(upper, "INT"), strings.Contains(upper, "SERIAL"):
		return "BIGINT"
	// NUMBER is Oracle and DM8's numeric spelling and must map before the
	// CHAR/TEXT catch-all, or a precision-bearing column degrades to TEXT.
	case strings.Contains(upper, "NUMERIC"), strings.Contains(upper, "DECIMAL"),
		strings.Contains(upper, "NUMBER"), strings.Contains(upper, "MONEY"):
		return "NUMERIC(38,10)"
	case strings.Contains(upper, "FLOAT"), strings.Contains(upper, "DOUBLE"),
		strings.Contains(upper, "REAL"):
		return "DOUBLE PRECISION"
	case strings.Contains(upper, "BOOL"):
		return "BOOLEAN"
	case strings.Contains(upper, "DATE"), strings.Contains(upper, "TIME"),
		strings.Contains(upper, "TIMESTAMP"):
		return "TIMESTAMP"
	case strings.Contains(upper, "JSON"):
		return "TEXT"
	case strings.Contains(upper, "UUID"):
		return "VARCHAR(36)"
	case strings.Contains(upper, "BLOB"), strings.Contains(upper, "BYTEA"),
		strings.Contains(upper, "VARBINARY"):
		return "BLOB"
	case strings.Contains(upper, "CHAR"), strings.Contains(upper, "TEXT"),
		strings.Contains(upper, "CLOB"):
		return "TEXT"
	}
	return "TEXT"
}

// syncCreateDDL builds the target's CREATE TABLE from the source's columns.
// The dialect decides identifier quoting and the type spelling; the column list
// keeps the source's nullability, defaults and primary key.
//
// syncTargetType runs on BOTH paths. The portable one matters just as much:
// portableColumnType emits generic names (TEXT, BOOLEAN) that Oracle rejects
// outright, so a sync that fell back and then still failed would report the
// ORIGINAL error and hide why.
func syncCreateDDL(table string, cols []dbcore.ColumnInfo, dialect string, portable bool) (string, error) {
	return syncCreateDDLIn("", table, cols, dialect, portable)
}

// syncCreateDDLIn is syncCreateDDL with the target schema named.
//
// The schema matters on engines whose CREATE TABLE cannot fall back to the
// connection's default scope — measured on Trino, which needs catalog.schema
// ("memory.default.zs") and reports a bare name as a missing table. Every other
// engine in the matrix resolves "" to its default scope, so the caller passes the
// schema only where the engine requires it (trinoCreateSchema below) and the
// already-verified engines keep byte-identical statements.
func syncCreateDDLIn(schema, table string, cols []dbcore.ColumnInfo, dialect string, portable bool) (string, error) {
	if len(cols) == 0 {
		return "", errors.New(tr("没有列可建表"))
	}
	draft := make([]colDraft, len(cols))
	for i, c := range cols {
		typ := c.Type
		if portable || typ == "" {
			typ = portableColumnType(c.Type)
		}
		typ = syncTargetType(typ, dialect)
		def := ""
		if c.Default != nil {
			def = *c.Default
		}
		draft[i] = colDraft{
			Name:         c.Name,
			Type:         typ,
			Nullable:     c.Nullable,
			Default:      def,
			IsPrimaryKey: c.IsPrimaryKey,
		}
	}
	return createTableDDL(schema, table, draft, dialect)
}

// syncKeyOf renders one row's primary-key identity, so source and target rows
// can be compared as strings. NULL is a distinct token: two NULLs are not
// "equal" in SQL but for de-duplication a row missing its key is its own key.
func syncKeyOf(row []string, pk []int) string {
	parts := make([]string, len(pk))
	for i, idx := range pk {
		if idx < len(row) {
			parts[i] = row[idx]
		} else {
			parts[i] = ""
		}
	}
	return strings.Join(parts, "\x1f")
}

// syncFilterRows drops rows whose key is already on the target. It also dedups
// WITHIN the current page, because a source table can hold repeated keys when
// it was built without constraints.
func syncFilterRows(rows [][]string, pk []int, existing map[string]bool) (keep [][]string, skipped int) {
	for _, row := range rows {
		key := syncKeyOf(row, pk)
		if existing[key] {
			skipped++
			continue
		}
		existing[key] = true
		keep = append(keep, row)
	}
	return
}

// syncIdent quotes an identifier for the target dialect. It is the app's one
// identifier rule (ident.go), shared with the exporter and the DDL generators so
// a cross-engine copy, an exported script and a generated ALTER cannot drift
// apart on quoting. SQL Server is included there for a reason measured on a live
// 2022: its brackets work whether or not the session has QUOTED_IDENTIFIER on.
func syncIdent(s, dialect string) string { return sqlIdent(s, dialect) }

// syncTableName qualifies a table for a sync statement. An empty schema keeps the
// bare quoted name — the spelling every already-verified engine uses — while a
// schema is applied per PART so "memory.default" becomes "memory"."default": Trino
// identifies the catalog by a dotted prefix that is itself two identifiers.
func syncTableName(schema, table, dialect string) string {
	if strings.TrimSpace(schema) == "" {
		return syncIdent(table, dialect)
	}
	// The schema is a dotted PATH, not one identifier: Trino's "memory.default" is
	// catalog + schema, and quoting the whole string would ask for a table named
	// "memory.default" inside the current catalog. Each part is quoted on its own,
	// which is also correct for an ordinary single-part schema.
	parts := strings.Split(schema, ".")
	for i, p := range parts {
		parts[i] = syncIdent(strings.TrimSpace(p), dialect)
	}
	return strings.Join(parts, ".") + "." + syncIdent(table, dialect)
}

// syncSelectKeysSQL reads the target's existing primary keys, so a re-run
// writes only what is genuinely new.
func syncSelectKeysSQL(table string, cols []dbcore.ColumnInfo, pk []int, dialect string) string {
	return syncSelectKeysSQLIn("", table, cols, pk, dialect)
}

// syncSelectKeysSQLIn is syncSelectKeysSQL with the target's schema named, for the
// engines whose statements cannot fall back to a default scope (see
// targetCreateSchema). Every other engine keeps the bare name it had.
func syncSelectKeysSQLIn(schema, table string, cols []dbcore.ColumnInfo, pk []int, dialect string) string {
	if len(pk) == 0 {
		return ""
	}
	names := make([]string, len(pk))
	for i, idx := range pk {
		names[i] = syncIdent(cols[idx].Name, dialect)
	}
	return "SELECT " + strings.Join(names, ", ") + " FROM " + syncTableName(schema, table, dialect)
}

// syncInsertChunk is how many rows one bound INSERT carries. 200 rows of a
// wide table is a few thousand placeholders — well inside what drivers accept,
// and small enough that a failure names a bounded range.
const syncInsertChunk = 200

// syncInsertRows writes rows with BOUND parameters, never spliced text. The
// file-import path builds literals (a CSV cell has no type to keep), but a
// database-to-database copy has no excuse: a value containing a quote or a
// semicolon must be data, and the rule is that user values bind.
//
// A NULL cell (the grid's NULL marker) binds NULL; an empty text cell binds
// the empty string — the grid distinguishes the two, and collapsing "" to
// NULL would change NOT NULL / default semantics on the target. A BLOB column
// binds its raw bytes when the read kept them, so a binary value survives
// instead of arriving as the grid's "<blob 12 bytes>" placeholder text.
func (c *dbConn) syncInsertRows(ctx context.Context, table string, cols []dbcore.ColumnInfo, headers []string, rows [][]string, blobs map[int][]byte) (int, error) {
	dialect := c.dialectName()
	indexByLower := map[string]int{}
	types := map[string]string{}
	for i, col := range cols {
		indexByLower[strings.ToLower(col.Name)] = i
		types[strings.ToLower(col.Name)] = col.Type
	}
	var positions []int // source column index per target column
	var names []string  // quoted target column names
	for i, h := range headers {
		if _, ok := indexByLower[strings.ToLower(h)]; !ok {
			continue // the target has no such column
		}
		names = append(names, syncIdent(h, dialect))
		positions = append(positions, i)
	}
	if len(names) == 0 {
		return 0, errors.New(tr("源列与目标列没有交集，无法按列名匹配"))
	}
	isBlob := make([]bool, len(names))
	isBool := make([]bool, len(names))
	isTime := make([]bool, len(names))
	colType := make([]string, len(names))
	for j, name := range names {
		bare := strings.Trim(strings.Trim(strings.ToLower(name), "\""), "`")
		typesUp := strings.ToUpper(types[bare])
		colType[j] = typesUp
		isBlob[j] = strings.Contains(typesUp, "BLOB") ||
			strings.Contains(typesUp, "BYTEA") ||
			strings.Contains(typesUp, "VARBINARY")
		isBool[j] = strings.Contains(typesUp, "BOOL")
		// A timestamp read out of one engine arrives as text ("2026-01-02 ...").
		// Bind it as a time value so the target's TIMESTAMP/TIMESTAMP columns
		// accept it under strict mode instead of rejecting it.
		isTime[j] = strings.Contains(typesUp, "TIMESTAMP") ||
			strings.Contains(typesUp, "DATE") ||
			strings.Contains(typesUp, "TIME")
	}
	one := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ") + ")"
	quoteCols := make([]string, len(names))
	copy(quoteCols, names)

	inserted := 0
	for start := 0; start < len(rows); start += syncInsertChunk {
		end := min(start+syncInsertChunk, len(rows))
		var tuple []string
		var args []dbcore.Value
		for ri := start; ri < end; ri++ {
			row := rows[ri]
			tuple = append(tuple, one)
			for j, p := range positions {
				text := ""
				if p < len(row) {
					text = row[p]
				}
				// 空字符串是一个真实值，和 NULL 不同：空单元格绑定 ""，只有
				// 网格的 NULL 标记才绑定 NULL。以前的 `"" || NULLMark` 把空串
				// 也变成了 NULL，导致目标列上的 NOT NULL / 默认值语义被改变。
				if text == NULLMark {
					args = append(args, dbcore.Value{Kind: dbcore.ValNull})
					continue
				}
				// A BLOB column binds its raw bytes when the read kept them;
				// the text form ("<blob 12 bytes>") is a label, not a value.
				if isBlob[j] {
					if raw, ok := blobs[ri*1000+p]; ok {
						args = append(args, dbcore.Value{Kind: dbcore.ValBlob, B: raw})
						continue
					}
				}
				// A boolean column: bind 1/0 so a text "true"/"false" from the
				// source is stored as a real boolean on the target.
				if isBool[j] {
					args = append(args, dbcore.Value{Kind: dbcore.ValBool, Bool: text == "true" || text == "1" || text == "t"})
					continue
				}
				// A timestamp column: bind as a time value so the target's
				// TIMESTAMP/DATE/TIME columns accept the source's text form
				// under strict mode. A parse that fails is left as text — the
				// caller reports the type as portable, and a value the target
				// cannot bind is reported rather than silently wrong.
				if isTime[j] {
					if t, err := time.Parse(time.RFC3339Nano, text); err == nil {
						args = append(args, dbcore.Value{Kind: dbcore.ValTime, T: t})
						continue
					}
				}
				// A NUMERIC column binds a number, not its text form. Strict engines
				// refuse the implicit conversion outright — a live Trino 476 answered
				// an integer column bound as varchar with "Insert query has
				// mismatched column types: Table: [integer, …], Query: [varchar(1),
				// …]" — while the lenient ones accept either, so binding the declared
				// type is what works everywhere. bindValue is the same converter the
				// grid's writes use; text that is not a number falls back to text,
				// which the server then reports rather than the value being dropped.
				if v := bindValue(text, colType[j]); v.Kind != dbcore.ValText {
					args = append(args, v)
					continue
				}
				args = append(args, dbcore.Value{Kind: dbcore.ValText, S: text})
			}
		}
		// The schema is resolved here rather than threaded through: this method
		// runs on the TARGET connection, so it already knows the engine and profile
		// that decide whether a schema must be named (targetCreateSchema).
		stmt := "INSERT INTO " + syncTableName(targetCreateSchema(c), table, dialect) + " (" +
			strings.Join(quoteCols, ", ") + ") VALUES " + strings.Join(tuple, ", ")
		if _, err := c.execOneArgs(ctx, stmt, args...); err != nil {
			return inserted, fmt.Errorf("第 %d 行附近：%w", start+1, err)
		}
		inserted += end - start
	}
	return inserted, nil
}

// syncPageSize is how many source rows one read carries. Large enough to
// keep the round trips down, small enough that a million-row table never
// lands in memory at once.
const syncPageSize = 1000

// dialectName is the target's SQL dialect for DDL generation. The profile's
// kind is normalized so a MariaDB connection builds MySQL syntax.
func (c *dbConn) dialectName() string { return kernelKind(c.Profile.Kind) }

// tableForeignKeys reads one table's outbound keys, used to order a sync so
// parents land before children. An engine without foreign keys returns none,
// which leaves the plan in catalog order — a fine default.
func (c *dbConn) tableForeignKeys(ctx context.Context, schema, table string) ([]dbcore.ForeignKeyInfo, error) {
	sqlD, ok := c.Driver.AsSQL()
	if !ok {
		return nil, nil
	}
	fks, err := sqlD.ListForeignKeys(ctx, schema, table)
	if err != nil {
		return nil, err
	}
	return fks, nil
}

// targetCreateSchema is the schema a CREATE TABLE must name on the target
// connection, or "" when the engine resolves its own default.
//
// Only Trino needs it: its CREATE TABLE must be catalog.schema-qualified ("memory.
// default.zs"), and a bare name is reported as a missing table (measured on a live
// 476 while proving a real sync end to end). The catalog rides the connection's
// profile (Database), the schema in Params["schema"] — the same two fields the
// kernel's DSN builder reads. Every other engine resolves "" to its default scope
// and keeps the statement it already had.
func targetCreateSchema(c *dbConn) string {
	if c == nil || kernelKind(c.dialectName()) != string(dbcore.KindTrino) {
		return ""
	}
	cat := strings.TrimSpace(c.Profile.Database)
	sch := strings.TrimSpace(c.Profile.paramsMap()["schema"])
	switch {
	case cat != "" && sch != "":
		return cat + "." + sch
	case cat != "":
		return cat
	}
	// No catalog on the profile: let the server report its own error rather than
	// inventing one (the kernel refuses with its own Chinese message about a
	// missing catalog; that text is the kernel's, not this client's UI copy, so
	// it is not quoted here or added to the translation dictionary).
	return ""
}

// syncTable copies one table from src to dst. The target is created with the
// source's real types when missing, and rows whose primary key already
// exists there are skipped — so a re-run converges instead of duplicating.
//
// A table with no primary key cannot be deduplicated. When its target already
// holds rows the run reports that and leaves the data alone: silently
// double-loading a table is the failure mode this feature must not have.
func syncTable(ctx context.Context, src, dst *dbConn, schema, table string) syncTableResult {
	res := syncTableResult{Schema: schema, Table: table}

	cols, ok := src.tableColumns(ctx, schema, table)
	if !ok || len(cols) == 0 {
		res.Err = tr("读不到该表的列（请在对象树展开一次）")
		return res
	}
	pk := pkIndexes(cols)
	res.Dedupable = len(pk) > 0

	// The target's schema, for the engines that must name one (targetCreateSchema).
	dstSchema := targetCreateSchema(dst)
	dstCols, exists := dst.tableColumns(ctx, dstSchema, table)
	if !exists {
		ddl, err := syncCreateDDLIn(dstSchema, table, cols, dst.dialectName(), false)
		if err != nil {
			res.Err = err.Error()
			return res
		}
		if _, err := dst.execOne(ctx, ddl); err != nil {
			// The declared type was rejected: retry once with portable ones
			// and say so, rather than failing the table outright.
			ddl2, err2 := syncCreateDDLIn(dstSchema, table, cols, dst.dialectName(), true)
			if err2 != nil {
				res.Err = err.Error()
				return res
			}
			if _, err2 := dst.execOne(ctx, ddl2); err2 != nil {
				res.Err = err.Error()
				return res
			}
			res.TypeFallback = true
			res.Created = true
			dstCols = cols
		} else {
			res.Created = true
			dstCols = cols
		}
	}

	// The target's current keys, so a re-run writes only what is new.
	existing := map[string]bool{}
	if len(pk) > 0 && len(dstCols) > 0 {
		if err := collectTargetKeys(ctx, dst, table, dstCols, pk, existing); err != nil {
			res.Err = err.Error()
			return res
		}
	} else if len(pk) == 0 {
		// Keyless: count what is there so an already-loaded table is skipped.
		n, err := countTableRows(ctx, dst, table)
		if err != nil {
			res.Err = err.Error()
			return res
		}
		if n > 0 {
			res.Err = tr("目标表已有数据且无主键，无法去重：已跳过")
			res.Skipped = n
			return res
		}
	}

	for page := 1; ; page++ {
		if ctx.Err() != nil {
			if res.Err == "" {
				res.Err = ctx.Err().Error()
			}
			return res
		}
		view, err := src.browseRows(ctx, schema, table, page, syncPageSize, nil, nil, nil)
		if err != nil {
			if res.Err == "" {
				res.Err = err.Error()
			}
			return res
		}
		if view == nil || len(view.Rows) == 0 {
			break
		}
		res.Rows += len(view.Rows)
		keep, skipped := syncFilterRows(view.Rows, pk, existing)
		res.Skipped += skipped
		if len(keep) > 0 {
			inserted, err := dst.syncInsertRows(ctx, table, dstCols, view.Columns, keep, view.Blobs)
			if err != nil {
				if res.Err == "" {
					res.Err = err.Error()
				}
				return res
			}
			res.Inserted += inserted
		}
		if len(view.Rows) < syncPageSize {
			break // last page
		}
	}
	return res
}

// collectTargetKeys loads the destination's existing primary keys into set.
// It pages the same way the copy does, so a large target cannot exhaust
// memory; keys are short strings, so the set is the cheap part of the run.
func collectTargetKeys(ctx context.Context, dst *dbConn, table string, cols []dbcore.ColumnInfo, pk []int, set map[string]bool) error {
	// dst knows the engine and profile that decide whether a schema must be named
	// (targetCreateSchema), so it is resolved here rather than threaded in.
	// 主键本身按走网格的 browse 路径分页读，避免一次性把大表的主键列全部拉进内存；
	// 与 syncTable 一样，只有「本页不足一页」才收尾，所以超一页的大表也不会只读第一页。
	schema := targetCreateSchema(dst)
	firstKeyOf := func(view *resultView) string {
		if len(view.Rows) == 0 {
			return ""
		}
		return syncKeyOf(view.Rows[0], pk)
	}
	var prevFirst string
	for page := 1; ; page++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		view, err := dst.browseRows(ctx, schema, table, page, syncPageSize, nil, nil, nil)
		if err != nil {
			return err
		}
		if view == nil || len(view.Rows) == 0 {
			return nil
		}
		// 插件侧的浏览协议没有 page/offset 腾（已上报内核缺陷 5）：若翻页失效，
		// 第二页起会复读第一页。主键在同一张表里唯一，重复的第一页说明协议
		// 没有推进，继续翻只会空转，此时如实报错而非静默去重不全。
		if page > 1 {
			first := firstKeyOf(view)
			if first != "" && first == prevFirst {
				return fmt.Errorf("目标表 %s.%s 的主键分页复读了第一页，无法安全收集已有主键", schema, table)
			}
		}
		prevFirst = firstKeyOf(view)
		for _, row := range view.Rows {
			set[syncKeyOf(row, pk)] = true
		}
		if len(view.Rows) < syncPageSize {
			return nil // last page
		}
	}
}

// countTableRows answers whether a target table already holds rows, which is
// the condition for skipping a keyless copy.
func countTableRows(ctx context.Context, dst *dbConn, table string) (int, error) {
	view, err := dst.browseRows(ctx, targetCreateSchema(dst), table, 1, 1, nil, nil, nil)
	if err != nil {
		return 0, err
	}
	if view == nil {
		return 0, nil
	}
	if view.Trunc {
		// The view is capped, so "some rows exist" is the only claim made.
		return 1, nil
	}
	return len(view.Rows), nil
}

// syncDatabase runs the whole plan, one table at a time, and returns the
// per-table results even when one fails — a partial sync that reports which
// tables landed is far more useful than an error after the third table.
func syncDatabase(ctx context.Context, src, dst *dbConn, plans []syncPlan) syncOutcome {
	out := syncOutcome{}
	for _, p := range syncTableOrder(plans, func(plan syncPlan) []dbcore.ForeignKeyInfo {
		fks, _ := src.tableForeignKeys(ctx, plan.Schema, plan.Table)
		return fks
	}) {
		if ctx.Err() != nil {
			out.Tables = append(out.Tables, syncTableResult{
				Schema: p.Schema, Table: p.Table, Err: ctx.Err().Error(),
			})
			continue
		}
		out.Tables = append(out.Tables, syncTable(ctx, src, dst, p.Schema, p.Table))
	}
	return out
}

// syncTableOrder sorts a plan so parent tables (fewer outbound keys) come
// first: creating and filling them before their children keeps foreign keys
// satisfiable when the target enforces them.
func syncTableOrder(plans []syncPlan, fkOf func(syncPlan) []dbcore.ForeignKeyInfo) []syncPlan {
	out := append([]syncPlan(nil), plans...)
	sort.SliceStable(out, func(i, j int) bool {
		return len(fkOf(out[i])) < len(fkOf(out[j]))
	})
	return out
}
