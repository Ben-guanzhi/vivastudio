package main

// sqlscan.go — a tiny scanner that says WHERE IN THE STATEMENT a caret is:
// inside a string literal, inside a comment, inside parentheses, and what the
// enclosing clause is.
//
// The completion needs exactly these answers and nothing more. A full SQL
// parser would be wrong here twice over: it would reject the half-typed
// statement the user is completing, and it would cost more than a client can
// spend per keystroke.

import "strings"

// sqlScan is the caret's position inside one statement.
type sqlScan struct {
	// InString is true when the caret is inside a single-quoted string
	// literal. Nothing can be completed there: the characters are data, and
	// offering a table name after "WHERE name = 'J" would insert it inside
	// the quoted value.
	InString bool
	// InComment is true when the caret is inside a "--" line comment or a
	// "/* */" block comment. Same answer as a string: the characters are
	// prose, not code.
	InComment bool
	// ParenDepth is how many unclosed "(" the caret is inside. An INSERT's
	// column list, a function's arguments and a derived table all live at
	// depth >= 1.
	ParenDepth int
	// LastKeyword is the last SQL keyword before the caret, upper-cased.
	LastKeyword string
	// LastFunction is the function name whose "(" the caret is directly
	// inside ("COUNT", "SUM", ...), empty elsewhere.
	LastFunction string
}

// scanSQLAt walks the text up to the caret and reports the position.
//
// Strings: a single quote opens and closes, with ” as the escaped quote.
// Double quotes open and close identifiers. Comments: "--" to the end of the
// line, "/*" to "*/". Keywords are recognized only outside strings and
// comments — a table named "from" must not set the clause context.
func scanSQLAt(text string) sqlScan {
	s := sqlScan{}
	upper := strings.ToUpper(text)
	runes := []rune(text)
	n := len(runes)

	inString := false // inside a single-quoted literal
	i := 0
	for i < n {
		// Comments first: "--" opens a line comment, "/*" a block comment.
		if !inString && strings.HasPrefix(upper[i:], "--") {
			// The comment runs to the end of the line. A line with no newline
			// after it means the caret is INSIDE the comment.
			nl := false
			for i < n {
				if runes[i] == '\n' {
					nl = true
					break
				}
				i++
			}
			if !nl {
				s.InComment = true
				i = n
				break
			}
			i++
			continue
		}
		if !inString && strings.HasPrefix(upper[i:], "/*") {
			end := strings.Index(upper[i:], "*/")
			if end < 0 {
				s.InComment = true
				i = n
				break
			}
			i += end + 2
			continue
		}
		switch runes[i] {
		case '\'':
			if inString {
				// A closing quote, or '' as the escaped quote.
				if i+1 < n && runes[i+1] == '\'' {
					i += 2
					continue
				}
				inString = false
				i++
				continue
			}
			inString = true
			i++
			continue
		case '"':
			if !inString {
				i++
				for i < n && runes[i] != '"' {
					i++
				}
				i++
				continue
			}
			i++
			continue
		case '(':
			if !inString {
				s.ParenDepth++
				if name := identifierBefore(upper, i-1); isAggregateName(name) {
					s.LastFunction = name
				}
			}
			i++
			continue
		case ')':
			if !inString {
				s.ParenDepth--
				if s.ParenDepth < 0 {
					s.ParenDepth = 0
				}
				s.LastFunction = ""
			}
			i++
			continue
		}
		if !inString {
			if r := runes[i]; isIdentRune(r) && (i == 0 || !isIdentRune(runes[i-1])) {
				if kw := keywordAt(upper, i); kw != "" {
					s.LastKeyword = kw
				}
				for i < n && isIdentRune(runes[i]) {
					i++
				}
				continue
			}
		}
		i++
	}
	// The scan ended inside an unterminated literal: the caret is in a string
	// the user has not closed yet.
	s.InString = inString
	return s
}

// identifierBefore reads the identifier ending at index end (exclusive).
func identifierBefore(upper string, end int) string {
	start := end
	for start >= 0 && isIdentRune(rune(upper[start])) {
		start--
	}
	if start+1 > end {
		return ""
	}
	return upper[start+1 : end+1]
}

// isAggregateName reports whether name is an aggregate the completion should
// fill with columns.
func isAggregateName(name string) bool {
	switch name {
	case "COUNT", "SUM", "AVG", "MIN", "MAX", "ARRAY_AGG", "STRING_AGG", "BOOL_AND", "BOOL_OR":
		return true
	}
	return false
}

// insertTargetTable reads the table name out of "INSERT INTO <table> (".
// Empty when the shape does not match yet (the user is still typing). The
// name may be schema-qualified ("public.users"), which is returned whole: the
// column lookup matches against the catalog's own spelling.
func insertTargetTable(before string) string {
	upper := strings.ToUpper(before)
	at := strings.Index(upper, " INTO ")
	if at < 0 {
		return ""
	}
	rest := before[at+len(" INTO "):]
	// The table name runs from here to the first character that cannot be
	// part of it: whitespace, or the "(" that opens the column list.
	name := rest
	if i := strings.IndexAny(name, " \t\r\n("); i >= 0 {
		name = name[:i]
	}
	return strings.TrimRight(name, " \t\r\n")
}

// keywordAt reads the SQL keyword starting at index, if one does. The check
// needs the word boundary AFTER the word too: "FROMX" is not "FROM".
func keywordAt(upper string, start int) string {
	for _, kw := range sqlKeywords {
		end := start + len(kw)
		if end <= len(upper) && upper[start:end] == kw {
			after := end == len(upper) || !isIdentRune(rune(upper[end]))
			if after {
				return kw
			}
		}
	}
	return ""
}
