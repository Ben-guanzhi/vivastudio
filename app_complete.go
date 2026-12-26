package main

// app_complete.go — SQL completion in the editor: trigger, candidate list,
// and the choose step.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"strings"

	"github.com/vivaui/viva/gfx"
)

// moveCompletion moves the highlighted candidate, wrapping at both ends so
// Up from the first row lands on the last (DBeaver's behaviour).
func (m *model) moveCompletion(delta int) {
	n := len(m.completeOpts)
	if n == 0 {
		return
	}
	cur := m.completeSelected
	if cur < 0 || cur >= n {
		cur = 0
	} else {
		cur = (cur + delta + n) % n
	}
	m.completeSelected = cur
	m.completeList.Select(cur)
	m.requestRepaint()
}

// completionKey handles the arrow keys for the completion popup from the
// editor's own key route. The editor keeps the focus — taking it away would
// make the popup modal — and this hook runs before the TextArea moves its
// caret, so the arrows move the highlighted candidate instead.
func (m *model) completionKey(event gfx.KeyEvent) gfx.EventResult {
	if !m.completeOpen || len(m.completeOpts) == 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEnter:
		if i := m.completeSelected; i >= 0 && i < len(m.completeOpts) {
			m.completeChoose(m.completeOpts[i])
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyUp:
		m.moveCompletion(-1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyDown:
		m.moveCompletion(1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEscape:
		m.completeOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// autocompleteOnEdit fires the completion when the editor's text changed
// since the last paint. It keeps its own snapshot instead of asking the
// framework's Box.Changed: bindings are settled at the END of a paint, so by
// the time the caller reaches the editor the flag has already been consumed.
// A render test drives a real keystroke through the frame to prove this path.
func (m *model) autocompleteOnEdit() {
	text := m.editorText()
	// The first snapshot establishes the baseline and never fires: an empty
	// editor equals an empty baseline, so comparing first would make the very
	// first real edit compare against itself.
	if !m.editorSnapInit {
		m.editorSeen = text
		m.editorSnapInit = true
		return
	}
	if text == m.editorSeen {
		return
	}
	m.editorSeen = text
	if m.completeOpen {
		// The user kept typing while the popup was open. Refresh its
		// candidates and prefix instead of freezing the old list — a popup
		// that ignores further edits feels like a modal that took the input.
		m.refreshCompletion()
		return
	}
	m.autocompleteAfterTyping()
}

// refreshCompletion recomputes the popup from the current caret text while
// it is already open. Unlike openComplete it keeps the highlighted row where
// the user put it with the arrows, and closes the popup if nothing matches —
// a stale empty list is worse than closing.
func (m *model) refreshCompletion() {
	before, after := m.splitAtCaret(m.editorText())
	aliases := aliasContext(before)
	m.completeBefore, m.completeAfter = before, after
	sem := completeAt(before, after, m.catalogNames(), m.catalogColumns(), aliases, 30)
	m.completeOpts, m.completeKinds = rankCandidates(sem.Candidates, sem.Kinds, completionGroup, m.completeMRU)
	m.completeHints = m.hintsFor(m.completeOpts)
	m.completeWord = sem.Prefix
	if len(m.completeOpts) == 0 {
		m.completeOpen = false
		return
	}
	if i := m.completeList.Selected(); i < 0 || i >= len(m.completeOpts) {
		m.completeList.Select(0)
		m.completeSelected = 0
	}
}

// autocompleteAfterTyping opens the completion list after an edit, when the
// caret sits right after a word character. That is the trigger DBeaver uses:
// typing "se" pops the list, typing a space or a newline does not.
//
// It stays quiet when a popup is already open, so it cannot fight the user's
// Ctrl+Space or reopen a list they just dismissed by choosing. Two characters
// are the minimum prefix: opening on the first keystroke of a word would flash
// the list constantly.
func (m *model) autocompleteAfterTyping() {
	before := m.textBeforeCaret()
	runes := []rune(before)
	if len(runes) == 0 {
		return
	}
	// Only right after a word character: a space, a quote, a paren or a dot
	// means the user is between tokens (the dot has its own trigger).
	if !isIdentRune(runes[len(runes)-1]) {
		return
	}
	if len(trailingWord(before)) < 2 {
		return
	}
	m.openComplete()
}

// openComplete arms the popup for the CARET position, with the semantic
// context deciding the candidates.
//
// The caret comes from the bound text.Editor (m.queryEditor.Caret()), which
// the declarative Field does not surface but the client binds itself — so
// completion works anywhere in the statement, not only at its end. The text
// after the caret is kept and restored on insertion.
//
// Two shapes are offered: "alias." (the dot just typed — no trailing word)
// offers that alias's columns, prefixed with the alias; a bare fragment
// offers keywords, tables and unqualified columns.
func (m *model) openComplete() {
	// The field's text is what the user sees; the editor's caret says where
	// in it they are. The two are the framework's binding of one value: the
	// field holds the text, the editor holds the caret.
	text := m.editorText()
	before, after := m.splitAtCaret(text)
	prefix := trailingWord(before)
	aliases := aliasContext(before)

	m.completeBefore, m.completeAfter = before, after

	// The dot trigger: the text ends with "alias." (identifier + dot). The
	// trailing word is empty in that case, but the char before is a dot.
	if prefix == "" && strings.HasSuffix(strings.TrimRight(before, " \t"), ".") {
		dotted := strings.TrimRight(before, " \t")
		alias := trailingWord(dotted[:len(dotted)-1])
		if alias != "" {
			if opts := columnCandidates(alias, aliases, m.catalogColumns()); len(opts) > 0 {
				// All these candidates are columns; the MRU just floats the
				// ones picked before to the front of that single group.
				kinds := make([]completionKind, len(opts))
				m.completeOpts, m.completeKinds = rankCandidates(opts, kinds, completionGroup, m.completeMRU)
				m.completeHints = m.hintsFor(m.completeOpts)
				m.completeWord = "" // insert at the caret, after the dot
				m.completeOpen = true
				m.completeList.Select(0)
				m.completeSelected = 0
				m.requestRepaint()
				return
			}
		}
	}

	// The semantic completion: what can go HERE depends on the clause the
	// caret is in (a table after FROM, a column after WHERE, that alias's
	// columns after "alias."), and the catalog's real names come before the
	// generic keywords.
	sem := completeAt(before, after, m.catalogNames(), m.catalogColumns(), aliases, 30)
	// The MRU reorders WITHIN a group only: a recently-picked keyword cannot
	// jump ahead of a real catalog name, which is what the semantic order
	// exists to guarantee.
	m.completeOpts, m.completeKinds = rankCandidates(sem.Candidates, sem.Kinds, completionGroup, m.completeMRU)
	m.completeHints = m.hintsFor(m.completeOpts)
	m.completeWord = sem.Prefix
	if len(m.completeOpts) == 0 {
		return
	}
	m.completeOpen = true
	m.completeList.Select(0)
	m.completeSelected = 0
	m.requestRepaint()
}

// splitAtCaret splits the text at the editor's caret. Without a caret (a
// model built in a test, or before the editor is bound) the whole text is
// "before" — the trailing-word behaviour, which is still correct at the
// end of a statement.
func (m *model) splitAtCaret(text string) (before, after string) {
	if m.queryEditor == nil {
		return text, ""
	}
	caret := m.queryEditor.Caret()
	runes := []rune(text)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	return string(runes[:caret]), string(runes[caret:])
}

// editorText is the editor's current text, falling back to the field when no
// editor is bound.
func (m *model) editorText() string {
	if m.queryEditor != nil {
		return m.queryEditor.String()
	}
	return m.query.Text()
}

// textBeforeCaret is the part of the editor's text before the caret: what a
// caret-position feature (the signature help) reads.
func (m *model) textBeforeCaret() string {
	if m.queryEditor == nil {
		return m.query.Text()
	}
	runes := []rune(m.queryEditor.String())
	caret := m.queryEditor.Caret()
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	return string(runes[:caret])
}

// completeChoose applies the chosen candidate and closes the popup. The
// splice is pure (applyChoice); SetText hands the whole string back to the
// bound Field, whose editor keeps it undo-able as one replacement. A dot
// trigger ("u." typed) retracts the typed "u." first: the choice carries its
// own alias ("u.id"), so nothing fuses into "u.u.id" or "uu.id".
func (m *model) completeChoose(choice string) {
	m.completeOpen = false
	// A choice the user actually made floats to the front of its kind next
	// time. Recorded BEFORE the edit, so even a cancel-safe completion counts.
	m.completeMRU.record(choice)
	prefix := m.completeWord
	before, after := m.completeBefore, m.completeAfter

	// The dot trigger: the text ends with "alias." (the dot just typed). The
	// choice carries its own alias ("u.id"), so the typed "u." is retracted
	// first — otherwise it would fuse into "u.u.id".
	if prefix == "" && strings.HasSuffix(strings.TrimRight(before, " \t"), ".") {
		dotted := strings.TrimRight(before, " \t")
		alias := trailingWord(dotted[:len(dotted)-1])
		before = before[:len(before)-1-len(alias)]
	}

	newText, caret := applyCompletion(before, after, prefix, choice)
	m.setEditorText(newText)
	// Put the caret after the inserted text, so the user can keep typing.
	if m.queryEditor != nil {
		m.queryEditor.MoveTo(caret, false)
	}
	m.requestRepaint()
}
