package main

// params_test.go — named-parameter scanning/rewriting (pure) and the bound
// execution path against a real SQLite file.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func TestSQLParamNamesOrderDistinct(t *testing.T) {
	sql := "SELECT :b, :a, :b FROM t WHERE id = :a AND name <> ':not_a_param' -- :also_not"
	names := sqlParamNames(sql)
	if len(names) != 2 || names[0] != "b" || names[1] != "a" {
		t.Fatalf("names = %v, want [b a] (first-appearance order, strings/comments excluded)", names)
	}
}

func TestSQLParamNamesExcludesOtherPrefixes(t *testing.T) {
	sql := "SELECT @x, $y, ?, ::casted, :real FROM t"
	names := sqlParamNames(sql)
	if len(names) != 1 || names[0] != "real" {
		t.Fatalf("names = %v, want [real] (@/$/?/:: stay verbatim)", names)
	}
}

func TestSQLParamNamesNone(t *testing.T) {
	if got := sqlParamNames("SELECT 1"); len(got) != 0 {
		t.Fatalf("names = %v, want none", got)
	}
}

func TestRewriteSQLParamsReplacesAndBinds(t *testing.T) {
	sql := "SELECT :a, :b, :a"
	bound, args := rewriteSQLParams(sql, map[string]string{"a": "1", "b": "x"})
	if bound != "SELECT ?, ?, ?" {
		t.Fatalf("bound = %q", bound)
	}
	if len(args) != 3 {
		t.Fatalf("args = %d, want 3", len(args))
	}
	want := []string{"1", "x", "1"}
	for i, a := range args {
		if a.Kind != dbcore.ValText || a.S != want[i] {
			t.Fatalf("arg %d = %+v, want text %q", i, a, want[i])
		}
	}
}

func TestRewriteSQLParamsKeepsStringsAndCasts(t *testing.T) {
	sql := "SELECT 'lit:kept' || (x::int) FROM t WHERE c = :v"
	bound, args := rewriteSQLParams(sql, map[string]string{"v": "7"})
	if !strings.Contains(bound, "'lit:kept'") {
		t.Fatalf("string literal was rewritten: %q", bound)
	}
	if !strings.Contains(bound, "::int") {
		t.Fatalf("PG cast was rewritten: %q", bound)
	}
	if !strings.Contains(bound, "c = ?") || len(args) != 1 || args[0].S != "7" {
		t.Fatalf("bound = %q args = %+v", bound, args)
	}
}

func TestEncodeDecodeParamValuesRoundTrip(t *testing.T) {
	rows := []paramRow{{Name: "a", Value: "1"}, {Name: "b", Value: "x;y"}}
	packed := encodeParamValues(rows)
	got := decodeParamValues(packed)
	if got["a"] != "1" || got["b"] != "x;y" || len(got) != 2 {
		t.Fatalf("round trip = %+v", got)
	}
}

func TestRunScriptParamsBindsValues(t *testing.T) {
	conn := openLiveConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, _, err := conn.runScript(ctx, "CREATE TABLE p (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO p (name) VALUES ('alpha'), ('beta')"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// A bound filter: the value rides as a Value, and the same name binds
	// twice in one statement.
	views, msgs, err := conn.runScriptParams(ctx,
		"SELECT id, name FROM p WHERE name = :which ORDER BY id; SELECT :which AS echoed, :which AS again",
		map[string]string{"which": "alpha"})
	if err != nil {
		t.Fatalf("run: %v / msgs %+v", err, msgs)
	}
	if len(views) != 2 {
		t.Fatalf("views = %d, want 2", len(views))
	}
	if len(views[0].Rows) != 1 || views[0].Rows[0][1] != "alpha" {
		t.Fatalf("filter rows = %+v", views[0].Rows)
	}
	if views[1].Rows[0][0] != "alpha" || views[1].Rows[0][1] != "alpha" {
		t.Fatalf("echo rows = %+v", views[1].Rows)
	}

	// The bound text is not spliced: an injection attempt stays a literal
	// value and simply matches nothing.
	evil := "x' OR '1'='1"
	views, _, err = conn.runScriptParams(ctx,
		"SELECT id FROM p WHERE name = :inj", map[string]string{"inj": evil})
	if err != nil {
		t.Fatalf("injection run: %v", err)
	}
	if len(views) != 1 || len(views[0].Rows) != 0 {
		t.Fatalf("injection matched rows: %+v", views)
	}
}

func TestExecuteNowPromptsForParams(t *testing.T) {
	m := newTestModel(t)
	// No connection: executeNow must not even open the prompt.
	m.executeNow("SELECT :a")
	if m.paramOpen {
		t.Fatal("prompt opened without a connection")
	}

	// A live connection wired straight into the model (no page/driver needed:
	// the test asserts the prompt and the armed key, not a finished run).
	conn := openLiveConn(t)
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name

	m.executeNow("SELECT :a, :b")
	if !m.paramOpen || m.paramPendingSQL != "SELECT :a, :b" {
		t.Fatalf("prompt = %v pending = %q", m.paramOpen, m.paramPendingSQL)
	}
	if len(m.paramRows) != 2 || m.paramRows[0].Name != "a" || m.paramRows[1].Name != "b" {
		t.Fatalf("rows = %+v", m.paramRows)
	}
	m.paramRows[0].Value = "1"
	m.paramRows[1].Value = "x"
	m.submitParams()
	if m.paramOpen || m.paramPendingSQL != "" {
		t.Fatal("dialog did not close after submit")
	}
	// Multi-mode consoles arm their own con.execKey; Single/shared runs arm m.qKey.
	armed := m.qKey
	if con := m.activeConsole(); con != nil && con.execKey.gen > 0 {
		armed = con.execKey
	}
	if !m.running || armed.params == "" || armed.sql != "SELECT :a, :b" {
		t.Fatalf("run not armed: running=%v params=%q", m.running, armed.params)
	}
	// The session remembers the values for the next prompt.
	rows := m.paramRowsFor([]string{"b"})
	if len(rows) != 1 || rows[0].Value != "x" {
		t.Fatalf("remembered = %+v", rows)
	}
	m.cancelParams()
}
