package main

// joinhint_test.go — the JOIN suggestions read the catalog's foreign keys and
// the user's virtual ones, in both directions, and never invent a condition.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func hintCatalog() []schemaNode {
	return []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{
				Schema: "public", Name: "users",
				Foreigns: []dbcore.ForeignKeyInfo{{
					Name: "fk_orders_user", Columns: []string{"id"},
					RefTable: "orders", RefColumns: []string{"uid"},
				}},
			},
			{
				Schema: "public", Name: "orders",
				Columns: []dbcore.ColumnInfo{{Name: "uid"}, {Name: "total"}},
			},
		},
	}}
}

func TestJoinHintFromMainDeclaredFK(t *testing.T) {
	// users declares a key pointing at orders: main=users, join=orders uses
	// it as-is (users' columns on the left).
	got := joinSuggestionsFor("users", "orders", hintCatalog(), nil, "postgres")
	if len(got) != 1 {
		t.Fatalf("suggestions = %d", len(got))
	}
	if got[0].Condition != `"users"."id" = "orders"."uid"` {
		t.Fatalf("condition = %q", got[0].Condition)
	}
}

func TestJoinHintFromJoinDeclaredFK(t *testing.T) {
	// orders declares a key pointing at users: main=users, join=orders must
	// SWAP, so the condition still names main first.
	catalog := []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{Schema: "public", Name: "users"},
			{
				Schema: "public", Name: "orders",
				Foreigns: []dbcore.ForeignKeyInfo{{
					Name: "fk_orders_user", Columns: []string{"uid"},
					RefTable: "users", RefColumns: []string{"id"},
				}},
			},
		},
	}}
	got := joinSuggestionsFor("users", "orders", catalog, nil, "postgres")
	if len(got) != 1 {
		t.Fatalf("suggestions = %d", len(got))
	}
	if !strings.Contains(got[0].Condition, `"users"."id" =`) {
		t.Fatalf("the condition does not name main first: %q", got[0].Condition)
	}
	if !strings.Contains(got[0].Condition, `"orders"."uid"`) {
		t.Fatalf("the condition does not name join second: %q", got[0].Condition)
	}
}

func TestJoinHintCompositeKey(t *testing.T) {
	// A composite key becomes paired conditions joined by AND.
	catalog := []schemaNode{{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "orders_items",
			Foreigns: []dbcore.ForeignKeyInfo{{
				Name: "fk_oi", Columns: []string{"order_id", "line"},
				RefTable: "orders", RefColumns: []string{"id", "line_no"},
			}},
		}},
	}}
	got := joinSuggestionsFor("orders", "orders_items", catalog, nil, "postgres")
	if len(got) != 1 {
		t.Fatalf("suggestions = %d", len(got))
	}
	cond := got[0].Condition
	if !strings.Contains(cond, " AND ") {
		t.Fatalf("a composite key needs AND: %q", cond)
	}
	if strings.Count(cond, " = ") != 2 {
		t.Fatalf("a composite key pairs two columns: %q", cond)
	}
}

func TestJoinHintFromVirtualFK(t *testing.T) {
	vfks := []virtualFK{{
		Name: "vf_users_orders", Table: "orders", Columns: []string{"uid"},
		RefTable: "users", RefColumns: []string{"id"},
	}}
	got := joinSuggestionsFor("users", "orders", hintCatalog(), vfks, "postgres")
	// Both the real key and the virtual one connect the pair; the virtual one
	// is marked in its source.
	var virtual bool
	for _, s := range got {
		if strings.Contains(s.Source, "vf_users_orders") {
			virtual = true
		}
	}
	if !virtual {
		t.Fatalf("the virtual key is missing from %+v", got)
	}
}

func TestJoinHintRefusesNoRelationship(t *testing.T) {
	// Two tables with no key between them: no suggestions, no invention.
	got := joinSuggestionsFor("users", "products", hintCatalog(), nil, "postgres")
	if len(got) != 0 {
		t.Fatalf("suggestions = %+v", got)
	}
}

func TestJoinHintRefusesSameTable(t *testing.T) {
	if got := joinSuggestionsFor("users", "users", hintCatalog(), nil, "postgres"); len(got) != 0 {
		t.Fatalf("a self-join suggestion = %+v", got)
	}
}
