package main

// headertooltip_render_test.go — the header's hint must reach the canvas's
// hit list, where the tooltip machinery reads it. The hint travels on the hit
// itself because the table header is painted through the canvas rather than
// declared as a frame element.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestHeaderTooltipsReachTheHits(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "main",
		Tables: []tableNode{{
			Schema: "main", Name: "users",
			Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "created_at", Type: "TIMESTAMP", Comment: "记录创建时间"},
			},
		}},
	}}
	m.browseSchema, m.browseTable = "main", "users"
	m.browseData = &resultView{
		Columns: []string{"id", "created_at"},
		Rows:    [][]string{{"1", "2026-01-02 03:04:05"}},
	}
	m.tab = tabData

	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}

	var foundID, foundCreatedAt bool
	for _, hit := range driver.Snapshot().Hits {
		switch hit.Label {
		case "id":
			if !strings.Contains(hit.Hint, "INTEGER") {
				t.Fatalf("the id header's hint = %q", hit.Hint)
			}
			foundID = true
		case "created_at":
			if !strings.Contains(hit.Hint, "TIMESTAMP") || !strings.Contains(hit.Hint, "记录创建时间") {
				t.Fatalf("the created_at header's hint = %q", hit.Hint)
			}
			foundCreatedAt = true
		}
	}
	if !foundID || !foundCreatedAt {
		t.Fatalf("the header hits are missing (id=%v created_at=%v)", foundID, foundCreatedAt)
	}
}

// TestHeaderTooltipsEmptyWhenCatalogDoesNotKnow pins the other half: a
// column the catalog does not know gets a hint-less header, which paints
// exactly as before.
func TestHeaderTooltipsEmptyWhenCatalogDoesNotKnow(t *testing.T) {
	m := newTestModel(t)
	m.browseSchema, m.browseTable = "main", "scratch"
	m.browseData = &resultView{
		Columns: []string{"whatever"},
		Rows:    [][]string{{"1"}},
	}
	m.tab = tabData

	driver := open(t, m)
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "whatever" && hit.Hint != "" {
			t.Fatalf("an unknown column fabricated a hint: %q", hit.Hint)
		}
	}
}
