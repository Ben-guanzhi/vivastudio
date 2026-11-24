package main

// aicontext.go — the assistant's conversation target and explicit references.
//
// Mature tools (DBX, DataGrip, TablePlus) all bind a conversation to a
// connection/database/schema and let the user @-mention objects instead of
// asking the model to guess among every table. Both matter here:
//
//   - binding stops a follow-up on a different connection from silently
//     reusing a conversation that was started against a production schema
//   - explicit references CUT the prompt: only the named tables' metadata is
//     sent, which is both cheaper and more accurate than a truncated catalog
//
// The identifier grammar is deliberately tiny: @name and @schema.name. An
// unresolved mention is reported, not dropped — silently ignoring "@users"
// would send the whole schema and waste tokens while the user thought the
// scope was narrow.

import (
	"strings"
)

// aiTarget is the database namespace a conversation is bound to.
type aiTarget struct {
	Conn   string
	Schema string
}

// Same reports whether two targets name the same place. The connection name
// is the profile's unique key; an empty schema means "the connection's
// default", which is how engines without schemas report theirs.
func (t aiTarget) Same(other aiTarget) bool {
	return strings.EqualFold(t.Conn, other.Conn) && strings.EqualFold(t.Schema, other.Schema)
}

// Label names the target for the UI and the history turn.
func (t aiTarget) Label() string {
	if t.Conn == "" {
		return tr("未绑定连接")
	}
	if t.Schema == "" {
		return t.Conn
	}
	return t.Conn + " / " + t.Schema
}

// aiRef is one parsed @mention.
type aiRef struct {
	// Raw is the exact text after @, as typed ("users", "public.orders").
	Raw string
	// Resolved is the catalog's own spelling when the mention matched.
	Resolved string
}

// parseAIRefs extracts @mentions from a question. A mention runs from @ to
// whitespace or a punctuation character that cannot be part of a table name.
// Trailing punctuation (a comma, a full stop after the name) is trimmed so
// "@users," still resolves to users.
func parseAIRefs(question string) []aiRef {
	var out []aiRef
	for i := 0; i < len(question); i++ {
		if question[i] != '@' {
			continue
		}
		j := i + 1
		for j < len(question) && isAIRefByte(question[j]) {
			j++
		}
		if j == i+1 {
			continue // a bare "@" is the trigger, not a mention
		}
		name := strings.TrimRight(question[i+1:j], ".,;:!?)")
		if name != "" {
			out = append(out, aiRef{Raw: name})
		}
		i = j - 1
	}
	return out
}

// isAIRefByte reports whether b may be part of a table reference. The set
// matches the identifier characters the catalog itself accepts, plus the dot
// that separates schema from table.
func isAIRefByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	switch b {
	case '_', '.', '$', '-':
		return true
	}
	return false
}

// resolveAIRefs matches parsed mentions against the catalog. A mention may
// name a bare table or a schema-qualified one, and the match is
// case-insensitive: engines report names in their own case.
func resolveAIRefs(refs []aiRef, catalog []schemaNode) []aiRef {
	out := make([]aiRef, len(refs))
	copy(out, refs)
	for i := range out {
		for _, s := range catalog {
			for _, t := range s.Tables {
				bare := strings.EqualFold(out[i].Raw, t.Name)
				qualified := strings.EqualFold(out[i].Raw, s.Name+"."+t.Name)
				if bare || qualified || strings.EqualFold(out[i].Raw, t.Schema+"."+t.Name) {
					out[i].Resolved = s.Name + "." + t.Name
					break
				}
			}
			if out[i].Resolved != "" {
				break
			}
		}
	}
	return out
}

// unresolvedAIRefs names the mentions the catalog could not match, so the
// caller can say so rather than silently widening the prompt.
func unresolvedAIRefs(refs []aiRef) []string {
	var out []string
	for _, r := range refs {
		if r.Resolved == "" {
			out = append(out, r.Raw)
		}
	}
	return out
}
