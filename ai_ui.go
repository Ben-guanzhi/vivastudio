package main

// ai_ui.go — the AI assistant's dialog: a question in, SQL out, into a new
// console for review. The endpoint and model are the user's own ollama; the
// dialog shows what the model was told (the catalog context) so nothing is
// a black box.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

// aiOpen seeds the dialog. The question survives a reopen only within the
// session: the assistant is a scratchpad, not a history.
func (m *model) aiOpen() {
	m.aiOpenDlg = true
	m.aiErr = ""
	m.requestRepaint()
}

// aiDialog renders the assistant: the question, the model row, the catalog
// context note, and the answer's path — preview, insert into the editor, or
// a new console.
func (m *model) aiDialog(c ui.C) {
	ui.Modal(c, &m.aiOpenDlg, tr("AI 助手"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			// The provider decides the protocol, the endpoint and whether a
			// key is needed at all. The default is the local runtime.
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("提供方")).FontSize(11).Bold().Width(60)
				names := aiProviderChoices()
				labels := make([]string, len(names))
				for i, k := range names {
					labels[i] = aiProviderLabel(k)
				}
				ui.Select(c, &m.settings.AIProvider, providerNames(names), func(s string) string {
					for i, k := range names {
						if string(k) == s {
							return labels[i]
						}
					}
					return s
				}).Grow(1)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("服务")).FontSize(11).Bold().Width(60)
				ui.TextField(c, &m.settings.AIURL, "", aiDefaultBaseURL(m.aiProviderKind())).Grow(1)
			})
			// The API key: only a cloud provider needs one, and it goes to
			// the OS secret store — never into settings.json.
			if aiProviderNeedsKey(m.aiProviderKind()) {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("API Key")).FontSize(11).Bold().Width(60)
					ui.TextField(c, &m.aiKeyInput, tr("存于系统凭据库，不写入配置文件"), "").Secure().Grow(1)
					if ui.Button(c, tr("保存")).Ghost().XSmall().Clicked() {
						if err := saveAIKey(m.aiKeyInput); err != nil {
							m.aiErr = tr("保存 API Key 失败：") + err.Error()
						} else {
							m.aiKeyInput = ""
							m.aiErr = ""
						}
					}
				})
				if loadAIKey() != "" {
					ui.Text(c, tr("已保存 API Key（显示为空即已设置）")).FontSize(10).Muted()
				}
			}
			models, modelErr := aiListModels(m.aiURL())
			if modelErr != nil || len(models) == 0 {
				ui.Text(c, tr("AI 服务不可达或没有已下载的模型（本地 ollama：ollama pull <模型>）。")).FontSize(10).Muted()
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("模型")).FontSize(11).Bold().Width(60)
					ui.TextField(c, &m.settings.AIModel, "", aiDefaultModel).Grow(1)
				})
			} else {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("模型")).FontSize(11).Bold().Width(60)
					ui.Select(c, &m.settings.AIModel, models, func(s string) string { return s }).Grow(1)
				})
			}
			if m.activeConn() != nil {
				ctx, cols := m.aiCatalogPreview()
				ui.Text(c, fmt.Sprintf(tr("上下文：%d 个 schema、%d 个已加载列。"), ctx, cols)).FontSize(10).Muted()
			}
			ui.Text(c, tr("用自然语言描述要查什么")).FontSize(11).Bold().Muted()
			ui.TextField(c, &m.aiQuestion, tr("例如：最近 10 条订单及其用户名"), "").Grow(1)
			if m.aiErr != "" {
				ui.Text(c, m.aiErr).FontSize(11).Color(c.Theme().Danger)
			}
			if m.aiBusy {
				ui.Spinner(c)
				ui.Text(c, tr("正在生成…")).FontSize(10).Muted()
			} else if m.aiSQL != "" {
				ui.Text(c, tr("生成结果（请核对后再执行）：")).FontSize(10).Muted()
				ui.Text(c, m.aiSQL).FontSize(12).Mono()
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, tr("生成 SQL")).Outline().Small().Disabled(m.aiBusy).Clicked() {
					m.aiRun()
				}
				if !m.aiBusy && m.aiSQL != "" {
					if ui.Button(c, tr("插入编辑器")).Ghost().Small().Clicked() {
						m.aiInsertIntoEditor()
					}
					if ui.Button(c, tr("送到控制台")).Small().Clicked() {
						m.aiToConsole()
					}
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.aiOpenDlg = false
			}
		})
	})
}

// aiRun generates synchronously on the window thread: the model runs on the
// user's own ollama, and the request carries a timeout, so waiting here is
// bounded and keeps the dialog's state simple.
func (m *model) aiRun() {
	question := strings.TrimSpace(m.aiQuestion)
	if question == "" {
		m.toast.Show(tr("先写问题"), "", ui.ToastWarning)
		return
	}
	schemaCtx, _ := m.aiCatalogPreview()
	m.aiBusy = true
	m.aiErr = ""
	m.requestRepaint()
	// The prompt differs per protocol: the local runtime takes one prompt
	// string, while the cloud providers take the instruction separately.
	prompt := aiPrompt(question, schemaCtx)
	if m.aiProviderKind() != aiProviderOllama {
		prompt = question + "\n\n" + schemaCtx
	}
	result, err := aiGenerateWith(context.Background(), m.aiProviderKind(),
		m.aiBaseURL(), m.aiModelName(), loadAIKey(), prompt, 120*time.Second)
	m.aiBusy = false
	if err != nil {
		m.aiErr = err.Error()
		m.requestRepaint()
		return
	}
	if result.SQL == "" {
		m.aiErr = tr("模型没有给出 SQL；看原文自行取用或换个问法。")
		m.aiSQL = ""
		m.requestRepaint()
		return
	}
	m.aiSQL = result.SQL
	m.aiErr = ""
	m.settings.AIProvider = string(m.aiProviderKind())
	m.settings.AIURL = m.aiBaseURL()
	saveSettings(m.settings)
	m.requestRepaint()
}

// aiInsertIntoEditor puts the generated SQL where the caret is.
func (m *model) aiInsertIntoEditor() {
	if m.aiSQL == "" || m.queryEditor == nil {
		return
	}
	m.queryEditor.Insert(m.aiSQL)
	m.requestRepaint()
}

// aiToConsole hands the generated SQL to a fresh console, the same hand-off
// every generator uses: the user reviews before running.
func (m *model) aiToConsole() {
	if m.aiSQL == "" {
		return
	}
	m.aiOpenDlg = false
	m.tab = tabQuery
	m.newConsole()
	m.activeConsole().Text = m.aiSQL
	m.setEditorText(m.aiSQL)
	m.requestRepaint()
}
