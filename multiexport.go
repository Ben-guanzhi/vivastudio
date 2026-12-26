package main

// multiexport.go — the multi-table export wizard: pick several catalog tables,
// one format and an output directory; write one file per table. All database
// reads and file writes happen on the effect worker, never on the window thread.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
)

// multiTableKey builds the selection key for one catalog table.
func multiTableKey(schema, table string) string { return schema + "\x00" + table }

// openMultiExport seeds the wizard from the loaded catalog and opens it.
func (m *model) openMultiExport() {
	if len(m.schemas) == 0 {
		m.toast.Show(tr("没有可导出的表"), tr("先连接并加载目录"), ui.ToastWarning)
		return
	}
	m.multiSel = map[string]bool{}
	m.multiKind = "csv"
	m.multiErr = ""
	m.multiDone = ""
	m.multiOpen = true
}

// multiTableList flattens the catalog into (schema, table) pairs for the wizard.
func (m *model) multiTableList() [][2]string {
	var out [][2]string
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			if t.Type == "view" || t.Type == "materialized_view" {
				continue // the wizard exports tables, not views
			}
			out = append(out, [2]string{s.Name, t.Name})
		}
	}
	return out
}

// toggleMultiTable flips one table's selection.
func (m *model) toggleMultiTable(schema, table string) {
	key := multiTableKey(schema, table)
	if m.multiSel == nil {
		m.multiSel = map[string]bool{}
	}
	m.multiSel[key] = !m.multiSel[key]
}

// armMultiExport validates the wizard and arms the export effect.
func (m *model) armMultiExport() {
	if m.multiRunning {
		return
	}
	dir := strings.TrimSpace(m.multiDir)
	if dir == "" {
		m.multiErr = tr("先选择导出目录")
		m.requestRepaint()
		return
	}
	var tables []string
	for key, on := range m.multiSel {
		if on {
			tables = append(tables, key)
		}
	}
	if len(tables) == 0 {
		m.multiErr = tr("至少选一张表")
		m.requestRepaint()
		return
	}
	conn := m.activeConn()
	if conn == nil {
		m.multiErr = tr("没有活动连接")
		m.requestRepaint()
		return
	}
	m.gen++
	m.multiProgress.reset(m.requestRepaint)
	m.multiKey = multiExportKey{conn: conn, tables: strings.Join(tables, "\x01"), kind: m.multiKind, dir: dir,
		limit: resolveExportCap(m.settings.ExportRowLimit), gen: m.gen}
	m.multiRunning = true
	m.multiErr = ""
	m.multiDropped = nil
	m.requestRepaint()
}

// runMultiExport reads each selected table to the export's own row bound and
// writes one file per table. The worker owns both the reads and the writes.
//
// The read is the paged one, not the grid's first page: a file that quietly
// carried the grid's display cap would drop rows the user asked for, and the
// only evidence would be a short file.
func runMultiExport(ctx context.Context, k multiExportKey) (multiExportOutcome, string) {
	var o multiExportOutcome
	if err := os.MkdirAll(k.dir, 0o700); err != nil {
		return o, tr("无法创建目录：") + err.Error()
	}
	cap := resolveExportCap(k.limit)
	keys := strings.Split(k.tables, "\x01")
	planned := 0
	for _, key := range keys {
		if key != "" {
			planned++
		}
	}
	setProgressTotal(ctx, planned)
	for _, key := range keys {
		if ctx.Err() != nil {
			if o.Err == "" {
				o.Err = ctx.Err().Error()
			}
			break
		}
		if key == "" {
			continue
		}
		schema, table, _ := strings.Cut(key, "\x00")
		rows, headers, pages, err := k.conn.readTableRowsView(ctx, schema, table, cap, true)
		if err != nil {
			if o.Err == "" {
				o.Err = table + "：" + firstLine(err.Error())
			}
			continue
		}
		res := &resultView{Columns: headers, Rows: rows}
		// The engine's facts and the BLOB bytes ride the combined view: pages
		// arrive with per-page row indices, so each page's keys shift to its
		// position in the flattened result (the key is row*1000+column).
		if len(pages) > 0 {
			res.Dialect = pages[0].Dialect
			res.NoBackslashEscapes = pages[0].NoBackslashEscapes
		}
		offset := 0
		for _, p := range pages {
			for key, b := range p.Blobs {
				if res.Blobs == nil {
					res.Blobs = map[int][]byte{}
				}
				res.Blobs[(key/1000+offset)*1000+key%1000] = b
			}
			offset += len(p.Rows)
		}
		name := multiExportName(k.kind, schema, table)
		path := filepath.Join(k.dir, name)
		data, err := renderExport(k.kind, res, table)
		if err != nil {
			if o.Err == "" {
				o.Err = table + "：" + err.Error()
			}
			continue
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			if o.Err == "" {
				o.Err = table + "：" + err.Error()
			}
			continue
		}
		o.Files++
		// A read that landed exactly on the bound may have more behind it:
		// the table is named so the wizard says so rather than shrugging.
		if len(rows) >= cap {
			o.Dropped = append(o.Dropped, table)
		}
		addProgress(ctx, 1)
	}
	if o.Files == 0 && o.Err == "" {
		o.Err = tr("没有写出任何文件")
	}
	return o, ""
}

// renderExport dispatches one result through the chosen format.
func renderExport(kind string, res *resultView, table string) ([]byte, error) {
	switch kind {
	case "json":
		return jsonOf(res), nil
	case "sql":
		return sqlOf(res, table), nil
	case "md":
		return markdownOf(res), nil
	case "html":
		return htmlOf(res), nil
	case "xml":
		return xmlOf(res), nil
	case "xlsx":
		return xlsxOf(res)
	default:
		return csvOf(res), nil
	}
}

// multiExportKinds is the format choices in the wizard.
func multiExportKinds() []string {
	return []string{"csv", "json", "sql", "md", "html", "xml", "xlsx"}
}

// multiExportLabel names a format in the wizard's Select.
func multiExportLabel(kind string) string {
	return strings.ToUpper(exportExt(kind))
}

// multiExportCountText is the wizard's selection summary.
func multiExportCountText(m *model) string {
	n := 0
	for _, on := range m.multiSel {
		if on {
			n++
		}
	}
	return fmt.Sprintf(tr("已选 %d 张表"), n)
}

// multiExportDialog is the wizard modal.
func (m *model) multiExportDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.multiOpen, tr("多表导出向导"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, multiExportCountText(m)).FontSize(12).Bold()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("格式")).FontSize(11).Muted()
				ui.Select(c, &m.multiKind, multiExportKinds(), multiExportLabel).Width(120)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目录")).FontSize(11).Muted()
				ui.TextField(c, &m.multiDir, tr("导出目录"), "C:\\exports").Grow(1)
			})
			ui.Text(c, tr("选择要导出的表：")).FontSize(11).Muted()
			ui.Scroll(c).Height(260).FillWidth().Gap(2).Children(func() {
				for _, pair := range m.multiTableList() {
					schema, table := pair[0], pair[1]
					key := multiTableKey(schema, table)
					label := table
					if schema != "" {
						label = schema + "." + table
					}
					mark := "☐"
					if m.multiSel[key] {
						mark = "☑"
					}
					if ui.Button(c, mark+" "+label).Ghost().Small().Clicked() {
						m.toggleMultiTable(schema, table)
					}
				}
			})
			if m.multiErr != "" {
				ui.Text(c, m.multiErr).FontSize(12).Color(theme.Danger)
			}
			if m.multiDone != "" {
				ui.Text(c, m.multiDone).FontSize(11).Color(theme.Success)
			}
			// A table that hit the bound is named, not left for the reader
			// of the file to discover.
			if len(m.multiDropped) > 0 {
				ui.Text(c, tr("达到导出上限的表：")+strings.Join(m.multiDropped, ", ")).FontSize(11).Color(theme.Accent)
			}
			ui.Text(c, exportCapChoicesText(m.exportCap())).FontSize(10).Muted()
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.multiOpen = false
			}
			if m.multiRunning {
				ui.Spinner(c)
			} else if ui.Button(c, tr("导出")).Clicked() {
				c.After(func() { m.armMultiExport() })
			}
		})
	})
}
