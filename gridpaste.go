package main

// gridpaste.go — pasting a block of cells into the data grid (DBeaver's
// spreadsheet-style paste). The framework's Table has no paste event, but the
// host owns the Ctrl+V chord and can read the clipboard, so the block lands
// here: parse TSV, constrain it to the selected rectangle, and generate one
// UPDATE per changed cell under the row's primary key.
//
// The write still goes through executeNow, so the guard, the history and the
// message pane are the same as for an inline edit. Nothing here talks to the
// database.

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// parsePasteBlock splits clipboard text into rows of cells. Cells are
// tab-separated and rows newline-separated; a trailing newline does not add
// an empty row. An empty cell is a real empty value, not a skipped column.
func parsePasteBlock(text string) [][]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	out := make([][]string, len(lines))
	for i, line := range lines {
		out[i] = strings.Split(line, "\t")
	}
	return out
}

// pasteUpdate builds one parameterized-style UPDATE for a pasted cell: the
// table and column names come from the live catalog (not the clipboard), and
// every value is escaped as a SQL literal. A row without a primary key cannot
// be addressed and is refused rather than writing a whole table.
func pasteUpdate(table, column, keyColumn, newValue, keyValue string) (string, bool) {
	if table == "" || column == "" || keyColumn == "" {
		return "", false
	}
	return "UPDATE " + quoteIdent(table) +
		" SET " + quoteIdent(column) + " = " + pasteLiteral(newValue) +
		"\nWHERE " + quoteIdent(keyColumn) + " = " + pasteLiteral(keyValue) + ";", true
}

// pasteLiteral renders a value as a SQL string literal. An embedded quote is
// doubled; a NULL marker stays NULL rather than becoming a string.
func pasteLiteral(v string) string {
	if v == NULLMark {
		return "NULL"
	}
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// quoteIdent quotes an identifier with doubled inner quotes. Identifiers come
// from the catalog, not the clipboard, but quoting them is still correct: a
// column named "order" must not become a syntax error.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// pasteCellCount is how many non-empty changes a block carries from a given
// anchor. It bounds a paste to the visible grid and refuses an oversized
// block before any statement is emitted.
func pasteCellCount(block [][]string, maxRows, maxCols int) int {
	n := 0
	for r, row := range block {
		if r >= maxRows {
			break
		}
		for c, cell := range row {
			if c >= maxCols {
				break
			}
			if cell != "" {
				n++
			}
		}
	}
	return n
}

// formatPasteSummary is the toast text: how many cells changed and how many
// rows the block covered, so a paste that stops at the grid's edge is visible.
func formatPasteSummary(cells, rows int, truncated bool) string {
	summary := strconv.Itoa(cells) + " " + tr("个单元格 ·") + " " + strconv.Itoa(rows) + " " + tr("行")
	if truncated {
		summary += tr("（超出网格范围的部分已忽略）")
	}
	return summary
}

// pasteIntoGrid reads a TSV block from the clipboard and writes it into the
// data grid starting at the selected row and column, one UPDATE per changed
// cell keyed by the row's primary key. A block larger than the remaining grid
// is truncated and the toast says so. A row without a key is refused: there
// is no safe way to address one row of a keyless table.
func (m *model) pasteIntoGrid() {
	if m.browseData == nil {
		return
	}
	row := m.browseGrid.Selected()
	if row < 0 || row >= len(m.browseData.Rows) || m.editCol < 0 || m.editCol >= len(m.browseData.Columns) {
		return
	}
	// Check the key BEFORE touching the clipboard: a keyless table cannot be
	// pasted into whatever the clipboard holds, and saying so at once is
	// better than reading the clipboard only to refuse.
	keyName, keyIdx := "", -1
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, col := range cols {
			if col.IsPrimaryKey {
				keyName = col.Name
				break
			}
		}
		for i, name := range m.browseData.Columns {
			if name == keyName {
				keyIdx = i
				break
			}
		}
	}
	if keyName == "" || keyIdx < 0 {
		m.toast.Show(tr("无法粘贴"), tr("数据网格粘贴需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	clip, err := app.ClipboardText()
	if err != nil || clip == "" {
		return
	}
	block := parsePasteBlock(clip)
	if len(block) == 0 {
		return
	}
	maxRows := len(m.browseData.Rows) - row
	maxCols := len(m.browseData.Columns) - m.editCol
	truncated := len(block) > maxRows
	for _, r := range block {
		if len(r) > maxCols {
			truncated = true
		}
	}
	var stmts []string
	changed, rows := 0, 0
	for r, cells := range block {
		if row+r >= len(m.browseData.Rows) {
			break
		}
		rows++
		for c, value := range cells {
			if m.editCol+c >= len(m.browseData.Columns) {
				break
			}
			old := m.browseData.Rows[row+r][m.editCol+c]
			if value == old {
				continue
			}
			stmt, ok := pasteUpdate(m.browseTable, m.browseData.Columns[m.editCol+c],
				keyName, value, m.browseData.Rows[row+r][keyIdx])
			if !ok {
				continue
			}
			stmts = append(stmts, stmt)
			changed++
		}
	}
	if len(stmts) == 0 {
		m.toast.Show(tr("没有可粘贴的更改"), "", ui.ToastSuccess)
		return
	}
	m.executeNow(strings.Join(stmts, "\n"))
	m.toast.Show(tr("已粘贴"), formatPasteSummary(changed, rows, truncated), ui.ToastSuccess)
}
