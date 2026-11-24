package main

// semanticcomplete.go — LSP-style completion: what can go HERE, at an
// arbitrary caret position, not just at the end of the text.
//
// The older completion only handled the trailing word because the declarative
// ui.Field did not surface a caret. The underlying text.Editor does expose
// Caret()/MoveTo()/SetSelection(), which the client already binds as
// m.queryEditor — so a caret-aware completion needs no framework change.
//
// A caret split into (before, after) is enough to answer the semantic
// question: the last meaningful keyword in `before` decides the context, and
// the trailing identifier in `before` is the prefix to complete. The text
// AFTER the caret is preserved when the choice is inserted, which is what
// makes mid-statement completion safe.

import (
	"sort"
	"strings"
)

// completionContext is the kind of position the caret is at.
type completionContext int

const (
	ctxGeneral    completionContext = iota // anywhere: keywords, tables, columns
	ctxFrom                                // after FROM / JOIN: tables and aliases
	ctxSelectList                          // between SELECT and FROM: columns
	ctxWhere                               // after WHERE / ON / AND / OR: columns
	ctxAfterDot                            // after alias.: that alias's columns
	ctxAfterSet                            // after SET: columns
	// The contexts the scanner adds: a position the keyword search cannot
	// classify on its own.
	ctxString        // inside a string literal: nothing to complete
	ctxComment       // inside a comment: nothing to complete
	ctxAggregate     // inside COUNT(...) and friends: columns
	ctxInsertColumns // inside INSERT INTO t (...): that table's columns
	ctxOrderBy       // after ORDER BY / GROUP BY: columns
)

// String makes test failures readable.
func (c completionContext) String() string {
	switch c {
	case ctxFrom:
		return "from"
	case ctxSelectList:
		return "select-list"
	case ctxWhere:
		return "where"
	case ctxAfterDot:
		return "after-dot"
	case ctxAfterSet:
		return "after-set"
	case ctxString:
		return "string"
	case ctxComment:
		return "comment"
	case ctxAggregate:
		return "aggregate"
	case ctxInsertColumns:
		return "insert-columns"
	case ctxOrderBy:
		return "order-by"
	}
	return "general"
}

// completionAt is the result for a caret position.
// completionKind is what a candidate IS: the popup shows a small glyph for
// it, so a table and a column with the same-looking name can be told apart.
type completionKind int

const (
	kindColumn   completionKind = iota // a catalog column
	kindTable                          // a catalog table
	kindAlias                          // an alias declared in the statement
	kindFunction                       // a SQL function
	kindKeyword                        // a SQL keyword
)

// Glyph is the single character shown before a candidate. Chosen to be
// readable in a monospace font and distinct at a glance.
func (k completionKind) Glyph() string {
	switch k {
	case kindTable:
		return "▦" // a grid of rows: a table
	case kindAlias:
		return "→" // points at the table it stands for
	case kindFunction:
		return "ƒ" // a function
	case kindKeyword:
		return "◆" // a language word
	}
	return "▤" // a column: a slice of a table
}

// Label names a kind for the status line / accessibility.
func (k completionKind) Label() string {
	switch k {
	case kindTable:
		return tr("表")
	case kindAlias:
		return tr("别名")
	case kindFunction:
		return tr("函数")
	case kindKeyword:
		return tr("关键字")
	}
	return tr("列")
}

type completionAt struct {
	Context completionContext
	Prefix  string
	// Candidates in display order (keywords, tables, columns as the context
	// calls for). The caller inserts the chosen one over Prefix.
	Candidates []string
	// Kinds is parallel to Candidates: the category of each candidate, for
	// the popup's glyph.
	Kinds []completionKind
}

// completeAt computes completion for the caret split. `before` is the text
// before the caret, `after` the text after it (needed to know the caret is
// mid-word, e.g. "SE|LECT" -> the word is "SE" with "LECT" following).
//
// catalogTables / catalogColumns are the live catalog names; aliases maps an
// alias to its table, from the same statement, so "u." completes users'
// columns.
func completeAt(before, after string, catalogTables []string, catalogColumns []columnInfoLite, aliases map[string]string, cap int) completionAt {
	prefix := trailingWord(before)
	ctx, owner := contextAt(before, aliases)

	// The scan refines the context with what a keyword search cannot see:
	// the caret may be inside a string or a comment (where nothing can be
	// completed), inside an INSERT's column list or an aggregate's arguments
	// (where the enclosing table's columns are what is wanted).
	scan := scanSQLAt(before)
	switch {
	case scan.InString:
		return completionAt{Context: ctxString, Prefix: prefix}
	case scan.InComment:
		return completionAt{Context: ctxComment, Prefix: prefix}
	case scan.LastFunction != "":
		ctx = ctxAggregate
	case scan.LastKeyword == "INSERT" || scan.LastKeyword == "INTO":
		if scan.ParenDepth >= 1 {
			ctx = ctxInsertColumns
			// The INSERT's own table: "INSERT INTO users (" names it between
			// INTO and the opening parenthesis.
			owner = insertTargetTable(before)
		}
	case scan.LastKeyword == "ORDER" || scan.LastKeyword == "GROUP":
		ctx = ctxOrderBy
	}

	var names, keywords []string
	switch ctx {
	case ctxFrom:
		names = append(names, catalogTables...)
		names = append(names, aliasNames(aliases)...)
	case ctxAfterDot:
		names = append(names, columnCandidates(owner, aliases, catalogColumns)...)
	case ctxSelectList, ctxWhere, ctxAfterSet, ctxOrderBy:
		if owner != "" {
			names = append(names, columnCandidates(owner, aliases, catalogColumns)...)
		}
		for _, c := range catalogColumns {
			names = append(names, c.Name)
		}
		if ctx == ctxWhere {
			keywords = append(keywords, "AND", "OR", "IS", "NULL", "IN", "LIKE")
		}
		keywords = append(keywords, sqlKeywords...)
	case ctxAggregate:
		// An aggregate's argument is a COLUMN. Keywords do not belong inside
		// COUNT(...), and offering them there would be noise.
		if owner != "" {
			names = append(names, columnCandidates(owner, aliases, catalogColumns)...)
		}
		for _, c := range catalogColumns {
			names = append(names, c.Name)
		}
	case ctxInsertColumns:
		// The INSERT's own table: its columns are what the parenthesized
		// list takes, and nothing else belongs there.
		names = append(names, columnsOfTableFor(owner, catalogColumns, catalogTables)...)
	case ctxString, ctxComment:
		// The characters are data or prose: offering a table name here would
		// insert it INSIDE the literal.
		return completionAt{Context: ctx, Prefix: prefix, Candidates: nil}
	case ctxGeneral:
		names = append(names, catalogTables...)
		for _, c := range catalogColumns {
			names = append(names, c.Name)
		}
		keywords = append(keywords, sqlKeywords...)
	}

	// candidatesFor emits keywords first then catalog names. To keep real
	// names ahead of generic keywords (a column beats SELECT at a caret in a
	// WHERE clause), call it twice: fill from names, then top up with keywords.
	prefixLower := strings.ToLower(prefix)
	var out []string
	var kinds []completionKind
	appendMatch := func(n string, kind completionKind) {
		if len(out) >= cap {
			return
		}
		if prefixLower == "" || strings.HasPrefix(strings.ToLower(n), prefixLower) {
			out = append(out, n)
			kinds = append(kinds, kind)
		}
	}
	for _, n := range dedupe(names) {
		kind := kindColumn
		switch ctx {
		case ctxFrom:
			// Aliases and tables share this list; an alias is the one that
			// appears in the statement's alias map.
			if _, ok := aliases[strings.ToLower(n)]; ok {
				kind = kindAlias
			} else {
				kind = kindTable
			}
		}
		appendMatch(n, kind)
	}
	for _, k := range dedupe(keywords) {
		kind := kindKeyword
		if _, ok := sqlFunctions[k]; ok {
			kind = kindFunction
		}
		appendMatch(k, kind)
	}
	return completionAt{Context: ctx, Prefix: prefix, Candidates: out, Kinds: kinds}
}

// contextAt reads the statement around the caret and decides what the user is
// typing. It works from the LAST decisive keyword before the caret, so a
// mid-statement caret still gets the right answer.
func contextAt(before string, aliases map[string]string) (completionContext, string) {
	words := splitLooseWords(before)
	lower := strings.ToLower(before)

	// The word immediately before the caret decides "alias." completion.
	trimmed := strings.TrimRight(before, " \t\r\n")
	if dot := strings.LastIndex(trimmed, "."); dot >= 0 {
		owner := trailingWord(trimmed[:dot])
		if _, ok := aliases[strings.ToLower(owner)]; ok {
			return ctxAfterDot, owner
		}
	}

	lastKeyword := ""
	for _, w := range words {
		u := strings.ToUpper(w)
		for _, k := range []string{"FROM", "JOIN", "WHERE", "SET", "SELECT", "AND", "OR", "ON", "HAVING", "BY"} {
			if u == k {
				lastKeyword = k
			}
		}
	}
	// A SET belongs to UPDATE; a WHERE/ON/HAVING wants columns; FROM/JOIN
	// wants tables; a SELECT list wants columns.
	switch lastKeyword {
	case "FROM", "JOIN":
		return ctxFrom, ""
	case "WHERE", "ON", "AND", "OR", "HAVING", "BY":
		return ctxWhere, tableAfterKeyword(words, aliases)
	case "SET":
		return ctxAfterSet, tableAfterKeyword(words, aliases)
	case "SELECT":
		return ctxSelectList, tableAfterKeyword(words, aliases)
	}
	// Fallbacks for the very common shapes even when the keyword is partial.
	if strings.HasSuffix(strings.TrimSpace(lower), " from") ||
		strings.HasSuffix(strings.TrimSpace(lower), " join") {
		return ctxFrom, ""
	}
	return ctxGeneral, ""
}

// tableAfterKeyword finds the table/alias most recently named, so a column
// completion can narrow to it. The last alias mentioned before the caret is
// the best guess; the caller can always widen from the full catalog.
func tableAfterKeyword(words []string, aliases map[string]string) string {
	for i := len(words) - 1; i >= 0; i-- {
		if a, ok := aliases[strings.ToLower(strings.Trim(words[i], `",`))]; ok {
			return a
		}
	}
	return ""
}

// aliasNames returns the aliases defined in the statement (for FROM
// completion, after a table name a user often wants its alias).
func aliasNames(aliases map[string]string) []string {
	out := make([]string, 0, len(aliases))
	for a := range aliases {
		out = append(out, a)
	}
	return out
}

// columnsOfTableFor returns one table's column names. The INSERT's
// parenthesized list takes that table's columns, and nothing else belongs
// there; a table the catalog does not know yields nothing (SELECT-less
// columns would be a guess).
func columnsOfTableFor(table string, catalog []columnInfoLite, tables []string) []string {
	table = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(table)), "public.")
	for _, t := range tables {
		if strings.EqualFold(t, table) || strings.HasSuffix(strings.ToLower(t), "."+table) {
			table = t
			break
		}
	}
	var out []string
	for _, c := range catalog {
		if strings.EqualFold(c.Table, table) {
			out = append(out, c.Name)
		}
	}
	return out
}

// dedupe removes duplicate candidate names, keeping first occurrence.
func dedupe(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, n := range names {
		k := strings.ToLower(strings.TrimSpace(n))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// applyCompletion replaces the word before the caret with the chosen
// candidate and returns the new full text and caret. The text AFTER the caret
// is preserved, which is the difference from the trailing-word completion.
//
// A trailing space follows the inserted word when nothing follows it, so the
// next word cannot fuse with it ("products" + "WHERE" must not become
// "productsWHERE").
func applyCompletion(before, after, prefix, choice string) (string, int) {
	cut := len([]rune(before))
	if prefix != "" && strings.HasSuffix(strings.ToLower(before), strings.ToLower(prefix)) {
		cut = len([]rune(before)) - len([]rune(prefix))
	}
	head := []rune(before)[:cut]
	result := string(head) + choice
	if after == "" {
		result += " "
	}
	caret := len([]rune(result))
	return result + after, caret
}
