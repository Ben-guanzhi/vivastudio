package main

// completehint.go — the type hint the completion shows beside a candidate.
//
// A column list without types is a guessing game: the user sees "id",
// "name", "created_at" and cannot tell which is a timestamp without
// running the query. DBeaver's completion shows the column's type next to
// the name for exactly this reason, and so does this one.
//
// The hint is built from the catalog the completion already reads, so it is
// never a guess: a column the navigator has not expanded has no type, and
// the hint says nothing rather than inventing one.

import "strings"

// completionHint is what a candidate says about itself.
type completionHint struct {
	// Detail is the type text ("INTEGER"), the engine's own spelling.
	Detail string
	// Note is the extra line: the column's comment, or where the candidate
	// comes from when it is not a column.
	Note string
}

// hintForCandidate describes one completion candidate.
//
// A column candidate gets its declared type and its comment; a table
// candidate says which schema it lives in; a keyword gets nothing (a
// keyword has no type, and a made-up one would be a lie).
func hintForCandidate(candidate string, columns []columnInfoLite, tables []string) completionHint {
	// A column first: the table-qualified candidates ("u.name") end with a
	// column name.
	base := candidate
	if i := strings.LastIndex(candidate, "."); i >= 0 {
		base = candidate[i+1:]
	}
	for _, c := range columns {
		if !strings.EqualFold(c.Name, base) {
			continue
		}
		h := completionHint{Detail: c.Type, Note: c.Comment}
		if h.Note == "" && c.Table != "" {
			h.Note = c.Table
		}
		return h
	}
	for _, t := range tables {
		if strings.EqualFold(t, base) {
			return completionHint{Note: t}
		}
	}
	return completionHint{}
}

// hintsFor builds the per-candidate hint texts for the popup.
func (m *model) hintsFor(candidates []string) []string {
	if len(candidates) == 0 {
		return nil
	}
	columns := m.catalogColumns()
	tables := m.catalogNames()
	out := make([]string, len(candidates))
	for i, c := range candidates {
		out[i] = hintText(hintForCandidate(c, columns, tables))
	}
	return out
}

// headerTooltipsFor builds the header-cell hints for a result grid: one
// string per column, saying what the column HOLDS (its declared type and its
// comment). A column the catalog does not know gets an empty hint, and the
// table header then behaves exactly as before.
func (m *model) headerTooltipsFor(headers []string) []string {
	columns := m.catalogColumns()
	out := make([]string, len(headers))
	for i, name := range headers {
		for _, c := range columns {
			if strings.EqualFold(c.Name, name) {
				var b strings.Builder
				if c.Type != "" {
					b.WriteString(c.Type)
				}
				if c.Comment != "" {
					if b.Len() > 0 {
						b.WriteString("\n")
					}
					b.WriteString(c.Comment)
				}
				out[i] = b.String()
				break
			}
		}
	}
	return out
}

// hintText renders the hint for the popup's right-hand column.
func hintText(h completionHint) string {
	switch {
	case h.Detail != "" && h.Note != "":
		return h.Detail + "  ·  " + h.Note
	case h.Detail != "":
		return h.Detail
	case h.Note != "":
		return h.Note
	}
	return ""
}
