package main

// aicontext_test.go — explicit @references and conversation binding: the two
// context-engineering patterns every mature database tool now has. A named
// table narrows the prompt; an unresolved mention is reported, not ignored.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func aiContextCatalog() []schemaNode {
	return []schemaNode{{
		Name: "public",
		Tables: []tableNode{
			{Schema: "public", Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "name"}}},
			{Schema: "public", Name: "orders", Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "uid"}}},
		},
	}}
}

func TestParseAIRefs(t *testing.T) {
	cases := map[string][]string{
		"count @users please":       {"users"},
		"@users and @public.orders": {"users", "public.orders"},
		"@users, @orders!":          {"users", "orders"},
		"@users_email":              {"users_email"},
		"just a question":           nil,
		"an @ mention":              nil, // a bare @ is the trigger, not a ref
	}
	for q, want := range cases {
		got := parseAIRefs(q)
		if len(got) != len(want) {
			t.Errorf("%q refs = %v, want %v", q, got, want)
			continue
		}
		for i := range got {
			if got[i].Raw != want[i] {
				t.Errorf("%q ref %d = %q, want %q", q, i, got[i].Raw, want[i])
			}
		}
	}
}

func TestResolveAIRefs(t *testing.T) {
	refs := resolveAIRefs(parseAIRefs("show @users and @PUBLIC.ORDERS and @ghost"), aiContextCatalog())
	if len(refs) != 3 {
		t.Fatalf("refs = %v", refs)
	}
	if refs[0].Resolved != "public.users" {
		t.Fatalf("users resolved to %q", refs[0].Resolved)
	}
	if !strings.EqualFold(refs[1].Resolved, "public.orders") {
		t.Fatalf("qualified ref resolved to %q", refs[1].Resolved)
	}
	unknown := unresolvedAIRefs(refs)
	if len(unknown) != 1 || unknown[0] != "ghost" {
		t.Fatalf("unresolved = %v", unknown)
	}
}

func TestAISchemaForRefsNarrows(t *testing.T) {
	refs := resolveAIRefs(parseAIRefs("@users"), aiContextCatalog())
	ctx, used := aiSchemaContextForRefs(aiContextCatalog(), 60, refs)
	if len(used) != 1 || !strings.Contains(used[0], "users") {
		t.Fatalf("used = %v", used)
	}
	if !strings.Contains(ctx, "users") {
		t.Fatalf("the referenced table is missing: %q", ctx)
	}
	if strings.Contains(ctx, "orders") {
		t.Fatalf("an unreferenced table leaked into the prompt: %q", ctx)
	}
}

func TestAISchemaForRefsFallsBackWithoutRefs(t *testing.T) {
	ctx, used := aiSchemaContextForRefs(aiContextCatalog(), 60, nil)
	if len(used) != 0 {
		t.Fatalf("used = %v, want no narrow list", used)
	}
	if !strings.Contains(ctx, "users") || !strings.Contains(ctx, "orders") {
		t.Fatalf("the full schema was not sent: %q", ctx)
	}
}

func TestAITargetSame(t *testing.T) {
	a := aiTarget{Conn: "prod", Schema: "public"}
	if !a.Same(aiTarget{Conn: "PROD", Schema: "PUBLIC"}) {
		t.Fatal("case-insensitive target comparison failed")
	}
	if a.Same(aiTarget{Conn: "prod", Schema: "other"}) {
		t.Fatal("a different schema compared equal")
	}
	if !strings.Contains(a.Label(), "prod") || !strings.Contains(a.Label(), "public") {
		t.Fatalf("label = %q", a.Label())
	}
	if got := (aiTarget{}).Label(); got == "" {
		t.Fatal("an unbound target has no label")
	}
}

// TestAIRunBindsTargetAndRefs pins the host wiring: sending a question
// records the namespace and the resolved references for later review.
func TestAIRunBindsTargetAndRefs(t *testing.T) {
	m := newTestModel(t)
	m.activeKey = "local"
	m.schemas = aiContextCatalog()
	m.aiQuestion = "count @users"
	m.aiRun()
	if m.aiTarget.Conn != "local" || m.aiTarget.Schema != "public" {
		t.Fatalf("target = %+v", m.aiTarget)
	}
	if len(m.aiLastRefs) != 1 || !strings.Contains(m.aiLastRefs[0], "users") {
		t.Fatalf("refs = %v", m.aiLastRefs)
	}
	if !strings.Contains(m.aiGenKey.prompt, "users") {
		t.Fatalf("the prompt lost the narrowed schema: %q", m.aiGenKey.prompt)
	}
	if strings.Contains(m.aiGenKey.prompt, "orders") {
		t.Fatalf("the prompt still carries an unreferenced table: %q", m.aiGenKey.prompt)
	}
}
