package main

// renametable_test.go — the dialect-correct rename statements, and the
// refusals that stop a no-op or an ambiguous rename before it reaches the
// server.

import (
	"strings"
	"testing"
)

func TestRenameTableDDLByDialect(t *testing.T) {
	cases := []struct {
		kind, schema, oldName, newName string
		want                           string
	}{
		{"postgresql", "app", "orders", "orders_old", `ALTER TABLE "app"."orders" RENAME TO "orders_old";`},
		{"mysql", "app", "orders", "orders_old", "ALTER TABLE `app`.`orders` RENAME TO `orders_old`;"},
		{"duckdb", "main", "orders", "orders_old", `ALTER TABLE "main"."orders" RENAME TO "orders_old";`},
		{"sqlite", "", "orders", "orders_old", `ALTER TABLE "orders" RENAME TO "orders_old";`},
		// SQL Server takes both names as string literals.
		{"mssql", "app", "orders", "orders_old", "EXEC sp_rename 'app.orders', 'orders_old';"},
		// Oracle/DM8: the target stays bare (a qualified target is rejected).
		{"oracle", "APP", "ORDERS", "ORDERS_OLD", `ALTER TABLE "APP"."ORDERS" RENAME TO "ORDERS_OLD";`},
		{"dm", "APP", "ORDERS", "ORDERS_OLD", `ALTER TABLE "APP"."ORDERS" RENAME TO "ORDERS_OLD";`},
	}
	for _, tc := range cases {
		got, err := renameTableDDL(tc.schema, tc.oldName, tc.newName, tc.kind)
		if err != nil {
			t.Errorf("%s: %v", tc.kind, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.kind, got, tc.want)
		}
	}
}

func TestRenameTableDDLRefuses(t *testing.T) {
	// An unchanged name is a no-op, and sending it would look like success.
	if _, err := renameTableDDL("", "orders", "orders", "postgresql"); err == nil {
		t.Fatal("a same-name rename was accepted")
	}
	// Case-insensitive: ORDERS -> orders would "rename" nothing on engines
	// that fold identifiers.
	if _, err := renameTableDDL("", "ORDERS", "orders", "postgresql"); err == nil {
		t.Fatal("a case-only rename was accepted")
	}
	if _, err := renameTableDDL("", "", "x", "postgresql"); err == nil {
		t.Fatal("an empty old name was accepted")
	}
	if _, err := renameTableDDL("", "orders", "  ", "postgresql"); err == nil {
		t.Fatal("a blank new name was accepted")
	}
	// An engine without a rename recipe (the KV/document engines) is refused.
	if _, err := renameTableDDL("", "a", "b", builtInKVKind); err == nil {
		t.Fatal("redis reported a rename recipe")
	}
}

func TestRenameTableDDLTrimsInput(t *testing.T) {
	got, err := renameTableDDL("app", " orders ", "  orders_v2  ", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"orders"`) || !strings.Contains(got, `"orders_v2"`) {
		t.Fatalf("names were not trimmed: %q", got)
	}
}
