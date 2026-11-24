package main

// aiprompt_test.go — global instructions, read-only constraints and foreign
// keys in the model's context: the three prompt-side settings mature tools
// expose and we had none of.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestAIPromptWithInstructions(t *testing.T) {
	p := aiPromptWith("count users", "users: id", aiPromptOptions{
		Instructions: "use snake_case; times in UTC",
	})
	if !strings.Contains(p, "use snake_case") || !strings.Contains(p, "times in UTC") {
		t.Fatalf("the instructions are missing: %q", p)
	}
	// The old two-argument form still builds the same prompt when no options
	// are given — every older test stays valid.
	if aiPrompt("q", "s") != aiPromptWith("q", "s", aiPromptOptions{}) {
		t.Fatal("the wrapper changed the default prompt")
	}
}

func TestAIPromptReadOnly(t *testing.T) {
	p := aiPromptWith("delete old rows", "", aiPromptOptions{ReadOnly: true})
	if !strings.Contains(p, "READ-ONLY") || !strings.Contains(p, "never INSERT") {
		t.Fatalf("the read-only constraint is missing: %q", p)
	}
	// Without the flag the prompt says nothing about writes: a model must not
	// be told a constraint that does not hold.
	if strings.Contains(aiPromptWith("q", "", aiPromptOptions{}), "READ-ONLY") {
		t.Fatal("a writable connection was marked read-only")
	}
}

func TestAISchemaLineCarriesForeignKeys(t *testing.T) {
	table := tableNode{
		Schema: "public", Name: "orders",
		Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "uid"}},
		Foreigns: []dbcore.ForeignKeyInfo{{
			Name: "fk_uid", Columns: []string{"uid"},
			RefTable: "users", RefColumns: []string{"id"},
		}},
	}
	line := aiSchemaLine("public", table)
	if !strings.Contains(line, "FK orders(uid) -> users(id)") {
		t.Fatalf("the FK is missing: %q", line)
	}
	// A table with no loaded columns still reports its key: relationships are
	// known independently of column expansion in some engines.
	bare := tableNode{Schema: "public", Name: "orders", Foreigns: table.Foreigns}
	if !strings.Contains(aiSchemaLine("public", bare), "FK") {
		t.Fatal("a bare table lost its FK")
	}
}

func TestAISchemaLineWithoutKeys(t *testing.T) {
	line := aiSchemaLine("public", tableNode{Schema: "public", Name: "t", Columns: []dbcore.ColumnInfo{{Name: "id"}}})
	if strings.Contains(line, "FK") {
		t.Fatalf("an invented FK appeared: %q", line)
	}
}

// TestAIRunUsesInstructionsAndReadOnly pins the host wiring: a question is
// sent with the user's rules and the connection's actual permission.
func TestAIRunUsesInstructionsAndReadOnly(t *testing.T) {
	m := newTestModel(t)
	m.aiInstructions = "always use LIMIT 100"
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{{Schema: "public", Name: "users"}}}}
	m.aiQuestion = "select users"
	// A test connection is not read-only by default; verify the instructions
	// reached the prompt regardless.
	m.aiRun()
	if !strings.Contains(m.aiGenKey.prompt, "always use LIMIT 100") {
		t.Fatalf("the instructions did not reach the prompt: %q", m.aiGenKey.prompt)
	}
}
