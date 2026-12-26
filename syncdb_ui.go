package main

// syncdb_ui.go — the whole-database sync wizard.
//
// The table-to-table transfer opens a dialog about one table. Syncing a
// database is a different shape: pick a target connection, tick the tables,
// watch a per-table report. The heavy lifting lives in syncdb.go; this file
// only declares state and widgets.
//
// The run happens on the transfer's worker convention (ui.EffectKeyed): the
// window keeps painting, and the Cancel button reaches the in-flight work.

import (
	"context"
	"fmt"
	"strings"

	"github.com/vivaui/viva/ui"
)

// openSyncWizard seeds the dialog from the live catalog. An unloaded catalog
// is a real case (a connection opened but never expanded), and the wizard says
// so instead of presenting an empty table list.
func (m *model) openSyncWizard(connName string) {
	if len(m.schemas) == 0 {
		m.toast.Show(tr("目录尚未加载"), tr("先在对象树展开该连接一次"), ui.ToastWarning)
		return
	}
	m.syncOpen = true
	m.syncErr = ""
	m.syncResult = syncOutcome{}
	m.syncSrcName = connName
	m.syncDstConn = ""
	for _, n := range m.connNames() {
		if n != connName {
			m.syncDstConn = n
			break
		}
	}
	m.syncSel = map[string]bool{}
	m.syncRows = 0
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			if !syncIsDataObject(t.Type) {
				continue
			}
			key := syncTableKey(s.Name, t.Name)
			m.syncSel[key] = true // tables are pre-ticked: syncing means "all"
			m.syncRows++
		}
	}
	m.requestRepaint()
}

// syncIsDataObject accepts tables and materialized views. A plain view has no
// rows of its own, and a synonym resolves elsewhere; copying either would put
// the user's data in a shape they did not ask for.
func syncIsDataObject(kind string) bool {
	switch strings.ToUpper(strings.TrimSpace(kind)) {
	case "", "TABLE", "BASE TABLE", "MATERIALIZED VIEW", "LOCAL TEMPORARY":
		return true
	}
	return false
}

// syncTableKey is the comparable identity of one catalog entry.
func syncTableKey(schema, table string) string { return schema + "\x00" + table }

// syncSelectionCount is how many tables are currently ticked.
func (m *model) syncSelectionCount() int {
	n := 0
	for _, on := range m.syncSel {
		if on {
			n++
		}
	}
	return n
}

// syncPlansForSelection turns the ticks into the plan the worker runs.
func (m *model) syncPlansForSelection() []syncPlan {
	var out []syncPlan
	for _, s := range m.schemas {
		for _, t := range s.Tables {
			if !syncIsDataObject(t.Type) {
				continue
			}
			if m.syncSel[syncTableKey(s.Name, t.Name)] {
				out = append(out, syncPlan{Schema: s.Name, Table: t.Name})
			}
		}
	}
	return out
}

// toggleAllSyncTables checks or unchecks every table in one action.
func (m *model) toggleAllSyncTables(on bool) {
	for key := range m.syncSel {
		m.syncSel[key] = on
	}
	m.requestRepaint()
}

// armSync validates the wizard and starts the run.
func (m *model) armSync() {
	if m.syncRunning {
		return
	}
	src := m.conns[m.syncSrcName]
	if src == nil {
		m.syncErr = tr("源连接未打开")
		m.requestRepaint()
		return
	}
	dst := m.conns[m.syncDstConn]
	if dst == nil {
		m.syncErr = tr("选择并连接一个目标")
		m.requestRepaint()
		return
	}
	if src == dst {
		m.syncErr = tr("源与目标是同一个连接")
		m.requestRepaint()
		return
	}
	if dst.readOnly {
		// The target refuses writes at the connection layer, so saying so now
		// beats a half-finished run.
		m.syncErr = tr("目标是只读连接，无法写入")
		m.requestRepaint()
		return
	}
	plans := m.syncPlansForSelection()
	if len(plans) == 0 {
		m.syncErr = tr("至少勾选一张表")
		m.requestRepaint()
		return
	}
	if !m.syncConfirmed {
		// A whole-database write deserves one explicit confirmation: it can
		// touch every table on the target.
		m.syncConfirmed = true
		m.syncErr = fmt.Sprintf(tr("将向 %s 同步 %d 张表（已存在的行按主键跳过）。再次点击确认执行。"),
			m.syncDstConn, len(plans))
		m.requestRepaint()
		return
	}
	m.syncConfirmed = false
	var names []string
	for _, p := range plans {
		names = append(names, syncTableKey(p.Schema, p.Table))
	}
	m.gen++
	m.syncProgress.reset(m.requestRepaint)
	m.syncKey = syncKey{src: src, dst: dst, tables: strings.Join(names, "\x01"), gen: m.gen}
	m.syncRunning = true
	m.syncErr = ""
	m.syncResult = syncOutcome{}
	m.requestRepaint()
}

// cancelSync stops an in-flight synchronization.
func (m *model) cancelSync() {
	if !m.syncRunning {
		return
	}
	m.syncState.Cancel()
	m.syncRunning = false
	// Zero the key so the next paint does not re-declare and restart the run.
	m.syncKey = syncKey{}
	m.syncErr = tr("已取消同步")
	m.requestRepaint()
}

// syncDialog renders the wizard.
func (m *model) syncDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.syncOpen, tr("整库同步"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("源")).FontSize(11).Muted().Width(80)
				ui.Text(c, m.syncSrcName).FontSize(12).Mono().Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("目标")).FontSize(11).Muted().Width(80)
				ui.Select(c, &m.syncDstConn, m.connNames(), func(s string) string { return s }).Grow(1)
			})
			ui.Text(c, tr("目标缺表时按源列的真实类型建表；已有主键的行跳过，所以重复执行会收敛而不是翻倍。")).FontSize(10).Muted()

			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf(tr("表（已选 %d / %d）"), m.syncSelectionCount(), m.syncRows)).
					FontSize(11).Bold().Muted().Grow(1)
				if ui.Button(c, tr("全选")).Ghost().XSmall().Clicked() {
					m.toggleAllSyncTables(true)
				}
				if ui.Button(c, tr("全不选")).Ghost().XSmall().Clicked() {
					m.toggleAllSyncTables(false)
				}
			})
			ui.Scroll(c).FillWidth().Height(200).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, s := range m.schemas {
						for _, t := range s.Tables {
							if !syncIsDataObject(t.Type) {
								continue
							}
							key := syncTableKey(s.Name, t.Name)
							on := m.syncSel[key]
							label := t.Name
							if s.Name != "" {
								label = s.Name + "." + t.Name
							}
							if ui.Checkbox(c, &on, label).Clicked() {
								m.syncSel[key] = on
							}
						}
					}
				})
			})

			if m.syncErr != "" {
				ui.Text(c, m.syncErr).FontSize(11).Color(theme.Danger)
			}
			if m.syncRunning {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在同步…")).FontSize(11).Muted()
				})
			} else if len(m.syncResult.Tables) > 0 {
				m.syncReport(c)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.syncOpen = false
			}
			if m.syncRunning {
				if ui.Button(c, tr("中止")).Destructive().Clicked() {
					c.After(func() { m.cancelSync() })
				}
			} else if ui.Button(c, tr("开始同步")).Clicked() {
				c.After(func() { m.armSync() })
			}
		})
	})
}

// syncReport lists one row per table so a partial run is visible in full.
func (m *model) syncReport(c ui.C) {
	theme := c.Theme()
	ui.Text(c, m.syncResult.Summary()).FontSize(11).Bold()
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		for i := range m.syncResult.Tables {
			r := m.syncResult.Tables[i]
			line := fmt.Sprintf("%s · %d 行 · 写入 %d · 跳过 %d",
				r.Table, r.Rows, r.Inserted, r.Skipped)
			switch {
			case r.Err != "":
				line += " · " + r.Err
			case r.Created:
				line += " · " + tr("已建表")
			}
			if r.TypeFallback {
				line += " · " + tr("类型已回退")
			}
			// A failed table is red, a good one muted: the report should show
			// the problems without the user reading every line.
			color := theme.MutedForeground
			if r.Err != "" {
				color = theme.Danger
			}
			ui.Text(c, line).FontSize(10).Mono().Color(color)
		}
	})
}

// syncLanding handles a finished run: report, refresh the target's catalog.
func (m *model) syncLanding(out syncOutcome, err error) {
	m.syncRunning = false
	m.syncResult = out
	if err != nil {
		m.syncErr = firstLine(err.Error())
		return
	}
	m.syncErr = ""
	m.toast.Show(tr("同步完成"), out.Summary(), ui.ToastSuccess)
	// New tables exist on the target: its catalog must be re-read or the tree
	// keeps showing a database that no longer matches reality.
	if m.activeKey == m.syncDstConn {
		m.startLoad()
	}
}

// syncKey names one synchronization run. The table list is joined into a
// comparable string because the effect machinery keys on the whole value.
type syncKey struct {
	src, dst *dbConn
	tables   string
	gen      int
}

// runSync performs the plan against live connections. It runs on the effect
// worker, so the window thread never touches the database.
func runSync(ctx context.Context, k syncKey) (syncOutcome, error) {
	var names []string
	if k.tables != "" {
		names = strings.Split(k.tables, "\x01")
	}
	plans := make([]syncPlan, 0, len(names))
	for _, n := range names {
		parts := strings.SplitN(n, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		plans = append(plans, syncPlan{Schema: parts[0], Table: parts[1]})
	}
	if len(plans) == 0 {
		return syncOutcome{}, fmt.Errorf("%s", tr("没有勾选任何表"))
	}
	return syncDatabase(ctx, k.src, k.dst, plans), nil
}
