package main

// editor_tools.go — the editor's find/replace and SQL templates, as pure
// logic over text. The UI (findbar_ui.go) drives these; keeping the matching
// and the template expansion here makes both testable without a window.

import (
	"fmt"
	"sort"
	"strings"
)

// findMatch is one occurrence of the needle.
type findMatch struct {
	Start int // rune index
	End   int // rune index, exclusive
}

// findAll returns every occurrence of needle in text, case-insensitively when
// ignoreCase is set. The matches are in text order and never overlap.
//
// The needle is matched on runes, not bytes, so a match inside a multi-byte
// character cannot split it.
func findAll(text, needle string, ignoreCase bool) []findMatch {
	if needle == "" {
		return nil
	}
	hay := text
	need := needle
	if ignoreCase {
		hay = strings.ToLower(hay)
		need = strings.ToLower(need)
	}
	// Work on rune slices so the indexes line up with the editor's.
	hayRunes := []rune(hay)
	needRunes := []rune(need)
	if len(needRunes) == 0 || len(needRunes) > len(hayRunes) {
		return nil
	}
	var out []findMatch
	for i := 0; i+len(needRunes) <= len(hayRunes); i++ {
		match := true
		for j := range needRunes {
			if hayRunes[i+j] != needRunes[j] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		out = append(out, findMatch{Start: i, End: i + len(needRunes)})
		i += len(needRunes) - 1 // no overlap; the loop's own i++ follows
	}
	return out
}

// countMatches is how many times the needle occurs.
func countMatches(text, needle string, ignoreCase bool) int {
	return len(findAll(text, needle, ignoreCase))
}

// replaceAll replaces every occurrence of needle with replacement and reports
// how many were replaced. The replacement is literal: no pattern syntax, no
// group references — what the user typed is what lands.
//
// The scan runs over the original text, so a replacement that contains the
// needle cannot loop.
func replaceAll(text, needle, replacement string, ignoreCase bool) (string, int) {
	matches := findAll(text, needle, ignoreCase)
	if len(matches) == 0 {
		return text, 0
	}
	runes := []rune(text)
	var b strings.Builder
	prev := 0
	for _, m := range matches {
		b.WriteString(string(runes[prev:m.Start]))
		b.WriteString(replacement)
		prev = m.End
	}
	b.WriteString(string(runes[prev:]))
	return b.String(), len(matches)
}

// replaceOne replaces the occurrence of needle that starts at or after
// from, and returns the new text, whether it replaced, and the rune index of
// the replacement (so the caller can put the caret there). from is a rune
// index into the ORIGINAL text.
//
// This is the "replace current" of a find bar: it replaces the match under
// the caret (or the next one) and leaves the rest alone.
func replaceOne(text, needle, replacement string, ignoreCase bool, from int) (string, bool, int) {
	matches := findAll(text, needle, ignoreCase)
	if len(matches) == 0 {
		return text, false, from
	}
	target := matches[0]
	for _, m := range matches {
		if m.Start >= from {
			target = m
			break
		}
	}
	runes := []rune(text)
	var b strings.Builder
	b.WriteString(string(runes[:target.Start]))
	b.WriteString(replacement)
	b.WriteString(string(runes[target.End:]))
	return b.String(), true, target.Start + len([]rune(replacement))
}

// sqlTemplate is one snippet: a prefix the user types and the SQL it expands
// to. Placeholders are written as {{name}} and the expansion asks for them.
type sqlTemplate struct {
	Prefix string
	Name   string
	Body   string
}

// sqlTemplates are the built-in snippets (DBeaver's SQL templates): typing a
// prefix and pressing the expansion key writes the snippet.
var sqlTemplates = []sqlTemplate{
	{Prefix: "sel", Name: "SELECT", Body: "SELECT {{columns}}\nFROM {{table}}\nWHERE {{condition}}\nLIMIT {{limit}};"},
	{Prefix: "ins", Name: "INSERT", Body: "INSERT INTO {{table}} ({{columns}})\nVALUES ({{values}});"},
	{Prefix: "upd", Name: "UPDATE", Body: "UPDATE {{table}}\nSET {{column}} = {{value}}\nWHERE {{key}} = {{key_value}};"},
	{Prefix: "del", Name: "DELETE", Body: "DELETE FROM {{table}}\nWHERE {{key}} = {{key_value}};"},
	{Prefix: "ct", Name: "CREATE TABLE", Body: "CREATE TABLE {{table}} (\n  {{column}} {{type}}{{primary_key}}{{not_null}}\n);"},
	{Prefix: "alt", Name: "ALTER TABLE", Body: "ALTER TABLE {{table}}\n  {{action}} {{column}} {{type}};"},
	{Prefix: "joi", Name: "JOIN", Body: "SELECT {{columns}}\nFROM {{left_table}} AS {{left_alias}}\n{{join_type}} JOIN {{right_table}} AS {{right_alias}}\n  ON {{left_alias}}.{{key}} = {{right_alias}}.{{foreign_key}};"},
	{Prefix: "cnt", Name: "COUNT", Body: "SELECT COUNT(*)\nFROM {{table}}\nWHERE {{condition}};"},
	{Prefix: "un", Name: "UNION", Body: "{{query_one}}\nUNION ALL\n{{query_two}};"},
}

// templateMatches lists the templates whose prefix the word before the caret
// starts with, longest prefix first (so "ct" beats "c" when both exist).
func templateMatches(word string) []sqlTemplate {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return nil
	}
	var out []sqlTemplate
	for _, t := range sqlTemplates {
		if strings.HasPrefix(t.Prefix, word) {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Prefix) != len(out[j].Prefix) {
			return len(out[i].Prefix) > len(out[j].Prefix)
		}
		return out[i].Prefix < out[j].Prefix
	})
	return out
}

// expandTemplate renders a template's body with the placeholder values,
// leaving an unknown placeholder visible in {{braces}} so the user sees what
// is still to fill in.
func expandTemplate(t sqlTemplate, values map[string]string) string {
	out := t.Body
	// Replace every {{name}} occurrence; the names are known, so a simple
	// scan is enough.
	for name, value := range values {
		out = strings.ReplaceAll(out, "{{"+name+"}}", value)
	}
	return out
}

// templatePlaceholders lists the placeholders a template body carries, in the
// order they first appear — the order the expansion dialog asks for them.
func templatePlaceholders(body string) []string {
	var out []string
	seen := map[string]bool{}
	rest := body
	for {
		start := strings.Index(rest, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(rest[start:], "}}")
		if end < 0 {
			break
		}
		name := rest[start+2 : start+end]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		rest = rest[start+end+2:]
	}
	return out
}

// templatePreview renders the template's body with its placeholders marked,
// so the dialog can show what will be written.
func templatePreview(t sqlTemplate) string {
	out := t.Body
	for _, name := range templatePlaceholders(t.Body) {
		out = strings.ReplaceAll(out, "{{"+name+"}}", "‹"+name+"›")
	}
	return out
}

// expandTemplateAt expands the template at the caret: the word before the
// caret is the prefix, and it is replaced by the expanded body. The caret
// ends up at the end of the inserted text.
//
// The word may be followed by spaces (the user typed "sel " before pressing
// the expansion key): the spaces are part of what the expansion replaces, so
// the result does not carry a stray space.
//
// The values are the placeholder values the user filled in.
func expandTemplateAt(text string, caret int, t sqlTemplate, values map[string]string) (string, int) {
	runes := []rune(text)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	// The word before the caret: letters, digits and underscore. Spaces typed
	// after the word are skipped first, so "sel " still finds the word.
	wordEnd := caret
	for wordEnd > 0 && (runes[wordEnd-1] == ' ' || runes[wordEnd-1] == '\t') {
		wordEnd--
	}
	start := wordEnd
	for start > 0 && isIdentRune(rune(runes[start-1])) {
		start--
	}
	prefix := string(runes[start:wordEnd])
	if !strings.EqualFold(prefix, t.Prefix) {
		return text, caret
	}
	body := expandTemplate(t, values)
	var b strings.Builder
	b.WriteString(string(runes[:start]))
	b.WriteString(body)
	b.WriteString(string(runes[caret:]))
	return b.String(), start + len([]rune(body))
}

// findStatus is the find bar's status line: how many matches, and where.
func findStatus(text, needle string, ignoreCase bool, current int) string {
	matches := findAll(text, needle, ignoreCase)
	if len(matches) == 0 {
		return tr("未找到")
	}
	pos := 0
	for i, m := range matches {
		if m.Start == current {
			pos = i + 1
			break
		}
	}
	if pos == 0 {
		pos = 1
	}
	return fmt.Sprintf(tr("%d/%d 处匹配"), pos, len(matches))
}
