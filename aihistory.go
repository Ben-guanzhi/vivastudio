package main

// aihistory.go — the assistant's in-memory conversation.
//
// The assistant started as a scratchpad: every generation wiped the previous
// answer. That makes a follow-up question ("now add a WHERE on that") useless
// — the user has to paste the previous SQL back in by hand. A conversation is
// a short list of turns, each carrying the question, the answer and the
// error, so a turn can be replayed, copied or refined.
//
// The history is in-memory and capped, like the completion MRU: it belongs to
// this editing session, and an AI conversation is not a setting to persist.

import (
	"strings"
)

// aiTurn is one question and its result.
type aiTurn struct {
	Question string
	SQL      string
	Raw      string
	Err      string
	// Provider and model are recorded so a turn says what answered it — a
	// conversation can span a switch from local to cloud.
	Provider string
	Model    string
	// Usage is what the provider billed for this turn. Zero is fine: ollama
	// reports none, and the UI must not print a made-up "0 tokens".
	Usage aiUsage
}

// aiHistory is the capped conversation.
type aiHistory struct {
	turns []aiTurn
	limit int
}

// newAIHistory makes a history holding at most limit turns.
func newAIHistory(limit int) *aiHistory {
	if limit <= 0 {
		limit = 20
	}
	return &aiHistory{limit: limit}
}

// add appends a turn, dropping the oldest when full.
func (h *aiHistory) add(t aiTurn) {
	h.turns = append(h.turns, t)
	if len(h.turns) > h.limit {
		h.turns = append([]aiTurn(nil), h.turns[len(h.turns)-h.limit:]...)
	}
}

// all returns the turns in chat order (oldest first).
func (h *aiHistory) all() []aiTurn {
	return append([]aiTurn(nil), h.turns...)
}

// clear forgets the conversation.
func (h *aiHistory) clear() { h.turns = nil }

// forkAt returns a NEW history holding the turns before index, so the user
// can take a different line of questioning from that point without losing the
// original thread. Navicat's "chat forking": the current conversation is left
// untouched, and the caller swaps in the returned branch.
//
// The turn AT index is excluded: forking from a question means "ask something
// else instead of this", so the question being replaced is not carried.
func (h *aiHistory) forkAt(index int) *aiHistory {
	if index < 0 {
		index = 0
	}
	if index > len(h.turns) {
		index = len(h.turns)
	}
	out := newAIHistory(h.limit)
	out.turns = append([]aiTurn(nil), h.turns[:index]...)
	return out
}

// clone copies the history so a fork can be taken without mutating the
// original — the "keep the thread" half of the feature.
func (h *aiHistory) clone() *aiHistory {
	out := newAIHistory(h.limit)
	out.turns = append([]aiTurn(nil), h.turns...)
	return out
}

// lastQuestion returns the most recent question, for "retry" and for a
// follow-up that wants to extend it. Empty when there is no turn.
func (h *aiHistory) lastQuestion() string {
	if len(h.turns) == 0 {
		return ""
	}
	return h.turns[len(h.turns)-1].Question
}

// lastSuccessfulSQL returns the latest turn that produced SQL, skipping
// failures. A follow-up should refine the last answer that WORKED.
func (h *aiHistory) lastSuccessfulSQL() string {
	for i := len(h.turns) - 1; i >= 0; i-- {
		if t := h.turns[i]; t.SQL != "" {
			return t.SQL
		}
	}
	return ""
}

// aiTurnLabel renders one turn for the history list: the question and the
// outcome in a line.
func aiTurnLabel(t aiTurn) string {
	question := strings.TrimSpace(t.Question)
	if len([]rune(question)) > 40 {
		question = string([]rune(question)[:40]) + "…"
	}
	switch {
	case t.Err != "":
		return question + "  ·  " + tr("失败")
	case t.SQL != "":
		return question + "  ·  " + tr("已生成")
	}
	return question + "  ·  " + tr("无结果")
}

// lastUsage returns the token usage of the most recent turn, if any.
func (m *model) aiLastUsage() aiUsage {
	turns := m.aiHist.all()
	if len(turns) == 0 {
		return aiUsage{}
	}
	return turns[len(turns)-1].Usage
}

// aiRetryPrompt builds the prompt for retrying a turn: the same question,
// with the catalog context the caller supplies. It exists so retry and the
// original generation go through exactly the same prompt path.
func aiRetryPrompt(t aiTurn, schemaCtx string) string {
	if t.Question == "" {
		return ""
	}
	if strings.TrimSpace(schemaCtx) == "" {
		return t.Question
	}
	return t.Question + "\n\n" + schemaCtx
}
