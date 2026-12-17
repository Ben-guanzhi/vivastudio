package main

// exportcolumns.go — the export's column projection. The result grid can
// hide columns ("选择列"), and an export should be able to write exactly
// what the user is looking at. The projection produces a result view of the
// chosen columns and leaves the original untouched, so every serializer —
// CSV, JSON, SQL, Markdown, HTML, XML and XLSX — gets the same shape without
// knowing about hiding at all.

// projectResultColumns returns a copy of res containing only the columns at
// indices, in that order. A nil or empty indices means all columns. A row
// shorter than the column list reads as an empty cell, the same tolerance
// the grid's own source has.
func projectResultColumns(res *resultView, indices []int) *resultView {
	if res == nil {
		return nil
	}
	if len(indices) == 0 {
		return res // the caller wants everything; no copy needed
	}
	out := &resultView{
		Columns:  make([]string, 0, len(indices)),
		Rows:     make([][]string, len(res.Rows)),
		Affected: res.Affected,
		Trunc:    res.Trunc,
		Note:     res.Note,
		Elapsed:  res.Elapsed,
		TotalEst: res.TotalEst,
		Blobs:    map[int][]byte{},
		// The engine's own facts survive the projection: an export of the
		// visible columns still has to escape for the engine the data came from.
		Dialect:            res.Dialect,
		NoBackslashEscapes: res.NoBackslashEscapes,
	}
	for _, i := range indices {
		if i >= 0 && i < len(res.Columns) {
			out.Columns = append(out.Columns, res.Columns[i])
		}
	}
	for r, row := range res.Rows {
		cells := make([]string, len(out.Columns))
		for c, i := range indices {
			if i >= 0 && i < len(row) {
				cells[c] = row[i]
			}
		}
		out.Rows[r] = cells
		// BLOB bytes ride along under the projected column index.
		for c, i := range indices {
			if b, ok := res.Blobs[r*1000+i]; ok {
				out.Blobs[r*1000+c] = b
			}
		}
	}
	return out
}

// visibleColumnIndices is the projection from the grid's hidden-column set:
// every column the user has not hidden, in source order.
func (m *model) visibleColumnIndices(res *resultView) []int {
	if res == nil {
		return nil
	}
	out := make([]int, 0, len(res.Columns))
	for i, name := range res.Columns {
		if m.columnVisible(name, i) {
			out = append(out, i)
		}
	}
	return out
}

// exportResult is the view the exporters serialize: all columns by default,
// or just the grid's visible ones when the user asked for that.
func (m *model) exportResult() *resultView {
	if m == nil || m.result == nil {
		return nil
	}
	if !m.exportVisibleOnly {
		return m.result
	}
	return projectResultColumns(m.result, m.visibleColumnIndices(m.result))
}
