package main

// exporttasks_ui.go — the export queue's panel: what is queued, what is
// running, what finished, and a way to cancel.
//
// The panel is the point of the queue: without it, a background export is
// invisible, and the user either waits or clicks the button twice.

import (
	"github.com/vivaui/viva/ui"
)

// exportTasksDialog renders the queue.
func (m *model) exportTasksDialog(c ui.C) {
	ui.Modal(c, &m.exportTasksOpen, tr("导出任务"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			tasks := m.exportQueue.snapshot()
			if len(tasks) == 0 {
				ui.Text(c, tr("没有导出任务。")).FontSize(12).Muted()
				return
			}
			for i := range tasks {
				t := tasks[i]
				ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).Children(func() {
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
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("全部取消")).Outline().Small().Clicked() {
				c.After(func() { m.exportQueue.cancelAll() })
			}
			if ui.Button(c, tr("关闭")).Clicked() {
				m.exportTasksOpen = false
			}
		})
	})
}
