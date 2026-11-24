package main

// sqlsig_test.go — signature help: which function the caret is inside, which
// argument it is on, and where a comma or a string is NOT a boundary.

import (
	"strings"
	"testing"
)

func TestSignatureAtSimple(t *testing.T) {
	// The caret inside the open call: help shows.
	h, ok := signatureAt("SELECT COUNT(id")
	if !ok || h.Name != "COUNT" || h.Active != 0 {
		t.Fatalf("open call = %+v, ok=%v", h, ok)
	}
	// The call closed: the help is gone (nothing to say about a finished
	// call).
	if _, ok := signatureAt("SELECT COUNT(id) "); ok {
		t.Fatal("help offered after the call closed")
	}
}

func TestSignatureAtTracksTheActiveArgument(t *testing.T) {
	// SUBSTRING(text, start, length): the caret after one comma is on
	// "start" (index 1).
	h, ok := signatureAt("SELECT SUBSTRING(email, 2")
	if !ok || h.Name != "SUBSTRING" {
		t.Fatalf("help = %+v, ok=%v", h, ok)
	}
	if h.Active != 1 {
		t.Fatalf("active = %d, want 1", h.Active)
	}
	// After two commas: "length" (index 2).
	h, _ = signatureAt("SELECT SUBSTRING(email, 2, 5")
	if h.Active != 2 {
		t.Fatalf("active = %d, want 2", h.Active)
	}
}

func TestSignatureAtNestedCallShowsTheInner(t *testing.T) {
	// The caret is inside LOWER, which is inside COUNT: the inner call is
	// the one the caret is in, the way every editor behaves.
	h, ok := signatureAt("SELECT COUNT(LOWER(name")
	if !ok || h.Name != "LOWER" {
		t.Fatalf("help = %+v, ok=%v", h, ok)
	}
	// Closing ROUND returns to ABS (whose own parentheses are still open).
	h, ok = signatureAt("SELECT ABS(ROUND(2.5)")
	if !ok || h.Name != "ABS" {
		t.Fatalf("after the inner close = %+v, ok=%v", h, ok)
	}
}

func TestSignatureAtIgnoresCommasInStrings(t *testing.T) {
	// The comma inside the quoted value is DATA, not an argument boundary:
	// the caret is still on the first argument.
	h, ok := signatureAt("SELECT COALESCE(note, 'a,b', 'c'")
	if !ok {
		t.Fatal("no help")
	}
	if h.Name != "COALESCE" {
		t.Fatalf("name = %q", h.Name)
	}
	if h.Active != 2 {
		t.Fatalf("active = %d, want 2 (the string's comma is not a separator)", h.Active)
	}
}

func TestSignatureAtRefuses(t *testing.T) {
	// No open call at all.
	if _, ok := signatureAt("SELECT * FROM t WHERE "); ok {
		t.Fatal("help offered with no call")
	}
	// The caret is inside a string: the characters are data.
	if _, ok := signatureAt("SELECT 'COALESCE(a"); ok {
		t.Fatal("help offered inside a string literal")
	}
	// An unknown function: no signature to show.
	if _, ok := signatureAt("SELECT MYSTERY_FUNC(a"); ok {
		t.Fatal("help offered for an unknown function")
	}
}

func TestSignatureTextMarksTheActive(t *testing.T) {
	h := signatureHelpAt{
		Name:   "SUBSTRING",
		Params: []string{"text", "start", "length"},
		Active: 1,
	}
	got := signatureText(h)
	if !strings.Contains(got, "SUBSTRING(") || !strings.Contains(got, "【start】") {
		t.Fatalf("text = %q", got)
	}
	// The inactive parameters are not marked.
	if strings.Contains(got, "【text】") || strings.Contains(got, "【length】") {
		t.Fatalf("inactive parameters were marked: %q", got)
	}
}

func TestSignatureTextVarying(t *testing.T) {
	// COALESCE with the caret on the fallback shows the ellipsis marked.
	h := signatureHelpAt{
		Name:    "COALESCE",
		Params:  []string{"value", "fallback"},
		Active:  2,
		Varying: true,
	}
	got := signatureText(h)
	if !strings.Contains(got, "【…】") {
		t.Fatalf("the varying tail was not marked: %q", got)
	}
	// On a described argument, the ellipsis trails unmarked.
	h.Active = 0
	got = signatureText(h)
	if strings.Contains(got, "【…】") || !strings.Contains(got, "…") {
		t.Fatalf("text = %q", got)
	}
}
