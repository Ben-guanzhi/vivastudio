package main

// sqoutline.go — the SQL editor's outline (DBeaver's script structure view):
// the statements of the current console as a row of chips, each naming the
// statement kind and its line, a click jumping to and selecting it. The
// splitting rides splitStatementsLocated, so the outline, the error locator
// and the runner always agree on which statement is which.

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
)

// outlineEntry is one statement of the script as the outline shows it.
type outlineEntry struct {
	Index   int    // 1-based, matching the message panel's numbering
	Kind    string // the statement's first keyword, upper-cased ("SELECT")
	Summary string // the first line, trimmed, an ellipsis when longer
	Line    int    // 1-based line of the statement's first token
	EndLine int    // the line the statement ends on
}

// buildOutline splits the script and derives each entry's kind and summary.
// A script that is nothing but comments and whitespace yields no entries.
func buildOutline(sqlText string) []outlineEntry {
	stmts := splitStatementsLocated(sqlText)
	out := make([]outlineEntry, 0, len(stmts))
	for i, s := range stmts {
		// A statement that is only comments or whitespace is not an entry:
		// the highlighter's tokenizer sees no real token there, and there is
		// nothing to jump to.
		if !outlineHasToken(s.Text) {
			continue
		}
		kind := outlineKind(s.Text)
		out = append(out, outlineEntry{
			Index:   i + 1,
			Kind:    kind,
			Summary: outlineSummary(s.Text),
			Line:    s.Line,
			EndLine: s.EndLine,
		})
	}
	return out
}

// outlineKind names the statement by its first keyword. The highlighter's
// tokenizer does the word-splitting, so a comment or a string cannot fake a
// kind; an empty script yields an empty kind.
func outlineKind(stmtText string) string {
	toks := tokenizeSQL(stmtText)
	for _, t := range toks {
		if t.Kind == tokKeyword {
			return strings.ToUpper(stmtText[t.Start:t.End])
		}
	}
	return "?"
}

// outlineHasToken reports whether the statement's text holds anything beyond
// comments and whitespace: the highlighter's tokenizer is the authority, and
// its token list excluding comments is what an outline entry needs.
func outlineHasToken(stmtText string) bool {
	for _, t := range tokenizeSQL(stmtText) {
		if t.Kind != tokComment {
			return true
		}
	}
	return false
}

// outlineSummary is the statement's first non-empty line, capped: the chip
// must stay a chip, not become a second copy of the editor.
func outlineSummary(stmtText string) string {
	for _, line := range strings.Split(stmtText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		runes := []rune(line)
		if len(runes) > 40 {
			return string(runes[:40]) + "…"
		}
		return line
	}
	return ""
}

// jumpToStatement moves the caret to a statement and selects it whole: the
// user sees exactly which text belongs to the entry they clicked. Line
// numbers are 1-based, matching splitStatementsLocated and the editor.
func (m *model) jumpToStatement(entry outlineEntry) {
	if m.queryEditor == nil {
		return
	}
	content := m.queryEditor.String()
	start := lineStartOffset(content, entry.Line)
	// The end line's start, then to that line's end: the selection covers the
	// statement, its trailing newline excluded when there is one after it.
	var end int
	if entry.EndLine > entry.Line {
		end = lineStartOffset(content, entry.EndLine)
	} else {
		end = start
	}
	// Extend the end to the end of its line (or the text's end).
	if nl := strings.IndexByte(content[end:], '\n'); nl >= 0 {
		end += len([]rune(content[end : end+nl]))
	} else {
		end += len([]rune(content[end:]))
	}
	if end < start {
		end = start
	}
	m.queryEditor.SetSelection(text2Range(start, end))
	m.requestRepaint()
}

// outlineChipLabel is one chip's text: the index, the kind and the line the
// statement starts on ("3 INSERT · L7").
func outlineChipLabel(e outlineEntry) string {
	return strconv.Itoa(e.Index) + " " + e.Kind + " · L" + strconv.Itoa(e.Line)
}

// outlineBar renders the strip above the editor: one chip per statement, a
// click selecting that statement in the editor. The chips re-derive from the
// editor's text every paint — an outline that lagged one keystroke would
// point at the wrong statement.
func (m *model) outlineBar(c ui.C) {
	entries := buildOutline(m.query.Text())
	if len(entries) == 0 {
		ui.Text(c, tr("没有可导航的语句。")).FontSize(10).Muted()
		return
	}
	ui.Scroll(c).FillWidth().Height(30).Children(func() {
		ui.Row(c).Gap(4).Items(ui.Center).Children(func() {
			for _, e := range entries {
				e := e
				if ui.Button(c, outlineChipLabel(e)).Ghost().XSmall().Tooltip(e.Summary).Clicked() {
					c.After(func() { m.jumpToStatement(e) })
				}
			}
		})
	})
}
