package main

// sqlscan_test.go — the scanner that says where in the statement a caret is:
// strings, comments, parentheses, aggregates, and the clause keywords. The
// completion's honesty depends on these answers.

import (
	"strings"
	"testing"
)

func TestScanSQLString(t *testing.T) {
	// An unclosed literal: the caret is inside a string, and offering a
	// table name would insert it INSIDE the quoted value.
	s := scanSQLAt("SELECT * FROM users WHERE name = 'J")
	if !s.InString {
		t.Fatal("an unclosed literal did not set InString")
	}
	// A closed literal: the caret is back in code.
	s = scanSQLAt("SELECT * FROM users WHERE name = 'J' AND id = 1")
	if s.InString {
		t.Fatal("a closed literal left InString set")
	}
	// '' is the escaped quote, not a closing one.
	s = scanSQLAt("SELECT 'it''s fine' FROM t")
	if s.InString {
		t.Fatal("the escaped quote read as a closing one")
	}
	// A quote inside a comment does not open a string. The comment itself is
	// still a comment (the caret is inside it), which is the part that
	// matters for completion.
	s = scanSQLAt("SELECT 1 -- don't care")
	if s.InString {
		t.Fatal("a comment's quote leaked into a string")
	}
}

func TestScanSQLComment(t *testing.T) {
	if !scanSQLAt("SELECT 1 -- halfway").InComment {
		t.Fatal("a line comment did not set InComment")
	}
	if !scanSQLAt("SELECT /* halfway").InComment {
		t.Fatal("an unterminated block comment did not set InComment")
	}
	if scanSQLAt("SELECT /* closed */ 1").InComment {
		t.Fatal("a closed block comment left InComment set")
	}
}

func TestScanSQLParenAndAggregate(t *testing.T) {
	s := scanSQLAt("SELECT COUNT(id) FROM t")
	if s.ParenDepth != 0 {
		t.Fatalf("depth after the close = %d", s.ParenDepth)
	}
	s = scanSQLAt("SELECT COUNT(")
	if s.ParenDepth != 1 || s.LastFunction != "COUNT" {
		t.Fatalf("aggregate = %+v", s)
	}
	// A non-aggregate's arguments are not a column context.
	s = scanSQLAt("SELECT ABS(")
	if s.LastFunction != "" {
		t.Fatalf("ABS claimed to be an aggregate: %+v", s)
	}
	// A keyword inside a string does not set the clause.
	s = scanSQLAt("SELECT 'from where' ")
	if s.LastKeyword == "FROM" || s.LastKeyword == "WHERE" {
		t.Fatalf("a keyword inside a string set the clause: %+v", s)
	}
}

func TestInsertTargetTable(t *testing.T) {
	cases := map[string]string{
		"INSERT INTO users (":        "users",
		"insert into public.users (": "public.users",
		"INSERT INTO orders":         "orders",
		"INSERT INTO ":               "",
		"SELECT * FROM users":        "",
	}
	for before, want := range cases {
		if got := insertTargetTable(before); got != want {
			t.Errorf("insertTargetTable(%q) = %q, want %q", before, got, want)
		}
	}
}

// TestCompleteAtRefusesInsideStrings pins the LSP-level refusal: the
// characters after "WHERE name = 'J" are DATA, and offering a table name
// there would insert it inside the quoted value.
func TestCompleteAtRefusesInsideStrings(t *testing.T) {
	tables := []string{"users", "orders"}
	got := completeAt("SELECT * FROM users WHERE name = 'J", "", tables, nil, map[string]string{}, 30)
	if got.Context != ctxString || len(got.Candidates) != 0 {
		t.Fatalf("inside a string = %+v", got)
	}
}

func TestCompleteAtRefusesInsideComments(t *testing.T) {
	tables := []string{"users", "orders"}
	got := completeAt("SELECT * FROM users -- ", "", tables, nil, map[string]string{}, 30)
	if got.Context != ctxComment || len(got.Candidates) != 0 {
		t.Fatalf("inside a comment = %+v", got)
	}
}

func TestCompleteAtInsertColumns(t *testing.T) {
	cols := []columnInfoLite{
		{Name: "id", Table: "users"},
		{Name: "name", Table: "users"},
		{Name: "total", Table: "orders"},
	}
	// The INSERT's parenthesized list takes that table's columns — and the
	// other table's column must not leak in.
	got := completeAt("INSERT INTO users (", "", nil, cols, map[string]string{}, 30)
	if got.Context != ctxInsertColumns {
		t.Fatalf("context = %v", got.Context)
	}
	if len(got.Candidates) != 2 {
		t.Fatalf("candidates = %v, want only users' two columns", got.Candidates)
	}
	for _, c := range got.Candidates {
		if strings.Contains(c, "total") {
			t.Fatalf("another table's column leaked in: %v", got.Candidates)
		}
	}
}

func TestCompleteAtAggregateTakesColumns(t *testing.T) {
	cols := []columnInfoLite{
		{Name: "id", Table: "users"},
		{Name: "name", Table: "users"},
	}
	got := completeAt("SELECT COUNT(", "", nil, cols, map[string]string{}, 30)
	if got.Context != ctxAggregate {
		t.Fatalf("context = %v", got.Context)
	}
	// An aggregate's argument is a column, so keywords must not appear.
	for _, c := range got.Candidates {
		if strings.EqualFold(c, "SELECT") || strings.EqualFold(c, "FROM") {
			t.Fatalf("a keyword leaked into an aggregate argument: %v", got.Candidates)
		}
	}
}
