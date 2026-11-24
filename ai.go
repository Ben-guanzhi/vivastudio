package main

// ai.go — the AI assistant (DBeaver EE's AI helper, on a LOCAL runtime): a
// natural-language question plus the catalog's schema context goes to an
// ollama server the user names, and the model's SQL comes back for review.
// Nothing here calls a cloud API: the default endpoint is localhost, and the
// connection's own credentials never leave the machine.
//
// The assistant is a generator, not an executor: its output lands in a
// console for the user to read, exactly like every other SQL generation in
// this client. A wrong model answer is text the user can see, not a query
// that already ran.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// aiDefaultURL is the local ollama endpoint: the runtime the user runs on
// their own machine, no key, no cloud.
const aiDefaultURL = "http://127.0.0.1:11434"

// aiDefaultModel is the small model the live verification used; any model
// the server has works, and the dialog lists them.
const aiDefaultModel = "qwen2.5:0.5b"

// aiSettings are the assistant's persisted choices.
type aiSettings struct {
	URL   string `json:"aiUrl,omitempty"`
	Model string `json:"aiModel,omitempty"`
}

// aiURL returns the configured endpoint or the local default.
func (m *model) aiURL() string {
	if u := strings.TrimSpace(m.settings.AIURL); u != "" {
		return u
	}
	return aiDefaultURL
}

// aiProviderKind returns the configured provider. The default is the LOCAL
// ollama runtime: a database tool should not require an account, and a user
// who wants a cloud model says so explicitly.
func (m *model) aiProviderKind() aiProviderKind {
	switch aiProviderKind(strings.ToLower(strings.TrimSpace(m.settings.AIProvider))) {
	case aiProviderOpenAI:
		return aiProviderOpenAI
	case aiProviderAnthropic:
		return aiProviderAnthropic
	}
	return aiProviderOllama
}

// aiBaseURL returns the provider's endpoint: the configured URL, or the
// provider's default. A cloud provider's default is its public endpoint; the
// local one's is the ollama runtime.
func (m *model) aiBaseURL() string {
	if u := strings.TrimSpace(m.settings.AIURL); u != "" {
		return u
	}
	return aiDefaultBaseURL(m.aiProviderKind())
}

// aiModelName returns the configured model or the small default.
func (m *model) aiModelName() string {
	if s := strings.TrimSpace(m.settings.AIModel); s != "" {
		return s
	}
	return aiDefaultModel
}

// aiSchemaBudget is the character budget of the schema block in a prompt.
// Roughly 8k tokens at typical SQL name density: enough for a real schema,
// small enough not to crowd the question out of a 32k context. Pi's
// compaction is a full agent-loop system; for one SQL generation a budget and
// an honest "N tables omitted" line are the proportionate answer.
const aiSchemaBudget = 8000

// aiSchemaContext renders the loaded catalog as compact schema text for the
// prompt: tables with their columns, capped so a 500-table catalog does not
// become a 100k-token prompt. The navigator's expanded tables come first —
// they are the ones the user has been looking at.
//
// When the budget is hit, the text says how many tables were left out rather
// than silently truncating: a model told "use only the listed tables" must
// know the list is partial.
func aiSchemaContext(catalog []schemaNode, maxTables int) string {
	var b strings.Builder
	count := 0
	omitted := 0
	// Count everything the budget cannot include, up front. The two limits
	// (table count and character budget) are independent; whichever binds
	// first decides what the model sees.
	total := 0
	for _, s := range catalog {
		total += len(s.Tables)
	}
	for _, s := range catalog {
		for _, t := range s.Tables {
			if count >= maxTables {
				omitted = total - count
				break
			}
			line := aiSchemaLine(s.Name, t)
			if len(line) > aiSchemaBudget-b.Len() {
				omitted = total - count
				break
			}
			b.WriteString(line)
			count++
		}
		if omitted > 0 {
			break
		}
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "(%d more tables omitted — prompt budget reached)\n", omitted)
	}
	return b.String()
}

// aiSchemaContextForRefs builds the schema block from the user's explicit
// @mentions when there are any: only those tables are sent. Without
// mentions it falls back to the whole expanded catalog (still budget-capped).
// This is the "explicit mentions reduce tokens and guesswork" design shared
// by DBX and DataGrip.
func aiSchemaContextForRefs(catalog []schemaNode, maxTables int, refs []aiRef) (string, []string) {
	resolved := make(map[string]bool)
	var names []string
	for _, r := range refs {
		if r.Resolved != "" && !resolved[strings.ToLower(r.Resolved)] {
			resolved[strings.ToLower(r.Resolved)] = true
			names = append(names, r.Resolved)
		}
	}
	if len(names) == 0 {
		return aiSchemaContext(catalog, maxTables), nil
	}
	var filtered []schemaNode
	for _, s := range catalog {
		copySchema := schemaNode{Name: s.Name}
		for _, t := range s.Tables {
			qualified := s.Name + "." + t.Name
			if resolved[strings.ToLower(qualified)] || resolved[strings.ToLower(t.Schema+"."+t.Name)] {
				copySchema.Tables = append(copySchema.Tables, t)
			}
		}
		if len(copySchema.Tables) > 0 {
			filtered = append(filtered, copySchema)
		}
	}
	// With explicit references the budget is not the constraint (a handful of
	// tables), so send the CREATE statements: types, nullability and the
	// primary key are what a correct DDL or JOIN answer needs, and a bare
	// column list cannot express them (TablePlus's approach).
	var b strings.Builder
	for _, s := range filtered {
		for _, t := range s.Tables {
			if ddl := aiCreateStatement(s.Name, t); ddl != "" {
				b.WriteString(ddl)
				b.WriteString(";\n\n")
				continue
			}
			b.WriteString(aiSchemaLine(s.Name, t))
		}
	}
	if b.Len() == 0 {
		return aiSchemaContext(filtered, maxTables), names
	}
	// Still honour the budget: a referenced table with hundreds of columns
	// must not blow the prompt.
	if b.Len() > aiSchemaBudget {
		return b.String()[:aiSchemaBudget] + "\n(-- truncated to fit the prompt budget)\n", names
	}
	return b.String(), names
}

// aiSchemaLine renders one table's schema line. The foreign keys go along
// when the navigator has loaded them: DBeaver PRO's setting "Send foreign
// keys information" exists because relationships are what make a multi-table
// JOIN accurate. A table not expanded has no keys to send — silence, not a
// guess.
func aiSchemaLine(schema string, t tableNode) string {
	cols := make([]string, 0, len(t.Columns))
	for _, c := range t.Columns {
		cols = append(cols, c.Name)
	}
	var b strings.Builder
	if len(cols) == 0 {
		fmt.Fprintf(&b, "%s(%s): (columns not loaded)\n", t.Name, schema)
	} else {
		fmt.Fprintf(&b, "%s(%s): %s\n", t.Name, schema, strings.Join(cols, ", "))
	}
	for _, fk := range t.Foreigns {
		if len(fk.Columns) == 0 || fk.RefTable == "" {
			continue
		}
		fmt.Fprintf(&b, "  FK %s(%s) -> %s(%s)\n",
			t.Name, strings.Join(fk.Columns, ","), fk.RefTable, strings.Join(fk.RefColumns, ","))
	}
	return b.String()
}

// aiCreateStatement renders a table as a compact CREATE TABLE. TablePlus adds
// the CREATE statement (not just a column list) to the assistant's context
// for a reason: types, nullability and keys are what a correct DDL answer
// needs, and a bare column list cannot express them.
//
// The statement is a SKETCH, not a dump: it carries the columns with their
// types and the primary key, and says so in a comment. A full DDL renderer
// already exists (ddlgen.go) — this is the shape the model needs, kept short
// enough to stay inside the prompt budget.
func aiCreateStatement(schema string, t tableNode) string {
	if len(t.Columns) == 0 {
		return ""
	}
	var b strings.Builder
	name := t.Name
	if schema != "" {
		name = schema + "." + t.Name
	}
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", name)
	var primaries []string
	for i, c := range t.Columns {
		typ := c.Type
		if typ == "" {
			typ = "?"
		}
		fmt.Fprintf(&b, "  %s %s", c.Name, typ)
		if !c.Nullable {
			b.WriteString(" NOT NULL")
		}
		if c.IsPrimaryKey {
			primaries = append(primaries, c.Name)
		}
		if i < len(t.Columns)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	if len(primaries) > 0 {
		fmt.Fprintf(&b, "  , PRIMARY KEY (%s)\n", strings.Join(primaries, ", "))
	}
	b.WriteString(")")
	return b.String()
}

// aiPromptOptions are the user-level rules that shape a generation.
type aiPromptOptions struct {
	// Instructions are global rules injected into every request ("naming
	// rules, time zone, soft-delete conventions, production constraints" in
	// DBX's words). They are the USER's, not the model's, so they belong at
	// the top of the prompt.
	Instructions string
	// ReadOnly tells the model the connection forbids writes: DBeaver 26.1
	// passes this through the system prompt so generated SQL respects the
	// database's actual permissions.
	ReadOnly bool
}

// aiPrompt is the whole prompt: the instruction, the schema the question is
// about, and the question. The schema comes from the catalog the user
// already loaded — the model sees the same names the tree shows.
func aiPrompt(question, schemaContext string) string {
	return aiPromptWith(question, schemaContext, aiPromptOptions{})
}

// aiPromptWith builds the prompt from the question, the (possibly narrowed)
// schema and the user's global instructions.
func aiPromptWith(question, schemaContext string, opts aiPromptOptions) string {
	var b strings.Builder
	b.WriteString("You are a SQL assistant. Write ONE SQL statement that answers the question.\n")
	b.WriteString("Rules: use only the tables and columns listed; quote identifiers with double quotes; end with a semicolon; answer with the SQL only, no explanations.\n")
	if opts.ReadOnly {
		b.WriteString("The connection is READ-ONLY: produce a SELECT or another read statement only; never INSERT, UPDATE, DELETE or DDL.\n")
	}
	if rules := strings.TrimSpace(opts.Instructions); rules != "" {
		b.WriteString("\nUser instructions (follow these):\n" + rules + "\n")
	}
	if strings.TrimSpace(schemaContext) != "" {
		b.WriteString("\nSchema:\n" + schemaContext + "\n")
	}
	b.WriteString("\nQuestion: " + strings.TrimSpace(question) + "\nSQL:")
	return b.String()
}

// aiGenerateResult is what one generation yields: the SQL the model wrote
// and the raw response for diagnosis.
// aiUsage is the token accounting a provider reported for one generation.
// Pi's pi-ai makes token and cost tracking a first-class part of its unified
// API; a SQL console cannot show a cost without a currency rate table, but it
// can show the token counts the provider actually billed, including how much
// of the prompt came from its cache.
type aiUsage struct {
	Input  int // input tokens
	Output int // output tokens
	// CacheRead is input served from the provider's prompt cache (cheaper).
	CacheRead int
	// CacheWrite is input written to the cache (often slightly dearer).
	CacheWrite int
}

// Has reports whether the provider returned any usage at all. A zero value
// must stay invisible in the UI: ollama reports none, and "0 tokens" would be
// a lie, not information.
func (u aiUsage) Has() bool {
	return u.Input > 0 || u.Output > 0 || u.CacheRead > 0 || u.CacheWrite > 0
}

// Text renders the usage as one compact status line.
func (u aiUsage) Text() string {
	if !u.Has() {
		return ""
	}
	parts := []string{
		fmt.Sprintf(tr("输入 %d"), u.Input),
		fmt.Sprintf(tr("输出 %d"), u.Output),
	}
	if u.CacheRead > 0 {
		parts = append(parts, fmt.Sprintf(tr("缓存读 %d"), u.CacheRead))
	}
	if u.CacheWrite > 0 {
		parts = append(parts, fmt.Sprintf(tr("缓存写 %d"), u.CacheWrite))
	}
	return strings.Join(parts, " · ")
}

// Add accumulates another usage into this one, for the session total.
func (u *aiUsage) Add(other aiUsage) {
	u.Input += other.Input
	u.Output += other.Output
	u.CacheRead += other.CacheRead
	u.CacheWrite += other.CacheWrite
}

type aiGenerateResult struct {
	SQL      string
	Response string
	Usage    aiUsage
}

// aiGenerate calls the ollama server once, non-streaming, with a timeout
// generous enough for a small local model on a cold cache.
func aiGenerate(endpoint, model, prompt string, timeout time.Duration) (aiGenerateResult, error) {
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "http://" + endpoint
	}
	endpoint = strings.TrimRight(endpoint, "/")
	payload, err := json.Marshal(map[string]any{
		"model":  model,
		"prompt": prompt,
		"stream": false,
		"raw":    false,
	})
	if err != nil {
		return aiGenerateResult{}, err
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Post(endpoint+"/api/generate", "application/json", bytes.NewReader(payload))
	if err != nil {
		return aiGenerateResult{}, fmt.Errorf("无法连接 AI 服务 %s：%w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return aiGenerateResult{}, fmt.Errorf("AI 服务返回 %d", resp.StatusCode)
	}
	var out struct {
		Response string `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return aiGenerateResult{}, err
	}
	return aiGenerateResult{
		SQL:      aiExtractSQL(out.Response),
		Response: out.Response,
	}, nil
}

// aiExtractSQL pulls the SQL statement out of a model's answer: models add
// prose and markdown fences around it despite the instruction, so the
// extraction strips the wrapping instead of trusting the model to behave.
func aiExtractSQL(response string) string {
	text := strings.TrimSpace(response)
	// Prefer a fenced block when the model used one.
	if at := strings.Index(text, "```"); at >= 0 {
		inner := text[at+len("```"):]
		// Skip a language tag on the same line.
		if nl := strings.IndexByte(inner, '\n'); nl >= 0 && !strings.HasPrefix(inner, "\n") {
			inner = inner[nl+1:]
		} else if strings.HasPrefix(inner, "\n") {
			inner = inner[1:]
		}
		if end := strings.Index(inner, "```"); end >= 0 {
			text = strings.TrimSpace(inner[:end])
		}
	}
	// Find where the SQL actually starts: a keyword at a word boundary.
	// A prose-only answer ("I cannot answer that") has no such start and
	// yields nothing, rather than being passed off as SQL.
	upper := strings.ToUpper(text)
	start := -1
	for _, kw := range []string{"SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "CREATE", "ALTER", "DROP"} {
		for i := 0; i+len(kw) <= len(text); i++ {
			if upper[i:i+len(kw)] != kw {
				continue
			}
			before := i == 0 || !isSQLWordByte(text[i-1])
			after := i+len(kw) == len(text) || !isSQLWordByte(text[i+len(kw)])
			if before && after {
				start = i
				break
			}
		}
		if start >= 0 {
			break
		}
	}
	if start < 0 {
		return ""
	}
	text = strings.TrimSpace(text[start:])
	// Keep up to the first semicolon (inclusive): the instruction asks for
	// ONE statement, and the tail is where prose shows up.
	if sc := strings.Index(text, ";"); sc >= 0 {
		text = text[:sc+1]
	}
	text = strings.TrimSpace(text)
	for _, prefix := range []string{"SQL:", "SQL :", "sql:"} {
		if strings.HasPrefix(text, prefix) {
			text = strings.TrimSpace(strings.TrimPrefix(text, prefix))
		}
	}
	// The generated text must actually be SQL-shaped before anything runs
	// it; the extraction is best-effort, the review is the user's.
	if text == "" || len([]rune(text)) > 8000 {
		return ""
	}
	return text
}

// isSQLWordByte reports whether a byte is part of an identifier, for the
// word-boundary check the extraction uses.
func isSQLWordByte(b byte) bool {
	return b == '_' || b == '$' ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9')
}

// aiCatalogPreview is the catalog the question will mention, capped for the
// prompt; the dialog shows it so the user sees what the model was told.
func (m *model) aiCatalogPreview() (string, int) {
	ctx := aiSchemaContext(m.schemas, 60)
	return ctx, len(m.schemas)
}

// aiListModels asks the server what it has, for the dialog's model Select.
func aiListModels(endpoint string) ([]string, error) {
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "http://" + endpoint
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(strings.TrimRight(endpoint, "/") + "/api/tags")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(out.Models))
	for _, model := range out.Models {
		names = append(names, model.Name)
	}
	return names, nil
}

// aiColumnCount is the schema context's rough size, shown in the dialog.
func aiColumnCount(catalog []schemaNode) int {
	n := 0
	for _, s := range catalog {
		for _, t := range s.Tables {
			n += len(t.Columns)
		}
	}
	return n
}

// The catalog types reappear here so the prompt's column names are the same
// ones the tree shows; the import keeps the connection to dbcore honest.
var _ = dbcore.ColumnInfo{}
