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

	"github.com/Ben-guanzhi/dbcore"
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

// pasteUpdate builds one BOUND UPDATE for a pasted cell: the table, column and
// key names come from the live catalog (never the clipboard), and both values
// ride parameters (铁律二). Clipboard bytes are the least trustworthy input in
// the app — a pasted value must never be able to change the statement's shape,
// which literal escaping cannot guarantee on every engine (MySQL treats \ as
// an escape by default). A row without a primary key cannot be addressed and
// is refused rather than writing a whole table.
//
// The identifiers are quoted FOR THE ENGINE (exportIdent), because this
// statement is executed, not reviewed: a live MySQL 8.4 rejected
// UPDATE "t" SET "c" = ? WHERE "id" = ? with ERROR 1064, since without
// ANSI_QUOTES a double-quoted name is read as a string. An empty dialect means
// the ANSI spelling, which is what the built-in engine wants.
//
// Values bind as text, exactly as the old literal renderer emitted them
// (everything quoted); the engine's own affinity rules apply.
func pasteUpdate(table, column, keyColumn, newValue, keyValue, dialect string) (boundStmt, bool) {
	if table == "" || column == "" || keyColumn == "" {
		return boundStmt{}, false
	}
	sql := "UPDATE " + exportIdent(table, dialect) +
		" SET " + exportIdent(column, dialect) + " = ?" +
		"\nWHERE " + exportIdent(keyColumn, dialect) + " = ?"
	return boundStmt{SQL: sql, Args: []dbcore.Value{
		bindValue(newValue, ""), bindValue(keyValue, ""),
	}}, true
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
	var stmts []boundStmt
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
			// The dialect is the one the browsed result came from (stamped onto
			// the view when the page was read): the statement is executed as
			// written, so its identifier style has to be the one this engine
			// parses.
			stmt, ok := pasteUpdate(m.browseTable, m.browseData.Columns[m.editCol+c],
				keyName, value, m.browseData.Rows[row+r][keyIdx], m.browseData.Dialect)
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
	// The paste writes immediately, so it rides the bound path: clipboard
	// bytes are parameters, never part of the executed text.
	m.runGuardedBound(stmts)
	m.toast.Show(tr("已粘贴"), formatPasteSummary(changed, rows, truncated), ui.ToastSuccess)
}
