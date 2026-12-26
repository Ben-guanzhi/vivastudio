package main

// app_browse.go — browsing a table: paging (including the keyset cursor
// snapshot for the next page), page size, column visibility, catalog lookups.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"context"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

const browsePageSize = 200

type afterValue struct {
	Kind  int64
	I     int64
	F     float64
	S     string
	T     int64 // unix nano
	IsNul bool
}

// browseTitle returns the data pane's heading (cached; the pane renders it
// every frame while the tab is visible).
func (m *model) browseTitle() string { return m.browseTitleCache }

// --- keyset paging ----------------------------------------------------------

// captureAfter snapshots the last row's sort-column value for the next page's
// keyset cursor. Called when a browse result lands.
func (m *model) captureAfter(res *resultView) {
	m.browseAfter = nil
	if res == nil || len(res.Rows) == 0 || m.browseSort == nil {
		return
	}
	col := -1
	for i, name := range res.Columns {
		if strings.EqualFold(name, m.browseSort.Col) {
			col = i
			break
		}
	}
	if col < 0 {
		return
	}
	last := res.Rows[len(res.Rows)-1]
	if col >= len(last) {
		return
	}
	text := last[col]
	switch {
	case text == NULLMark:
		m.browseAfter = []afterValue{{Kind: 4}}
	case isNumericText(text):
		if v, err := strconv.ParseInt(text, 10, 64); err == nil {
			m.browseAfter = []afterValue{{Kind: 1, I: v}}
		} else if f, err := strconv.ParseFloat(text, 64); err == nil {
			m.browseAfter = []afterValue{{Kind: 2, F: f}}
		}
	default:
		m.browseAfter = []afterValue{{Kind: 3, S: text}}
	}
}

// decodeAfter converts the stored cursor into kernel values.
func decodeAfter(stored []afterValue) []dbcore.Value {
	if len(stored) == 0 {
		return nil
	}
	out := make([]dbcore.Value, 0, len(stored))
	for _, a := range stored {
		switch a.Kind {
		case 1:
			out = append(out, dbcore.Value{Kind: dbcore.ValInt, I: a.I})
		case 2:
			out = append(out, dbcore.Value{Kind: dbcore.ValFloat, F: a.F})
		case 3:
			out = append(out, dbcore.Value{Kind: dbcore.ValText, S: a.S})
		case 4:
			out = append(out, dbcore.Value{Kind: dbcore.ValNull})
		}
	}
	return out
}

// reopenLastTable switches to the connection named and re-opens the table it
// last had browsed (the context menu's 打开数据: two clicks instead of
// connect, find the table, click it). The last table lives per profile.
func (m *model) reopenLastTable(profile string) {
	last, ok := m.lastBrowse[profile]
	m.connectSaved(profile)
	if ok && last.table != "" {
		m.gen++
		m.pendingOpen = last
	}
}

// noteBrowse remembers the table a connection last browsed (the adopt pass
// calls it when a browse lands).
func (m *model) noteBrowse(schema, table string) {
	if m.activeKey == "" || table == "" {
		return
	}
	if m.lastBrowse == nil {
		m.lastBrowse = map[string]lastTable{}
	}
	m.lastBrowse[m.activeKey] = lastTable{schema: schema, table: table}
}

// lastTable is a connection's most recently browsed table.
type lastTable struct {
	schema string
	table  string
}

// primaryKeyOf reads a table's primary-key column names through the kernel
// catalog; a table without one answers nil (the diff falls back to whole-row
// keys).
func primaryKeyOf(ctx context.Context, conn *dbConn, schema, table string) []string {
	cols, ok := conn.tableColumns(ctx, schema, table)
	if !ok {
		return nil
	}
	var pks []string
	for _, c := range cols {
		if c.IsPrimaryKey {
			pks = append(pks, c.Name)
		}
	}
	return pks
}

// catalogNames flattens the loaded catalog into qualified candidate names:
// "table" when the schema is the connection's single/default one, otherwise
// "schema.table" — the qualified form is what SQL accepts everywhere.
func (m *model) catalogNames() []string {
	var out []string
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			if len(m.schemas) == 1 {
				out = append(out, t.Name)
			} else {
				out = append(out, s.Name+"."+t.Name)
			}
		}
	}
	return out
}

// catalogColumns flattens the loaded catalog's columns (the tables the
// navigator has expanded carry them): the alias-aware completion's source.
func (m *model) catalogColumns() []columnInfoLite {
	var out []columnInfoLite
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			for _, c := range t.Columns {
				out = append(out, columnInfoLite{
					Name:    c.Name,
					Table:   t.Name,
					Type:    c.Type,
					Comment: c.Comment,
				})
			}
		}
	}
	return out
}

// openTable switches to the data tab and reads its first page. A new table
// invalidates the keyset cursor: the stored After value belongs to the
// previous table's sort column, and feeding it to the new table's WHERE
// would silently filter rows that never existed there.
func (m *model) openTable(schema, table string) {
	m.tab = tabData
	m.browseSort = nil
	m.browseAfter = nil
	m.startBrowse(schema, table, 1)
	// The structure pane loads on first visit of the table.
	m.tabDetailTable = table
	m.startDetail(schema, table)
}

// pageSizeOptions is the rows-per-page choices (DBeaver's page-size list).
func (m *model) pageSizeOptions() []string {
	return []string{"50", "100", "200", "500", "1000"}
}

// pageSize is the data tab's rows per page, from settings with a sane floor
// and cap (DBeaver's configurable page size).
func (m *model) pageSize() int {
	n := m.settings.PageSize
	if n <= 0 {
		return browsePageSize
	}
	if n > 2000 {
		return 2000
	}
	return n
}

// setPageSize persists a new page size and reloads the open table's page 1
// (a different page size invalidates the current offset/keyset).
func (m *model) setPageSize(n int) {
	if n <= 0 || n > 2000 || n == m.settings.PageSize {
		return
	}
	m.settings.PageSize = n
	saveSettings(m.settings)
	if m.browseTable != "" {
		m.browsing = false
		m.startBrowse(m.browseSchema, m.browseTable, 1)
	}
	m.requestRepaint()
}

func (m *model) startBrowse(schema, table string, page int) {
	conn := m.activeConn()
	if conn == nil || m.browsing {
		return
	}
	if page < 1 {
		page = 1
	}
	// A jump to page 1 (sort change, new table, manual restart) also
	// invalidates the cursor: it belongs to the previous page's last row.
	if page == 1 {
		m.browseAfter = nil
	}
	m.gen++
	k := browseKey{conn: conn, schema: schema, table: table, page: page, pageSize: m.pageSize(), gen: m.gen}
	if m.browseSort != nil {
		k.sortCol, k.sortDesc = m.browseSort.Col, m.browseSort.Desc
	}
	if m.browseColFilter != "" {
		k.filterCol, k.filterValue = m.browseColFilter, m.browseColValue
	}
	m.bKey = k
	m.browsePage = page
	m.browseSchema, m.browseTable = schema, table
	m.browsing = true
	m.browseErr = ""
	m.requestRepaint()
}

func (m *model) startDetail(schema, table string) {
	conn := m.activeConn()
	if conn == nil || m.detailLoading {
		return
	}
	m.gen++
	m.dKey = detailKey{conn: conn, schema: schema, table: table, gen: m.gen}
	m.detailTable = table
	m.detailLoading = true
	m.detailErr = ""
	m.requestRepaint()
}

// toggleTableColumns opens or closes a table's column branch in the navigator.
// Opening fires the lazy column fetch unless the columns are already known;
// the rows re-derive when the fetch lands (adopt) — and immediately when the
// columns were cached, so a re-open paints at once.
func (m *model) toggleTableColumns(schema, table string) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	needLoad := m.tree.toggleTable(schema, table)
	if needLoad {
		// Already fetched? The catalog node keeps them across toggles.
		for _, s := range m.schemas {
			if s.Name != schema {
				continue
			}
			for _, tb := range s.Tables {
				if tb.Name == table && tb.Columns != nil {
					m.tree.rebuild(m.schemas, m.catalogVersion)
					m.requestRepaint()
					return
				}
			}
		}
		if m.colsLoading {
			return
		}
		m.gen++
		m.cKey = colsKey{conn: conn, schema: schema, table: table, gen: m.gen}
		m.colsLoading = true
	}
	m.tree.rebuild(m.schemas, m.catalogVersion)
	m.requestRepaint()
}

// loadSchemaExtra arms the schema's extra-metadata fetch (sequences,
// routines) when the schema is expanding for the first time. An engine that
// answered ErrNotSupported lands with ExtraLoaded and is never asked again.
func (m *model) loadSchemaExtra(schema string) {
	conn := m.activeConn()
	if conn == nil || schema == "" {
		return
	}
	for _, s := range m.schemas {
		if s.Name == schema && s.ExtraLoaded {
			return // asked once; the answer (possibly "none") stands
		}
	}
	m.gen++
	m.mKey = metaKey{conn: conn, schema: schema, gen: m.gen}
}

// sortByColumn opens a table's data ordered by one of its columns (a column
// press in the navigator: DBeaver's "order by this attribute").
func (m *model) sortByColumn(schema, table, col string) {
	if m.activeConn() == nil {
		return
	}
	m.browseSort = &dbSort{Col: col}
	m.openTable(schema, table)
}

// browsePKColumns returns the primary-key column names of the browsed table
// (catalog order), or nil when the table has none the tree knows of.
func (m *model) browsePKColumns() []string {
	cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable)
	if !ok {
		return nil
	}
	var pks []string
	for _, c := range cols {
		if c.IsPrimaryKey {
			pks = append(pks, c.Name)
		}
	}
	return pks
}

// browsePKColumnTypes returns the primary-key COLUMNS (name + declared type),
// so a bound DELETE/UPDATE keys on the real type — a numeric PK binds a
// number, a text PK binds text. The old builders forced "int" for every key,
// which mis-bound a text primary key.
func (m *model) browsePKColumnTypes() []dbcore.ColumnInfo {
	cols, ok := m.tableColumnsOf(m.browseSchema, m.browseTable)
	if !ok {
		return nil
	}
	var pks []dbcore.ColumnInfo
	for _, c := range cols {
		if c.IsPrimaryKey {
			pks = append(pks, c)
		}
	}
	return pks
}

// generateInsertsFromBrowse writes the browsed page's rows as a full INSERT
// script into a new console (the tree's 生成全部 INSERT): sqlOf serializes
// what the data tab holds — the current page, NULLs as NULL, quotes doubled.
// An empty browse asks for the table first.
func (m *model) generateInsertsFromBrowse(schema, table string) {
	if m.activeConn() == nil {
		return
	}
	if m.browseTable != table || m.browseData == nil || len(m.browseData.Rows) == 0 {
		m.toast.Show(tr("数据未加载"), tr("先在数据页签打开这张表（点目录里的表），再生成含数据的 INSERT"), ui.ToastWarning)
		return
	}
	script := string(sqlOf(m.browseData, table))
	m.tab = tabQuery
	m.newConsole()
	m.activeConsole().Text = script
	m.setEditorText(script)
	m.requestRepaint()
}
