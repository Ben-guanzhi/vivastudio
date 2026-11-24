package main

// complete.go — the SQL editor's completion: Ctrl+Space opens a popup of
// candidates for the word at the editor's end. Candidates are SQL keywords
// plus the live catalog's table names, so "SELECT * FROM <Ctrl+Space>" offers
// the tables the connection actually has.
//
// The word is the trailing identifier of the committed text (Tab-completion
// semantics) rather than one at a caret position: ui.Field does not expose
// its caret, and sniffing keystrokes to track one would fight the platform's
// own IME editing. "Type the fragment, hit Ctrl+Space, choose, keep typing"
// covers the lookup shape this client targets; mid-statement completion can
// come later on the ui.Field/text.Editor API surface if a need shows.
//
// The design stays deliberately small:
//   - Trigger is explicit (Ctrl+Space), not keystroke-sniffing — no IME
//     fights, no per-keystroke filtering cost.
//   - Candidates are computed once per trigger; the popup's type-ahead
//     (ui.List's built-in first-letter jump) does the narrowing.

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// sqlKeywords are the completion pool's fixed half (upper case; insertion
// preserves the user's leading case style when the prefix started lower).
var sqlKeywords = []string{
	"SELECT", "FROM", "WHERE", "INSERT", "INTO", "VALUES", "UPDATE", "SET",
	"DELETE", "CREATE", "TABLE", "DROP", "ALTER", "JOIN", "LEFT", "RIGHT",
	"INNER", "OUTER", "ON", "GROUP", "BY", "ORDER", "HAVING", "LIMIT",
	"OFFSET", "AS", "AND", "OR", "NOT", "NULL", "IS", "IN", "LIKE", "BETWEEN",
	"EXISTS", "CASE", "WHEN", "THEN", "ELSE", "END", "DISTINCT", "COUNT",
	"SUM", "AVG", "MIN", "MAX", "UNION", "ALL", "EXCEPT", "PRIMARY", "KEY",
	"FOREIGN", "REFERENCES", "INDEX", "VIEW", "WITH", "BEGIN", "COMMIT",
	"ROLLBACK", "EXPLAIN",
}

// trailingWord returns the identifier prefix at the very end of text: the
// fragment the user just typed and wants finished. Empty when the text ends
// in whitespace/punctuation (nothing to complete).
func trailingWord(text string) string {
	i := len(text)
	for i > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:i])
		if !isIdentRune(r) {
			break
		}
		i -= size
	}
	return text[i:]
}

func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// candidatesFor pools the keywords and the catalog names against the prefix:
// case-insensitive prefix match, keywords first, catalog second, each group
// sorted — a deterministic list, or the popup's order would reshuffle between
// triggers. Hard cap keeps the popup bounded (the typeahead narrows further).
func candidatesFor(prefix string, keywords []string, catalog []string, cap int) []string {
	if cap <= 0 {
		cap = 30
	}
	p := strings.ToLower(prefix)
	var kw, cat []string
	for _, k := range keywords {
		if p == "" || strings.HasPrefix(strings.ToLower(k), p) {
			kw = append(kw, k)
		}
	}
	for _, name := range catalog {
		if p == "" || strings.HasPrefix(strings.ToLower(name), p) {
			cat = append(cat, name)
		}
	}
	sort.Strings(kw)
	sort.Strings(cat)
	out := make([]string, 0, cap)
	for _, k := range kw {
		if len(out) >= cap {
			break
		}
		out = append(out, k)
	}
	for _, name := range cat {
		if len(out) >= cap {
			break
		}
		out = append(out, name)
	}
	return out
}

// applyChoice replaces the trailing prefix with the chosen text and returns
// the new whole text plus where the insertion ended (the caller may move a
// caret there; here it is information for tests). Matching the user's leading
// case keeps "sel" → "select" and "SEL" → "SELECT" both natural; a choice
// glued to nothing gets a trailing space so the next word cannot fuse.
func applyChoice(text, prefix, choice string) (string, int) {
	if prefix == "" {
		with := choice + " "
		return text + with, len(text) + len(with)
	}
	start := len(text) - len(prefix)
	if start < 0 {
		start = 0
		prefix = text[start:]
	}
	inserted := choice
	if unicode.IsLower(rune(prefix[0])) && unicode.IsUpper(rune(choice[0])) {
		inserted = strings.ToLower(choice)
	}
	return text[:start] + inserted + " ", start + len(inserted)
}

// aliasContext reads the statement's FROM/JOIN clause into the alias map the
// completion offers from: "FROM users u" means typing "u." then Ctrl+Space
// lists users' columns (DBeaver's alias-aware completion). The alias map is
// exact on word boundaries — "user" is not an alias just because "users u"
// appears later.
func aliasContext(text string) map[string]string {
	out := map[string]string{}
	words := splitLooseWords(text)
	for i := 1; i < len(words); i++ {
		verb := strings.ToUpper(words[i-1])
		if verb != "FROM" && verb != "JOIN" && verb != "INTO" && verb != "UPDATE" {
			continue
		}
		table := words[i]
		if i+1 < len(words) {
			next := strings.ToUpper(words[i+1])
			if next != "AS" && next != "ON" && next != "WHERE" && next != "SET" &&
				next != "LEFT" && next != "RIGHT" && next != "INNER" && next != "JOIN" &&
				next != "GROUP" && next != "ORDER" && next != "VALUES" {
				// The next word is the alias (bare, or AS it).
				if words[i+1] != "," && words[i+1] != ";" {
					out[words[i+1]] = table
				}
			}
		}
		// The table itself is also a key: "users." completes its columns too.
		out[table] = table
	}
	return out
}

// splitLooseWords splits on whitespace and the punctuation that ends an
// identifier in SQL — the dot included, so "u." contributes the alias "u"
// rather than a fused "u." token — keeping the order (the alias map is
// positional).
func splitLooseWords(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' ||
			r == ',' || r == ';' || r == '(' || r == ')' || r == '=' ||
			r == '<' || r == '>' || r == '+' || r == '-' || r == '*' || r == '/' ||
			r == '.'
	})
	return fields
}

// columnCandidates is what "alias." offers: the columns of the table the
// alias stands for, in catalog order (the tree's order is stable), each
// prefixed with the alias the user typed — completing into "u.email".
func columnCandidates(alias string, aliases map[string]string, catalog []columnInfoLite) []string {
	table, ok := aliases[alias]
	if !ok {
		return nil
	}
	var out []string
	for _, col := range catalog {
		if col.Table == table {
			out = append(out, alias+"."+col.Name)
		}
	}
	return out
}

// columnInfoLite is the completion's view of one catalog column: its name,
// the table it belongs to (schema-qualified lookups normalize before compare),
// and — when the catalog knows them — its declared type and comment. The
// last two are what the completion popup shows beside a candidate: a column
// list without types is a guessing game.
type columnInfoLite struct {
	Name  string
	Table string
	// Type is the engine's declared type text ("INTEGER", "varchar(64)",
	// "Nullable(Int64)"). Empty when the catalog reports none.
	Type string
	// Comment is the column's comment, when the engine has one.
	Comment string
}

// currentStatement is the statement the text's tail belongs to: everything
// from after the last statement-terminating semicolon to the end (or to the
// next semicolon, when the tail carries one). The editor completes and runs
// per statement — ui.Field exposes no caret, so "the tail" is the statement
// position this client can know; with no semicolons the whole text is one
// statement and the answer is the whole text.
func currentStatement(text string) string {
	trimmed := strings.TrimRight(text, " \t\n\r")
	if trimmed == "" {
		return ""
	}
	// Split statement-safely (literals/comments keep their semicolons) and
	// take the last non-empty statement; the text after the last separator
	// is the one being typed.
	stmts := splitStatements(trimmed)
	for i := len(stmts) - 1; i >= 0; i-- {
		if strings.TrimSpace(stmts[i]) != "" {
			return strings.TrimSpace(stmts[i])
		}
	}
	return ""
}
