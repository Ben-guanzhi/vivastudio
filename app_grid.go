package main

// app_grid.go — the result grid: cell viewing and editing, selection, copy,
// column fit, and the row filter over the current result.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func isNumericText(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// applyFilter re-derives the grid's filtered rows from the current filter
// text. Called where the field is declared: binding writes happen in the
// declaring paint, so the view follows on the same frame the text changed.
func (m *model) applyFilter() {
	if m.result == nil {
		return
	}
	m.filteredRows = filterRows(m.result.Rows, len(m.result.Columns), m.filter)
}

// selectResult switches the active result tab: m.result follows the chosen
// set and the grid's per-result view state (filter, cell, transpose) resets,
// exactly as a fresh run would.
func (m *model) selectResult(i int) {
	if i < 0 || i >= len(m.results) {
		return
	}
	m.resultIdx = i
	m.result = m.results[i]
	m.filteredRows = nil
	m.applyFilter()
	m.hiddenCols = nil
	m.cellCol = 0
	m.transposed = false
	m.cellDetail = false
	m.multiRows = nil
	m.selectAnchor = 0
	m.queryGrid.ClearSort()
	m.requestRepaint()
}

// openCellViewer opens one browse cell's full text (long text / BLOB-ish
// values read better in the viewer than clipped in a grid column).
func (m *model) openCellViewer() {
	if m.browseData == nil {
		return
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) || m.editCol < 0 || m.editCol >= len(m.browseData.Columns) {
		return
	}
	m.cellViewerCol = m.browseData.Columns[m.editCol]
	m.cellViewerText = m.browseData.Rows[sel][m.editCol]
	m.cellViewerBlob, m.cellViewerIsBlob = blobAt(m.browseData, sel, m.editCol)
	m.cellViewerHex = m.cellViewerIsBlob
	// A stored PNG/JPEG gets an image view for free: the framework's bitmap
	// control renders it, and a non-image BLOB simply leaves this unset.
	m.cellViewerBitmap, m.cellViewerHasImage = gfx.Bitmap{}, false
	m.cellViewerImage = false
	if m.cellViewerIsBlob {
		if bmp, ok := blobBitmap(m.cellViewerBlob); ok {
			m.cellViewerBitmap, m.cellViewerHasImage = bmp, true
			m.cellViewerImage = true
		}
	}
	m.cellViewerOpen = true
	m.requestRepaint()
}

// copyResult puts the selection on the clipboard as TSV. Priority: a picked
// cell copies just its value; then a selected row copies that row; then the
// whole grid with its header (DBeaver's semantics).
func (m *model) copyResult() {
	if m.result == nil {
		return
	}
	if v, ok := m.cellValue(); ok {
		if err := app.SetClipboardText(v); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			col := m.gridColumnName()
			if col == "" {
				col = "?"
			}
			m.toast.Show(tr("已复制单元格"), col+" = "+firstLine(v), ui.ToastSuccess)
		}
		return
	}
	var sb strings.Builder
	// A multi-row selection copies every chosen row (in grid order), one
	// line each — the whole grid is the fallback, not a single row.
	//
	// The rows come from the grid's VIEW, not the raw result: a grid row is
	// a position in the view, and once a header sort or a filter has moved
	// things about, the raw row at that index is a different row's data.
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		return
	}
	if rows := m.selectedRows(&m.queryGrid, view.Len()); len(rows) > 1 {
		for _, r := range rows {
			for i, cell := range view.Row(r) {
				if i > 0 {
					sb.WriteByte('\t')
				}
				if cell != NULLMark {
					sb.WriteString(cell)
				}
			}
			sb.WriteByte('\n')
		}
		if err := app.SetClipboardText(sb.String()); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			m.toast.Show(fmt.Sprintf(tr("已复制 %d 行"), len(rows)), "", ui.ToastSuccess)
		}
		return
	}
	// No selection at all: copy the whole grid, header included. Leaving the
	// clipboard alone would be worse — the user would see their OLD content
	// in the target app and think the copy had produced it.
	if len(m.selectedRows(&m.queryGrid, view.Len())) == 0 {
		for i, col := range view.columns {
			if i > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(col)
		}
		sb.WriteByte('\n')
		for r := 0; r < view.Len(); r++ {
			for i, cell := range view.Row(r) {
				if i > 0 {
					sb.WriteByte('\t')
				}
				if cell != NULLMark {
					sb.WriteString(cell)
				}
			}
			sb.WriteByte('\n')
		}
		if err := app.SetClipboardText(sb.String()); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			m.toast.Show(fmt.Sprintf(tr("已复制 %d 行"), view.Len()), "", ui.ToastSuccess)
		}
		return
	}
	if sel := m.queryGrid.Selected(); sel >= 0 && sel < view.Len() {
		cells := view.Row(sel)
		for i, cell := range cells {
			if i > 0 {
				sb.WriteByte('\t')
			}
			if cell != NULLMark {
				sb.WriteString(cell)
			}
		}
		sb.WriteByte('\n')
		if err := app.SetClipboardText(sb.String()); err != nil {
			m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
		} else {
			m.toast.Show(tr("已复制 1 行"), firstLine(strings.Join(cells, " · ")), ui.ToastSuccess)
		}
		return
	}
	for i, col := range m.result.Columns {
		if i > 0 {
			sb.WriteByte('\t')
		}
		sb.WriteString(col)
	}
	sb.WriteByte('\n')
	for _, row := range m.result.Rows {
		for i, cell := range row {
			if i > 0 {
				sb.WriteByte('\t')
			}
			if cell != NULLMark {
				sb.WriteString(cell)
			}
		}
		sb.WriteByte('\n')
	}
	if err := app.SetClipboardText(sb.String()); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制"), fmt.Sprintf(tr("%d 行 × %d 列"), len(m.result.Rows), len(m.result.Columns)), ui.ToastSuccess)
	}
}

// --- result-grid cell actions ----------------------------------------------

// cellValue is the selected cell's raw text: ok is false when no cell is
// picked (no row, or the column out of range).
//
// It reads through the grid's VIEW, not the raw result: a grid row is a
// position in the view, and once a header sort or a filter has moved things
// about, the source row at that index is a different row's data. The cell
// the user selected is the cell the grid showed, so the copy, the cell
// detail and "use value in filter" all read the same way the grid paints.
func (m *model) cellValue() (string, bool) {
	if m.result == nil {
		return "", false
	}
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		return "", false
	}
	sel := m.queryGrid.Selected()
	if sel < 0 || sel >= view.Len() {
		return "", false
	}
	if m.cellCol < 0 || m.cellCol >= view.columnCount() {
		return "", false
	}
	return view.Cell(sel, m.cellCol), true
}

// editCell opens the data tab's inline cell editor for the selected cell:
// the cell's rect anchors an overlay TextField (DBeaver's in-place edit).
// Editing commits to a parameterized UPDATE through the write guard.
func (m *model) editCell() {
	if m.browseData == nil {
		return
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) || m.editCol < 0 || m.editCol >= len(m.browseData.Columns) {
		return
	}
	m.editRow, m.editOpenCell = sel, true
	m.editValue = m.browseData.Rows[sel][m.editCol]
	m.requestRepaint()
}

// commitCellEdit writes the edited value as one parameterized UPDATE keyed
// by the row's primary key, through the same path the editor uses (the write
// guard sees it, history records it, messages report it). It then re-browses
// so the grid shows the committed value.
func (m *model) commitCellEdit() {
	if !m.editOpenCell {
		return
	}
	m.editOpenCell = false
	sel := m.editRow
	if sel < 0 || sel >= len(m.browseData.Rows) {
		return
	}
	col := m.browseData.Columns[m.editCol]
	newVal := m.editValue
	oldVal := m.browseData.Rows[sel][m.editCol]
	if newVal == oldVal {
		return // nothing changed, nothing to write
	}
	// The key: the browse's primary key column, when the catalog knows it.
	pk, pkIdx, pkType := "", -1, ""
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, c := range cols {
			if c.IsPrimaryKey {
				pk, pkType = c.Name, c.Type
				break
			}
		}
		// Find the key column's position in the browsed columns.
		for i, name := range m.browseData.Columns {
			if name == pk {
				pkIdx = i
				break
			}
		}
	}
	if pk == "" || pkIdx < 0 {
		m.toast.Show(tr("无法定位主键"), tr("行内编辑需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	key := m.browseData.Rows[sel][pkIdx]
	// The new value's bound type follows the target column's declared type.
	colType := ""
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, c := range cols {
			if strings.EqualFold(c.Name, col) {
				colType = c.Type
				break
			}
		}
	}
	conn := m.activeConn()
	if conn == nil {
		m.toast.Show(tr("无法定位主键"), tr("行内编辑需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	m.runGuardedBound([]boundStmt{updateCellStmt(m.browseTable, col, colType, pk, pkType, newVal, key, conn.dialectName())})
	// Refresh the browsed page once the write lands: the adopt pass sees the
	// run finish; the next paint's !m.running re-browses page 1 of the filter.
}

// openInsertRow prepares the add-row dialog from the browsed columns (the
// same column list the grid shows, in the same order). A table whose columns
// are not yet known loads them first — the tree's lazy cache.
func (m *model) openInsertRow() {
	if m.browseTable == "" {
		return
	}
	cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable)
	if !ok || len(cols) == 0 {
		m.toast.Show(tr("列信息未加载"), tr("先在目录树展开这张表，再添加行"), ui.ToastWarning)
		return
	}
	m.insertCols = cols
	m.insertTexts = make([]string, len(cols))
	m.insertErr = ""
	m.insertOpen = true
}

// commitInsertRow builds the INSERT from the dialog's inputs: an empty text
// omits the column (the engine's default applies), the NULL glyph writes an
// explicit NULL. The statement rides the guarded path, so the confirm dialog
// and the history see it like any editor write.
func (m *model) commitInsertRow() {
	if !m.insertOpen || m.browseTable == "" {
		return
	}
	conn := m.activeConn()
	if conn == nil {
		m.insertErr = "未连接"
		return
	}
	stmt, err := insertRowStmt(m.browseTable, m.insertCols, m.insertTexts, conn.dialectName())
	if err != nil {
		m.insertErr = err.Error()
		return
	}
	m.insertOpen = false
	m.runGuardedBound([]boundStmt{stmt})
}

// deleteSelectedRows builds one DELETE per selected row, keyed by the table's
// primary key as read from the grid (the same values the user sees). A table
// without a usable key refuses up front — a keyless DELETE is how one row
// becomes zero.
func (m *model) deleteSelectedRows() {
	if m.browseTable == "" || m.browseData == nil {
		return
	}
	pks := m.browsePKColumnTypes()
	if len(pks) == 0 {
		m.toast.Show(tr("无法定位主键"), tr("删除行需要表有主键，且浏览列包含主键列"), ui.ToastError)
		return
	}
	// Locate each PK column's position in the browsed result.
	idx := map[string]int{}
	for i, name := range m.browseData.Columns {
		idx[name] = i
	}
	colPos := make([]int, len(pks))
	for i, pk := range pks {
		p, ok := idx[pk.Name]
		if !ok {
			m.toast.Show(tr("无法定位主键"), tr("浏览列不包含主键列 ")+pk.Name, ui.ToastError)
			return
		}
		colPos[i] = p
	}
	rows := m.selectedRows(&m.browseGrid, len(m.browseData.Rows))
	if len(rows) == 0 {
		m.toast.Show(tr("未选中行"), tr("先在网格里选中要删除的行"), ui.ToastWarning)
		return
	}
	var stmts []boundStmt
	conn := m.activeConn()
	if conn == nil {
		m.toast.Show(tr("无法定位主键"), tr("删除行需要主连接先打开"), ui.ToastError)
		return
	}
	for _, r := range rows {
		keyCells := make([]string, len(pks))
		for i := range pks {
			keyCells[i] = m.browseData.Rows[r][colPos[i]]
		}
		stmts = append(stmts, deleteRowStmt(m.browseTable, pks, keyCells, conn.dialectName()))
	}
	m.runGuardedBound(stmts)
}

// The transpose is a view transform, and it is applied by the grid's view
// (gridsource.go): the rows are read column-major instead of being
// materialized. The underlying result is untouched, so export and "copy
// everything" still operate on the original (DBeaver's transpose is a
// presentation toggle).

// selectRows handles a row click with modifiers: Ctrl toggles one row, Shift
// selects the range from the anchor, plain click resets to one (DBeaver's
// grid multi-selection, built on Box.ClickModifiers).
func (m *model) selectRows(mods gfx.Modifiers, row int, state *ui.TableState) {
	if m.multiRows == nil {
		m.multiRows = map[int]bool{}
	}
	if mods&gfx.ModifierControl != 0 {
		if m.multiRows[row] {
			delete(m.multiRows, row)
		} else {
			m.multiRows[row] = true
		}
		state.Select(row)
		m.selectAnchor = row
		return
	}
	if mods&gfx.ModifierShift != 0 {
		lo, hi := m.selectAnchor, row
		if lo > hi {
			lo, hi = hi, lo
		}
		for i := lo; i <= hi; i++ {
			m.multiRows[i] = true
		}
		state.Select(row)
		return
	}
	// Plain click: a fresh single selection — the row IS the set, so a
	// following Ctrl+click accumulates (DBeaver's semantics).
	m.multiRows = map[int]bool{row: true}
	m.selectAnchor = row
	state.Select(row)
}

// selectedRows is the set of rows to copy: the multi-selection when it has
// entries, otherwise the single TableState row (or all rows when none).
func (m *model) selectedRows(state *ui.TableState, total int) []int {
	if m.multiRows != nil {
		out := make([]int, 0, len(m.multiRows))
		for i := range m.multiRows {
			if i >= 0 && i < total {
				out = append(out, i)
			}
		}
		sort.Ints(out)
		return out
	}
	if sel := state.Selected(); sel >= 0 && sel < total {
		return []int{sel}
	}
	return nil
}

// copyTableName puts a table's bare name (or schema-qualified when the
// catalog spans several schemas) on the clipboard — DBeaver's "copy name".
func (m *model) copyTableName(table string) {
	name := table
	if len(m.schemas) > 1 {
		for _, s := range m.schemas {
			for _, t := range s.Tables {
				if t.Name == table && s.Name != "" {
					name = s.Name + "." + t.Name
					break
				}
			}
		}
	}
	if err := app.SetClipboardText(name); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制表名"), name, ui.ToastSuccess)
	}
}

// --- result-grid column chooser ---------------------------------------------

// toggleColumn hides or shows a named result column (DBeaver's column
// chooser). The first column cannot hide — it is the frozen identity column.
func (m *model) toggleColumn(name string, index int) {
	if index == 0 {
		return
	}
	if m.hiddenCols == nil {
		m.hiddenCols = map[string]bool{}
	}
	m.hiddenCols[name] = !m.hiddenCols[name]
	m.requestRepaint()
}

// columnVisible answers whether a result column is showing.
func (m *model) columnVisible(name string, index int) bool {
	if index == 0 {
		return true // the frozen identity column stays
	}
	return !m.hiddenCols[name]
}

// visibleIndices maps the grid's source columns to the visible ones, so the
// view's rows carry only shown cells while sort/select use source indices.
func (m *model) visibleIndices(res *resultView) []int {
	out := make([]int, 0, len(res.Columns))
	for i, c := range res.Columns {
		if m.columnVisible(c, i) {
			out = append(out, i)
		}
	}
	return out
}

// --- persistence ---

// gridColumnName is the header of the grid's column, read through the view
// so a hidden column cannot shift the name. It is "" past the end.
func (m *model) gridColumnName() string {
	if m.result == nil {
		return ""
	}
	view := m.gridView(m.result, &m.queryGrid)
	if view == nil {
		return ""
	}
	return view.columnName(m.cellCol)
}

// cellDetailText returns the full text of the selected cell plus its column
// name (DBeaver's value viewer content). ok is false when no cell is picked.
//
// The column's TYPE and comment ride along when the catalog knows them: a
// value viewer that shows only the text leaves "2026-01-02" ambiguous
// between a date, a string and an epoch.
func (m *model) cellDetailText() (name, value string, ok bool) {
	v, ok := m.cellValue()
	if !ok {
		return "", "", false
	}
	name = m.gridColumnName()
	if name == "" {
		name = "?"
	}
	if v == NULLMark {
		v = "NULL"
	}
	return name, v, true
}

// cellTypeHint describes the selected cell's column: its declared type and
// its comment, when the catalog has them. Empty when it does not — the hint
// never guesses.
func (m *model) cellTypeHint() (detail, note string) {
	name := m.gridColumnName()
	if name == "" {
		return "", ""
	}
	for _, c := range m.catalogColumns() {
		if strings.EqualFold(c.Name, name) {
			return c.Type, c.Comment
		}
	}
	return "", ""
}

// copyCell puts one cell's raw value on the clipboard (DBeaver's copy cell;
// a NULL copies nothing but the empty string).
func (m *model) copyCell() {
	v, ok := m.cellValue()
	if !ok {
		return
	}
	if err := app.SetClipboardText(v); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		col := m.gridColumnName()
		if col == "" {
			col = "?"
		}
		m.toast.Show(tr("已复制单元格"), col+" = "+firstLine(v), ui.ToastSuccess)
	}
}

// useCellInFilter puts the selected cell's column and value into the data
// tab's column filter and opens that tab (DBeaver's "use value in filter").
func (m *model) useCellInFilter() {
	v, ok := m.cellValue()
	if !ok {
		return
	}
	col := m.gridColumnName()
	if col == "" {
		return
	}
	m.browseColFilter = col
	m.browseColValue = v
	m.tab = tabData
	m.requestRepaint()
}

// moveCell moves the cell cursor left or right within the selected row
// (keyboard cell navigation on a row grid).
func (m *model) moveCell(delta int) {
	if m.result == nil || m.queryGrid.Selected() < 0 {
		return
	}
	n := len(m.result.Columns)
	next := m.cellCol + delta
	if next < 0 {
		next = 0
	}
	if next >= n {
		next = n - 1
	}
	m.cellCol = next
	m.requestRepaint()
}

// browseCellValue is the browse grid's picked cell: the selected row, the
// column the last click landed in (the whole row when no column is known).
func (m *model) browseCellValue() (string, bool) {
	if m.browseData == nil {
		return "", false
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) {
		return "", false
	}
	col := m.editCol
	if col < 0 || col >= len(m.browseData.Rows[sel]) {
		return "", false
	}
	return m.browseData.Rows[sel][col], true
}

// useBrowseCellInFilter hands the browse cell's column and value to the data
// tab's column filter.
func (m *model) useBrowseCellInFilter() {
	if m.browseData == nil {
		return
	}
	sel := m.browseGrid.Selected()
	if sel < 0 || sel >= len(m.browseData.Rows) || m.editCol >= len(m.browseData.Columns) {
		return
	}
	m.browseColFilter = m.browseData.Columns[m.editCol]
	m.browseColValue = m.browseData.Rows[sel][m.editCol]
	m.startBrowse(m.browseSchema, m.browseTable, 1)
}

// fitColumnsFor measures one grid's columns by content: the widest cell of
// each column (clamped to a sane range) decides its width. Approximate by
// runes — CJK counts one, which under-sells wide glyphs, but the result is
// far better than a fixed 170 and costs one pass over the rows.
func fitColumnsFor(cols []string, rows [][]string) []components.TableColumn {
	out := make([]components.TableColumn, len(cols))
	for i := range cols {
		w := len([]rune(cols[i])) + 2 // the header itself, plus padding
		for _, row := range rows {
			if i < len(row) {
				if n := len([]rune(row[i])); n > w {
					w = n
				}
			}
		}
		if w < 6 {
			w = 6
		}
		if w > 60 {
			w = 60
		}
		out[i] = components.TableColumn{Width: float32(8 * w)}
	}
	return out
}

// copyResultAs writes the whole result to the clipboard in a chosen format
// (the export menu's "复制为" items): the same serializers the file exports
// use, minus the file. A toast names the shape that landed.
func (m *model) copyResultAs(kind string) {
	if m.result == nil || len(m.result.Rows) == 0 {
		m.toast.Show(tr("没有可复制的结果"), tr("先运行一条查询"), ui.ToastWarning)
		return
	}
	var data []byte
	var label string
	switch kind {
	case "md":
		data, label = markdownOf(m.result), "MD"
	case "tsv":
		// The spreadsheet's own separator: a paste into Excel or a Google
		// Sheet splits the cells instead of folding them into one column.
		data, label = tsvOf(m.result), "TSV"
	case "json":
		data, label = jsonOf(m.result), "JSON"
	case "html":
		data, label = htmlOf(m.result), "HTML"
	case "xml":
		data, label = xmlOf(m.result), "XML"
	case "sql":
		// INSERTs the user can replay; the table name is the browse page's
		// when there is one, "exported" otherwise (sqlOf already handles it).
		data, label = sqlOf(m.result, m.browseTable), "SQL"
	default:
		data, label = csvOf(m.result), "CSV"
	}
	if err := app.SetClipboardText(string(data)); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制"), fmt.Sprintf(tr("%d 行 × %d 列（%s）"), len(m.result.Rows), len(m.result.Columns), label), ui.ToastSuccess)
	}
}
