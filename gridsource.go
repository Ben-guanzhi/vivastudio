package main

// gridsource.go — the result grid's view, built once and read lazily.
//
// The framework's TableSource contract reads a cell at a time, only for the
// rows on screen, so painting a big result is already incremental. The host
// was undoing that twice over. First, resultGrid projected EVERY row onto
// the visible columns into fresh string slices on EVERY paint (visibleRows),
// and sortRows copied that whole projection again when a header sort was
// active: a 5,000-row result paid for 5,000 rows per frame to show thirty.
// Second — and worse — the grid paints a VIEW (transposed, filtered,
// sorted), while the readers that take a row index from the grid
// (cellValue, and through it the copy, the cell detail and "use value in
// filter") indexed the un-sorted, un-filtered source with it. Once a header
// sort or a filter was active, the selected cell was a different row's data.
//
// One view object fixes both: the grid paints through it and every reader
// reads through the same rules, so the cell you select is the cell you see.

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/vivaui/viva/ui"
)

// gridSource projects rows through a column view and a row order, one cell
// at a time.
type gridSource struct {
	rows [][]string
	// indices maps a grid column to the row's column. Nil is the identity:
	// every column visible, in order.
	indices []int
	// order maps a grid row to the source row. Nil is the identity: no
	// header sort is active.
	order []int
	// transposed reads the result column-major: a grid row is a source
	// COLUMN and a grid column is a source row. The transpose is a view the
	// user turns on deliberately, and materializing it turned the whole
	// result into fresh strings every paint — so it is read the other way
	// round instead.
	transposed bool
	// srcColumns is how many columns the source has: the number of grid ROWS
	// in the transposed view.
	srcColumns int
	// transposedNames are the source's column names: the corner column of a
	// transposed view names the column its row holds.
	transposedNames []string
}

func (g *gridSource) Len() int {
	if g.transposed {
		return g.srcColumns
	}
	if g.order != nil {
		return len(g.order)
	}
	return len(g.rows)
}

func (g *gridSource) Cell(row, column int) string {
	if g.transposed {
		// A grid row is a source column; a grid column is a source row.
		// The corner column names the source's column, so it reads from the
		// header list rather than from a cell.
		if column == 0 {
			if row < 0 || row >= len(g.transposedNames) {
				return ""
			}
			return g.transposedNames[row]
		}
		if row < 0 || row >= g.srcColumns {
			return ""
		}
		src := column - 1
		if src < 0 || src >= len(g.rows) {
			return ""
		}
		cells := g.rows[src]
		if row >= len(cells) {
			return ""
		}
		return cells[row]
	}
	if g.order != nil {
		if row < 0 || row >= len(g.order) {
			return ""
		}
		row = g.order[row]
	}
	if row < 0 || row >= len(g.rows) {
		return ""
	}
	cells := g.rows[row]
	if g.indices != nil {
		if column < 0 || column >= len(g.indices) {
			return ""
		}
		column = g.indices[column]
	}
	if column < 0 || column >= len(cells) {
		return ""
	}
	return cells[column]
}

// rankCell classifies one cell for sorting: NULL, a number, or text. The
// rules sortRows applies; a lazily built view must not sort differently from
// the eager one it replaced.
func rankCell(s string) (f float64, isNum, isNull bool) {
	if s == NULLMark {
		return 0, false, true
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil, false
}

// cellLess is the grid's comparator over two cell values: NULLs last
// regardless of direction, numbers before text.
func cellLess(a, b string, desc bool) bool {
	af, aNum, aNull := rankCell(a)
	bf, bNum, bNull := rankCell(b)
	switch {
	case aNull:
		return false
	case bNull:
		return true
	case aNum && bNum:
		if af == bf {
			return false
		}
		if desc {
			return af > bf
		}
		return af < bf
	case aNum != bNum:
		return aNum
	}
	if desc {
		return a > b
	}
	return a < b
}

// sortOrderBy returns the row permutation a header sort asks for, or nil
// when the sort column is out of range. It orders the SOURCE rows by the
// value at the projected column, so the comparator reads through the same
// view the grid shows: a hidden column shifts the sort column onto its
// visible partner exactly the way the projection does.
func sortOrderBy(rows [][]string, indices []int, col int, desc bool) []int {
	at := func(row int) string {
		c := col
		if indices != nil && c < len(indices) {
			c = indices[c]
		}
		if c >= len(rows[row]) {
			return ""
		}
		return rows[row][c]
	}
	if indices == nil {
		// No projection: order the rows in place by the raw column. A
		// short row reads as an empty key rather than panicking, the way
		// the view's own Cell does.
		order := make([]int, len(rows))
		for i := range order {
			order[i] = i
		}
		at := func(row int) string {
			if col >= len(rows[row]) {
				return ""
			}
			return rows[row][col]
		}
		sort.SliceStable(order, func(i, j int) bool {
			return cellLess(at(order[i]), at(order[j]), desc)
		})
		return order
	}
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return cellLess(at(order[i]), at(order[j]), desc)
	})
	return order
}

// gridView is the result grid's view: the transpose, the column chooser, the
// filter and the header sort, as one object the grid paints through and the
// model's readers read through.
type gridView struct {
	src *gridSource
	// columns are the visible headers, so a reader can name a grid column.
	columns []string
	// allColumns are the columns before the chooser hid any: the chooser
	// itself lists them, so hiding a column cannot make it unreachable.
	allColumns []string
}

// gridView builds the view for one result under the current filter,
// transpose, column choice and header sort. It copies nothing: the rows it
// reads are the result's own.
func (m *model) gridView(res *resultView, state *ui.TableState) *gridView {
	if res == nil || len(res.Columns) == 0 {
		return nil
	}
	var columns []string
	var rows [][]string
	var indices []int
	var allColumns []string
	transposed := false
	switch {
	case m.filter != "":
		// The filter's view shows every column of the matching rows; the
		// column chooser applies to the unfiltered grid.
		columns, rows = res.Columns, m.filteredRows
		allColumns = columns
	default:
		columns, rows = res.Columns, res.Rows
		if m.transposed {
			// The transposed view reads the result column-major: its rows
			// are the source's columns and its columns the source's rows.
			// The headers are the source's column names down the side and
			// "Row N" across the top.
			transposed = true
			allColumns = res.Columns
			columns = transposedHeaders(len(res.Rows))
		} else {
			// The chooser lists the columns before any were hidden, so
			// hiding one cannot make it unreachable.
			allColumns = columns
			idx := m.visibleIndices(&resultView{Columns: columns, Rows: rows})
			if !identityIndices(idx, len(columns)) {
				indices = idx
				headers := make([]string, len(idx))
				for j, i := range idx {
					headers[j] = columns[i]
				}
				columns = headers
			}
		}
	}
	col, desc, sorted := state.Sort()
	g := newGridSource(rows, indices, col, desc, sorted)
	if transposed {
		g.transposed = true
		g.srcColumns = len(res.Columns)
		g.transposedNames = res.Columns
	}
	return &gridView{src: g, columns: columns, allColumns: allColumns}
}

// transposedHeaders names the columns of a transposed view: one per source
// row, plus the corner that names the source's columns.
func transposedHeaders(rows int) []string {
	out := make([]string, rows+1)
	out[0] = "列"
	for i := 1; i < len(out); i++ {
		out[i] = fmt.Sprintf(tr("行 %d"), i)
	}
	return out
}

// newGridSource builds the lazy source for one view: the column projection
// (nil when nothing is hidden) and the header sort's row order (nil when no
// sort is active, or the column is out of range).
func newGridSource(rows [][]string, indices []int, sortCol int, sortDesc, sorted bool) *gridSource {
	g := &gridSource{rows: rows, indices: indices}
	if sorted && sortCol >= 0 && (indices == nil || sortCol < len(indices)) {
		g.order = sortOrderBy(rows, indices, sortCol, sortDesc)
	}
	return g
}

// gridEmptyNote names the reason a view has no rows to show. The filter and
// the transpose both can, and the two read differently: one says nothing
// matched, the other says there was nothing to turn.
func gridEmptyNote(filtered bool) string {
	if filtered {
		return tr("没有匹配的行。")
	}
	return tr("转置后没有可显示的行。")
}

// identityIndices reports whether a projection keeps every column in order,
// in which case the view needs no index list at all.
func identityIndices(idx []int, n int) bool {
	if len(idx) != n {
		return false
	}
	for i, v := range idx {
		if v != i {
			return false
		}
	}
	return true
}

// Len is how many rows the view shows.
func (v *gridView) Len() int { return v.src.Len() }

// Cell reads one cell of the view.
func (v *gridView) Cell(row, column int) string { return v.src.Cell(row, column) }

// Row returns one view row's visible cells.
func (v *gridView) Row(row int) []string {
	out := make([]string, len(v.columns))
	for c := range out {
		out[c] = v.src.Cell(row, c)
	}
	return out
}

// columnName is the header at a grid column, or "" past the end.
func (v *gridView) columnName(column int) string {
	if column < 0 || column >= len(v.columns) {
		return ""
	}
	return v.columns[column]
}

// columnCount is how many columns the view shows.
func (v *gridView) columnCount() int { return len(v.columns) }

// materialize projects the whole view into string slices. Only the one-shot
// column fitting asks for it; the grid's own painting never does.
func (v *gridView) materialize() [][]string {
	out := make([][]string, v.Len())
	for r := range out {
		out[r] = v.Row(r)
	}
	return out
}
