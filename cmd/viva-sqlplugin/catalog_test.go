package main

// catalog_test.go — the plugin's catalog list: bare names from the
// connection's own scope, deduplicated. The kernel drivers report the
// connection's default scope, so names are already unambiguous there; the
// dedupe only guards against a driver returning the same name twice.

import (
	"testing"

	"github.com/Ben-guanzhi/dbcore"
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
