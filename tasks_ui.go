package main

// tasks_ui.go — the unified background task panel: in-flight import, sync,
// transfer and multi-table export (with progress and cancel) plus the export
// queue. Replaces the export-only panel; every long-running worker is visible
// and cancellable from one place (TablePlus Notification Center pattern).
//
// Cancelling a task cancels only its own effect context and zeroes its key so
// the next paint does not re-declare and restart it. Connections stay open:
// a cancelled transfer rolls back its transaction and leaves sibling
// connections untouched.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// runningTask is one in-flight effect task as the panel renders it.
type runningTask struct {
	Label    string
	Progress string
	Cancel   func()
}

// progressText renders done/total when the total is known, otherwise just
// done: an unknown total is reported as such, never as zero.
func progressText(full, partial string, done, total int) string {
	if total > 0 {
		return fmt.Sprintf(full, done, total)
	}
	return fmt.Sprintf(partial, done)
}

// runningTasks snapshots the effect workers that are currently armed. Pure
// model state: the panel and tests read the same list.
func (m *model) runningTasks() []runningTask {
	var out []runningTask
	if m.importing {
		done, total := m.importProgress.snapshot()
		out = append(out, runningTask{
			Label:    tr("导入") + " · " + m.iKey.table,
			Progress: progressText(tr("导入中（%d/%d 行）"), tr("导入中（%d 行）"), done, total),
			Cancel:   m.cancelImport,
		})
	}
	if m.syncRunning {
		done, _ := m.syncProgress.snapshot()
		src := m.syncSrcName
		if src == "" && m.syncKey.src != nil {
			src = m.syncKey.src.Profile.Name
		}
		out = append(out, runningTask{
			Label:    tr("同步") + " · " + src + " → " + m.syncDstConn,
			Progress: fmt.Sprintf(tr("同步中（%d 行）"), done),
			Cancel:   m.cancelSync,
		})
	}
	if m.xferRunning {
		done, total := m.xferProgress.snapshot()
		srcTable := m.xferKey.srcTable
		if srcTable == "" {
			srcTable = m.browseTable
		}
		out = append(out, runningTask{
			Label:    tr("传输") + " · " + srcTable + " → " + m.xferDstConn + "." + m.xferDstTable,
			Progress: progressText(tr("传输中（%d/%d 行）"), tr("传输中（%d 行）"), done, total),
			Cancel:   m.cancelTransfer,
		})
	}
	if m.multiRunning {
		done, total := m.multiProgress.snapshot()
		out = append(out, runningTask{
			Label:    tr("多表导出") + " · " + m.multiDir,
			Progress: progressText(tr("导出中（%d/%d 张表）"), tr("导出中（%d 张表）"), done, total),
			Cancel:   m.cancelMultiExport,
		})
	}
	return out
}

// cancelImport stops the in-flight CSV import and forgets its key so the next
// paint does not restart it. The connection is not closed.
func (m *model) cancelImport() {
	if !m.importing {
		return
	}
	m.imp.Cancel()
	m.importing = false
	m.iKey = importKey{}
	m.importErr = tr("已取消导入")
	m.requestRepaint()
}

// cancelTransfer stops the in-flight table-to-table transfer; the target's
// transaction is rolled back by the worker, the connections stay open.
func (m *model) cancelTransfer() {
	if !m.xferRunning {
		return
	}
	m.xfer.Cancel()
	m.xferRunning = false
	m.xferKey = xferKey{}
	m.xferErr = tr("已取消传输")
	m.requestRepaint()
}

// cancelMultiExport stops the multi-table export; no half-written file is
// left behind because each file is written through its own temp-then-rename
// in the serializer path.
func (m *model) cancelMultiExport() {
	if !m.multiRunning {
		return
	}
	m.multi.Cancel()
	m.multiRunning = false
	m.multiKey = multiExportKey{}
	m.multiErr = tr("已取消导出")
	m.requestRepaint()
}

// cancelAllTasks cancels the export queue and every running effect task.
func (m *model) cancelAllTasks() {
	m.exportQueue.cancelAll()
	m.cancelImport()
	m.cancelSync()
	m.cancelTransfer()
	m.cancelMultiExport()
	m.requestRepaint()
}

// tasksDialog renders the unified background task panel.
func (m *model) tasksDialog(c ui.C) {
	ui.Modal(c, &m.tasksOpen, tr("后台任务"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			running := m.runningTasks()
			exports := m.exportQueue.snapshot()
			if len(running) == 0 && len(exports) == 0 {
				ui.Text(c, tr("没有后台任务。")).FontSize(12).Muted()
				return
			}
			if len(running) > 0 {
				ui.Text(c, tr("进行中")).FontSize(11).Bold().Muted()
				for i := range running {
					t := running[i]
					ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, t.Label).FontSize(11).Mono()
							ui.Text(c, t.Progress).FontSize(10).Muted()
						})
						if ui.Button(c, tr("取消")).Ghost().XSmall().Clicked() {
							cancel := t.Cancel
							c.After(func() { cancel() })
						}
					})
				}
			}
			if len(exports) > 0 {
				ui.Text(c, tr("导出队列")).FontSize(11).Bold().Muted()
				for i := range exports {
					t := exports[i]
					ui.Row(c.KeyInt(1000 + i)).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, exportTaskLabel(t)).FontSize(11).Mono()
							ui.Text(c, exportTaskProgress(t)).FontSize(10).Muted()
						})
						if t.State == exportQueued || t.State == exportRunning {
							if ui.Button(c, tr("取消")).Ghost().XSmall().Clicked() {
								c.After(func() { m.exportQueue.cancelTask(t.ID) })
							}
						}
					})
				}
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("全部取消")).Outline().Small().Clicked() {
				c.After(func() { m.cancelAllTasks() })
			}
			if ui.Button(c, tr("关闭")).Clicked() {
				m.tasksOpen = false
			}
		})
	})
}
