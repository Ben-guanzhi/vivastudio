package main

// ai_boundary_test.go — the AI boundary: generated SQL lands in the editor or
// a new console for review and is NEVER dispatched for execution on its own.
// Each hand-off is driven through the real page where possible, with a stub
// driver attached to prove no statement reached the database.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// aiStubConn attaches a stub driver so any accidental execution increments
// stub.executeN and can be asserted.
func aiStubConn(m *model, stub *stubDriver) {
	conn := &dbConn{Profile: connProfile{Name: "k", Kind: builtInKind}, Driver: stub}
	m.conns["k"] = conn
	m.activeKey = "k"
}

// assertNoExecution pins the invariant: no query effect armed, not running,
// no console execution armed, and the stub saw zero statements.
func assertNoExecution(t *testing.T, m *model, stub *stubDriver, genBefore int) {
	t.Helper()
	if stub != nil && stub.executeN != 0 {
		t.Fatalf("AI hand-off executed %d statement(s) (last: %q)", stub.executeN, stub.lastSQL)
	}
	if m.running {
		t.Fatal("AI hand-off marked a query as running")
	}
	if m.qKey.gen != 0 {
		t.Fatalf("AI hand-off armed a query key: %+v", m.qKey)
	}
	if m.gen != genBefore {
		t.Fatalf("AI hand-off advanced the query generation: %d -> %d", genBefore, m.gen)
	}
	if con := m.activeConsole(); con != nil && con.execKey.gen != 0 {
		t.Fatalf("AI hand-off armed a console execution key: %+v", con.execKey)
	}
}

func TestAIInsertIntoEditorDoesNotExecute(t *testing.T) {
	m := newTestModel(t)
	stub := &stubDriver{kind: dbcore.KindSQLite}
	aiStubConn(m, stub)
	m.query.SetText("SELECT 1")
	m.aiSQL = "SELECT 2"
	genBefore := m.gen

	m.aiInsertIntoEditor()

	if !strings.Contains(m.query.Text(), "SELECT 2") {
		t.Fatalf("editor = %q, want it to contain the generated SQL", m.query.Text())
	}
	assertNoExecution(t, m, stub, genBefore)
}

func TestAIToConsoleDoesNotExecute(t *testing.T) {
	m := newTestModel(t)
	stub := &stubDriver{kind: dbcore.KindSQLite}
	aiStubConn(m, stub)
	m.query.SetText("SELECT 1")
	m.aiSQL = "SELECT 3"
	m.aiOpenDlg = true
	genBefore := m.gen

	m.aiToConsole()

	if m.aiOpenDlg {
		t.Fatal("aiToConsole left the dialog open")
	}
	if m.tab != tabQuery {
		t.Fatalf("tab = %v, want query", m.tab)
	}
	if got := m.activeConsole().Text; got != "SELECT 3" {
		t.Fatalf("new console = %q, want the generated SQL", got)
	}
	if m.query.Text() != "SELECT 3" {
		t.Fatalf("editor = %q, want the generated SQL", m.query.Text())
	}
	assertNoExecution(t, m, stub, genBefore)
}

func TestAICommandFinishDoesNotExecute(t *testing.T) {
	m := newTestModel(t)
	stub := &stubDriver{kind: dbcore.KindSQLite}
	aiStubConn(m, stub)
	m.query.SetText("SELECT 1;\n@ai count users\n")
	genBefore := m.gen

	m.aiRunCommand()
	if m.aiCommandPending == nil {
		t.Fatal("the directive was not recorded")
	}
	m.finishAICommand("SELECT COUNT(*) FROM users;")

	got := m.query.Text()
	if strings.Contains(got, "@ai") || !strings.Contains(got, "COUNT(*)") {
		t.Fatalf("editor = %q, want the directive replaced", got)
	}
	assertNoExecution(t, m, stub, genBefore)
}

// TestAIDialogButtonsNeverExecute drives the real AI dialog: "替换编辑器内容",
// "插入编辑器" and "送到控制台" each write SQL into the editor and none of them
// reaches the database.
func TestAIDialogButtonsNeverExecute(t *testing.T) {
	m := newTestModel(t)
	stub := &stubDriver{kind: dbcore.KindSQLite}
	aiStubConn(m, stub)
	m.query.SetText("SELECT 1")
	m.aiOpenDlg = true
	m.aiSQL = "SELECT 2"
	m.aiFixKind = aiFixStatement
	m.aiFixSQL = "SELECT 3"
	genBefore := m.gen

	driver := open(t, m)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Replace editor content (fix answer button).
	clickName(t, driver, "替换编辑器内容")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.query.Text() != "SELECT 3" {
		t.Fatalf("editor after replace = %q", m.query.Text())
	}
	assertNoExecution(t, m, stub, genBefore)

	// Reopen and click "插入编辑器".
	m.aiOpenDlg = true
	m.query.SetText("SELECT 1")
	m.requestRepaint()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "插入编辑器")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.query.Text(), "SELECT 2") {
		t.Fatalf("editor after insert = %q", m.query.Text())
	}
	assertNoExecution(t, m, stub, genBefore)

	// Reopen and click "送到控制台".
	m.aiOpenDlg = true
	m.requestRepaint()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "送到控制台")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := m.activeConsole().Text; got != "SELECT 2" {
		t.Fatalf("console after send = %q", got)
	}
	assertNoExecution(t, m, stub, genBefore)
}

// TestAIRunDoesNotExecute pins that starting a generation arms the AI effect
// only: no query effect, no console execution, no driver call.
func TestAIRunDoesNotExecute(t *testing.T) {
	m := newTestModel(t)
	stub := &stubDriver{kind: dbcore.KindSQLite}
	aiStubConn(m, stub)
	m.aiQuestion = "count users"
	genBefore := m.gen

	m.aiRun()

	if m.aiGenKey.gen == 0 || !m.aiBusy {
		t.Fatalf("aiRun did not arm the generation: key=%+v busy=%v", m.aiGenKey, m.aiBusy)
	}
	assertNoExecution(t, m, stub, genBefore)
}
