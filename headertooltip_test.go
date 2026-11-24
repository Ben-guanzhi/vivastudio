package main

// headertooltip_test.go — the result grid's header hints: what a column
// HOLDS, from the catalog. A column the catalog does not know gets an empty
// hint, and the header then behaves exactly as before.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func tooltipCatalogModel(t *testing.T) *model {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "users",
			Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "created_at", Type: "TIMESTAMP", Comment: "记录创建时间"},
			},
		}},
	}}
	return m
}

func TestHeaderTooltipsCarryTypeAndComment(t *testing.T) {
	m := tooltipCatalogModel(t)
	got := m.headerTooltipsFor([]string{"id", "created_at", "unknown"})
	if len(got) != 3 {
		t.Fatalf("tooltips = %d entries, want 3", len(got))
	}
	if got[0] != "INTEGER" {
		t.Fatalf("id hint = %q", got[0])
	}
	if !strings.Contains(got[1], "TIMESTAMP") || !strings.Contains(got[1], "记录创建时间") {
		t.Fatalf("created_at hint = %q", got[1])
	}
	// An unknown column says nothing: the hint never guesses.
	if got[2] != "" {
		t.Fatalf("unknown hint = %q", got[2])
	}
}

func TestHeaderTooltipsCaseInsensitive(t *testing.T) {
	m := tooltipCatalogModel(t)
	// Engines report column names in their own case; the match is by name.
	got := m.headerTooltipsFor([]string{"ID"})
	if !strings.Contains(got[0], "INTEGER") {
		t.Fatalf("ID hint = %q", got[0])
	}
}
