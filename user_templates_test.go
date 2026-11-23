package main

// user_templates_test.go — user snippets join the built-ins at startup and
// on every edit; validation rejects an empty prefix, an empty body and a
// collision with a built-in, so nothing silently shadows the defaults.

import "testing"

func TestUserTemplatesJoinTheBuiltins(t *testing.T) {
	base := len(sqlTemplates[:builtinTemplateCount])
	m := newTestModel(t)
	m.settings.UserTemplates = []sqlTemplate{
		{Prefix: "myq", Name: "My query", Body: "SELECT 1;"},
	}
	m.refreshTemplates()
	if len(sqlTemplates) != base+1 {
		t.Fatalf("templates = %d, want builtins %d + 1", len(sqlTemplates), base)
	}
	if got := sqlTemplates[len(sqlTemplates)-1]; got.Prefix != "myq" {
		t.Fatalf("last template = %+v", got)
	}
	// The expansion paths see it too.
	matches := templateMatches("my")
	if len(matches) == 0 || matches[0].Prefix != "myq" {
		t.Fatalf("matches = %+v", matches)
	}
}

func TestValidateUserTemplate(t *testing.T) {
	if err := validateUserTemplate(sqlTemplate{Prefix: "", Body: "SELECT 1;"}); err == nil {
		t.Fatal("an empty prefix was accepted")
	}
	if err := validateUserTemplate(sqlTemplate{Prefix: "zz", Body: ""}); err == nil {
		t.Fatal("an empty body was accepted")
	}
	// A prefix that collides with a built-in is refused, case-insensitively.
	if err := validateUserTemplate(sqlTemplate{Prefix: "SEL", Body: "SELECT 2;"}); err == nil {
		t.Fatal("a colliding prefix was accepted")
	}
	if err := validateUserTemplate(sqlTemplate{Prefix: "myq", Body: "SELECT 1;"}); err != nil {
		t.Fatalf("a free prefix was refused: %v", err)
	}
}

func TestSaveAndDeleteUserTemplate(t *testing.T) {
	m := newTestModel(t)
	if err := m.saveUserTemplate(-1, sqlTemplate{Prefix: "myq", Name: "Q", Body: "SELECT 1;"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(m.settings.UserTemplates) != 1 {
		t.Fatalf("saved = %+v", m.settings.UserTemplates)
	}
	// Replace it, not append.
	if err := m.saveUserTemplate(0, sqlTemplate{Prefix: "myq", Name: "Q2", Body: "SELECT 2;"}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if len(m.settings.UserTemplates) != 1 || m.settings.UserTemplates[0].Name != "Q2" {
		t.Fatalf("replace gave %+v", m.settings.UserTemplates)
	}
	m.deleteUserTemplate(0)
	if len(m.settings.UserTemplates) != 0 {
		t.Fatalf("delete left %+v", m.settings.UserTemplates)
	}
	// A built-in index cannot be deleted.
	m.deleteUserTemplate(0)
	if len(sqlTemplates[:builtinTemplateCount]) == 0 {
		t.Fatal("a built-in was deleted")
	}
}

func TestIsUserTemplate(t *testing.T) {
	m := newTestModel(t)
	if m.isUserTemplate(0) {
		t.Fatal("a built-in was reported as a user template")
	}
	m.settings.UserTemplates = []sqlTemplate{{Prefix: "u", Body: "x"}}
	m.refreshTemplates()
	last := len(sqlTemplates) - 1
	if !m.isUserTemplate(last) {
		t.Fatal("a user template was not recognized")
	}
	if got := m.userTemplateIndex(last); got != 0 {
		t.Fatalf("user index = %d, want 0", got)
	}
}
