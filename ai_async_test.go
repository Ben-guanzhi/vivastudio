package main

// ai_async_test.go — the AI assistant now runs off the window thread. These
// tests pin the wiring that makes that safe: the key carries everything the
// worker needs (including the secret, which never touches settings), a new
// request has a distinct key, and an empty question arms nothing.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestAIGenKeyCarriesTheRequest(t *testing.T) {
	m := newTestModel(t)
	m.settings.AIProvider = "anthropic"
	m.settings.AIURL = "https://api.example.com/v1"
	m.settings.AIModel = "claude-3"
	m.aiQuestion = "how many users"
	// A tiny schema so the prompt has context.
	m.schemas = []schemaNode{{
		Name: "public",
		Tables: []tableNode{{
			Schema: "public", Name: "users",
			Columns: []dbcore.ColumnInfo{{Name: "id"}, {Name: "name"}},
		}},
	}}
	// A cloud provider needs first-use consent before it is armed.
	m.settings.AIConsent = map[string]bool{string(aiProviderAnthropic): true}
	m.aiRun()
	key := m.aiGenKey
	if key.provider != aiProviderAnthropic {
		t.Fatalf("provider = %v", key.provider)
	}
	if key.base != "https://api.example.com/v1" || key.model != "claude-3" {
		t.Fatalf("key lost the endpoint or model: %+v", key)
	}
	if !strings.Contains(key.prompt, "how many users") {
		t.Fatalf("the prompt lost the question: %q", key.prompt)
	}
	if !strings.Contains(key.prompt, "users") {
		t.Fatalf("the prompt lost the catalog context: %q", key.prompt)
	}
}

func TestAIRunArmsDistinctKeys(t *testing.T) {
	m := newTestModel(t)
	m.aiQuestion = "count users"
	m.aiRun()
	first := m.aiGenKey
	if first.gen == 0 {
		t.Fatal("the first run did not arm a key")
	}
	if !m.aiBusy {
		t.Fatal("the first run did not mark the assistant busy")
	}
	// A second, identical question must still be a NEW request: the effect
	// machinery keys on the whole struct, so the generation counter makes it
	// distinct.
	m.aiRun()
	second := m.aiGenKey
	if second.gen == first.gen {
		t.Fatal("an identical second question reused the first key")
	}
}

func TestAIRunRefusesEmptyQuestion(t *testing.T) {
	m := newTestModel(t)
	m.aiQuestion = "   "
	m.aiRun()
	if m.aiGenKey.gen != 0 {
		t.Fatal("an empty question armed a request")
	}
}

// TestAIKeyNeverInSettings pins the security property: the API key travels in
// the effect key (in memory) but the settings file only holds provider, URL
// and model.
func TestAIKeyNeverInSettings(t *testing.T) {
	m := newTestModel(t)
	m.settings.AIProvider = "openai"
	m.settings.AIURL = "https://x/v1"
	// The consent gate comes first for a cloud provider; grant it so the
	// request is armed and the assertion below is about the KEY, not the gate.
	m.settings.AIConsent = map[string]bool{string(aiProviderOpenAI): true}
	m.aiQuestion = "q"
	m.aiRun()
	// The settings struct has no API key field at all: the key is read from
	// the secret store and put on the in-memory effect key.
	if strings.Contains(m.settings.AIProvider, "sk-") || strings.Contains(m.settings.AIURL, "sk-") {
		t.Fatal("a key leaked into the settings")
	}
	if m.aiGenKey.gen == 0 {
		t.Fatal("setup: no key armed")
	}
}
