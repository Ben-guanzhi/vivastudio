package main

// batchedit_test.go — the data-edit enhancements: batch column edit statement
// generation and execution, the column-picker dispatch, and the viewer state.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func batchTestModel(t *testing.T) (*model, *dbConn) {
	t.Helper()
	m := newTestModel(t)
	conn := openLiveConn(t)
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	m.browseSchema, m.browseTable = "", "items"
	m.browseData = &resultView{
		Columns: []string{"id", "name"},
		Rows:    [][]string{{"1", "a"}, {"2", "b"}, {"3", "c"}},
	}
	// The navigator's catalog carries the PK flags the batch builder reads
	// (tree.go's tableColumnsOf); seed it the way an expanded tree would.
	m.schemas = []schemaNode{{
		Name: "",
		Tables: []tableNode{{
			Name: "items",
			Columns: []dbcore.ColumnInfo{
				{Name: "id", Type: "integer", IsPrimaryKey: true},
				{Name: "name", Type: "TEXT"},
			},
		}},
	}}
	return m, conn
}

func TestBatchStmtsBuildAndRun(t *testing.T) {
	m, conn := batchTestModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, _, err := conn.runScript(ctx,
		"CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);"+
			"INSERT INTO items (id, name) VALUES (1,'a'), (2,'b'), (3,'c')"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Rows 0 and 2 selected; the batch sets name='x' on exactly those rows.
	m.multiRows = map[int]bool{0: true, 2: true}
	m.batchCol = "name"
	m.batchValue = "x"
	stmts, err := m.buildBatchStmts()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(stmts) != 2 {
		t.Fatalf("stmts = %d, want 2: %q", len(stmts), stmts)
	}
	if !strings.Contains(stmts[0], "WHERE id = 1") || !strings.Contains(stmts[1], "WHERE id = 3") {
		t.Fatalf("key predicates wrong: %q", stmts)
	}
	if !strings.Contains(stmts[0], "SET name = 'x'") {
		t.Fatalf("value literal wrong: %q", stmts[0])
	}
	for _, stmt := range stmts {
		if _, err := conn.execOneArgs(ctx, stmt); err != nil {
			t.Fatalf("run %q: %v", stmt, err)
		}
	}
	view, err := conn.execOne(ctx, "SELECT id, name FROM items ORDER BY id")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if view.Rows[0][1] != "x" || view.Rows[1][1] != "b" || view.Rows[2][1] != "x" {
		t.Fatalf("rows after batch = %v", view.Rows)
	}

	// The NULL glyph writes an explicit NULL, not the four letters.
	m.batchValue = NULLMark
	stmts, err = m.buildBatchStmts()
	if err != nil {
		t.Fatalf("null build: %v", err)
	}
	if !strings.Contains(stmts[0], "SET name = NULL") {
		t.Fatalf("null literal wrong: %q", stmts[0])
	}
}

func TestBatchStmtsRejectsNoPKAndNoSelection(t *testing.T) {
	m, _ := batchTestModel(t)
	// No selection: the build refuses.
	m.multiRows = nil
	if _, err := m.buildBatchStmts(); err == nil {
		t.Fatal("build without a selection should fail")
	}

	// A table without a primary key: the build refuses with a message.
	m.multiRows = map[int]bool{1: true}
	m.browseSchema, m.browseTable = "", "nopk"
	m.browseData = &resultView{Columns: []string{"a"}, Rows: [][]string{{"1"}}}
	if _, err := m.buildBatchStmts(); err == nil {
		t.Fatal("build without a primary key should fail")
	}
}

func TestSubmitBatchArmsKey(t *testing.T) {
	m, _ := batchTestModel(t)
	m.multiRows = map[int]bool{0: true}
	m.batchCol = ""
	m.submitBatchEdit()
	if m.batchErr == "" || m.batchApplying {
		t.Fatalf("empty column submit: err=%q applying=%v", m.batchErr, m.batchApplying)
	}
	m.batchCol = "name"
	m.batchValue = "z"
	m.submitBatchEdit()
	if !m.batchApplying || m.batchKey.gen == 0 || m.batchKey.conn == nil {
		t.Fatalf("submit did not arm: applying=%v key=%+v", m.batchApplying, m.batchKey)
	}
	if !strings.Contains(m.batchKey.stmts, "SET name = 'z'") {
		t.Fatalf("key stmts = %q", m.batchKey.stmts)
	}
}

func TestChooseColumnDispatch(t *testing.T) {
	m, _ := batchTestModel(t)
	m.browseGrid.Select(1)

	m.colPickFor = "batch"
	m.chooseColumn(1)
	if m.colPickOpen || m.batchOpen != true || m.batchCol != "name" {
		t.Fatalf("batch dispatch: open=%v dialog=%v col=%q", m.colPickOpen, m.batchOpen, m.batchCol)
	}

	m.batchOpen = false
	m.colPickFor = "edit"
	m.chooseColumn(0)
	if !m.editOpenCell || m.editRow != 1 {
		t.Fatalf("edit dispatch: open=%v row=%d", m.editOpenCell, m.editRow)
	}

	m.editOpenCell = false
	m.colPickFor = "view"
	m.chooseColumn(1)
	if !m.cellViewerOpen || m.cellViewerCol != "name" || m.cellViewerText != "b" {
		t.Fatalf("view dispatch: open=%v col=%q text=%q", m.cellViewerOpen, m.cellViewerCol, m.cellViewerText)
	}

	m.cellViewerOpen = false
	m.colPickFor = "filter"
	m.chooseColumn(1)
	if m.browseColFilter != "name" || m.browseColValue != "b" {
		t.Fatalf("filter dispatch: %q / %q", m.browseColFilter, m.browseColValue)
	}

	// An out-of-range pick is a no-op, not a panic.
	m.colPickFor = "edit"
	m.chooseColumn(99)
	if m.colPickFor != "" || m.editOpenCell {
		t.Fatalf("bad pick: for=%q open=%v", m.colPickFor, m.editOpenCell)
	}
}

func TestOpenBatchEditRequiresSelection(t *testing.T) {
	m, _ := batchTestModel(t)
	m.multiRows = nil
	m.openBatchEdit()
	if m.batchOpen {
		t.Fatal("wizard opened without a selection")
	}
	m.multiRows = map[int]bool{1: true}
	m.openBatchEdit()
	if !m.batchOpen || m.batchCount != 1 {
		t.Fatalf("wizard state: open=%v count=%d", m.batchOpen, m.batchCount)
	}
}
