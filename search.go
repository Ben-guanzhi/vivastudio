package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// searchHit is one column of one row that matched a full-text search term.
// Row is a row ordinal (currently always 0; the UI does not depend on it).
type searchHit struct {
	Schema, Table, Column string
	Row                   int
	Value                 string
}

// searchResult is the unified view produced by a per-table search, or by
// merging several such searches (mergeSearchHits).
type searchResult struct {
	Hits      []searchHit
	Scanned   int      // number of tables/columns inspected
	Errs      []string // one entry per failed table
	Truncated bool     // hits were dropped because max was reached
}

// tableSearchKey joins a schema and table name into the map key used by
// searchableColumns. NUL is not a legal character in an SQL identifier, so
// "a\x00bc" and "ab\x00c" cannot collide.
func tableSearchKey(schema, table string) string {
	return schema + "\x00" + table
}

// searchableColumns returns the searchable columns of every non-view table,
// keyed by "schema\x00table". A column is searchable when its declared type
// contains CHAR, CLOB, TEXT, VARCHAR, NVARCHAR or STRING (case-insensitive),
// or when the type is empty (unknown types are given the benefit of the doubt).
func searchableColumns(schemas []schemaNode) map[string][]dbcore.ColumnInfo {
	out := make(map[string][]dbcore.ColumnInfo)
	for _, s := range schemas {
		for _, t := range s.Tables {
			if strings.EqualFold(t.Type, "view") || strings.EqualFold(t.Type, "materialized_view") {
				continue
			}
			var cols []dbcore.ColumnInfo
			for _, c := range t.Columns {
				if isSearchableType(c.Type) {
					cols = append(cols, c)
				}
			}
			out[tableSearchKey(t.Schema, t.Name)] = cols
		}
	}
	return out
}

// isSearchableType reports whether a column type denotes searchable text.
func isSearchableType(typ string) bool {
	if strings.TrimSpace(typ) == "" {
		return true
	}
	upper := strings.ToUpper(typ)
	for _, want := range [...]string{"CHAR", "CLOB", "TEXT", "VARCHAR", "NVARCHAR", "STRING"} {
		if strings.Contains(upper, want) {
			return true
		}
	}
	return false
}

// searchSQL builds one parameterized statement that finds every value matching
// term in cols of a single table. Each column contributes one UNION ALL branch
// selecting (column-name literal, row ordinal, value); the outer query filters
// the branches and applies the limit. The term is never inlined: the caller
// binds one pattern parameter per column (len(cols) in total).
func searchSQL(schema, table string, cols []dbcore.ColumnInfo, term string, dialect string, limit int) string {
	if limit <= 0 {
		limit = 1
	}
	tableRef := table
	if schema != "" {
		tableRef = schema + "." + table
	}

	// One branch per column. Each branch binds its own pattern (the caller
	// passes len(cols) copies of the search term, typically "%term%"); the
	// literal column name identifies the source column in the merged view.
	// Row numbers are stably 0: the UI does not depend on exact row positions.
	var branches []string
	for _, c := range cols {
		col := c.Name
		branches = append(branches, fmt.Sprintf(
			"SELECT %s AS __src, 0 AS __rowid, %s AS __val FROM %s WHERE (%s IS NOT NULL AND LOWER(CAST(%s AS CHAR)) LIKE LOWER(?))",
			quoteLiteral(col), col, tableRef, col, col))
	}
	if len(branches) == 0 {
		// Keep the statement valid even for a table with no text columns.
		branches = []string{"SELECT '' AS __src, 0 AS __rowid, '' AS __val WHERE 1 = 0"}
	}

	// term is deliberately NOT inlined anywhere above: it is a bound parameter
	// supplied by the caller, which is the SQL-injection boundary. dialect is
	// accepted for API symmetry; all target engines accept this common subset
	// (LIMIT n, LOWER, CAST ... AS CHAR and the ? placeholder).
	_ = term
	_ = dialect
	return fmt.Sprintf("SELECT * FROM (%s) t WHERE __val IS NOT NULL LIMIT %s",
		strings.Join(branches, " UNION ALL "), strconv.Itoa(limit))
}

// quoteLiteral escapes a string for use as a single-quoted SQL literal.
func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// mergeSearchHits combines results from several per-table searches: hit lists
// are concatenated, Scanned values summed, Errs joined, and the hit list is
// capped at max. Truncated is true when at least one hit was dropped.
func mergeSearchHits(results []searchResult, max int) searchResult {
	merged := searchResult{}
	for _, r := range results {
		merged.Hits = append(merged.Hits, r.Hits...)
		merged.Scanned += r.Scanned
		merged.Errs = append(merged.Errs, r.Errs...)
	}
	if max >= 0 && len(merged.Hits) > max {
		merged.Hits = merged.Hits[:max]
		merged.Truncated = true
	}
	return merged
}
