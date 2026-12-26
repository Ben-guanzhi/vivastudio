package main

import (
	"testing"

	"github.com/vivaui/viva/text"
)

// TestMatchBracketFindsPartner pins the bracket partner lookup behind the
// SQL editor's MatchBrackets highlight (sqleditor.go enables it). text.MatchBracket
// returns the byte offsets of the pair; caret sits right before or right after
// the bracket. Only ASCII () [] {} nest; strings/comments are not skipped.
func TestMatchBracketFindsPartner(t *testing.T) {
	cases := []struct {
		value               string
		at                  int // caret byte offset
		wantOpen, wantClose int
		wantOk              bool
	}{
		{`(abc)`, 4, 0, 4, true},  // caret right before ')'
		{`(abc)`, 0, 0, 4, true},  // caret right before '('
		{`[1,2]`, 4, 0, 4, true},  // caret right before ']'
		{`{a:1}`, 5, 0, 4, true},  // caret right before '}'
		{`([{}])`, 6, 0, 5, true}, // nested, caret after last ')'
		{`no brackets`, 5, 0, 0, false},
		{`(unclosed`, 1, 0, 0, false},
		{`unopened)`, 0, 0, 0, false},
		{``, 0, 0, 0, false},
	}
	for _, c := range cases {
		open, close, ok := text.MatchBracket(c.value, c.at)
		if ok != c.wantOk || open != c.wantOpen || close != c.wantClose {
			t.Fatalf("MatchBracket(%q, %d) = (%d,%d,%v), want (%d,%d,%v)",
				c.value, c.at, open, close, ok, c.wantOpen, c.wantClose, c.wantOk)
		}
	}
}

func TestMatchBracketIgnoresNonAdjacent(t *testing.T) {
	// Caret in the middle of text, not next to any bracket: no match.
	if _, _, ok := text.MatchBracket(`a (b) c`, 1); ok {
		t.Fatal("caret not adjacent to a bracket should not match")
	}
}

func TestMatchBracketNested(t *testing.T) {
	// Caret after inner ')' should match inner pair, not outer.
	open, close, ok := text.MatchBracket(`(x[y])`, 5)
	if !ok || open != 2 || close != 4 {
		t.Fatalf("nested: got (%d,%d,%v), want (2,4,true)", open, close, ok)
	}
}
