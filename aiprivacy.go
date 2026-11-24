package main

// aiprivacy.go — first-use consent and a reviewable request log.
//
// DBeaver calls consent MANDATORY: the first time a connection would send
// metadata to an AI provider, the user must confirm. We had no gate at all —
// pressing Generate sent a schema to api.openai.com without asking. The gate
// is per provider, remembered in settings (a boolean, never a secret), and
// revocable.
//
// The audit side is deliberately IN MEMORY. DBeaver writes a debug log with
// the whole request; that file contains table names and SQL and is easy to
// forget. Here the last requests are kept in the session, shown in the UI and
// copyable, and nothing is written to disk. The user can see exactly what was
// sent, which is the point of the log without the leak.

import (
	"fmt"
	"strings"
	"time"
)

// aiAuditEntry is one request that was actually sent.
type aiAuditEntry struct {
	At       time.Time
	Provider aiProviderKind
	Base     string
	Model    string
	// Target is the connection/schema the conversation was bound to.
	Target string
	// Refs are the explicitly @-mentioned tables, when any.
	Refs []string
	// Prompt is the EXACT text sent to the provider.
	Prompt string
}

// aiAudit is the bounded, in-memory request log.
type aiAudit struct {
	entries []aiAuditEntry
	limit   int
}

func newAIAudit(limit int) *aiAudit {
	if limit <= 0 {
		limit = 20
	}
	return &aiAudit{limit: limit}
}

// add appends a request, dropping the oldest when full.
func (a *aiAudit) add(e aiAuditEntry) {
	a.entries = append(a.entries, e)
	if len(a.entries) > a.limit {
		a.entries = append([]aiAuditEntry(nil), a.entries[len(a.entries)-a.limit:]...)
	}
}

// all returns the entries oldest-first.
func (a *aiAudit) all() []aiAuditEntry {
	return append([]aiAuditEntry(nil), a.entries...)
}

// clear forgets the log.
func (a *aiAudit) clear() { a.entries = nil }

// aiConsentNeeded reports whether this provider still needs a first-use
// confirmation. The local runtime needs none: nothing leaves the machine
// unless the user points it at a remote server.
func aiConsentNeeded(provider aiProviderKind, granted map[string]bool) bool {
	if provider == aiProviderOllama {
		return false
	}
	return !granted[string(provider)]
}

// aiConsentSummary says what the confirmation dialog will show: where the
// metadata goes and which tables are in scope. Vague consent ("send data to
// AI?") is worthless; the user needs the destination and the table names.
func aiConsentSummary(provider aiProviderKind, base string, target string, refs []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s → %s\n", aiProviderLabel(provider), base)
	if target != "" {
		fmt.Fprintf(&b, "%s: %s\n", tr("目标"), target)
	}
	if len(refs) > 0 {
		fmt.Fprintf(&b, "%s: %s\n", tr("仅发送引用表"), strings.Join(refs, ", "))
	} else {
		b.WriteString(tr("发送已展开的表名与列名（不含表内数据）") + "\n")
	}
	return strings.TrimSpace(b.String())
}

// aiAuditText renders one entry for the review panel. The prompt is printed
// verbatim after a marker — that is the whole point: what the model saw, not
// a paraphrase.
func aiAuditText(e aiAuditEntry) string {
	return fmt.Sprintf("%s  %s · %s\n%s\n--- %s ---\n%s",
		e.At.Local().Format("15:04:05"),
		aiProviderLabel(e.Provider), e.Model,
		aiConsentSummary(e.Provider, e.Base, e.Target, e.Refs),
		tr("实际发送的提示词"), e.Prompt)
}
