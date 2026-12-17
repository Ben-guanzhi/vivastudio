package main

// complete_test.go — the pure completion functions and the model wiring.
// These pin the splice/case/determinism invariants without opening a window.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func TestTrailingWord(t *testing.T) {
	cases := map[string]string{
		"SELECT * FROM pro": "pro",
		"SEL":               "SEL",
		"SELECT * FROM ":    "",
		"a.b":               "b", // qualified name completes the tail
		"id,na":             "na",
		"":                  "",
		"SELECT 中文":         "中文", // identifiers are letters, including non-ASCII
	}
	for in, want := range cases {
		if got := trailingWord(in); got != want {
			t.Fatalf("trailingWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCandidatesForDeterministicAndCapped(t *testing.T) {
	catalog := []string{"products", "customers", "prices"}
	// Prefix match, keywords first, then catalog; both groups sorted.
	got := candidatesFor("p", []string{"SELECT", "FROM", "PRIMARY"}, catalog, 30)
	want := []string{"PRIMARY", "prices", "products"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("candidates(p) = %v, want %v", got, want)
	}
	// Case-insensitive.
	got = candidatesFor("SEL", []string{"SELECT", "FROM"}, catalog, 10)
	if len(got) != 1 || got[0] != "SELECT" {
		t.Fatalf("case-insensitive match failed: %v", got)
	}
	// Cap is honored.
	got = candidatesFor("", []string{"A", "B", "C", "D"}, catalog, 2)
	if len(got) != 2 {
		t.Fatalf("cap not honored: %v", got)
	}
	// Empty prefix yields keywords + all catalog.
	got = candidatesFor("", []string{"A"}, catalog, 0)
	if len(got) != 4 {
		t.Fatalf("empty-prefix pool wrong: %v", got)
	}
}

func TestApplyChoiceSpliceAndCase(t *testing.T) {
	// Replaces the trailing prefix; lowercase prefix → lowercase insertion.
	text, end := applyChoice("SELECT * FROM pro", "pro", "products")
	if text != "SELECT * FROM products " {
		t.Fatalf("splice wrong: %q", text)
	}
	if end != len("SELECT * FROM products") {
		t.Fatalf("end = %d", end)
	}
	// Uppercase prefix keeps uppercase keyword.
	text, _ = applyChoice("SEL", "SEL", "SELECT")
	if text != "SELECT " {
		t.Fatalf("upper case wrong: %q", text)
	}
	// Empty prefix appends the choice plus a space.
	text, _ = applyChoice("SELECT * FROM ", "", "products")
	if text != "SELECT * FROM products " {
		t.Fatalf("empty-prefix splice wrong: %q", text)
	}
	// Prefix longer than text is clamped; case rule still applies (prefix
	// "x" is lowercase, so "Y" folds to "y").
	text, _ = applyChoice("x", "xxxxxxxx", "Y")
	if text != "y " {
		t.Fatalf("clamp wrong: %q", text)
	}
}

func TestOpenCompleteUsesLiveCatalog(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	m.query.SetText("SELECT * FROM pro")
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{
		{Name: "products"}, {Name: "customers"},
	}}}
	m.openComplete()
	if !m.completeOpen {
		t.Fatal("Ctrl+Space did not open the popup")
	}
	if m.completeWord != "pro" {
		t.Fatalf("prefix wrong: %q", m.completeWord)
	}
	// The catalog table starting with "pro" must be in the candidate set.
	found := false
	for _, c := range m.completeOpts {
		if c == "products" {
			found = true
		}
	}
	if !found {
		t.Fatalf("catalog candidate missing: %v", m.completeOpts)
	}
	// Choosing splices into the editor and closes the popup.
	m.completeChoose("products")
	if m.completeOpen {
		t.Fatal("choice did not close the popup")
	}
	if got := m.query.Text(); got != "SELECT * FROM products " {
		t.Fatalf("chosen text wrong: %q", got)
	}
}

func TestCatalogNamesQualifyWhenMultipleSchemas(t *testing.T) {
	m := newTestModel(t)
	_ = open(t, m)
	// One schema: bare names.
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{Name: "t"}}}}
	if got := m.catalogNames(); len(got) != 1 || got[0] != "t" {
		t.Fatalf("single schema names wrong: %v", got)
	}
	// Two schemas: qualified names (SQL-valid everywhere).
	m.schemas = []schemaNode{
		{Name: "main", Tables: []tableNode{{Name: "t"}}},
		{Name: "other", Tables: []tableNode{{Name: "u"}}},
	}
	got := m.catalogNames()
	if len(got) != 2 || got[0] != "main.t" || got[1] != "other.u" {
		t.Fatalf("multi schema names wrong: %v", got)
	}
}

func TestCurrentStatement(t *testing.T) {
	cases := []struct{ text, want string }{
		// No semicolon: the whole text is one statement.
		{"SELECT 1", "SELECT 1"},
		// The tail after the last separator is the current one.
		{"SELECT 1; SELECT 2", "SELECT 2"},
		{"SELECT 1;\nUPDATE t SET a = 1\n", "UPDATE t SET a = 1"},
		// A trailing separator: the last non-empty statement.
		{"SELECT 1; ", "SELECT 1"},
		// A semicolon inside a literal is not a separator.
		{"SELECT 'a;b'", "SELECT 'a;b'"},
		// Empty: nothing.
		{"  \n\t", ""},
	}
	for _, c := range cases {
		if got := currentStatement(c.text); got != c.want {
			t.Errorf("currentStatement(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

func TestHistoryFilterRecentByConn(t *testing.T) {
	// A temp dir, not "": append() persists, and an empty path resolves to
	// history.jsonl in the process's working directory — the test used to
	// write SELECT 1/2/3 into the repo root.
	h := newHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	h.append(historyEntry{At: time.Now(), Conn: "a", SQL: "SELECT 1"})
	h.append(historyEntry{At: time.Now(), Conn: "b", SQL: "SELECT 2"})
	h.append(historyEntry{At: time.Now(), Conn: "a", SQL: "SELECT 3"})

	// "" is every entry, newest first.
	all := h.filterRecent(10, "")
	if len(all) != 3 || all[0].SQL != "SELECT 3" {
		t.Fatalf("all = %+v", all)
	}
	// One connection's entries only.
	onlyA := h.filterRecent(10, "a")
	if len(onlyA) != 2 || onlyA[0].SQL != "SELECT 3" {
		t.Fatalf("a = %+v", onlyA)
	}
	// The cap applies after the filter.
	oneA := h.filterRecent(1, "a")
	if len(oneA) != 1 || oneA[0].SQL != "SELECT 3" {
		t.Fatalf("capped a = %+v", oneA)
	}
}

func TestHistorySearchEntries(t *testing.T) {
	entries := []historyEntry{
		{SQL: "SELECT * FROM users"},
		{SQL: "UPDATE orders SET x = 1 WHERE id = 2"},
		{SQL: "select count(*) from USERS"},
	}
	// Empty query is all.
	if got := searchEntries(entries, ""); len(got) != 3 {
		t.Fatalf("empty query = %d", len(got))
	}
	// Case-insensitive substring across SQL text.
	got := searchEntries(entries, "users")
	if len(got) != 2 {
		t.Fatalf("users matches = %d", len(got))
	}
	got = searchEntries(entries, "WHERE")
	if len(got) != 1 || !strings.Contains(got[0].SQL, "UPDATE") {
		t.Fatalf("WHERE matches = %+v", got)
	}
	if got := searchEntries(entries, "zzz"); len(got) != 0 {
		t.Fatalf("no match = %+v", got)
	}
}

func TestHistoryClearEmptiesAndPersists(t *testing.T) {
	dir := t.TempDir()
	h := newHistory(filepath.Join(dir, "hist.jsonl"))
	h.append(historyEntry{At: time.Now(), Conn: "a", SQL: "SELECT 1"})
	if h.Count() != 1 {
		t.Fatal("append failed")
	}
	h.clear()
	if h.Count() != 0 {
		t.Fatalf("clear left %d entries", h.Count())
	}
	// The file is rewritten empty: a fresh load sees nothing.
	h2 := newHistory(filepath.Join(dir, "hist.jsonl"))
	h2.load()
	if h2.Count() != 0 {
		t.Fatalf("the file still holds %d entries", h2.Count())
	}
}

func TestAliasContextReadsFromJoin(t *testing.T) {
	// "FROM users u" maps u→users; the table itself is also a key; other
	// statements do not invent aliases.
	aliases := aliasContext("SELECT u.email FROM users u JOIN orders o ON o.uid = u.id")
	if aliases["u"] != "users" {
		t.Fatalf("u = %q", aliases["u"])
	}
	if aliases["o"] != "orders" {
		t.Fatalf("o = %q", aliases["o"])
	}
	if aliases["users"] != "users" {
		t.Fatalf("the table itself is not a key: %v", aliases)
	}
	if got := aliasContext("SELECT 1"); len(got) != 0 {
		t.Fatalf("SELECT 1 invented %v", got)
	}
	// A bare table is a key but invents no alias.
	got := aliasContext("SELECT * FROM users")
	if _, ok := got["users"]; !ok {
		t.Fatalf("bare table missing as key: %v", got)
	}
	if len(got) != 1 {
		t.Fatalf("bare table invented aliases: %v", got)
	}
}

func TestColumnCandidatesPrefixWithAlias(t *testing.T) {
	// "u." offers u.email etc. — the alias is part of the completion, so the
	// choice splices in cleanly after the dot the user typed.
	catalog := []columnInfoLite{
		{Name: "id", Table: "users"},
		{Name: "email", Table: "users"},
		{Name: "oid", Table: "orders"},
	}
	got := columnCandidates("u", map[string]string{"u": "users"}, catalog)
	want := []string{"u.id", "u.email"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// An unknown alias offers nothing (the popup does not open).
	if got := columnCandidates("x", map[string]string{"u": "users"}, catalog); got != nil {
		t.Fatalf("unknown alias invented %v", got)
	}
}

func TestApplyChoiceInsertsAfterDot(t *testing.T) {
	// The dot trigger completes at the end (empty prefix): the caller strips
	// the typed dot, the choice supplies the alias, and the trailing space
	// keeps the next word from fusing.
	got, end := applyChoice("SELECT ", "", "u.email")
	want := "SELECT u.email "
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if end != len(want) {
		t.Fatalf("end = %d, want %d", end, len(want))
	}
}

func TestOpenCompleteDotTriggerListsAliasColumns(t *testing.T) {
	// The full path: "SELECT u.email FROM users u" then typing "u." opens the
	// popup on the alias's columns (the alias map comes from the FROM).
	m := newTestModel(t)
	_ = open(t, m)
	m.schemas = []schemaNode{{Name: "main", Tables: []tableNode{{
		Name: "users", Type: "table",
		Columns: []dbcore.ColumnInfo{
			{Name: "id", Type: "INTEGER"},
			{Name: "email", Type: "TEXT"},
		},
	}}}}
	m.query.SetText("SELECT u.email FROM users u JOIN orders o ON o.uid = u.id WHERE u.")
	m.openComplete()
	if !m.completeOpen {
		t.Fatalf("popup did not open; opts=%v", m.completeOpts)
	}
	if len(m.completeOpts) != 2 || m.completeOpts[0] != "u.id" || m.completeOpts[1] != "u.email" {
		t.Fatalf("alias column candidates wrong: %v", m.completeOpts)
	}
	// Choosing splices after the dot: the text ends "…WHERE u." and the
	// choice carries its own alias, so nothing fuses.
	m.completeChoose(m.completeOpts[0])
	if got := m.query.Text(); got != "SELECT u.email FROM users u JOIN orders o ON o.uid = u.id WHERE u.id " {
		t.Fatalf("chosen text = %q", got)
	}
}
