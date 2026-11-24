package main

// aiprivacy_ui.go — the first-use consent gate and the request audit panel.
//
// Both are visible surfaces for a privacy promise: consent asks before ANY
// metadata leaves the machine, and the audit shows exactly what was sent.

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// aiConsentDialog asks before the first request to a cloud provider. Nothing
// has been sent at this point — the pending key is not armed until Confirm.
func (m *model) aiConsentDialog(c ui.C) {
	if m.aiPending == nil {
		return
	}
	open := m.aiPending != nil
	ui.Modal(c, &open, tr("首次发送元数据确认"), func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, tr("此 AI 提供方将收到以下信息。请确认后再发送：")).FontSize(12)
			ui.Text(c, m.aiConsentText).FontSize(11).Mono()
			ui.Text(c, tr("不会发送表内数据。确认后本提供方不再重复询问；可在 AI 对话框中撤销。")).FontSize(10).Muted()
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				c.After(func() { m.aiDenySend() })
			}
			if ui.Button(c, tr("确认并发送")).Clicked() {
				c.After(func() { m.aiConfirmSend() })
			}
		})
	})
}

// aiAuditDialog shows the requests actually sent in this session. The prompt
// is printed verbatim — a paraphrase would defeat the point of an audit.
func (m *model) aiAuditDialog(c ui.C) {
	open := m.aiAuditOpen
	ui.Modal(c, &open, tr("AI 请求记录"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			entries := m.aiAudit.all()
			if len(entries) == 0 {
				ui.Text(c, tr("本次会话还没有发送请求。")).FontSize(12).Muted()
			} else {
				ui.Text(c, tr("仅保存在内存中，不写入磁盘。")).FontSize(10).Muted()
				ui.Scroll(c).FillWidth().Height(320).Children(func() {
					for i := range entries {
						entry := entries[i]
						ui.Column(c).FillWidth().Pad(6).Gap(2).Children(func() {
							ui.Text(c, aiAuditText(entry)).FontSize(10).Mono()
							if ui.Button(c, tr("复制此请求")).Ghost().XSmall().Clicked() {
								m.copyAIAudit(entry)
							}
						})
					}
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if ui.Button(c, tr("清空记录")).Ghost().Small().Clicked() {
				m.aiAudit.clear()
			}
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.aiAuditOpen = false
			}
		})
	})
}

// copyAIAudit puts one request's exact text on the clipboard.
func (m *model) copyAIAudit(entry aiAuditEntry) {
	if err := app.SetClipboardText(aiAuditText(entry)); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制请求"), "", ui.ToastSuccess)
	}
}
