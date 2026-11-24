package main

// exportlimit_test.go — the export's row bound is its own, not the grid's.
//
// The grid caps a result at rowCap so a stray SELECT * cannot exhaust
// memory. That bound belongs to the screen. An export that reused it wrote
// short files while saying nothing — the reader of the file could not tell
// a complete export from a truncated one. These tests pin the difference.

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveExportCap(t *testing.T) {
	if got := resolveExportCap(0); got != exportRowCapDefault {
		t.Fatalf("zero = %d, want the default", got)
	}
	if got := resolveExportCap(-5); got != exportRowCapDefault {
		t.Fatalf("negative = %d, want the default", got)
	}
	if got := resolveExportCap(1234); got != 1234 {
		t.Fatalf("explicit = %d", got)
	}
	// The bound must sit above the grid's display cap: that gap is the
	// entire point of having a separate one.
	if resolveExportCap(0) <= rowCap {
		t.Fatalf("export cap %d does not exceed the grid cap %d", resolveExportCap(0), rowCap)
	}
}

func TestExportTruncationNote(t *testing.T) {
	// Nothing missing: no note.
	if got := exportTruncationNote(10, 10, 100); got != "" {
		t.Fatalf("a full export produced a note: %q", got)
	}
	// The source is known to be bigger.
	got := exportTruncationNote(100, 250, 100)
	if !strings.Contains(got, "100") || !strings.Contains(got, "250") {
		t.Fatalf("note = %q", got)
	}
	// The source size is unknown but the bound was hit.
	got = exportTruncationNote(100, 100, 100)
	if !strings.Contains(got, "100") {
		t.Fatalf("note = %q", got)
	}
}

func TestGridTruncationWarning(t *testing.T) {
	got := gridTruncationWarning(5000)
	if !strings.Contains(got, "5000") {
		t.Fatalf("warning = %q", got)
	}
	// It points at the way to get a complete file.
	if !strings.Contains(got, "多表导出向导") {
		t.Fatalf("warning does not name the full-table path: %q", got)
	}
}

func TestFormatThousands(t *testing.T) {
	cases := map[int]string{
		0:       "0",
		999:     "999",
		1000:    "1,000",
		50000:   "50,000",
		1000000: "1,000,000",
	}
	for in, want := range cases {
		if got := formatThousands(in); got != want {
			t.Errorf("formatThousands(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestExportCapLabel(t *testing.T) {
	for _, n := range exportRowCapChoices {
		if exportCapLabel(n) == n {
			t.Errorf("choice %q has no label", n)
		}
	}
	// A value outside the list is shown as it is.
	if got := exportCapLabel("7"); got != "7" {
		t.Fatalf("unknown = %q", got)
	}
}

func TestModelExportCap(t *testing.T) {
	m := newTestModel(t)
	if m.exportCap() != exportRowCapDefault {
		t.Fatalf("default cap = %d", m.exportCap())
	}
	m.setExportCap(50000)
	if m.exportCap() != 50000 {
		t.Fatalf("after set = %d", m.exportCap())
	}
	// A nonsense bound is ignored rather than stored: a bound of zero would
	// export nothing, which is worse than keeping the previous one.
	m.setExportCap(0)
	m.setExportCap(-1)
	if m.exportCap() != 50000 {
		t.Fatalf("after nonsense = %d", m.exportCap())
	}
}

// TestArmMultiExportCarriesTheBound checks that the wizard hands the worker
// the configured bound. A key without it would fall back to whatever the
// worker guessed.
func TestArmMultiExportCarriesTheBound(t *testing.T) {
	m := newTestModel(t)
	conn := openLiveConn(t)
	conn.Profile.Name = "mx"
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	m.schemas = []schemaNode{{Name: "", Tables: []tableNode{{Name: "items", Type: "table"}}}}
	m.settings.ExportRowLimit = 0
	m.multiDir = t.TempDir()
	m.multiSel = map[string]bool{multiTableKey("", "items"): true}
	m.armMultiExport()
	if !m.multiRunning {
		t.Fatalf("did not arm: err=%q", m.multiErr)
	}
	if m.multiKey.limit != exportRowCapDefault {
		t.Fatalf("key limit = %d, want %d", m.multiKey.limit, exportRowCapDefault)
	}
	m.setExportCap(10000)
	m.multiRunning = false
	m.armMultiExport()
	if m.multiKey.limit != 10000 {
		t.Fatalf("key limit after change = %d", m.multiKey.limit)
	}
}

// TestMultiExportWritesPastTheGridCap is the regression guard for the defect
// this fixes: the wizard used to read the grid's first page, so every table
// exported at most rowCap rows and said nothing about it.
func TestMultiExportWritesPastTheGridCap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn := openLiveConn(t)
	// More rows than the grid shows, so the old code would have stopped
	// short of this count.
	const rows = rowCap + 500
	if _, _, err := conn.runScript(ctx, fmt.Sprintf(
		"CREATE TABLE big (id INTEGER PRIMARY KEY, name TEXT); "+
			"INSERT INTO big (id, name) VALUES %s;", bulkRows(rows))); err != nil {
		t.Fatalf("seed: %v", err)
	}

	dir := t.TempDir()
	out, err := runMultiExport(ctx, multiExportKey{
		conn:   conn,
		tables: multiTableKey("", "big"),
		kind:   "csv",
		dir:    dir,
		limit:  resolveExportCap(0),
	})
	if err != "" {
		t.Fatalf("fatal: %s", err)
	}
	if out.Err != "" {
		t.Fatalf("export: %s", out.Err)
	}
	if out.Files != 1 {
		t.Fatalf("files = %d", out.Files)
	}

	path := filepath.Join(dir, multiExportName("csv", "", "big"))
	f, ferr := os.Open(path)
	if ferr != nil {
		t.Fatalf("open: %v", ferr)
	}
	defer f.Close()
	recs, rerr := csv.NewReader(f).ReadAll()
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	// One header line plus every row of the table.
	if len(recs)-1 != rows {
		t.Fatalf("the export wrote %d rows, want all %d (the grid cap is %d)",
			len(recs)-1, rows, rowCap)
	}
	// A complete read reports nothing dropped.
	if len(out.Dropped) != 0 {
		t.Fatalf("dropped = %v", out.Dropped)
	}
}

// TestMultiExportNamesATruncatedTable pins the other half of the fix: when
// the bound is hit, the outcome says which table, rather than leaving a
// short file as the only evidence.
func TestMultiExportNamesATruncatedTable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn := openLiveConn(t)
	const rows = 300
	if _, _, err := conn.runScript(ctx, fmt.Sprintf(
		"CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT); "+
			"INSERT INTO t (id, name) VALUES %s;", bulkRows(rows))); err != nil {
		t.Fatalf("seed: %v", err)
	}

	out, fatal := runMultiExport(ctx, multiExportKey{
		conn:   conn,
		tables: multiTableKey("", "t"),
		kind:   "csv",
		dir:    t.TempDir(),
		limit:  100, // deliberately below the table's size
	})
	if fatal != "" {
		t.Fatalf("fatal: %s", fatal)
	}
	if out.Files != 1 {
		t.Fatalf("files = %d", out.Files)
	}
	if len(out.Dropped) != 1 || out.Dropped[0] != "t" {
		t.Fatalf("the truncated table was not named: %v", out.Dropped)
	}
}

// TestSingleResultExportSaysItWasCapped covers the other half of the fix.
// A single-result export comes from the grid, so it does inherit the grid's
// display bound - which is honest only if the export says so. Silence here
// is what made the multi-table case a data-loss bug rather than a limit.
func TestSingleResultExportSaysItWasCapped(t *testing.T) {
	m := newTestModel(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "capped.csv")

	// A grid result that hit the display cap.
	m.result = &resultView{Columns: []string{"id"}, Rows: make([][]string, rowCap), Trunc: true}
	m.exportPath = path
	m.exportKind = "csv"
	m.doExport()
	// The export runs on the queue's worker, so the file appears when the
	// task finishes — not when the button is pressed.
	m.waitForExportTasks()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the file should still be written: %v", err)
	}
	if m.exportNote == "" {
		t.Fatal("a capped export said nothing about being capped")
	}
	if !strings.Contains(m.exportNote, "多表导出向导") {
		t.Fatalf("the note does not point at the way to get a full file: %q", m.exportNote)
	}

	// A complete export needs no such notice.
	m.result = &resultView{Columns: []string{"id"}, Rows: [][]string{{"1"}}}
	m.exportNote = ""
	m.doExport()
	m.waitForExportTasks()
	if m.exportNote != "" {
		t.Fatalf("a full export complained anyway: %q", m.exportNote)
	}
}

// TestOpenExportWarnsBeforeTheFileIsNamed puts the notice where it can
// still change what the user does: the dialog says the grid is capped
// before a file name is chosen, not after the short file is written.
func TestOpenExportWarnsBeforeTheFileIsNamed(t *testing.T) {
	m := newTestModel(t)
	m.result = &resultView{Columns: []string{"id"}, Rows: make([][]string, rowCap), Trunc: true}
	m.openExport("csv")
	if !m.exportOpen {
		t.Fatal("the dialog did not open")
	}
	if m.exportNote == "" {
		t.Fatal("the dialog opened on a capped grid without saying so")
	}

	// A complete result gets no notice.
	m.exportNote = ""
	m.result = &resultView{Columns: []string{"id"}, Rows: [][]string{{"1"}}}
	m.openExport("csv")
	if m.exportNote != "" {
		t.Fatalf("a complete grid was warned about anyway: %q", m.exportNote)
	}
}

// bulkRows renders n VALUES tuples for a seed.
func bulkRows(n int) string {
	tuples := make([]string, n)
	for i := range tuples {
		tuples[i] = fmt.Sprintf("(%d,'r%d')", i+1, i+1)
	}
	return strings.Join(tuples, ",")
}
