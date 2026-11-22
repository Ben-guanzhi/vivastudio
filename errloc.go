package main

// errloc.go — mapping a failed statement back to its place in the editor.
//
// A script runs statement by statement, and an engine's error names a
// position in the STATEMENT it failed on ("at line 3", "near 'foo'"). The
// editor shows the whole script, so the error has to be translated: the
// statement's number becomes a line in the editor, the engine's line becomes
// an offset inside it, and the offending fragment becomes a snippet to show.

import (
	"strconv"
	"strings"
)

// locatedStatement is one statement of a script together with where it sits in
// the original text. Line and Column are 1-based, as editors and engines both
// count them.
type locatedStatement struct {
	Text    string
	Line    int // the line the statement's first token sits on
	Column  int // the column it starts at (1-based)
	EndLine int // the line it ends on (inclusive)
}

// splitStatementsLocated splits a script into statements and remembers where
// each one starts. It follows the same rules as splitStatements (comments and
// quoted text may hold semicolons), so the two never disagree about which
// statement is which.
//
// The text's line breaks are normalized to "\n" first, the same way
// splitStatements does, so a line number here matches the line the editor
// shows (the editor sees the same normalized text).
func splitStatementsLocated(sqlText string) []locatedStatement {
	text := strings.ReplaceAll(sqlText, "\r\n", "\n")
	var out []locatedStatement
	var cur strings.Builder
	// The position where the current statement's first token sits.
	stmtLine, stmtCol := 1, 1
	haveStart := false
	// The position of the character being read, and the reader's offset.
	line, col, pos := 1, 1, 0
	inSingle, inDouble, inBacktick, inBracket, inLine, inBlock := false, false, false, false, false, false

	// advance moves the reader n bytes forward, tracking the line and column.
	advance := func(n int) {
		for k := 0; k < n && pos+k < len(text); k++ {
			if text[pos+k] == '\n' {
				line++
				col = 1
			} else {
				col++
			}
		}
		pos += n
	}
	// note records the position of a statement's first meaningful character.
	// Whitespace and comments do not count: the position must point at the
	// statement's own first token.
	note := func() {
		if haveStart {
			return
		}
		stmtLine, stmtCol = line, col
		haveStart = true
	}
	// finish cuts the accumulated text into a statement, if it holds one.
	finish := func() {
		stmt := strings.TrimSpace(cur.String())
		cur.Reset()
		if stmt != "" {
			out = append(out, locatedStatement{
				Text: stmt, Line: stmtLine, Column: stmtCol, EndLine: line,
			})
		}
		haveStart = false
	}

	for pos < len(text) {
		ch := text[pos]
		switch {
		case inLine:
			if ch == '\n' {
				inLine = false
			}
			cur.WriteByte(ch)
			advance(1)
		case inBlock:
			if ch == '*' && pos+1 < len(text) && text[pos+1] == '/' {
				inBlock = false
				cur.WriteString("*/")
				advance(2)
				continue
			}
			cur.WriteByte(ch)
			advance(1)
		case inSingle:
			if ch == '\'' {
				if pos+1 < len(text) && text[pos+1] == '\'' {
					cur.WriteString("''")
					advance(2)
					continue
				}
				inSingle = false
			}
			cur.WriteByte(ch)
			advance(1)
		case inDouble:
			if ch == '"' {
				if pos+1 < len(text) && text[pos+1] == '"' {
					cur.WriteString(`""`)
					advance(2)
					continue
				}
				inDouble = false
			}
			cur.WriteByte(ch)
			advance(1)
		case inBacktick:
			if ch == '`' {
				inBacktick = false
			}
			cur.WriteByte(ch)
			advance(1)
		case inBracket:
			if ch == ']' {
				inBracket = false
			}
			cur.WriteByte(ch)
			advance(1)
		case ch == '-' && pos+1 < len(text) && text[pos+1] == '-':
			inLine = true
			cur.WriteByte(ch)
			advance(1)
		case ch == '/' && pos+1 < len(text) && text[pos+1] == '*':
			inBlock = true
			cur.WriteString("/*")
			advance(2)
		case ch == '\'':
			note()
			inSingle = true
			cur.WriteByte(ch)
			advance(1)
		case ch == '"':
			note()
			inDouble = true
			cur.WriteByte(ch)
			advance(1)
		case ch == '`':
			note()
			inBacktick = true
			cur.WriteByte(ch)
			advance(1)
		case ch == '[':
			note()
			inBracket = true
			cur.WriteByte(ch)
			advance(1)
		case ch == ';':
			finish()
			advance(1)
		default:
			// Whitespace does not start a statement; a comment does not
			// either (it is written above, before this branch).
			if ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r' {
				note()
			}
			cur.WriteByte(ch)
			advance(1)
		}
	}
	finish()
	return out
}

// errorLocation is a position in the editor's text.
type errorLocation struct {
	Line    int    // 1-based line
	Column  int    // 1-based column
	Snippet string // the offending fragment, when the engine named one
	Found   bool   // whether a position could be determined at all
}

// locateError maps a failed statement back to the editor.
//
// stmtIndex is the statement's number in the script (0-based) and errMsg is
// the engine's message. The statement's place in the editor is the base;
// the engine's own line ("at line 3") is an offset inside that statement,
// and the offending fragment ("near 'foo'") pins the column when it can be
// found.
//
// A position that cannot be determined is reported as not found: the caller
// then shows the message without a location, never a wrong one.
func locateError(sqlText string, stmtIndex int, errMsg string) errorLocation {
	stmts := splitStatementsLocated(sqlText)
	if stmtIndex < 0 || stmtIndex >= len(stmts) {
		return errorLocation{}
	}
	stmt := stmts[stmtIndex]
	loc := errorLocation{Line: stmt.Line, Column: stmt.Column, Found: true}

	// The engine's line inside the statement (1-based, relative to it).
	if rel := parseErrorLine(errMsg); rel > 0 {
		loc.Line = stmt.Line + rel - 1
	}
	// The offending fragment pins the column, when it is in this statement.
	if frag := parseErrorFragment(errMsg); frag != "" {
		loc.Snippet = frag
		if idx := strings.Index(strings.ToLower(stmt.Text), strings.ToLower(frag)); idx >= 0 {
			line, col := lineColOf(stmt.Text, idx)
			loc.Line = stmt.Line + line - 1
			loc.Column = col
		}
	}
	return loc
}

// parseErrorLine reads the line number an engine reported. The spellings
// differ per engine ("at line 3", "Line 3:", "line 3, column 5"), so the
// patterns are tried in turn; 0 means "the engine named no line".
func parseErrorLine(msg string) int {
	lower := strings.ToLower(msg)
	for _, marker := range []string{"at line ", "line ", "第 "} {
		idx := strings.Index(lower, marker)
		if idx < 0 {
			continue
		}
		rest := msg[idx+len(marker):]
		n, ok := leadingInt(rest)
		if ok {
			return n
		}
	}
	return 0
}

// leadingInt reads the integer at the start of a string.
func leadingInt(s string) (int, bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s[:i])
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseErrorFragment reads the offending fragment an engine quoted. The
// engines spell it "near 'x'", "at or near \"x\"" or "no such column: \"x\"";
// the fragment is returned without the quotes. A message that names the
// object without quoting it ("no such table: users") yields the bare name.
func parseErrorFragment(msg string) string {
	lower := strings.ToLower(msg)
	for _, marker := range []string{"near ", "at or near ", ": "} {
		idx := strings.Index(lower, marker)
		if idx < 0 {
			continue
		}
		rest := strings.TrimSpace(msg[idx+len(marker):])
		if rest == "" {
			continue
		}
		quote := rest[0]
		if quote != '\'' && quote != '"' {
			// An unquoted name: take the identifier itself.
			name := rest
			if cut := strings.IndexAny(name, " \t\n,;()"); cut >= 0 {
				name = name[:cut]
			}
			if name != "" && isIdentRune(rune(name[0])) {
				return name
			}
			continue
		}
		end := strings.IndexByte(rest[1:], quote)
		if end < 0 {
			continue
		}
		return rest[1 : 1+end]
	}
	return ""
}

// lineColOf returns the 1-based line and column of a byte offset inside a
// text.
func lineColOf(text string, offset int) (int, int) {
	if offset > len(text) {
		offset = len(text)
	}
	line, col := 1, 1
	for i := 0; i < offset; i++ {
		if text[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// lineText returns the text of one 1-based line.
func lineText(text string, line int) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

// lineStartOffset returns the RUNE offset where a 1-based line starts, so
// the editor can select that line (the editor's ranges are counted in runes).
func lineStartOffset(text string, line int) int {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	offset := 0
	for i := 0; i < line-1 && i < len(lines); i++ {
		offset += len([]rune(lines[i])) + 1
	}
	return offset
}
