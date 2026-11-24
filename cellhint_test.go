package main

// cellhint_test.go — the selected cell's column hint: the type and comment
// the catalog knows, and nothing when it knows nothing.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestCellTypeHintFromCatalog(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "users",
			Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "INTEGER"},
				{Name: "email", Type: "TEXT", Comment: "登录邮箱"},
			},
		}},
	}}
	m.result = &resultView{
		Columns: []string{"id", "email"},
		Rows:    [][]string{{"1", "a@x.io"}},
	}
	// Pick the second column of the first row.
	m.queryGrid.Select(0)
	m.cellCol = 1

	detail, note := m.cellTypeHint()
	if detail != "TEXT" {
		t.Fatalf("detail = %q", detail)
	}
	if !strings.Contains(note, "登录邮箱") {
		t.Fatalf("note = %q", note)
	}
}

func TestCellTypeHintWithoutCatalog(t *testing.T) {
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"whatever"},
		Rows:    [][]string{{"1"}},
	}
	m.queryGrid.Select(0)
	m.cellCol = 0
	detail, note := m.cellTypeHint()
	if detail != "" || note != "" {
		t.Fatalf("an unknown column must not be guessed: %q / %q", detail, note)
	}
}
