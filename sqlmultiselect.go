package main

// sqlmultiselect.go — the editor's Ctrl+D: select the next occurrence of the
// word under the caret (or of the current selection), so a second caret is
// placed on it. The kernel's text.Editor already holds multiple selections
// and paints them; this supplies the gesture the declarative layer lacked.

import (
	"unicode"

	"github.com/vivaui/viva/text"
)

// selectNextOccurrence places a second caret on the next whole-word copy of
// the word under the caret (or of the current selection). It wraps to the
// start after the last occurrence, so repeated Ctrl+D walks the whole word
// set. Returns false when there is no word or no second occurrence.
func (m *model) selectNextOccurrence() bool {
	if m.queryEditor == nil {
		return false
	}
	runes := []rune(m.queryEditor.String())
	sel := m.queryEditor.Selection()
	lo, hi, ok := wordRangeAt(runes, sel.Start, sel.End)
	if !ok {
		return false
	}
	start := hi // search after the end of the current word
	if sel.End > sel.Start {
		start = sel.End
	}
	i, j, found := nextWordRange(runes, lo, hi, start)
	if !found {
		// Wrap around: look again from the start of the text.
		i, j, found = nextWordRange(runes, lo, hi, 0)
		if !found || (i == lo && j == hi) {
			return false
		}
	}
	return m.queryEditor.AddSelection(text.Range{Start: i, End: j})
}

// wordRangeAt returns the rune range of the identifier/caret word containing
// pos, or the current selection when it is non-empty. An empty result means
// there is no word to repeat (the caret is on punctuation or whitespace).
func wordRangeAt(runes []rune, start, end int) (lo, hi int, ok bool) {
	if end > start { // a non-empty selection is the thing to repeat
		return start, end, true
	}
	pos := start
	if pos < 0 || pos > len(runes) {
		return 0, 0, false
	}
	// Step back over identifier characters.
	lo = pos
	for lo > 0 && isSQLWordRune(runes[lo-1]) {
		lo--
	}
	// Step forward over identifier characters.
	hi = pos
	for hi < len(runes) && isSQLWordRune(runes[hi]) {
		hi++
	}
	if lo == hi {
		return 0, 0, false
	}
	return lo, hi, true
}

func isSQLWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

// nextWordRange finds the next whole-word occurrence of runes[lo:hi] at or
// after rune offset after. Whole-word matching keeps "id" from matching the
// "id" inside "valid"; the comparison is case-insensitive the way SQL
// identifiers are.
func nextWordRange(runes []rune, lo, hi, after int) (int, int, bool) {
	if hi <= lo || after < 0 {
		return 0, 0, false
	}
	n := hi - lo
	for i := max(lo, after); i+n <= len(runes); i++ {
		// A match must start on a word rune and end on one, and may not be
		// preceded or followed by another word rune.
		if i > 0 && isSQLWordRune(runes[i-1]) {
			continue
		}
		if i+n < len(runes) && isSQLWordRune(runes[i+n]) {
			continue
		}
		same := true
		for j := 0; j < n; j++ {
			if unicode.ToLower(runes[i+j]) != unicode.ToLower(runes[lo+j]) {
				same = false
				break
			}
		}
		if same {
			return i, i + n, true
		}
	}
	return 0, 0, false
}
