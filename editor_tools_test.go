package main

// editor_tools_test.go — the find/replace matcher and the SQL templates: the
// matcher must not split a multi-byte character, the replacement must be
// literal, and a template must expand at the caret without touching the rest
// of the text.

import (
	"strings"
	"testing"
)

func TestFindAllMatches(t *testing.T) {
	text := "SELECT id FROM users WHERE id = 1"
	matches := findAll(text, "id", false)
	if len(matches) != 2 {
		t.Fatalf("matches = %d, want 2 (%v)", len(matches), matches)
	}
	// The match indexes are rune indexes, so they slice the text correctly.
	runes := []rune(text)
	for _, m := range matches {
		if string(runes[m.Start:m.End]) != "id" {
			t.Fatalf("match %v does not spell the needle", m)
		}
	}
	// A case-insensitive search finds the upper-case spelling too.
	if len(findAll(text, "ID", true)) != 2 {
		t.Fatal("the case-insensitive search missed a match")
	}
	if len(findAll(text, "ID", false)) != 0 {
		t.Fatal("the case-sensitive search matched a different spelling")
	}
	// An empty needle matches nothing (not every position).
	if len(findAll(text, "", false)) != 0 {
		t.Fatal("an empty needle matched")
	}
}

func TestFindAllIgnoresOverlap(t *testing.T) {
	// "aa" in "aaa": the scan does not overlap, so the second "aa" (which
	// starts inside the first) is not a separate match.
	matches := findAll("aaa", "aa", false)
	if len(matches) != 1 {
		t.Fatalf("matches = %v", matches)
	}
	// Two separate occurrences are both found.
	matches = findAll("aa bb aa", "aa", false)
	if len(matches) != 2 {
		t.Fatalf("matches = %v", matches)
	}
}

func TestFindAllKeepsMultiByteCharactersIntact(t *testing.T) {
	// The needle is a single Chinese character; the indexes are rune indexes.
	text := "名字 like 张%"
	matches := findAll(text, "张", false)
	if len(matches) != 1 {
		t.Fatalf("matches = %v", matches)
	}
	runes := []rune(text)
	if string(runes[matches[0].Start:matches[0].End]) != "张" {
		t.Fatal("the match does not spell the needle")
	}
}

func TestReplaceAllIsLiteral(t *testing.T) {
	out, count := replaceAll("a.b.c", ".", "->", false)
	if count != 2 || out != "a->b->c" {
		t.Fatalf("out=%q count=%d", out, count)
	}
	// The replacement is literal: a "$1" lands as written, not as a group.
	out, count = replaceAll("x", "x", "$1", false)
	if count != 1 || out != "$1" {
		t.Fatalf("out=%q count=%d", out, count)
	}
	// A replacement that contains the needle does not loop.
	out, count = replaceAll("a", "a", "aa", false)
	if count != 1 || out != "aa" {
		t.Fatalf("out=%q count=%d", out, count)
	}
	// Nothing to replace leaves the text alone.
	out, count = replaceAll("abc", "z", "y", false)
	if count != 0 || out != "abc" {
		t.Fatalf("out=%q count=%d", out, count)
	}
}

func TestReplaceAllIsCaseInsensitive(t *testing.T) {
	out, count := replaceAll("Foo foo FOO", "foo", "bar", true)
	if count != 3 || out != "bar bar bar" {
		t.Fatalf("out=%q count=%d", out, count)
	}
}

func TestReplaceOneReplacesFromTheCaret(t *testing.T) {
	text := "one two one two"
	// From the caret at 0 the first match is replaced.
	out, ok, caret := replaceOne(text, "one", "1", false, 0)
	if !ok || out != "1 two one two" || caret != 1 {
		t.Fatalf("out=%q ok=%v caret=%d", out, ok, caret)
	}
	// From the caret after the first match, the second one is replaced.
	out, ok, caret = replaceOne(text, "one", "1", false, 5)
	if !ok || out != "one two 1 two" || caret != 9 {
		t.Fatalf("out=%q ok=%v caret=%d", out, ok, caret)
	}
	// Nothing to replace reports it.
	_, ok, _ = replaceOne(text, "zzz", "x", false, 0)
	if ok {
		t.Fatal("a missing needle reported a replacement")
	}
}

func TestTemplateMatchesPrefersTheLongerPrefix(t *testing.T) {
	matches := templateMatches("c")
	if len(matches) == 0 {
		t.Fatal("no template matched")
	}
	// The longest prefix comes first: "cnt" (COUNT) before "ct"
	// (CREATE TABLE), so a longer match is never shadowed by a shorter one.
	if matches[0].Prefix != "cnt" {
		t.Fatalf("first match = %q", matches[0].Prefix)
	}
	// An exact prefix still matches itself.
	exact := templateMatches("sel")
	if len(exact) == 0 || exact[0].Prefix != "sel" {
		t.Fatalf("exact match = %+v", exact)
	}
	// The match is case-insensitive.
	if len(templateMatches("SEL")) == 0 {
		t.Fatal("the prefix match is case-sensitive")
	}
	// An empty word matches nothing.
	if len(templateMatches("")) != 0 {
		t.Fatal("an empty word matched")
	}
}

func TestTemplatePlaceholders(t *testing.T) {
	names := templatePlaceholders("SELECT {{a}} FROM {{t}} WHERE {{a}} = 1")
	if len(names) != 2 || names[0] != "a" || names[1] != "t" {
		t.Fatalf("names = %v", names)
	}
}

func TestExpandTemplateFillsThePlaceholders(t *testing.T) {
	tpl := sqlTemplate{Prefix: "sel", Body: "SELECT {{cols}} FROM {{tbl}};"}
	out := expandTemplate(tpl, map[string]string{"cols": "id", "tbl": "users"})
	if out != "SELECT id FROM users;" {
		t.Fatalf("out = %q", out)
	}
	// An unfilled placeholder stays visible, so the user sees what is left.
	out = expandTemplate(tpl, map[string]string{"cols": "id"})
	if !strings.Contains(out, "{{tbl}}") {
		t.Fatalf("out = %q", out)
	}
}

func TestExpandTemplateAtReplacesThePrefix(t *testing.T) {
	tpl := sqlTemplate{Prefix: "sel", Body: "SELECT {{cols}}"}
	// The word before the caret is the prefix; it is replaced by the body.
	out, caret := expandTemplateAt("sel", 3, tpl, map[string]string{"cols": "id"})
	if out != "SELECT id" {
		t.Fatalf("out = %q", out)
	}
	if caret != len([]rune(out)) {
		t.Fatalf("caret = %d, want %d", caret, len([]rune(out)))
	}
	// Text after the caret survives.
	out, _ = expandTemplateAt("sel rest", 3, tpl, map[string]string{"cols": "id"})
	if out != "SELECT id rest" {
		t.Fatalf("out = %q", out)
	}
	// A word that is not the prefix is left alone.
	out, caret = expandTemplateAt("xyz", 3, tpl, map[string]string{"cols": "id"})
	if out != "xyz" || caret != 3 {
		t.Fatalf("out=%q caret=%d", out, caret)
	}
}

func TestFindStatus(t *testing.T) {
	text := "a b a b a"
	if findStatus(text, "a", false, 0) == "" {
		t.Fatal("no status for a matching needle")
	}
	if !strings.Contains(findStatus(text, "zzz", false, 0), "未找到") {
		t.Fatalf("status = %q", findStatus(text, "zzz", false, 0))
	}
	// The status names the current match.
	if !strings.Contains(findStatus(text, "a", false, 4), "2/3") {
		t.Fatalf("status = %q", findStatus(text, "a", false, 4))
	}
}
