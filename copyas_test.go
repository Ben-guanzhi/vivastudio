package main

// copyas_test.go — the "copy as" formats are the export's own serializers,
// so a copied result matches what the file would carry.

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestTsvOfSeparatesCellsOnTabs(t *testing.T) {
	res := &resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "ada"}, {"2", "grace"}},
	}
	got := string(tsvOf(res))
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if lines[0] != "id\tname" {
		t.Fatalf("header = %q", lines[0])
	}
	if lines[1] != "1\tada" || lines[2] != "2\tgrace" {
		t.Fatalf("rows = %q", got)
	}
}

func TestTsvOfQuotesCellsThatCarrySeparators(t *testing.T) {
	res := &resultView{
		Columns: []string{"note"},
		Rows:    [][]string{{"a\tb"}, {`say "hi"`}, {"plain"}},
	}
	got := string(tsvOf(res))
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	// The tab inside the cell quotes the whole cell; the tab itself stays a
	// literal tab inside the quotes.
	if lines[1] != "\"a\tb\"" {
		t.Fatalf("a tab inside a cell must quote the cell: %q", lines[1])
	}
	if lines[2] != `"say ""hi"""` {
		t.Fatalf("a quote inside a cell must be doubled: %q", lines[2])
	}
	if lines[3] != "plain" {
		t.Fatalf("a plain cell must stay bare: %q", lines[3])
	}
}

// saveClipboard lets a test restore what was on the clipboard before it ran:
// the clipboard is process-wide, and another test asserts its exact content.
func saveClipboard(t *testing.T) {
	t.Helper()
	before, err := app.ClipboardText()
	if err != nil {
		return
	}
	t.Cleanup(func() { _ = app.SetClipboardText(before) })
}

// TestCopyResultAsKinds covers the dispatch: each kind puts the right
// serializer's output on the clipboard, named by its label.
func TestCopyResultAsKinds(t *testing.T) {
	saveClipboard(t)
	m := newTestModel(t)
	m.result = &resultView{
		Columns: []string{"id"},
		Rows:    [][]string{{"1"}, {"2"}},
	}
	kinds := map[string]string{
		"csv":  "id\n1\n2\n",
		"tsv":  "id\n1\n2\n",
		"md":   "|",
		"json": `"id"`,
		"html": "<table",
		"xml":  "<",
		"sql":  "INSERT INTO",
	}
	for kind, want := range kinds {
		m.copyResultAs(kind)
		text, err := app.ClipboardText()
		if err != nil {
			t.Skipf("the clipboard is not readable here: %v", err)
		}
		if !strings.Contains(text, want) {
			t.Errorf("copy as %s gave %q, want something containing %q", kind, text, want)
		}
	}
}

// TestCopyResultAsSQLUsesTheBrowseTable pins the SQL copy: the INSERT names
// the browsed table, not a placeholder, when one is open.
func TestCopyResultAsSQLUsesTheBrowseTable(t *testing.T) {
	saveClipboard(t)
	m := newTestModel(t)
	m.result = &resultView{Columns: []string{"id"}, Rows: [][]string{{"7"}}}
	m.browseTable = "orders"
	m.copyResultAs("sql")
	text, err := app.ClipboardText()
	if err != nil {
		t.Skipf("the clipboard is not readable here: %v", err)
	}
	// Identifiers carry the catalog's own spelling quoted (sqlexport.go), so the
	// assertion is about the NAME being the browsed table, not a placeholder.
	if !strings.Contains(text, `INSERT INTO "orders"`) {
		t.Fatalf("sql copy = %q, want it to name orders", text)
	}
}
