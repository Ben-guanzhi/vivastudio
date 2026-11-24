package main

// aiprivacy_test.go — first-use consent and the in-memory request audit.
// The whole point is that NOTHING is sent before confirmation, and whatever
// was sent is reviewable verbatim without being written to disk.

import (
	"strings"
	"testing"
)

func TestAIConsentNeeded(t *testing.T) {
	if aiConsentNeeded(aiProviderOllama, nil) {
		t.Fatal("the local runtime should never need consent")
	}
	if !aiConsentNeeded(aiProviderOpenAI, nil) {
		t.Fatal("a cloud provider needs first-use consent")
	}
	granted := map[string]bool{string(aiProviderOpenAI): true}
	if aiConsentNeeded(aiProviderOpenAI, granted) {
		t.Fatal("a granted provider should not ask again")
	}
	if !aiConsentNeeded(aiProviderAnthropic, granted) {
		t.Fatal("a grant is per provider, not global")
	}
}

func TestAIConsentSummaryNamesScope(t *testing.T) {
	all := aiConsentSummary(aiProviderOpenAI, "https://api.openai.com/v1", "prod / public", nil)
	if !strings.Contains(all, "prod / public") || !strings.Contains(all, "openai") {
		t.Fatalf("summary = %q", all)
	}
	narrow := aiConsentSummary(aiProviderOpenAI, "https://x/v1", "prod / public", []string{"public.users"})
	if !strings.Contains(narrow, "users") || !strings.Contains(narrow, "仅发送引用表") {
		t.Fatalf("narrow summary = %q", narrow)
	}
}

func TestAIAuditBoundedAndClearable(t *testing.T) {
	a := newAIAudit(2)
	for i := 0; i < 3; i++ {
		a.add(aiAuditEntry{Prompt: "q" + string(rune('0'+i))})
	}
	entries := a.all()
	if len(entries) != 2 || entries[0].Prompt != "q1" || entries[1].Prompt != "q2" {
		t.Fatalf("entries = %+v", entries)
	}
	a.clear()
	if len(a.all()) != 0 {
		t.Fatal("clear left entries")
	}
}

func TestAIAuditTextIsVerbatim(t *testing.T) {
	entry := aiAuditEntry{
		Provider: aiProviderAnthropic,
		Base:     "https://api.anthropic.com/v1",
		Model:    "claude-3",
		Prompt:   "SELECT 1 -- exact prompt text",
	}
	text := aiAuditText(entry)
	if !strings.Contains(text, "SELECT 1 -- exact prompt text") {
		t.Fatalf("the prompt was paraphrased: %q", text)
	}
}

// TestAIRunConsentGate pins the security property: a cloud generation with no
// grant stays pending, and NOTHING is armed or logged until confirmation.
func TestAIRunConsentGate(t *testing.T) {
	m := newTestModel(t)
	m.settings.AIProvider = "openai"
	m.settings.AIURL = "https://api.openai.com/v1"
	m.aiQuestion = "count users"
	m.aiRun()
	if m.aiPending == nil {
		t.Fatal("a cloud question did not wait for consent")
	}
	if m.aiBusy || m.aiGenKey.gen != 0 {
		t.Fatal("the request was armed before consent")
	}
	if len(m.aiAudit.all()) != 0 {
		t.Fatal("a not-yet-sent request was logged as sent")
	}
	// Confirming records the request and arms it.
	m.aiConfirmSend()
	if m.aiPending != nil || !m.aiBusy {
		t.Fatalf("confirm left pending=%v busy=%v", m.aiPending, m.aiBusy)
	}
	if len(m.aiAudit.all()) != 1 {
		t.Fatal("the sent request was not audited")
	}
	if !m.settings.AIConsent[string(aiProviderOpenAI)] {
		t.Fatal("the grant was not remembered")
	}
}

func TestAIDenySendsNothing(t *testing.T) {
	m := newTestModel(t)
	m.settings.AIProvider = "openai"
	m.settings.AIURL = "https://x/v1"
	m.aiQuestion = "q"
	m.aiRun()
	m.aiDenySend()
	if m.aiPending != nil || m.aiBusy {
		t.Fatal("denial left a pending or armed request")
	}
	if len(m.aiAudit.all()) != 0 {
		t.Fatal("a denied request was logged as sent")
	}
	if m.settings.AIConsent[string(aiProviderOpenAI)] {
		t.Fatal("denial granted consent")
	}
}

func TestAIRevokeConsent(t *testing.T) {
	m := newTestModel(t)
	m.settings.AIConsent = map[string]bool{string(aiProviderOpenAI): true}
	m.aiRevokeConsent(aiProviderOpenAI)
	if aiConsentNeeded(aiProviderOpenAI, m.settings.AIConsent) == false {
		t.Fatal("revocation did not restore the consent gate")
	}
}

// TestAILocalRunNeedsNoConsent shows the gate does not get in the way of the
// default local assistant.
func TestAILocalRunNeedsNoConsent(t *testing.T) {
	m := newTestModel(t)
	m.aiQuestion = "count users"
	m.aiRun()
	if m.aiPending != nil {
		t.Fatal("the local runtime asked for consent")
	}
	if len(m.aiAudit.all()) != 1 {
		t.Fatal("the local request was not audited")
	}
}
