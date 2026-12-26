package main

// app_datatools.go — data tools over a table: search, data compare, batch
// edit, and the object / routine / package / enum source viewers.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// startSearch arms the full-text search across all loaded catalog tables that
// have text columns. Only tables expanded in the navigator carry columns; the
// status line says so when the catalog has none loaded.
func (m *model) startSearch() {
	conn := m.activeConn()
	if conn == nil || m.searchRunning {
		return
	}
	term := strings.TrimSpace(m.searchTerm)
	if term == "" {
		m.searchErr = "先输入要搜索的文本"
		m.requestRepaint()
		return
	}
	cols := searchableColumns(m.schemas)
	var packed []string
	for key, cc := range cols {
		if len(cc) == 0 {
			continue
		}
		parts := strings.Split(key, "\x00")
		schema, table := "", key
		if len(parts) == 2 {
			schema, table = parts[0], parts[1]
		}
		var names []string
		for _, c := range cc {
			names = append(names, c.Name)
		}
		packed = append(packed, schema+"\x00"+table+"\x00"+strings.Join(names, ","))
	}
	if len(packed) == 0 {
		m.searchErr = "没有可搜索的列：请先在对象树里展开表以加载列"
		m.requestRepaint()
		return
	}
	m.gen++
	m.searchKey = searchKey{conn: conn, term: term, tables: strings.Join(packed, "\x01"), gen: m.gen}
	m.searchRunning = true
	m.searchErr = ""
	m.tab = tabSearch
	m.requestRepaint()
}

// armDataCompare validates the data-diff form and arms the comparison effect.
func (m *model) armDataCompare() {
	if m.cmpRunning {
		return
	}
	left := m.activeConn()
	if left == nil {
		m.cmpErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	right := m.conns[m.cmpTargetConn]
	if right == nil {
		m.cmpErr = tr("选择对比目标连接")
		m.requestRepaint()
		return
	}
	table := strings.TrimSpace(m.cmpTable)
	if table == "" {
		table = m.browseTable
	}
	if table == "" {
		m.cmpErr = tr("先选择要对比的表")
		m.requestRepaint()
		return
	}
	m.gen++
	m.cmpKey = cmpKey{
		left: left, right: right,
		schema:     m.browseSchemaOrDefault(),
		leftTable:  table,
		rightTable: table,
		limit:      5000,
		gen:        m.gen,
	}
	m.cmpRunning = true
	m.cmpErr = ""
	m.requestRepaint()
}

// pickColumnFor opens the browse grid's column chooser for one cell action
// (Viva's Table reports row clicks only, so the column is asked explicitly).
func (m *model) pickColumnFor(action string) {
	if m.browseData == nil || len(m.browseData.Columns) == 0 {
		return
	}
	if action == "batch" {
		if n := len(m.selectedRows(&m.browseGrid, len(m.browseData.Rows))); n == 0 {
			m.toast.Show(tr("未选中行"), tr("先在网格里选中要编辑的行"), ui.ToastWarning)
			m.requestRepaint()
			return
		}
	}
	m.colPickFor = action
	m.colPickOpen = true
	m.requestRepaint()
}

// chooseColumn applies the picked column and dispatches the pending action.
func (m *model) chooseColumn(i int) {
	m.colPickOpen = false
	if m.browseData == nil || i < 0 || i >= len(m.browseData.Columns) {
		m.colPickFor = ""
		m.requestRepaint()
		return
	}
	m.editCol = i
	action := m.colPickFor
	m.colPickFor = ""
	switch action {
	case "edit":
		m.editCell()
	case "copy":
		if v, ok := m.browseCellValue(); ok {
			if err := app.SetClipboardText(v); err == nil {
				m.toast.Show(tr("已复制单元格"), firstLine(v), ui.ToastSuccess)
			}
		}
	case "filter":
		m.useBrowseCellInFilter()
	case "view":
		m.openCellViewer()
	case "batch":
		m.batchCol = m.browseData.Columns[i]
		m.batchOpen = true
	case "paste":
		// The column chooser set editCol to the paste anchor.
		m.pasteIntoGrid()
	}
	m.requestRepaint()
}

// openBatchEdit seeds the batch editor from the current selection.
func (m *model) openBatchEdit() {
	if m.browseData == nil || m.browseTable == "" {
		return
	}
	m.batchCount = len(m.selectedRows(&m.browseGrid, len(m.browseData.Rows)))
	if m.batchCount == 0 {
		m.toast.Show(tr("未选中行"), tr("先在网格里选中要编辑的行"), ui.ToastWarning)
		return
	}
	m.batchErr = ""
	m.batchValue = ""
	m.batchOpen = true
	m.requestRepaint()
}

// buildBatchStmts generates one PK-keyed UPDATE per selected row setting the
// chosen column to the dialog's value. The value and the key are BOUND
// parameters (铁律二), not literals: the NULL glyph binds NULL, a numeric
// column binds a number, everything else binds as text.
func (m *model) buildBatchStmts() ([]boundStmt, error) {
	pks := m.browsePKColumns()
	if len(pks) == 0 {
		return nil, errors.New(tr("批量编辑需要表有主键，且浏览列包含主键列"))
	}
	conn := m.activeConn()
	if conn == nil {
		return nil, errors.New("未连接")
	}
	dialect := conn.dialectName()
	idx := map[string]int{}
	for i, name := range m.browseData.Columns {
		idx[name] = i
	}
	colPos := make([]int, len(pks))
	for i, pk := range pks {
		p, ok := idx[pk]
		if !ok {
			return nil, fmt.Errorf(tr("浏览列不包含主键列 %s"), pk)
		}
		colPos[i] = p
	}
	rows := m.selectedRows(&m.browseGrid, len(m.browseData.Rows))
	if len(rows) == 0 {
		return nil, errors.New(tr("先选中要编辑的行"))
	}
	// The value's bound type follows the target column's declared type: a
	// numeric column binds a number, everything else text.
	colType := ""
	if cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable); ok {
		for _, c := range cols {
			if strings.EqualFold(c.Name, m.batchCol) {
				colType = c.Type
				break
			}
		}
	}
	// The key columns' types, so a numeric PK binds a number (the old builder
	// forced "int" for keys; the catalog type is the honest source).
	pkTypes := m.browsePKColumnTypes()
	var stmts []boundStmt
	for _, r := range rows {
		keyCells := make([]string, len(pks))
		for i := range pks {
			keyCells[i] = m.browseData.Rows[r][colPos[i]]
		}
		stmts = append(stmts, batchUpdateStmt(m.browseTable, m.batchCol, colType, pkTypes, keyCells, m.batchValue, dialect))
	}
	return stmts, nil
}

// submitBatchEdit validates the dialog and arms the batch effect.
func (m *model) submitBatchEdit() {
	if m.batchApplying {
		return
	}
	if strings.TrimSpace(m.batchCol) == "" {
		m.batchErr = tr("先选择目标列")
		m.requestRepaint()
		return
	}
	stmts, err := m.buildBatchStmts()
	if err != nil {
		m.batchErr = firstLine(err.Error())
		m.requestRepaint()
		return
	}
	conn := m.activeConn()
	if conn == nil {
		m.batchErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	m.gen++
	m.batchKey = batchKey{conn: conn, bound: encodeBound(stmts), gen: m.gen}
	m.batchApplying = true
	m.batchErr = ""
	m.requestRepaint()
}

// viewObjectSource arms the source fetch for one trigger/routine/view; the
// adopt pass writes the text into a new console when it lands.
func (m *model) viewObjectSource(kind, schema, name string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.gen++
	m.sKey = srcKey{conn: conn, kind: kind, schema: schema, name: name, gen: m.gen}
	m.requestRepaint()
}

// viewRoutineSource opens a routine's CREATE text in a new console.
func (m *model) viewRoutineSource(schema, name string) {
	m.viewObjectSource("routine", schema, name)
}

// viewPackageSource opens a package's spec and body in a new console. Both
// halves are rendered as their own CREATE statement; a package with one half
// answers that half.
func (m *model) viewPackageSource(schema, name string) {
	m.viewObjectSource("package", schema, name)
}

// viewEnumTypeSource opens an enum type's CREATE statement in a new console.
// The definition is composed from the type's labels: the kernel reports the
// labels in declaration order, and that is the whole type.
func (m *model) viewEnumTypeSource(schema, name string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	// The labels come from the catalog the tree already holds; a type that
	// is not there cannot be shown.
	for _, s := range m.schemas {
		if s.Name != schema {
			continue
		}
		for _, e := range s.EnumTypes {
			if !strings.EqualFold(e.Name, name) {
				continue
			}
			text := enumTypeDDL(schema, e)
			m.tab = tabQuery
			m.newConsole()
			m.activeConsole().Text = text
			m.setEditorText(text)
			m.requestRepaint()
			return
		}
	}
}
