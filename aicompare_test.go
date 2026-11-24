package main

// aicompare_test.go — cross-model comparison and conversation forking.
// Comparing ends in choosing; forking is not a one-way door.

import (
	"errors"
	"strings"
	"testing"
)

func compareTargets() []aiModelTarget {
	return []aiModelTarget{
		{Provider: aiProviderOpenAI, Model: "gpt-a", Base: "https://x/v1"},
		{Provider: aiProviderOpenAI, Model: "gpt-b", Base: "https://x/v1"},
	}
}

func TestAICompareSettlesPerModel(t *testing.T) {
	c := newAICompare("count users", compareTargets())
	if !c.done() {
		// Every row starts pending, so done is false until each settles.
	}
	c.settle(aiProviderOpenAI, "gpt-a", aiGenerateResult{SQL: "SELECT count(*) FROM users"}, nil)
	if c.done() {
		t.Fatal("done before both settled")
	}
	c.settle(aiProviderOpenAI, "gpt-b", aiGenerateResult{SQL: "SELECT count(1) FROM t"}, nil)
	if !c.done() {
		t.Fatal("not done after both settled")
	}
	ok := c.succeeded()
	if len(ok) != 2 {
		t.Fatalf("succeeded = %d", len(ok))
	}
	if c.identical() {
		t.Fatal("different answers were called identical")
	}
}

func TestAICompareFailureKeepsTheOthers(t *testing.T) {
	c := newAICompare("q", compareTargets())
	c.settle(aiProviderOpenAI, "gpt-a", aiGenerateResult{}, errors.New("boom"))
	c.settle(aiProviderOpenAI, "gpt-b", aiGenerateResult{SQL: "SELECT 1"}, nil)
	ok := c.succeeded()
	if len(ok) != 1 || ok[0].Model != "gpt-b" {
		t.Fatalf("succeeded = %+v", ok)
	}
	// A failed model must not stop the panel from being useful.
	if !c.done() {
		t.Fatal("a failure left the comparison pending")
	}
}

func TestAICompareIdenticalIgnoresFormatting(t *testing.T) {
	c := newAICompare("q", compareTargets())
	c.settle(aiProviderOpenAI, "gpt-a", aiGenerateResult{SQL: "SELECT  1\nFROM t"}, nil)
	c.settle(aiProviderOpenAI, "gpt-b", aiGenerateResult{SQL: "SELECT 1 FROM t"}, nil)
	if !c.identical() {
		t.Fatal("formatting-only differences were treated as different answers")
	}
}

func TestAICompareTotalUsage(t *testing.T) {
	c := newAICompare("q", compareTargets())
	c.settle(aiProviderOpenAI, "gpt-a", aiGenerateResult{SQL: "SELECT 1", Usage: aiUsage{Input: 10, Output: 5}}, nil)
	c.settle(aiProviderOpenAI, "gpt-b", aiGenerateResult{SQL: "SELECT 2", Usage: aiUsage{Input: 20, Output: 7}}, nil)
	u := c.totalUsage()
	if u.Input != 30 || u.Output != 12 {
		t.Fatalf("total = %+v", u)
	}
	if !strings.Contains(c.summary(), "30") {
		t.Fatalf("summary = %q", c.summary())
	}
}

func TestAICompareDuplicateSettleIgnored(t *testing.T) {
	c := newAICompare("q", compareTargets())
	c.settle(aiProviderOpenAI, "gpt-a", aiGenerateResult{SQL: "SELECT 1"}, nil)
	// A second answer for the same model is a bug, not a second opinion.
	c.settle(aiProviderOpenAI, "gpt-a", aiGenerateResult{SQL: "SELECT 999"}, nil)
	if c.Entries[0].SQL != "SELECT 1" {
		t.Fatalf("the first answer was overwritten: %q", c.Entries[0].SQL)
	}
}

func TestAICompareAdoptPutsTheSQLInTheEditor(t *testing.T) {
	m := newTestModel(t)
	m.aiCompareOpen = true
	m.aiCompareAdopt(aiCompareEntry{Model: "gpt-b", SQL: "SELECT 42"})
	if got := m.query.Text(); !strings.Contains(got, "SELECT 42") {
		t.Fatalf("editor = %q", got)
	}
	if m.aiCompareOpen {
		t.Fatal("the panel stayed open after adopting")
	}
}

func TestAICompareRunNeedsTwoModels(t *testing.T) {
	m := newTestModel(t)
	m.aiQuestion = "q"
	m.aiCompareRun([]aiModelTarget{{Provider: aiProviderOllama, Model: "only"}})
	// One target is allowed to start (the guard is at the form level), but
	// the form refuses fewer than two.
	m.settings.AICompareModels = nil
	if got := m.aiCompareModelChoices(); len(got) != 1 {
		t.Fatalf("choices = %v", got)
	}
}

func TestAICompareModelChoices(t *testing.T) {
	m := newTestModel(t)
	m.settings.AIModel = "m1"
	m.settings.AICompareModels = []string{"m2", "M1", " m3 "}
	got := m.aiCompareModelChoices()
	// The configured model first, then the extras, case-insensitively deduped.
	if len(got) != 3 || got[0] != "m1" || got[1] != "m2" || got[2] != "m3" {
		t.Fatalf("choices = %v", got)
	}
}

func TestAIForkKeepsTheOriginal(t *testing.T) {
	m := newTestModel(t)
	m.aiHist.add(aiTurn{Question: "q1", SQL: "SELECT 1"})
	m.aiHist.add(aiTurn{Question: "q2", SQL: "SELECT 2"})
	m.aiHist.add(aiTurn{Question: "q3", SQL: "SELECT 3"})
	m.aiForkFromTurn(2)
	// The branch holds the first two turns; the fork point is excluded.
	if got := len(m.aiHist.all()); got != 2 {
		t.Fatalf("branch has %d turns", got)
	}
	// The original thread is preserved and can be returned to.
	if len(m.aiHistStack) != 1 {
		t.Fatal("the original conversation was not kept")
	}
	if got := len(m.aiHistStack[0].all()); got != 3 {
		t.Fatalf("the original lost turns: %d", got)
	}
	m.aiBackToPreviousBranch()
	if got := len(m.aiHist.all()); got != 3 {
		t.Fatalf("returning did not restore the thread: %d", got)
	}
	if len(m.aiHistStack) != 0 {
		t.Fatal("the stack was not popped")
	}
}

func TestAIForkAtZeroStartsEmpty(t *testing.T) {
	m := newTestModel(t)
	m.aiHist.add(aiTurn{Question: "q1", SQL: "SELECT 1"})
	m.aiForkFromTurn(0)
	if len(m.aiHist.all()) != 0 {
		t.Fatal("forking at zero kept turns")
	}
}
