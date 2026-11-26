package main

// vqbdrag_test.go — canvas drag to create a JOIN: the drop targets derive
// conditions from the catalog's foreign keys, and the derived condition goes
// into the builder's JOIN field.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func vqbDragModel(t *testing.T) *model {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{Schema: "public", Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "name"}}},
			{Schema: "public", Name: "orders", Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "uid"}},
				Foreigns: []dbcore.ForeignKeyInfo{{
					Name: "fk_orders_user", Columns: []string{"uid"},
					RefTable: "users", RefColumns: []string{"id"},
				}}},
		},
	}}
	m.vqb = vqbState{MainTable: "users", JoinTable: "orders"}
	return m
}

func TestVQBDragHintsDeriveCondition(t *testing.T) {
	m := vqbDragModel(t)
	hints := m.vqbDragHints("users", "orders")
	if len(hints) == 0 {
		t.Fatal("no hints from the foreign key between the tables")
	}
	h := hints[0]
	if !strings.Contains(h.Conditions[0], `"users"."id" = "orders"."uid"`) {
		t.Fatalf("condition = %v", h.Conditions)
	}
	if !strings.Contains(h.Reason, "fk_orders_user") {
		t.Fatalf("source = %q", h.Reason)
	}
}

func TestVQBDragHintsAreEmptyWhenNoRelationship(t *testing.T) {
	m := vqbDragModel(t)
	if hints := m.vqbDragHints("users", "orders"); len(hints) != 1 {
		t.Fatalf("hints = %v, want one derived condition", hints)
	}
	if hints := m.vqbDragHints("users", "users"); len(hints) != 0 {
		t.Fatalf("a self-connect should have no hints: %v", hints)
	}
}

func TestVQBDragApplyWritesConditionIntoBuilder(t *testing.T) {
	m := vqbDragModel(t)
	m.applyDragHint(vqbDragHint{
		From: "users", To: "orders",
		Conditions: []string{`"users"."id" = "orders"."uid"`},
		Reason:     "fk",
	})
	if m.vqb.JoinOn != `"users"."id" = "orders"."uid"` {
		t.Fatalf("the builder's JOIN condition = %q", m.vqb.JoinOn)
	}
	if m.vqb.MainTable != "users" || m.vqb.JoinTable != "orders" {
		t.Fatalf("the builder state changed wrong: %+v", m.vqb)
	}
	// The condition is valid: the builder accepts it (no error path to hit).
	if _, err := m.vqbBuildSQL(m.vqb); err != nil {
		t.Fatalf("the built SQL rejected the derived condition: %v", err)
	}
}

func TestVQBDragHintsCompositeComposeAndCondition(t *testing.T) {
	m := vqbDragModel(t)
	m.schemas = append(m.schemas, schemaNode{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "items",
			Columns: []dbcore.ColumnInfo{{Name: "oid"}, {Name: "lineno"}},
			Foreigns: []dbcore.ForeignKeyInfo{{
				Name: "fk_oi", Columns: []string{"oid", "lineno"},
				RefTable: "orders", RefColumns: []string{"id", "order_no"},
			}},
		}},
	})
	m.vqb = vqbState{MainTable: "orders", JoinTable: "items"}
	hints := m.vqbDragHints("orders", "items")
	if len(hints) == 0 {
		t.Fatal("no hints for a composite key")
	}
	if got := hints[0].Conditions; len(got) != 1 {
		t.Fatalf("composite key should pair one condition, got %v", got)
	}
	if !strings.Contains(hints[0].Conditions[0], " AND ") {
		t.Fatalf("composite key should be a joined condition: %q", hints[0].Conditions[0])
	}
}
