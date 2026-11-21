package main

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestSearchableColumns(t *testing.T) {
	schemas := []schemaNode{{
		Name: "main",
		Tables: []tableNode{
			{Schema: "main", Name: "users", Type: "TABLE", Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "name", Type: "VARCHAR(100)"},
				{Name: "bio", Type: "text"},
				{Name: "notes", Type: "nclob"},
				{Name: "untyped", Type: ""},
				{Name: "blob", Type: "BLOB"},
			}},
			{Schema: "main", Name: "v_users", Type: "view", Columns: []dbcore.ColumnInfo{
				{Name: "name", Type: "VARCHAR(50)"},
			}},
			{Schema: "main", Name: "mv_users", Type: "MATERIALIZED_VIEW", Columns: []dbcore.ColumnInfo{
				{Name: "name", Type: "VARCHAR(50)"},
			}},
		},
	}}

	got := searchableColumns(schemas)

	if _, ok := got[tableSearchKey("main", "v_users")]; ok {
		t.Fatal("view must be skipped")
	}
	if _, ok := got[tableSearchKey("main", "mv_users")]; ok {
		t.Fatal("materialized view must be skipped")
	}
	cols, ok := got[tableSearchKey("main", "users")]
	if !ok {
		t.Fatalf("missing entry for users: %v", got)
	}
	var names []string
	for _, c := range cols {
		names = append(names, c.Name)
	}
	want := []string{"name", "bio", "notes", "untyped"}
	if len(names) != len(want) {
		t.Fatalf("searchable columns = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("searchable columns = %v, want %v", names, want)
		}
	}
}

func TestSearchSQL(t *testing.T) {
	cols := []dbcore.ColumnInfo{{Name: "name"}, {Name: "bio"}}
	term := "o'brien' OR 1=1 --"
	sql := searchSQL("main", "users", cols, term, "sqlite", 7)

	if n := strings.Count(sql, "UNION ALL"); n != len(cols)-1 {
		t.Fatalf("UNION ALL count = %d, want %d in %s", n, len(cols)-1, sql)
	}
	for _, want := range []string{
		"'name' AS __src", "'bio' AS __src",
		"LOWER(CAST(name AS CHAR))", "LOWER(CAST(bio AS CHAR))",
		"LIKE LOWER(?)", "LIMIT 7", "main.users", "__rowid", "__val",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("SQL missing %q: %s", want, sql)
		}
	}
	// The term must never appear in the statement: it is a bound parameter.
	if strings.Contains(sql, term) || strings.Contains(sql, "1=1") || strings.Contains(sql, "--") {
		t.Fatalf("term was inlined into SQL (injection risk): %s", sql)
	}
	if n := strings.Count(sql, "?"); n != len(cols) {
		t.Fatalf("placeholder count = %d, want %d in %s", n, len(cols), sql)
	}
}

func TestMergeSearchHits(t *testing.T) {
	hits := func(n int, tag string) []searchHit {
		out := make([]searchHit, n)
		for i := range out {
			out[i] = searchHit{Table: tag, Column: "c", Value: tag + string(rune('a'+i))}
		}
		return out
	}
	results := []searchResult{
		{Hits: hits(2, "a"), Scanned: 3, Errs: []string{"e1"}},
		{Hits: hits(2, "b"), Scanned: 4, Errs: []string{"e2"}},
	}

	all := mergeSearchHits(results, 10)
	if len(all.Hits) != 4 || all.Scanned != 7 || len(all.Errs) != 2 {
		t.Fatalf("merge = %+v, want 4 hits / scanned 7 / 2 errs", all)
	}
	if all.Truncated {
		t.Fatal("merge should not report truncation when under max")
	}
	if all.Hits[0].Table != "a" || all.Hits[3].Table != "b" {
		t.Fatalf("merge lost hit ordering: %+v", all.Hits)
	}

	capped := mergeSearchHits(results, 3)
	if len(capped.Hits) != 3 || !capped.Truncated {
		t.Fatalf("capped merge = %+v, want 3 hits and Truncated", capped)
	}
	if capped.Scanned != 7 || len(capped.Errs) != 2 {
		t.Fatalf("capped merge lost scan/error totals: %+v", capped)
	}
}
