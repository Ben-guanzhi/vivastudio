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
	// The executed form carries PARAMETERS, not values: the statement text is
	// the template, the values ride Args (铁律二).
	if !strings.Contains(stmts[0].SQL, `SET "name" = ? WHERE "id" = ?`) {
		t.Fatalf("batch template not parameterized: %q", stmts[0].SQL)
	}
	if len(stmts[0].Args) != 2 || stmts[0].Args[1].I != 1 {
		t.Fatalf("batch args wrong: %+v", stmts[0].Args)
	}
	if len(stmts[1].Args) != 2 || stmts[1].Args[1].I != 3 {
		t.Fatalf("second row keyed wrong: %+v", stmts[1].Args)
	}
	// The display form (what the user reviews) reads like SQL.
	if !strings.Contains(stmts[0].display(), `SET "name" = 'x' WHERE "id" = 1`) {
		t.Fatalf("display form wrong: %q", stmts[0].display())
	}
	for _, stmt := range stmts {
		if _, err := conn.execOneArgs(ctx, stmt.SQL, stmt.Args...); err != nil {
			t.Fatalf("run %q: %v", stmt.SQL, err)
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
	if stmts[0].Args[0].Kind != dbcore.ValNull {
		t.Fatalf("null glyph did not bind NULL: %+v", stmts[0].Args[0])
	}
	if !strings.Contains(stmts[0].display(), `SET "name" = NULL`) {
		t.Fatalf("null display wrong: %q", stmts[0].display())
	}
}

func TestBatchStmtsBindHostileValues(t *testing.T) {
	// The reason for the rewrite: a value that WOULD end a literal — a quote,
	// a backslash, a statement separator — must stay data. On the old literal
	// path a trailing backslash swallowed the closing quote on MySQL.
	m, conn := batchTestModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, _, err := conn.runScript(ctx,
		"CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);"+
			"INSERT INTO items (id, name) VALUES (1,'a')"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m.multiRows = map[int]bool{0: true}
	m.batchCol = "name"
	m.batchValue = `evil\'); DROP TABLE items; --`
	stmts, err := m.buildBatchStmts()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if strings.Contains(stmts[0].SQL, "DROP") || strings.Contains(stmts[0].SQL, "evil") {
		t.Fatalf("the value leaked into the executed text: %q", stmts[0].SQL)
	}
	if _, err := conn.execOneArgs(ctx, stmts[0].SQL, stmts[0].Args...); err != nil {
		t.Fatalf("run: %v", err)
	}
	// The value landed byte-for-byte, and the table still exists.
	view, err := conn.execOne(ctx, "SELECT name FROM items WHERE id = 1")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != m.batchValue {
		t.Fatalf("value not stored verbatim: %q", view.Rows)
	}
	if _, err := conn.execOne(ctx, "SELECT COUNT(*) FROM items"); err != nil {
		t.Fatalf("the table was dropped by its own data: %v", err)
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
	bound := decodeBound(m.batchKey.bound)
	if len(bound) != 1 || bound[0].SQL != `UPDATE "items" SET "name" = ? WHERE "id" = ?` {
		t.Fatalf("key bound payload = %q", m.batchKey.bound)
	}
	if strings.Contains(m.batchKey.bound, "'z'") {
		t.Fatalf("a value was spliced into the bound payload: %q", m.batchKey.bound)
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
