package main

// aihistory_test.go — the assistant's conversation: turns are kept, capped,
// and can be replayed, retried or used as the seed for a follow-up.

import (
	"strings"
	"testing"
)

func TestAIHistoryKeepsTurnsInOrder(t *testing.T) {
	h := newAIHistory(3)
	h.add(aiTurn{Question: "q1", SQL: "SELECT 1"})
	h.add(aiTurn{Question: "q2", Err: "boom"})
	h.add(aiTurn{Question: "q3", SQL: "SELECT 3"})
	got := h.all()
	if len(got) != 3 || got[0].Question != "q1" || got[2].Question != "q3" {
		t.Fatalf("turns = %+v", got)
	}
}

func TestAIHistoryCapped(t *testing.T) {
	h := newAIHistory(2)
	h.add(aiTurn{Question: "q1"})
	h.add(aiTurn{Question: "q2"})
	h.add(aiTurn{Question: "q3"})
	got := h.all()
	if len(got) != 2 || got[0].Question != "q2" || got[1].Question != "q3" {
		t.Fatalf("capped turns = %+v", got)
	}
}

func TestAIHistoryLastSuccessfulSQLSkipsFailures(t *testing.T) {
	h := newAIHistory(5)
	h.add(aiTurn{Question: "q1", SQL: "SELECT 1"})
	h.add(aiTurn{Question: "q2", Err: "boom"})
	if got := h.lastSuccessfulSQL(); got != "SELECT 1" {
		t.Fatalf("last successful SQL = %q", got)
	}
	if got := h.lastQuestion(); got != "q2" {
		t.Fatalf("last question = %q", got)
	}
	h.clear()
	if len(h.all()) != 0 || h.lastQuestion() != "" {
		t.Fatal("clear left turns behind")
	}
}

func TestAITurnLabelOutcome(t *testing.T) {
	ok := aiTurnLabel(aiTurn{Question: "count users", SQL: "SELECT 1"})
	if !strings.Contains(ok, "已生成") {
		t.Fatalf("label = %q", ok)
	}
	fail := aiTurnLabel(aiTurn{Question: "count users", Err: "boom"})
	if !strings.Contains(fail, "失败") {
		t.Fatalf("label = %q", fail)
	}
}

func TestAIRetryPromptIncludesContext(t *testing.T) {
	got := aiRetryPrompt(aiTurn{Question: "count users"}, "users(id, name)")
	if !strings.Contains(got, "count users") || !strings.Contains(got, "users(id") {
		t.Fatalf("retry prompt = %q", got)
	}
	if got := aiRetryPrompt(aiTurn{Question: "q"}, ""); got != "q" {
		t.Fatalf("no-context retry prompt = %q", got)
	}
}

// TestAIFollowUpSeedsLastSQL pins the host wiring: a follow-up question is
// seeded with the last successful SQL, not with a failed turn.
func TestAIFollowUpSeedsLastSQL(t *testing.T) {
	m := newTestModel(t)
	m.aiHist.add(aiTurn{Question: "q1", SQL: "SELECT id FROM users"})
	m.aiHist.add(aiTurn{Question: "q2", Err: "boom"})
	m.aiFollowUp()
	if !strings.Contains(m.aiQuestion, "SELECT id FROM users") {
		t.Fatalf("follow-up question = %q", m.aiQuestion)
	}
}

func TestAIRecallTurnRestoresView(t *testing.T) {
	m := newTestModel(t)
	m.aiRecallTurn(aiTurn{Question: "q", SQL: "SELECT 1", Raw: "raw text"})
	if m.aiQuestion != "q" || m.aiSQL != "SELECT 1" || m.aiRaw != "raw text" {
		t.Fatalf("recall state = %q / %q / %q", m.aiQuestion, m.aiSQL, m.aiRaw)
	}
}
