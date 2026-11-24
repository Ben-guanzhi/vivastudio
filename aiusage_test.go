package main

// aiusage_test.go — token accounting from the providers, following Pi's
// pi-ai: the counts actually reported are shown (including cache hits), and
// a provider that reports none shows nothing rather than a made-up zero.

import (
	"strings"
	"testing"
)

func TestAIUsageOpenAI(t *testing.T) {
	_, usage, err := aiParseResponse(aiProviderOpenAI, []byte(`{
		"choices":[{"message":{"content":"SELECT 1"}}],
		"usage":{"prompt_tokens":100,"completion_tokens":20,
		         "prompt_tokens_details":{"cached_tokens":40}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if usage.Input != 100 || usage.Output != 20 || usage.CacheRead != 40 {
		t.Fatalf("usage = %+v", usage)
	}
	// OpenAI includes cached tokens INSIDE prompt_tokens; don't add them
	// again in the text, or the input total would be inflated.
	if !strings.Contains(usage.Text(), "100") || !strings.Contains(usage.Text(), "40") {
		t.Fatalf("text = %q", usage.Text())
	}
}

func TestAIUsageAnthropic(t *testing.T) {
	_, usage, err := aiParseResponse(aiProviderAnthropic, []byte(`{
		"content":[{"type":"text","text":"SELECT 2"}],
		"usage":{"input_tokens":50,"output_tokens":12,
		         "cache_read_input_tokens":30,"cache_creation_input_tokens":10}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if usage.Input != 50 || usage.Output != 12 || usage.CacheRead != 30 || usage.CacheWrite != 10 {
		t.Fatalf("usage = %+v", usage)
	}
	if !strings.Contains(usage.Text(), "缓存写 10") {
		t.Fatalf("text = %q", usage.Text())
	}
}

func TestAIUsageLocalIsInvisible(t *testing.T) {
	_, usage, err := aiParseResponse(aiProviderOllama, []byte(`{"response":"SELECT 3"}`))
	if err != nil {
		t.Fatal(err)
	}
	if usage.Has() {
		t.Fatalf("ollama reported usage it does not have: %+v", usage)
	}
	if usage.Text() != "" {
		t.Fatalf("zero usage produced visible text: %q", usage.Text())
	}
}

func TestAIUsageAdd(t *testing.T) {
	m := newTestModel(t)
	m.aiHist.add(aiTurn{Question: "q1", Usage: aiUsage{Input: 10, Output: 5, CacheRead: 2}})
	m.aiHist.add(aiTurn{Question: "q2", Usage: aiUsage{Input: 20, Output: 8, CacheWrite: 3}})
	var total aiUsage
	for _, turn := range m.aiHist.all() {
		total.Add(turn.Usage)
	}
	if total.Input != 30 || total.Output != 13 || total.CacheRead != 2 || total.CacheWrite != 3 {
		t.Fatalf("total = %+v", total)
	}
	if got := m.aiLastUsage(); got.Input != 20 {
		t.Fatalf("last usage = %+v", got)
	}
}
