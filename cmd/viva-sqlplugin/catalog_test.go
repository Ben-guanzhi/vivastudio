package main

// catalog_test.go — the plugin's catalog list: bare names from the
// connection's own scope, deduplicated. The kernel drivers report the
// connection's default scope, so names are already unambiguous there; the
// dedupe only guards against a driver returning the same name twice.

import (
	"encoding/json"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func TestCatalogObjectsBareNamesDeduped(t *testing.T) {
	groups := []tableGroup{
		{schema: "dbcore", tables: []dbcore.TableInfo{
			{Name: "customers", Type: "table", Rows: 2},
			{Name: "products", Type: "table"},
		}},
		{schema: "public", tables: []dbcore.TableInfo{
			{Name: "customers", Type: "table", Rows: 2}, // the same table seen again — one row
		}},
	}
	got := catalogObjectsTagged(groups, true)
	if len(got) != 2 || got[0].Name != "customers" || got[1].Name != "products" {
		t.Fatalf("names wrong: %+v", got)
	}
	// Names stay bare: the browse/query paths address them directly.
	for _, o := range got {
		if len(o.Name) > 0 && (o.Name[0] == '.' || containsDot(o.Name)) {
			t.Fatalf("name carries a qualifier: %q", o.Name)
		}
	}
}

func TestCatalogObjectsRepeatedNameSameSchemaKeepsFirst(t *testing.T) {
	groups := []tableGroup{{schema: "main", tables: []dbcore.TableInfo{
		{Name: "t", Type: "table", Rows: 1},
		{Name: "t", Type: "table", Rows: 999},
	}}}
	got := catalogObjectsTagged(groups, false)
	if len(got) != 1 || got[0].Rows != 1 {
		t.Fatalf("duplicate not dropped/first not kept: %+v", got)
	}
}

func containsDot(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return true
		}
	}
	return false
}

// TestCatalogScopeNamesWhereTheWireCannot pins the substitution that made three
// engines usable at all.
//
// The kernel's connection-oriented wire carries no schema (ConnRef is an id,
// ConnTableRef is id+table), so the plugin used to forward "" to every driver.
// That is correct only for engines whose ListX resolves an empty name to the
// connection's default — measured working on PostgreSQL, MySQL, SQL Server,
// Oracle and DM8. On three engines "" matches NOTHING and returns zero rows with
// no error (live, 2026-12-16): DuckDB wants "main", ClickHouse wants the
// connection's database, Trino requires a catalog. All three therefore showed an
// empty catalog on servers that plainly had the table — the "zero for absent"
// failure the project's first rule forbids.
func TestCatalogScopeNamesWhereTheWireCannot(t *testing.T) {
	cases := []struct {
		name string
		spec dbcore.ConnSpec
		want string
		why  string
	}{
		// The three that need a name.
		{"duckdb", dbcore.ConnSpec{Kind: dbcore.KindDuckDB}, "main",
			"DuckDB's default schema; an empty name matches no rows"},
		{"clickhouse-with-db", dbcore.ConnSpec{Kind: dbcore.KindClickHouse, Database: "analytics"}, "analytics",
			"the database the connection opened"},
		{"clickhouse-no-db", dbcore.ConnSpec{Kind: dbcore.KindClickHouse}, "default",
			"ClickHouse's own default when the DSN omits the database"},
		{"trino-catalog-only", dbcore.ConnSpec{Kind: dbcore.KindTrino, Database: "memory"}, "memory",
			"Trino addresses a catalog, or catalog.schema"},
		{"trino-catalog-schema",
			dbcore.ConnSpec{Kind: dbcore.KindTrino, Database: "memory", Params: map[string]string{"schema": "tiny"}},
			"memory.tiny", "when a schema is known, name it too"},

		// The engines whose drivers resolve an empty name themselves: the empty
		// string is the CORRECT value there, and sending anything else would be an
		// unmeasured change to paths that already work on live servers.
		{"postgres", dbcore.ConnSpec{Kind: dbcore.KindPostgres}, "",
			"current_schema resolves it"},
		{"mysql", dbcore.ConnSpec{Kind: dbcore.KindMySQL, Database: "dbcore"}, "",
			"the current database is implicit"},
		{"mssql", dbcore.ConnSpec{Kind: dbcore.KindMSSQL}, "",
			"dbo is the default"},
		{"oracle", dbcore.ConnSpec{Kind: dbcore.KindOracle}, "",
			"the login schema resolves it"},
		{"dm", dbcore.ConnSpec{Kind: dbcore.KindDM}, "",
			"the login schema resolves it"},
		{"sqlite", dbcore.ConnSpec{Kind: dbcore.KindSQLite}, "",
			"single-file catalog, no schema level"},
	}
	for _, c := range cases {
		if got := catalogScope(c.spec); got != c.want {
			t.Fatalf("%s: catalogScope = %q, want %q (%s)", c.name, got, c.want, c.why)
		}
	}
}

// TestCatalogScopeTrinoWithoutCatalog stays empty on purpose: the kernel's own
// error ("trino: 需要一个 catalog 名") is the honest answer, and inventing a
// catalog name would query something the user never asked for.
func TestCatalogScopeTrinoWithoutCatalog(t *testing.T) {
	if got := catalogScope(dbcore.ConnSpec{Kind: dbcore.KindTrino}); got != "" {
		t.Fatalf("trino with no catalog = %q, want empty so the driver reports its own error", got)
	}
}

// TestScopeOfReadsTheConnection covers the map the handler consults: the scope is
// recorded at Open and must be gone after the connection closes (a stale entry
// would name one connection's scope for another's requests).
func TestScopeOfReadsTheConnection(t *testing.T) {
	s := &server{
		conns:  map[string]*dbcore.Driver{},
		scopes: map[string]string{"c1": "main", "c2": "default"},
	}
	for _, c := range []struct{ conn, want string }{
		{"c1", "main"}, {"c2", "default"}, {"nope", ""},
	} {
		req := plugindriver.Request{Params: mustJSON(t, plugindriver.ConnRef{ConnID: c.conn})}
		if got := s.scopeOf(req); got != c.want {
			t.Fatalf("scopeOf(%q) = %q, want %q", c.conn, got, c.want)
		}
	}
	// closeConn drops both the driver entry and the scope; with no driver the
	// entry is still removed (the map must not grow per closed connection).
	s.closeConn("c1")
	req := plugindriver.Request{Params: mustJSON(t, plugindriver.ConnRef{ConnID: "c1"})}
	if got := s.scopeOf(req); got != "" {
		t.Fatalf("scope survived the close: %q", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
