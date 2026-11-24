package main

// aicommand_test.go — the "@ai" editor directive: a LINE that starts with
// @ai, never an inline token, so text inside a string or a comment cannot be
// mistaken for a command.

import (
	"strings"
	"testing"
)

func TestParseAICommand(t *testing.T) {
	text := "SELECT 1;\n@ai count the users\n"
	cmd, ok := parseAICommand(text, len(text))
	if !ok {
		t.Fatal("the directive was not found")
	}
	if cmd.Request != "count the users" {
		t.Fatalf("request = %q", cmd.Request)
	}
	if cmd.Line != 1 {
		t.Fatalf("line = %d", cmd.Line)
	}
	// The span covers the whole line and nothing else.
	if text[cmd.Start:cmd.End] != "@ai count the users" {
		t.Fatalf("span = %q", text[cmd.Start:cmd.End])
	}
}

func TestParseAICommandRejectsNonCommands(t *testing.T) {
	cases := []string{
		"SELECT '@ai not a command';", // inside a string
		"-- @ai in a comment",         // inside a comment
		"@airport is not a command",   // no word boundary
		"@ai",                         // no request
		"@ai   ",                      // whitespace only
		"plain sql",
	}
	for _, text := range cases {
		if _, ok := parseAICommand(text, len(text)); ok {
			t.Errorf("%q was read as a command", text)
		}
	}
}

func TestParseAICommandPrefersTheCaretsLine(t *testing.T) {
	text := "@ai first\n\n@ai second\n"
	// The caret on the second directive selects that one, not the first.
	second := strings.Index(text, "@ai second")
	cmd, ok := parseAICommand(text, second)
	if !ok || cmd.Request != "second" {
		t.Fatalf("caret line = %+v ok=%v", cmd, ok)
	}
	// With the caret elsewhere the first directive is still found, so the
	// command key does something useful from anywhere in the script.
	cmd, ok = parseAICommand(text, 3)
	if !ok || cmd.Request != "first" {
		t.Fatalf("fallback = %+v ok=%v", cmd, ok)
	}
}

func TestApplyAICommandResultKeepsIndent(t *testing.T) {
	text := "SELECT 1;\n    @ai count users\n"
	cmd, ok := parseAICommand(text, len(text))
	if !ok {
		t.Fatal("no directive")
	}
	indent := aiCommandIndent(text, cmd)
	if indent != "    " {
		t.Fatalf("indent = %q", indent)
	}
	got := applyAICommandResult(text, cmd, indent, "SELECT COUNT(*) FROM users;\n")
	want := "SELECT 1;\n    SELECT COUNT(*) FROM users;\n"
	if got != want {
		t.Fatalf("result = %q, want %q", got, want)
	}
}

// TestAICommandRunReplacesTheLine is the host integration: running the
// command fills the question and opening the assistant, then the landing
// handler rewrites the directive's line.
func TestAICommandRunReplacesTheLine(t *testing.T) {
	m := newTestModel(t)
	m.query.SetText("SELECT 1;\n@ai count users\n")
	m.aiRunCommand()
	if !strings.Contains(m.aiQuestion, "count users") {
		t.Fatalf("question = %q", m.aiQuestion)
	}
	if m.aiCommandPending == nil {
		t.Fatal("the directive was not recorded")
	}
	// The landing handler rewrites the line in place.
	m.finishAICommand("SELECT COUNT(*) FROM users;")
	got := m.query.Text()
	if strings.Contains(got, "@ai") {
		t.Fatalf("the directive survived: %q", got)
	}
	if !strings.Contains(got, "COUNT(*)") {
		t.Fatalf("the SQL was not inserted: %q", got)
	}
	if !strings.Contains(got, "SELECT 1;") {
		t.Fatalf("the neighbouring statement was lost: %q", got)
	}
}

func TestAICommandRunWithoutDirective(t *testing.T) {
	m := newTestModel(t)
	m.query.SetText("SELECT 1;")
	m.aiRunCommand()
	if m.aiCommandPending != nil {
		t.Fatal("a request was armed without a directive")
	}
}

func TestFinishAICommandWithoutSQLKeepsTheLine(t *testing.T) {
	m := newTestModel(t)
	m.query.SetText("@ai do something\n")
	cmd, _ := parseAICommand(m.query.Text(), len(m.query.Text()))
	m.aiCommandPending = &cmd
	m.finishAICommand("")
	// The directive stays: silently deleting the user's words would be worse
	// than a message saying the model produced nothing.
	if !strings.Contains(m.query.Text(), "@ai do something") {
		t.Fatalf("the directive was eaten: %q", m.query.Text())
	}
}
