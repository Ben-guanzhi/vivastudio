package main

// syncdb_test.go — whole-database sync decisions: real types in the DDL,
// primary-key de-duplication, the no-PK refusal, and the portable fallback.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func syncCols() []dbcore.ColumnInfo {
	def := "0"
	return []dbcore.ColumnInfo{
		{Name: "id", Type: "bigint", IsPrimaryKey: true},
		{Name: "email", Type: "varchar(255)", Nullable: true},
		{Name: "total", Type: "numeric(12,2)", Default: &def},
	}
}

func TestSyncPKIndexes(t *testing.T) {
	if got := pkIndexes(syncCols()); len(got) != 1 || got[0] != 0 {
		t.Fatalf("pk = %v", got)
	}
	// A composite key keeps its column order.
	cols := []dbcore.ColumnInfo{
		{Name: "a"}, {Name: "b", IsPrimaryKey: true}, {Name: "c", IsPrimaryKey: true},
	}
	if got := pkIndexes(cols); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("composite pk = %v", got)
	}
	if got := pkIndexes([]dbcore.ColumnInfo{{Name: "x"}}); len(got) != 0 {
		t.Fatalf("a keyless table reported %v", got)
	}
}

func TestSyncCreateDDLKeepsRealTypes(t *testing.T) {
	ddl, err := syncCreateDDL("orders", syncCols(), "postgres", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CREATE TABLE", `"orders"`, "bigint", "varchar(255)", "PRIMARY KEY", "numeric(12,2)"} {
		if !strings.Contains(ddl, want) {
			t.Errorf("DDL missing %q:\n%s", want, ddl)
		}
	}
	// The fallback must NOT be used when the real type is fine.
	if strings.Contains(ddl, "TEXT DEFAULT") {
		t.Fatalf("portable types leaked into the normal path:\n%s", ddl)
	}
}

func TestSyncCreateDDLPortableFallback(t *testing.T) {
	ddl, err := syncCreateDDL("orders", syncCols(), "sqlite", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ddl, "BIGINT") || !strings.Contains(ddl, "TEXT") {
		t.Fatalf("fallback types missing:\n%s", ddl)
	}
	// varchar(255) is still legal on SQLite, but numeric(12,2) may not be;
	// either way the statement must still be a single CREATE TABLE.
	if strings.Count(ddl, "CREATE TABLE") != 1 {
		t.Fatalf("not one statement:\n%s", ddl)
	}
}

func TestSyncCreateDDLRejectsEmptyColumns(t *testing.T) {
	if _, err := syncCreateDDL("t", nil, "postgres", false); err == nil {
		t.Fatal("an empty column list built a table")
	}
}

func TestPortableColumnType(t *testing.T) {
	cases := map[string]string{
		"int unsigned":        "BIGINT",
		"serial8":             "BIGINT",
		"NUMBER(10,2)":        "NUMERIC(38,10)",
		"double precision":    "DOUBLE PRECISION",
		"boolean":             "BOOLEAN",
		"timestamp with zone": "TIMESTAMP",
		"jsonb":               "TEXT",
		"uuid":                "VARCHAR(36)",
		"bytea":               "BLOB",
		"clob":                "TEXT",
		"weirdtype":           "TEXT",
	}
	for in, want := range cases {
		if got := portableColumnType(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestSyncFilterRowsSkipsExistingKeys(t *testing.T) {
	pk := []int{0}
	existing := map[string]bool{"7": true}
	rows := [][]string{{"7", "a"}, {"8", "b"}, {"9", "c"}}
	keep, skipped := syncFilterRows(rows, pk, existing)
	if skipped != 1 {
		t.Fatalf("skipped = %d", skipped)
	}
	if len(keep) != 2 || keep[0][0] != "8" {
		t.Fatalf("kept = %v", keep)
	}
	// Newly kept keys join the set, so a later page cannot re-add them.
	if !existing["8"] {
		t.Fatal("inserted keys were not recorded")
	}
}

func TestSyncFilterRowsDedupsWithinPage(t *testing.T) {
	pk := []int{0}
	existing := map[string]bool{}
	rows := [][]string{{"1"}, {"1"}, {"2"}}
	keep, skipped := syncFilterRows(rows, pk, existing)
	if skipped != 1 || len(keep) != 2 {
		t.Fatalf("kept=%d skipped=%d", len(keep), skipped)
	}
}

// TestSyncFilterRowsCompositeKey: two columns are one key; matching only one
// of them must not skip the row.
func TestSyncFilterRowsCompositeKey(t *testing.T) {
	pk := []int{0, 1}
	existing := map[string]bool{syncKeyOf([]string{"1", "2"}, pk): true}
	rows := [][]string{{"1", "2"}, {"1", "3"}}
	keep, skipped := syncFilterRows(rows, pk, existing)
	if skipped != 1 || len(keep) != 1 || keep[0][1] != "3" {
		t.Fatalf("kept=%v skipped=%d", keep, skipped)
	}
}

func TestSyncSelectKeysSQL(t *testing.T) {
	sql := syncSelectKeysSQL("orders", syncCols(), []int{0}, "sqlite")
	if !strings.Contains(sql, `"id"`) || !strings.Contains(sql, `FROM "orders"`) {
		t.Fatalf("sql = %q", sql)
	}
	// MySQL quotes with backticks; double quotes there are string literals.
	mysql := syncSelectKeysSQL("orders", syncCols(), []int{0}, "mysql")
	if !strings.Contains(mysql, "`id`") || !strings.Contains(mysql, "FROM `orders`") {
		t.Fatalf("mysql sql = %q", mysql)
	}
	if strings.Contains(mysql, `"`) {
		t.Fatalf("a double quote leaked into MySQL SQL: %q", mysql)
	}
	// A keyless table yields no sensible SELECT; callers must not ask.
	if got := syncSelectKeysSQL("t", []dbcore.ColumnInfo{{Name: "a"}}, nil, "sqlite"); strings.Contains(got, "SELECT  FROM") {
		t.Fatalf("empty key list produced %q", got)
	}
}

func TestSyncTableOrderParentsFirst(t *testing.T) {
	plans := []syncPlan{{Schema: "public", Table: "orders"}, {Schema: "public", Table: "users"}}
	fk := func(p syncPlan) []dbcore.ForeignKeyInfo {
		if p.Table == "orders" {
			return []dbcore.ForeignKeyInfo{{Name: "fk_uid", RefTable: "users"}}
		}
		return nil
	}
	got := syncTableOrder(plans, fk)
	if got[0].Table != "users" {
		t.Fatalf("order = %v", []string{got[0].Table, got[1].Table})
	}
}

func TestSyncOutcomeSummary(t *testing.T) {
	o := syncOutcome{Tables: []syncTableResult{
		{Table: "users", Rows: 10, Inserted: 8, Skipped: 2, Dedupable: true},
		{Table: "logs", Rows: 5, Inserted: 5, Dedupable: false},
		{Table: "bad", Err: "boom"},
	}}
	line := o.Summary()
	if !strings.Contains(line, "3 张表") || !strings.Contains(line, "读取 15 行") {
		t.Fatalf("summary = %q", line)
	}
	if !strings.Contains(line, "无主键") || !strings.Contains(line, "失败") {
		t.Fatalf("the summary hides the problems: %q", line)
	}
}
