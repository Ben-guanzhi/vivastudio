package main

// history.go — the query history: one JSONL file, newest last, capped. The
// editor's ↑ recalls earlier entries (the model keeps an index), and the
// history pane can re-run or refill a statement. Text, connection and row
// count ride each entry; results never do.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const historyCap = 500

// historyEntry is one executed statement.
type historyEntry struct {
	At       time.Time `json:"at"`
	Conn     string    `json:"conn"`
	SQL      string    `json:"sql"`
	Rows     int64     `json:"rows,omitempty"`
	Affected int64     `json:"affected,omitempty"`
	Err      string    `json:"err,omitempty"`
}

// history is the process-wide append-only log, safe for the window thread and
// effects alike (the writer is the window thread; the mutex guards the cache).
//
// The UI reads through Snapshot against a version stamp: the pane caches the
// display view and refreshes only when the version moved. Re-deriving 500
// entries' display strings every repaint would be the "recompute what could
// be maintained incrementally" pattern this file exists to prevent — the log
// is append-only, so a version counter is a complete change detector.
type history struct {
	mu      sync.Mutex
	path    string
	entries []historyEntry
	version uint64
}

func newHistory(dir string) *history {
	return &history{path: filepath.Join(dir, "history.jsonl")}
}

// load reads the file tail (the cap), tolerating a torn last line: JSONL from
// a crashed process is data loss at the end, not corruption of the file.
func (h *history) load() {
	h.mu.Lock()
	defer h.mu.Unlock()
	data, err := os.ReadFile(h.path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e historyEntry
		if json.Unmarshal([]byte(line), &e) == nil {
			h.entries = append(h.entries, e)
		}
	}
	if len(h.entries) > historyCap {
		h.entries = h.entries[len(h.entries)-historyCap:]
	}
	h.version++
}

// append records one statement and rewrites the file when the cap binds.
// The write is whole-file (the file is capped at 500 lines), which keeps a
// torn-tail failure mode from ever compounding.
func (h *history) append(e historyEntry) {
	h.mu.Lock()
	h.entries = append(h.entries, e)
	if len(h.entries) > historyCap {
		h.entries = h.entries[len(h.entries)-historyCap:]
	}
	h.version++
	data, _ := h.marshalLocked()
	h.mu.Unlock()
	_ = os.MkdirAll(filepath.Dir(h.path), 0o700)
	tmp := h.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, h.path)
	}
}

func (h *history) marshalLocked() ([]byte, []string) {
	var sb strings.Builder
	for _, e := range h.entries {
		line, err := json.Marshal(e)
		if err != nil {
			continue
		}
		sb.Write(line)
		sb.WriteByte('\n')
	}
	return []byte(sb.String()), nil
}

// recent returns up to n entries, newest first.
func (h *history) recent(n int) []historyEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n > len(h.entries) {
		n = len(h.entries)
	}
	out := make([]historyEntry, n)
	for i := 0; i < n; i++ {
		out[i] = h.entries[len(h.entries)-1-i]
	}
	return out
}

// Version returns the log's change stamp: a UI pane compares it against the
// version it last rendered and re-derives its view only on movement.
func (h *history) Version() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.version
}

// Count returns the number of entries (for the pane's header line).
func (h *history) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.entries)
}

// filterRecent is recent(n) over one connection's entries (the history pane's
// connection filter; "" means every connection).
func (h *history) filterRecent(n int, conn string) []historyEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n <= 0 || n > len(h.entries) {
		n = len(h.entries)
	}
	var out []historyEntry
	for i := len(h.entries) - 1; i >= 0 && len(out) < n; i-- {
		if conn == "" || h.entries[i].Conn == conn {
			out = append(out, h.entries[i])
		}
	}
	return out
}

// searchEntries narrows a history view to entries whose SQL contains q
// (case-insensitive substring, DBeaver's history search). An empty q is all.
func searchEntries(entries []historyEntry, q string) []historyEntry {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return entries
	}
	var out []historyEntry
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.SQL), q) {
			out = append(out, e)
		}
	}
	return out
}

// clear empties the log (the pane's 清空按钮): the file is rewritten empty
// and the version moves, so every cached view refreshes to nothing.
func (h *history) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = nil
	h.version++
	data, _ := h.marshalLocked()
	if h.path == "" {
		return
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err == nil {
		_ = os.Rename(tmp, h.path)
	}
}

// ---- CSV export ------------------------------------------------------------

// csvCell quotes one cell for RFC 4180 CSV: fields with quotes, commas, new
// lines are wrapped and their quotes doubled. NULL renders as the empty
// field, which CSV cannot distinguish from ” — the export note says so once.
func csvCell(s string) string {
	if s == NULLMark {
		return ""
	}
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// csvOf renders a result as CSV bytes.
func csvOf(res *resultView) []byte {
	var sb strings.Builder
	for i, col := range res.Columns {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(csvCell(col))
	}
	sb.WriteByte('\n')
	for _, row := range res.Rows {
		for i, cell := range row {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(csvCell(cell))
		}
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

// tsvOf renders a result as tab-separated values, the separator spreadsheets
// paste on: a cell containing a tab or a newline is quoted, and a literal
// quote is doubled — the CSV rules with a tab instead of a comma.
func tsvOf(res *resultView) []byte {
	var sb strings.Builder
	for i, col := range res.Columns {
		if i > 0 {
			sb.WriteByte('\t')
		}
		sb.WriteString(tsvCell(col))
	}
	sb.WriteByte('\n')
	for _, row := range res.Rows {
		for i, cell := range row {
			if i > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(tsvCell(cell))
		}
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

// tsvCell quotes one cell for TSV: a tab, a newline or a quote needs the
// whole cell quoted, the way csvCell does for the comma.
func tsvCell(s string) string {
	if strings.ContainsAny(s, "\t\n\"") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// jsonOf renders a result as a JSON array of objects (column → cell).
// NULL becomes JSON null; everything else is the same text the grid shows.
func jsonOf(res *resultView) []byte {
	var sb strings.Builder
	sb.WriteByte('[')
	for i, row := range res.Rows {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('{')
		first := true
		for j, col := range res.Columns {
			if j >= len(row) {
				break
			}
			if !first {
				sb.WriteByte(',')
			}
			first = false
			key, _ := json.Marshal(col)
			sb.Write(key)
			sb.WriteByte(':')
			if row[j] == NULLMark {
				sb.WriteString("null")
			} else {
				val, _ := json.Marshal(row[j])
				sb.Write(val)
			}
		}
		sb.WriteByte('}')
	}
	sb.WriteByte(']')
	return []byte(sb.String())
}

// ---- result filtering ------------------------------------------------------

// filterRows returns the rows whose text matches the query in any column.
// Matching is a case-insensitive substring over the display text — the same
// text the grid shows, so what the user sees is what is searched. Empty
// query = every row (the nil-safe call sites rely on this).
//
// O(rows×cols) per keystroke would be the per-frame trap again: callers pass
// the result once when the query changed (a Memoable value — the query text
// itself), and the grid reads the filtered view. NULL cells match their
// display glyph, keeping "show me the NULLs" expressible.
func filterRows(rows [][]string, columns int, query string) [][]string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return rows
	}
	out := make([][]string, 0, len(rows)/2)
	for _, row := range rows {
		for j := 0; j < columns && j < len(row); j++ {
			if strings.Contains(strings.ToLower(row[j]), q) {
				out = append(out, row)
				break
			}
		}
	}
	return out
}

// sqlOf renders a result as INSERT statements (round-trippable data export).
// NULL becomes NULL; everything else is a quoted literal — SQLite (the one
// built-in dialect) coerces text back into numeric columns on insert.
func sqlOf(res *resultView, table string) []byte {
	var sb strings.Builder
	t := table
	if t == "" {
		t = "exported"
	}
	for _, row := range res.Rows {
		sb.WriteString("INSERT INTO " + t + " (")
		for i, col := range res.Columns {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(col)
		}
		sb.WriteString(") VALUES (")
		for i, cell := range row {
			if i > 0 {
				sb.WriteString(", ")
			}
			if cell == NULLMark {
				sb.WriteString("NULL")
			} else {
				sb.WriteString("'")
				sb.WriteString(strings.ReplaceAll(cell, "'", "''"))
				sb.WriteString("'")
			}
		}
		sb.WriteString(");\n")
	}
	return []byte(sb.String())
}

// markdownOf renders the result as a GitHub-flavored Markdown table: the
// columns as the header row, every cell escaped for pipes so a value cannot
// break the table's shape.
func markdownOf(res *resultView) []byte {
	var sb strings.Builder
	sb.WriteString("|")
	for _, col := range res.Columns {
		sb.WriteString(" ")
		sb.WriteString(mdEscape(col))
		sb.WriteString(" |")
	}
	sb.WriteString("\n|")
	for range res.Columns {
		sb.WriteString(" --- |")
	}
	sb.WriteString("\n")
	for _, row := range res.Rows {
		sb.WriteString("|")
		for _, cell := range row {
			sb.WriteString(" ")
			if cell == NULLMark {
				sb.WriteString("`NULL`")
			} else {
				sb.WriteString(mdEscape(cell))
			}
			sb.WriteString(" |")
		}
		sb.WriteString("\n")
	}
	return []byte(sb.String())
}

// mdEscape keeps a cell's pipes and newlines from breaking the table: pipes
// double up, newlines become spaces (a Markdown table row is one line).
func mdEscape(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
