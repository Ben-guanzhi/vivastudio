package main

// vqbparse.go — parse a SELECT back into the visual query builder's state.
//
// This closes the loop: a user with an existing statement can load it into
// the canvas, edit it visually, and generate SQL again. The parser is
// deliberately narrow. It accepts the shape the builder itself produces —
// SELECT list, FROM, zero or more JOIN ... ON, WHERE, ORDER BY — and REFUSES
// anything it cannot faithfully represent (subqueries, UNION, GROUP BY,
// aggregates, function calls, expressions in the select list). Silently
// dropping an unrecognised clause would show a query that no longer means
// what the original did, which is worse than saying "cannot parse this".
//
// Tokenization respects quoted identifiers and string literals, so an ON
// condition containing a quoted name with a keyword in it survives intact.

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/vivaui/viva/ui"
)

// vqbParseResult is a parsed statement, or an error saying why it cannot be
// represented.
type vqbParseResult struct {
	State vqbState
	// Notes records clauses preserved verbatim but not editable in the form.
	Notes []string
}

// vqbParseSelect parses one SELECT statement into builder state.
func vqbParseSelect(sqlText string) (vqbParseResult, error) {
	var out vqbParseResult
	text := strings.TrimSpace(sqlText)
	// A trailing semicolon is what the builder emits; accept it and nothing
	// after it (two statements cannot be loaded into one builder).
	text = strings.TrimSuffix(text, ";")
	if text == "" {
		return out, fmt.Errorf("空的 SQL 语句")
	}
	tokens := vqbTokens(text)
	if len(tokens) == 0 || !strings.EqualFold(tokens[0], "SELECT") {
		return out, fmt.Errorf("只有 SELECT 语句能载入查询构建器")
	}

	state := vqbState{Tick: map[string]bool{}}
	i := 1
	// SELECT list: everything up to FROM. Only bare (optionally qualified)
	// column names are representable; a function or * gets special handling.
	if i >= len(tokens) {
		return out, fmt.Errorf("SELECT 后没有内容")
	}
	selectEnd := i
	for selectEnd < len(tokens) && !strings.EqualFold(tokens[selectEnd], "FROM") {
		selectEnd++
	}
	if selectEnd >= len(tokens) {
		return out, fmt.Errorf("SELECT 缺少 FROM 子句")
	}
	selectList := strings.TrimSpace(strings.Join(tokens[i:selectEnd], " "))
	if selectList != "*" {
		for _, part := range strings.Split(selectList, ",") {
			col := strings.TrimSpace(part)
			if !vqbIsBareColumn(vqbUnquote(col)) {
				return out, fmt.Errorf("SELECT 列表里的 %q 不是简单列名，构建器无法表达", col)
			}
			state.Tick[vqbUnquote(col)] = true
		}
	}
	i = selectEnd + 1 // past FROM
	if i >= len(tokens) {
		return out, fmt.Errorf("FROM 后没有表名")
	}
	main := vqbUnquote(tokens[i])
	if !vqbIsTableRef(main) {
		return out, fmt.Errorf("表名 %q 无法识别", main)
	}
	state.MainTable = main
	i++
	state.TickSource = main

	var joins []vqbJoin
	for i < len(tokens) {
		word := tokens[i]
		switch {
		case strings.EqualFold(word, "JOIN"):
			i++
			if i >= len(tokens) {
				return out, fmt.Errorf("JOIN 后没有表名")
			}
			table := vqbUnquote(tokens[i])
			if !vqbIsTableRef(table) {
				return out, fmt.Errorf("JOIN 表名 %q 无法识别", table)
			}
			i++
			joins = append(joins, vqbJoin{Table: table})
		case strings.EqualFold(word, "ON"):
			i++
			if len(joins) == 0 {
				return out, fmt.Errorf("ON 前面没有 JOIN")
			}
			start := i
			for i < len(tokens) && !vqbIsClauseKeyword(tokens[i]) {
				i++
			}
			if start == i {
				return out, fmt.Errorf("ON 后没有条件")
			}
			joins[len(joins)-1].On = strings.Join(tokens[start:i], " ")
		case strings.EqualFold(word, "WHERE"):
			i++
			start := i
			for i < len(tokens) && !strings.EqualFold(tokens[i], "ORDER") {
				// A subquery or an expression block cannot be represented by
				// the WHERE text field without losing meaning.
				if vqbIsClauseKeyword(tokens[i]) {
					return out, fmt.Errorf("WHERE 中的 %q 无法用构建器表达", tokens[i])
				}
				i++
			}
			state.Where = strings.Join(tokens[start:i], " ")
		case strings.EqualFold(word, "ORDER"):
			i++
			if i < len(tokens) && strings.EqualFold(tokens[i], "BY") {
				i++
			}
			start := i
			for i < len(tokens) {
				i++
			}
			state.Order = strings.Join(tokens[start:i], " ")
		default:
			return out, fmt.Errorf("无法解析的子句 %q（构建器只支持 JOIN/WHERE/ORDER BY）", word)
		}
	}
	state.setJoins(joins)
	out.State = state
	return out, nil
}

// vqbLoadFromEditor parses the editor's current statement into the builder.
// Nothing is changed when the statement cannot be represented, so a failed
// load never destroys the query the user was building.
func (m *model) vqbLoadFromEditor() {
	stmt := currentStatement(m.editorText())
	res, err := vqbParseSelect(stmt)
	if err != nil {
		m.toast.Show(tr("无法载入到构建器"), err.Error(), ui.ToastWarning)
		return
	}
	m.vqb = res.State
	m.vqbPreview = ""
	m.vqbOpenDlg = true
	m.toast.Show(tr("已载入查询构建器"), tr("表、列、JOIN、WHERE 与 ORDER BY 已还原"), ui.ToastSuccess)
	m.requestRepaint()
}

// vqbIsClauseKeyword reports whether a token starts a clause the parser
// understands. An ON condition stops at one of these.
func vqbIsClauseKeyword(tok string) bool {
	switch strings.ToUpper(tok) {
	case "JOIN", "ON", "WHERE", "ORDER", "BY", "GROUP", "HAVING", "LIMIT", "UNION", "SELECT", "OFFSET", "INNER", "LEFT", "RIGHT", "FULL", "CROSS":
		return true
	}
	return false
}

// vqbIsBareColumn accepts a column name or a table.column pair, optionally
// quoted. Anything with a function call, arithmetic or a wildcard is not a
// column the builder can tick.
func vqbIsBareColumn(s string) bool {
	if s == "" || strings.ContainsAny(s, "()*+'\"0123456789") {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		p = strings.TrimSpace(strings.Trim(p, `"`))
		if p == "" {
			return false
		}
		for _, r := range p {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
				return false
			}
		}
	}
	return true
}

// vqbIsTableRef accepts a table name or schema.table.
func vqbIsTableRef(s string) bool {
	return vqbIsBareColumn(s)
}

// vqbUnquote strips double quotes around an identifier (one part at a time).
func vqbUnquote(s string) string {
	parts := strings.Split(s, ".")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && strings.HasPrefix(p, `"`) && strings.HasSuffix(p, `"`) && !strings.Contains(p[1:len(p)-1], `"`) {
			p = p[1 : len(p)-1]
		}
		parts[i] = p
	}
	return strings.Join(parts, ".")
}

// vqbTokens splits a statement into words, quoted identifiers and string
// literals. Operators are read as one token ("<>", ">=", "!=") so an ON or
// WHERE condition can be joined back verbatim.
func vqbTokens(text string) []string {
	var out []string
	runes := []rune(text)
	for i := 0; i < len(runes); {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		b := runes[i]
		// A quoted name may have a dotted continuation ("a"."b"): read the
		// whole qualified name as one token so the SELECT list keeps it.
		if b == '"' {
			start := i
			for {
				i = vqbSkipQuoted(runes, i, '"')
				if i+2 < len(runes) && runes[i] == '.' && runes[i+1] == '"' {
					i++ // include the dot
					continue
				}
				break
			}
			out = append(out, string(runes[start:i]))
			continue
		}
		if b == '\'' {
			start := i
			i = vqbSkipQuoted(runes, i, '\'')
			out = append(out, string(runes[start:i]))
			continue
		}
		// Two-character operators first, so "<>" and ">=" stay whole.
		if i+1 < len(runes) && (b == '<' || b == '>' || b == '!' || b == '=') && runes[i+1] == '=' {
			out = append(out, string(runes[i:i+2]))
			i += 2
			continue
		}
		if b == '<' && i+1 < len(runes) && runes[i+1] == '>' {
			out = append(out, "<>")
			i += 2
			continue
		}
		if strings.ContainsRune("<>=!+-*/(),;", b) {
			out = append(out, string(b))
			i++
			continue
		}
		start := i
		for i < len(runes) && !unicode.IsSpace(runes[i]) &&
			!strings.ContainsRune("<>=!+-*/(),;\"'", runes[i]) {
			i++
		}
		if i == start {
			i++ // defensive: never loop forever
		}
		out = append(out, string(runes[start:i]))
	}
	return out
}

// vqbSkipQuoted reads from a quote at start to the matching close (doubled
// quotes are the escape) and returns the index just after it.
func vqbSkipQuoted(runes []rune, start int, quote rune) int {
	i := start + 1
	for i < len(runes) {
		if runes[i] == quote {
			if i+1 < len(runes) && runes[i+1] == quote {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return i
}
