package main

// app_io.go — export, import and transfer: their dialogs, the arming of
// their workers, and the import column mapping.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"encoding/json"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// exportCap is the row bound one export writes. It is separate from the
// grid's page size and from the grid's display cap: a file is not a screen,
// and a file that silently inherited the screen's bound dropped rows.
func (m *model) exportCap() int {
	return resolveExportCap(m.settings.ExportRowLimit)
}

// setExportCap persists a new export bound. A nonsense value is ignored
// rather than stored: a bound of zero would export nothing, which is worse
// than keeping the previous one.
func (m *model) setExportCap(n int) {
	if n <= 0 || n == m.settings.ExportRowLimit {
		return
	}
	m.settings.ExportRowLimit = n
	saveSettings(m.settings)
	m.requestRepaint()
}

// --- export ---

// openExport arms the export dialog for the current result.
func (m *model) openExport(kind string) {
	if m.result == nil || len(m.result.Rows) == 0 {
		m.toast.Show(tr("没有可导出的结果"), tr("先运行一条查询"), ui.ToastWarning)
		return
	}
	m.exportKind = kind
	m.exportPath = ""
	m.exportErr = ""
	// The warning is decided when the dialog opens, not after the file is
	// written: a user who is about to export a capped grid should learn that
	// before choosing a file name, not after.
	if m.result.Trunc {
		m.exportNote = gridTruncationWarning(rowCap)
	} else {
		m.exportNote = ""
	}
	m.exportOpen = true
}

// pickExportPath opens the native save dialog. The synchronous picker runs on
// the window thread (a picker is modal by nature); the write itself happens
// when the user confirms, still on the thread.
func (m *model) pickExportPath() {
	extension := exportExt(m.exportKind)
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            "导出结果",
		SuggestedName:    "result." + extension,
		DefaultExtension: extension,
	})
	if err != nil {
		if err != app.ErrUnsupported {
			m.exportErr = err.Error()
		}
		m.requestRepaint()
		return
	}
	if path == "" {
		return // cancelled
	}
	m.exportPath = path
	m.requestRepaint()
}

// doExport queues the export instead of writing it on the window thread.
// Serializing a hundred thousand rows takes long enough to freeze the UI, and
// a frozen window cannot cancel it. The queue runs the write off-thread, the
// panel shows the progress, and the grid's rowCap warning still applies.
func (m *model) doExport() {
	path := strings.TrimSpace(m.exportPath)
	if path == "" {
		m.exportErr = "先选择目标文件"
		m.requestRepaint()
		return
	}
	src := m.exportResult()
	if src == nil {
		m.exportErr = tr("没有可导出的结果")
		m.requestRepaint()
		return
	}
	// The task captures the result view as it is NOW: a later query in the
	// grid must not change what this file carries.
	m.exportQueue.add(m.exportKind, path, src, m.browseTable)
	m.exportOpen = false
	m.tasksOpen = true
	// The grid's rowCap is a display bound. A file written from a capped
	// grid carries that bound silently — the reader of the file cannot tell
	// a full export from a truncated one — so the export says it out loud.
	if m.result != nil && m.result.Trunc {
		m.exportNote = gridTruncationWarning(rowCap)
		m.toast.Show(tr("导出已截断"), m.exportNote, ui.ToastWarning)
		return
	}
	m.exportNote = ""
	m.toast.Show(tr("已导出"), path, ui.ToastSuccess)
}

// pickImportFile opens the native picker and previews the chosen file (CSV /
// XLSX / JSON / XML by extension): the header (first row) and the row count,
// so the dialog shows what will land before anything is written.
func (m *model) pickImportFile() {
	files, err := app.OpenFiles(app.OpenFileOptions{
		Title:   tr("选择数据文件"),
		Filters: []app.FileFilter{{Name: tr("数据文件"), Pattern: "*.csv;*.txt;*.xlsx;*.xlsm;*.json;*.xml"}, {Name: tr("所有文件"), Pattern: "*"}},
	})
	if err != nil || len(files) == 0 {
		return
	}
	m.importPath = files[0]
	m.importErr = ""
	rows, headers, err := parseImportFile(m.importPath, true)
	if err != nil {
		m.importErr = firstLine(err.Error())
		m.importCols, m.importRows = nil, 0
		m.requestRepaint()
		return
	}
	m.importCols = headers
	m.importRows = len(rows)
	m.importTargetCols = nil
	m.importMapSel = nil
	m.iTargetKey = importTargetKey{}
	m.syncImportMapSel()
	m.requestRepaint()
}

// armImport starts the import run. The dialog stays open with a spinner
// until the effect lands (adopt shows the toast and closes it).
func (m *model) armImport() {
	conn := m.activeConn()
	if conn == nil {
		m.importErr = "未连接"
		return
	}
	if m.importPath == "" {
		m.importErr = tr("先选择数据文件")
		return
	}
	m.importTable = strings.TrimSpace(m.importTable)
	if m.importTable == "" {
		m.importErr = "给目标表起个名字"
		return
	}
	m.importing = true
	m.importErr = ""
	m.gen++
	m.importProgress.reset(m.requestRepaint)
	mappingJSON, _ := json.Marshal(m.buildImportMapping())
	m.iKey = importKey{conn: conn, schema: m.browseSchemaOrDefault(), path: m.importPath, table: m.importTable, header: m.importHeader, gen: m.gen, mapping: string(mappingJSON)}
	m.requestRepaint()
}

// openTransfer seeds the transfer wizard from the currently browsed table.
func (m *model) openTransfer() {
	conn := m.activeConn()
	if conn == nil || m.browseTable == "" {
		m.toast.Show(tr("没有可传输的表"), tr("先在数据页签打开一张表"), ui.ToastWarning)
		return
	}
	m.xferSrcName = conn.Profile.Name
	m.xferDstConn = ""
	m.xferDstTable = m.browseTable
	m.xferErr = ""
	m.xferOpen = true
	m.requestRepaint()
}

// armTransfer validates the wizard and arms the transfer effect. Same-
// connection transfers are allowed (a table copy inside one database).
func (m *model) armTransfer() {
	if m.xferRunning {
		return
	}
	src := m.activeConn()
	if src == nil {
		m.xferErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	dst := m.conns[m.xferDstConn]
	if dst == nil {
		m.xferErr = tr("选择目标连接")
		m.requestRepaint()
		return
	}
	m.xferDstTable = strings.TrimSpace(m.xferDstTable)
	if m.xferDstTable == "" {
		m.xferErr = tr("给目标表起个名字")
		m.requestRepaint()
		return
	}
	m.gen++
	m.xferProgress.reset(m.requestRepaint)
	m.xferKey = xferKey{
		src: src, dst: dst,
		srcSchema: m.browseSchemaOrDefault(), srcTable: m.browseTable,
		dstTable: m.xferDstTable, limit: 10000, gen: m.gen,
	}
	m.xferRunning = true
	m.xferErr = ""
	m.requestRepaint()
}

// skipValue is the import mapping dropdown's "do not import this column"
// sentinel; it must not collide with a real column name.
const skipValue = "\x00skip"

// syncImportMapSel keeps the per-source dropdown values aligned with the
// parsed source columns; new columns default to name matching.
func (m *model) syncImportMapSel() {
	for len(m.importMapSel) < len(m.importCols) {
		m.importMapSel = append(m.importMapSel, "")
	}
	if len(m.importMapSel) > len(m.importCols) {
		m.importMapSel = m.importMapSel[:len(m.importCols)]
	}
}

// armImportTarget fetches the target table's columns for the mapping UI. The
// key changes with the table name, so editing the target re-fetches once the
// repaint lands.
func (m *model) armImportTarget() {
	conn := m.activeConn()
	table := strings.TrimSpace(m.importTable)
	if conn == nil || table == "" {
		// The target is gone or no connection is active: drop any columns
		// fetched for the previous target so the mapping UI cannot render a
		// mapping against the wrong table.
		if len(m.importTargetCols) > 0 || m.iTargetKey.gen > 0 {
			m.importTargetCols = nil
			m.importMapSel = nil
			m.iTargetKey = importTargetKey{}
		}
		return
	}
	schema := m.browseSchemaOrDefault()
	if m.iTargetKey.conn == conn && m.iTargetKey.schema == schema &&
		m.iTargetKey.table == table && m.iTargetKey.gen > 0 {
		return
	}
	m.iTargetKey = importTargetKey{conn: conn, schema: schema, table: table, gen: m.gen + 1}
	m.importTargetCols = nil
	m.importMapSel = nil // a different target invalidates the old per-column picks
	m.syncImportMapSel()
	m.requestRepaint()
}

// buildImportMapping turns the dialog's per-source selections into the
// explicit mapping consumed by transferRows. With no target columns (the
// table does not exist yet) it returns nil so the create-and-name-match path
// runs.
func (m *model) buildImportMapping() []int {
	if len(m.importTargetCols) == 0 {
		return nil
	}
	mapping := make([]int, len(m.importCols))
	for i := range m.importCols {
		sel := ""
		if i < len(m.importMapSel) {
			sel = m.importMapSel[i]
		}
		if sel == skipValue {
			mapping[i] = -1
			continue
		}
		if sel == "" {
			// Name matching, exactly like the default path.
			want := strings.ToLower(importColumnName(m.importCols[i], i))
			mapping[i] = -1
			for j, tc := range m.importTargetCols {
				if strings.ToLower(tc) == want {
					mapping[i] = j
					break
				}
			}
			continue
		}
		mapping[i] = -1
		for j, tc := range m.importTargetCols {
			if tc == sel {
				mapping[i] = j
				break
			}
		}
	}
	return mapping
}
