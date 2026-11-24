package main

// aiprovider_test.go — the provider layer: the URL each protocol needs, the
// request body each protocol expects, the authentication header, and the
// answer's shape. A cloud provider that gets one of these wrong answers with
// an opaque 400, so they are pinned here.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAIEndpointFor(t *testing.T) {
	cases := []struct {
		kind aiProviderKind
		base string
		want string
	}{
		{aiProviderOllama, "http://127.0.0.1:11434", "http://127.0.0.1:11434/api/generate"},
		{aiProviderOpenAI, "https://api.openai.com/v1", "https://api.openai.com/v1/chat/completions"},
		{aiProviderAnthropic, "https://api.anthropic.com/v1", "https://api.anthropic.com/v1/messages"},
		// An empty base uses the provider's default.
		{aiProviderOpenAI, "", "https://api.openai.com/v1/chat/completions"},
		// A host without a scheme is assumed to be https.
		{aiProviderOpenAI, "api.example.com/v1", "https://api.example.com/v1/chat/completions"},
		// An endpoint that already names the path is not doubled.
		{aiProviderOpenAI, "https://x/v1/chat/completions", "https://x/v1/chat/completions"},
	}
	for _, tc := range cases {
		if got := aiEndpointFor(tc.kind, tc.base); got != tc.want {
			t.Errorf("%s: endpoint = %q, want %q", tc.kind, got, tc.want)
		}
	}
}

func TestAIRequestBodyShapes(t *testing.T) {
	// OpenAI: a messages list.
	body, err := aiRequestBody(aiProviderOpenAI, "gpt-4o", "question")
	if err != nil {
		t.Fatal(err)
	}
	var openai map[string]any
	if err := json.Unmarshal(body, &openai); err != nil {
		t.Fatal(err)
	}
	if openai["model"] != "gpt-4o" {
		t.Fatalf("model = %v", openai["model"])
	}
	msgs, ok := openai["messages"].([]any)
	if !ok || len(msgs) != 1 {
		t.Fatalf("messages = %v", openai["messages"])
	}
	msg := msgs[0].(map[string]any)
	if msg["role"] != "user" || msg["content"] != "question" {
		t.Fatalf("message = %v", msg)
	}

	// Anthropic: the instruction is a separate system field.
	body, err = aiRequestBody(aiProviderAnthropic, "claude-3", "question")
	if err != nil {
		t.Fatal(err)
	}
	var anthropic map[string]any
	if err := json.Unmarshal(body, &anthropic); err != nil {
		t.Fatal(err)
	}
	if anthropic["system"] != aiSystemInstruction {
		t.Fatalf("system = %v", anthropic["system"])
	}
	if _, has := anthropic["messages"]; !has {
		t.Fatal("anthropic body has no messages")
	}

	// The local runtime: one prompt.
	body, err = aiRequestBody(aiProviderOllama, "qwen2.5:0.5b", "question")
	if err != nil {
		t.Fatal(err)
	}
	var local map[string]any
	if err := json.Unmarshal(body, &local); err != nil {
		t.Fatal(err)
	}
	if local["prompt"] != "question" || local["stream"] != false {
		t.Fatalf("local body = %v", local)
	}
}

func TestAIApplyAuth(t *testing.T) {
	req, _ := http.NewRequest("POST", "https://x", nil)
	aiApplyAuth(req, aiProviderOpenAI, "sk-123")
	if got := req.Header.Get("Authorization"); got != "Bearer sk-123" {
		t.Fatalf("authorization = %q", got)
	}
	req2, _ := http.NewRequest("POST", "https://x", nil)
	aiApplyAuth(req2, aiProviderAnthropic, "sk-ant")
	if got := req2.Header.Get("x-api-key"); got != "sk-ant" {
		t.Fatalf("x-api-key = %q", got)
	}
	if req2.Header.Get("anthropic-version") == "" {
		t.Fatal("the anthropic version header is missing")
	}
	// An empty key adds no header: some compatible endpoints need none.
	req3, _ := http.NewRequest("POST", "https://x", nil)
	aiApplyAuth(req3, aiProviderOpenAI, "")
	if req3.Header.Get("Authorization") != "" {
		t.Fatal("an empty key still set the authorization header")
	}
	// The local provider never authenticates.
	req4, _ := http.NewRequest("POST", "https://x", nil)
	aiApplyAuth(req4, aiProviderOllama, "sk-123")
	if req4.Header.Get("Authorization") != "" {
		t.Fatal("the local provider authenticated")
	}
}

func TestAIParseResponse(t *testing.T) {
	// OpenAI: choices[0].message.content.
	got, _, err := aiParseResponse(aiProviderOpenAI,
		[]byte(`{"choices":[{"message":{"content":"SELECT 1"}}]}`))
	if err != nil || got != "SELECT 1" {
		t.Fatalf("openai = %q, %v", got, err)
	}
	// Anthropic: content[0].text.
	got, _, err = aiParseResponse(aiProviderAnthropic,
		[]byte(`{"content":[{"type":"text","text":"SELECT 2"}]}`))
	if err != nil || got != "SELECT 2" {
		t.Fatalf("anthropic = %q, %v", got, err)
	}
	// The local runtime: response.
	got, _, err = aiParseResponse(aiProviderOllama, []byte(`{"response":"SELECT 3"}`))
	if err != nil || got != "SELECT 3" {
		t.Fatalf("ollama = %q, %v", got, err)
	}
	// A provider's own error must surface, not be swallowed.
	if _, _, err := aiParseResponse(aiProviderOpenAI,
		[]byte(`{"error":{"message":"invalid api key"}}`)); err == nil ||
		!strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("error = %v", err)
	}
}

func TestAIProviderNeedsKey(t *testing.T) {
	if aiProviderNeedsKey(aiProviderOllama) {
		t.Fatal("the local runtime should not need a key")
	}
	if !aiProviderNeedsKey(aiProviderOpenAI) || !aiProviderNeedsKey(aiProviderAnthropic) {
		t.Fatal("a cloud provider should need a key")
	}
}

// TestAIProviderModelIsTheDefaults pins the per-provider default endpoint.
func TestAIProviderModelIsTheDefaults(t *testing.T) {
	if aiDefaultBaseURL(aiProviderOpenAI) != "https://api.openai.com/v1" {
		t.Fatalf("openai default = %q", aiDefaultBaseURL(aiProviderOpenAI))
	}
	if aiDefaultBaseURL(aiProviderAnthropic) != "https://api.anthropic.com/v1" {
		t.Fatalf("anthropic default = %q", aiDefaultBaseURL(aiProviderAnthropic))
	}
	if aiDefaultBaseURL(aiProviderOllama) == "" {
		t.Fatal("the local runtime has no default endpoint")
	}
}
