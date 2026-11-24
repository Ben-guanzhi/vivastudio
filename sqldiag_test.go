package main

// sqldiag_test.go — the live syntax hints. The scanner already drives the
// completion; these tests pin the diagnostics that read the SAME scan, so a
// string the completion treats as a literal cannot be called an open paren.

import (
	"strings"
	"testing"
)

func TestSyntaxDiagnosticsOpenString(t *testing.T) {
	diags := syntaxDiagnostics("SELECT * FROM t WHERE name = 'J")
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %v", diags)
	}
	if !strings.Contains(diags[0], "字符串") {
		t.Fatalf("the unclosed string was not named: %q", diags[0])
	}
}

func TestSyntaxDiagnosticsOpenParen(t *testing.T) {
	diags := syntaxDiagnostics("SELECT COUNT(id ")
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %v", diags)
	}
	if !strings.Contains(diags[0], "1") {
		t.Fatalf("the paren depth was not reported: %q", diags[0])
	}
}

func TestSyntaxDiagnosticsBalanced(t *testing.T) {
	// A string with parentheses inside is not an open paren; a paren with a
	// string inside is not an open string. The single scan must agree.
	for _, text := range []string{
		"SELECT COUNT(id) FROM t WHERE name = 'a(b'",
		"SELECT * FROM t WHERE note = 'it''s fine' AND id = 1",
		"SELECT 1 /* comment (with a paren) */",
	} {
		if got := syntaxDiagnostics(text); len(got) != 0 {
			t.Errorf("%q should be clean, got %v", text, got)
		}
	}
}

func TestSyntaxDiagnosticsOpenBlockComment(t *testing.T) {
	diags := syntaxDiagnostics("SELECT 1 /* unfinished")
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %v", diags)
	}
	if !strings.Contains(diags[0], "注释") {
		t.Fatalf("the unclosed comment was not named: %q", diags[0])
	}
}

func TestSyntaxDiagnosticLine(t *testing.T) {
	if got := syntaxDiagnosticLine("SELECT 1"); got != "" {
		t.Fatalf("clean text produced a line: %q", got)
	}
	got := syntaxDiagnosticLine("SELECT ('abc")
	if !strings.Contains(got, "·") {
		t.Fatalf("multiple diagnostics should be joined: %q", got)
	}
	if !strings.Contains(got, "字符串") || !strings.Contains(got, "括号") {
		t.Fatalf("both diagnostics should appear: %q", got)
	}
}
