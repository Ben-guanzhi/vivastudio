package main

// ai_test.go — the assistant's pure logic: it builds the prompt from the
// loaded catalog, and it strips the prose a model wraps around its SQL.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func TestAISchemaContextCappedAndShaped(t *testing.T) {
	catalog := []schemaNode{{Name: "app", Tables: []tableNode{
		{Name: "users", Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "name"}}},
		{Name: "orders"},
	}}}
	ctx := aiSchemaContext(catalog, 10)
	if !strings.Contains(ctx, "users(app): id, name") {
		t.Fatalf("context = %q", ctx)
	}
	if !strings.Contains(ctx, "orders(app): (columns not loaded)") {
		t.Fatalf("unexpanded table missing its honest note: %q", ctx)
	}
	// Capping: only the first table fits when maxTables is 1.
	if got := aiSchemaContext(catalog, 1); strings.Contains(got, "orders") {
		t.Fatalf("cap ignored: %q", got)
	}
}

func TestAISchemaContextBudgetHonest(t *testing.T) {
	// A huge table's column list cannot fit the prompt budget: the text must
	// say so rather than silently sending a truncated schema the model thinks
	// is complete.
	many := make([]dbcore.ColumnInfo, 2000)
	for i := range many {
		many[i] = dbcore.ColumnInfo{Name: "a_very_long_column_name_" + string(rune('a'+i%26))}
	}
	catalog := []schemaNode{{Name: "app", Tables: []tableNode{
		{Name: "huge", Columns: many},
		{Name: "small", Columns: []dbcore.ColumnInfo{{Name: "id"}}},
	}}}
	ctx := aiSchemaContext(catalog, 100)
	if len(ctx) > aiSchemaBudget+200 {
		t.Fatalf("the schema context is %d bytes, budget %d", len(ctx), aiSchemaBudget)
	}
	if !strings.Contains(ctx, "omitted") {
		t.Fatalf("the omitted table was not announced: %q", ctx[len(ctx)-200:])
	}
}

func TestAIPromptHasRulesAndSchema(t *testing.T) {
	p := aiPrompt("列出所有用户", "users(app): id, name")
	for _, want := range []string{"SQL assistant", "users(app)", "列出所有用户", "SQL:"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q:\n%s", want, p)
		}
	}
}

func TestAIExtractSQL(t *testing.T) {
	cases := map[string]string{
		"SELECT id FROM users;": "SELECT id FROM users;",
		"Here is the query:\nSELECT id FROM users;\nHope it helps.": "SELECT id FROM users;",
		"```sql\nSELECT 1;\n```":                                    "SELECT 1;",
		"SQL: SELECT 1;":                                            "SELECT 1;",
		"I cannot answer that.":                                     "",
		"":                                                          "",
	}
	for in, want := range cases {
		if got := aiExtractSQL(in); got != want {
			t.Errorf("aiExtractSQL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAIExtractSQLCapsRunaway(t *testing.T) {
	huge := "SELECT " + strings.Repeat("x", 9000) + ";"
	if got := aiExtractSQL(huge); got != "" {
		t.Fatalf("a runaway answer was kept (%d chars)", len(got))
	}
}

func TestAIURLAndModelDefaults(t *testing.T) {
	m := newTestModel(t)
	if got := m.aiURL(); got != aiDefaultURL {
		t.Fatalf("url = %q", got)
	}
	if got := m.aiModelName(); got != aiDefaultModel {
		t.Fatalf("model = %q", got)
	}
	m.settings.AIURL = " http://my-ollama:11434 "
	m.settings.AIModel = "my-model"
	if got := m.aiURL(); got != "http://my-ollama:11434" {
		t.Fatalf("configured url = %q", got)
	}
	if got := m.aiModelName(); got != "my-model" {
		t.Fatalf("configured model = %q", got)
	}
}

// aiTestURL is the ollama endpoint the live tests use. It defaults to the
// local runtime and can be pointed elsewhere (the dev environment runs
// ollama inside WSL, where the forwarded port is not always reachable).
func aiTestURL() string {
	if u := strings.TrimSpace(os.Getenv("VIVASTUDIO_TEST_OLLAMA_URL")); u != "" {
		return u
	}
	return aiDefaultURL
}

func TestAIListModelsLocalServer(t *testing.T) {
	// The live ollama in the dev environment: skipped when absent so the
	// suite stays green elsewhere.
	names, err := aiListModels(aiTestURL())
	if err != nil {
		t.Skipf("no local ollama: %v", err)
	}
	if len(names) == 0 {
		t.Skip("ollama is up but has no models")
	}
	var found bool
	for _, n := range names {
		if strings.HasPrefix(n, "qwen2.5") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the downloaded model is missing from %v", names)
	}
}

func TestAIGenerateAgainstLocalOllama(t *testing.T) {
	names, err := aiListModels(aiTestURL())
	if err != nil || len(names) == 0 {
		t.Skipf("no local ollama model: %v", err)
	}
	prompt := "Write a SQL statement: SELECT 1; Answer with the SQL only."
	result, err := aiGenerate(aiTestURL(), names[0], prompt, 90*time.Second)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if result.Response == "" {
		t.Fatal("the model returned an empty answer")
	}
	if result.SQL == "" {
		t.Fatalf("no SQL extracted from %q", result.Response)
	}
}
