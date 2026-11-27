package main

// ai_ui.go — the AI assistant's dialog: a question in, SQL out, into a new
// console for review. The endpoint and model are the user's own ollama; the
// dialog shows what the model was told (the catalog context) so nothing is
// a black box.

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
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
			// Global instructions ride EVERY request: naming rules, time
			// zone, soft-delete conventions, production constraints. DBX
			// and DBeaver PRO both expose this; session-scoped here.
			ui.Text(c, tr("全局指令（每次请求都会带上）")).FontSize(10).Bold().Muted()
			ui.TextArea(c, &m.aiInstructions, tr("例如：使用 snake_case；时间用 UTC；软删除用 deleted_at"), "").Height(56).Grow(1).FillWidth()
			if conn := m.activeConn(); conn != nil && conn.readOnly {
				ui.Text(c, tr("当前连接只读：生成时会自动要求模型只写读语句。")).FontSize(10).Muted()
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
			ui.TextField(c, &m.aiQuestion, tr("例如：@users 最近 10 条订单及其用户名"), "").Grow(1)
			// @table chips: clicking inserts an explicit reference. The
			// named tables are the ONLY metadata sent, so the question can
			// stay short ("@users count them") instead of listing a schema.
			if names := m.catalogNames(); len(names) > 0 {
				ui.Scroll(c).FillWidth().Height(28).Children(func() {
					ui.Row(c).Gap(4).Children(func() {
						ui.Text(c, tr("@ 引用表")).FontSize(10).Muted()
						// Cap the chips: a 500-table catalog would make the
						// strip unusable, and the full list is in the tree.
						for _, name := range names[:min(len(names), 20)] {
							name := name
							if ui.Button(c, "@"+name).Ghost().XSmall().Clicked() {
								m.aiQuestion = strings.TrimRight(m.aiQuestion, " ") + " @" + name + " "
								m.requestRepaint()
							}
						}
					})
				})
			}
			if bound := m.currentAITarget(); bound.Conn != "" || m.aiTarget.Conn != "" {
				ui.Text(c, tr("会话目标：")+m.aiTarget.Label()+tr("（发送问题时绑定）")).FontSize(10).Muted()
			}
			if len(m.aiLastRefs) > 0 {
				ui.Text(c, tr("上次引用：")+strings.Join(m.aiLastRefs, ", ")).FontSize(10).Muted()
			}
			// The conversation: each turn can be recalled into the question
			// box or have its SQL put in the result pane, so a follow-up can
			// refine an earlier answer instead of retyping it.
			if turns := m.aiHist.all(); len(turns) > 0 {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("本次会话")).FontSize(10).Bold().Muted()
					if total := m.aiTotalUsage.Text(); total != "" {
						ui.Text(c, tr("累计 ")+total).FontSize(10).Muted()
					}
				})
				ui.Scroll(c).Height(90).FillWidth().Children(func() {
					for i := range turns {
						index := i
						turn := turns[i]
						// Key the row by its position in the turn list: with
						// several identical ⑂ buttons, a fork on an earlier
						// turn would otherwise hit the wrong row after the
						// list changed (viva vet unkeyed-button).
						ui.Row(c.KeyInt(index)).Gap(4).Items(ui.Center).Children(func() {
							if ui.Button(c, aiTurnLabel(turn)).Ghost().XSmall().Clicked() {
								m.aiRecallTurn(turn)
							}
							// Forking at a turn keeps this thread and starts a
							// branch before it: a different line of
							// questioning without losing what worked.
							if ui.Button(c, "⑂").Ghost().XSmall().Tooltip(tr("从这一轮分叉")).Clicked() {
								c.After(func() { m.aiForkFromTurn(index) })
							}
						})
					}
				})
			}
			if m.aiErr != "" {
				ui.Text(c, m.aiErr).FontSize(11).Color(c.Theme().Danger)
			}
			if m.aiBusy {
				ui.Spinner(c)
				ui.Text(c, tr("正在生成…")).FontSize(10).Muted()
				if ui.Button(c, tr("取消")).Ghost().XSmall().Clicked() {
					m.aiCancel()
				}
			} else if m.aiSQL != "" {
				ui.Text(c, tr("生成结果（请核对后再执行）：")).FontSize(10).Muted()
				ui.Text(c, m.aiSQL).FontSize(12).Mono()
				// A fix answer offers the corrected statement directly: the
				// user asked for a repair, so the next gesture should be
				// "replace what failed", not copy-paste.
				if m.aiFixKind == aiFixStatement && m.aiFixSQL != "" {
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(c, tr("修复后的语句：")).FontSize(10).Muted()
						if ui.Button(c, tr("替换编辑器内容")).Outline().XSmall().Clicked() {
							m.setEditorText(m.aiFixSQL)
							m.aiOpenDlg = false
							m.requestRepaint()
						}
					})
				}
				// Token accounting, when the provider reported it: what the
				// last answer cost in tokens, cache hits included.
				if usage := m.aiLastUsage(); usage.Has() {
					ui.Text(c, usage.Text()).FontSize(10).Muted()
				}
				// The raw answer: models add prose around the statement; a
				// one-click copy lets the user take it as-is if the
				// extraction was too aggressive.
				if m.aiRaw != "" && m.aiRaw != m.aiSQL {
					ui.Text(c, tr("模型原文：")).FontSize(10).Muted()
					ui.Paragraph(c, m.aiRaw, 4).FontSize(10).Mono()
					if ui.Button(c, tr("复制原文")).Ghost().XSmall().Clicked() {
						m.copyAIRaw()
					}
				}
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if turns := m.aiHist.all(); len(turns) > 0 {
					if ui.Button(c, tr("重试")).Ghost().Small().Clicked() {
						m.aiRetry()
					}
					if ui.Button(c, tr("追问")).Ghost().Small().Clicked() {
						m.aiFollowUp()
					}
					if ui.Button(c, tr("清空会话")).Ghost().Small().Clicked() {
						m.aiHist.clear()
						m.requestRepaint()
					}
					if len(m.aiHistStack) > 0 {
						if ui.Button(c, tr("回到原会话")).Ghost().Small().Clicked() {
							m.aiBackToPreviousBranch()
						}
					}
				}
				if ui.Button(c, tr("生成 SQL")).Outline().Small().Disabled(m.aiBusy).Clicked() {
					m.aiRun()
				}
				if ui.Button(c, tr("请求记录")).Ghost().Small().Clicked() {
					m.aiAuditOpen = true
				}
				// Comparing runs the same question against several models and
				// shows the answers side by side (Navicat's cross-model view).
				if ui.Button(c, tr("跨模型对比")).Ghost().Small().Disabled(m.aiBusy).Clicked() {
					m.aiCompareFromForm()
				}
				if aiProviderNeedsKey(m.aiProviderKind()) && m.settings.AIConsent[string(m.aiProviderKind())] {
					if ui.Button(c, tr("撤销发送授权")).Ghost().Small().Clicked() {
						m.aiRevokeConsent(m.aiProviderKind())
					}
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

// currentAITarget reads the namespace the user is looking at now: the active
// connection and the schema of the first loaded schema node. A conversation
// records it when a question is sent, so a later switch cannot silently
// rewrite what that conversation was about.
func (m *model) currentAITarget() aiTarget {
	t := aiTarget{Conn: m.activeKey}
	for _, s := range m.schemas {
		if s.Name != "" {
			t.Schema = s.Name
			break
		}
	}
	return t
}

// aiRun arms the generation effect: the model runs off the window thread, so
// a cloud answer that takes tens of seconds leaves the UI responsive and the
// Cancel button usable. The key carries everything the request needs; a new
// generation bumps gen so an identical question still starts a fresh run.
func (m *model) aiRun() {
	question := strings.TrimSpace(m.aiQuestion)
	if question == "" {
		m.toast.Show(tr("先写问题"), "", ui.ToastWarning)
		return
	}
	// Explicit @mentions narrow the schema to the named tables: cheaper and
	// more accurate than asking the model to guess among the whole catalog.
	// Unresolved mentions are reported rather than silently widening scope.
	refs := resolveAIRefs(parseAIRefs(question), m.schemas)
	if unknown := unresolvedAIRefs(refs); len(unknown) > 0 {
		m.toast.Show(tr("未找到引用的表"), strings.Join(unknown, ", "), ui.ToastWarning)
	}
	schemaCtx, used := aiSchemaContextForRefs(m.schemas, 60, refs)
	m.aiLastRefs = used
	m.aiTarget = m.currentAITarget()
	// The prompt differs per protocol: the local runtime takes one prompt
	// string, while the cloud providers take the instruction separately.
	opts := aiPromptOptions{Instructions: m.aiInstructions}
	if conn := m.activeConn(); conn != nil {
		opts.ReadOnly = conn.readOnly
	}
	prompt := aiPromptWith(question, schemaCtx, opts)
	if m.aiProviderKind() != aiProviderOllama {
		prompt = question + "\n\n" + schemaCtx
		if opts.Instructions != "" {
			prompt = opts.Instructions + "\n\n" + prompt
		}
		if opts.ReadOnly {
			prompt = "READ-ONLY connection: answer with a read statement only.\n\n" + prompt
		}
	}
	m.aiGenSeq++
	key := aiGenKey{
		provider: m.aiProviderKind(),
		base:     m.aiBaseURL(),
		model:    m.aiModelName(),
		apiKey:   loadAIKey(),
		question: question,
		prompt:   prompt,
		gen:      m.aiGenSeq,
	}
	// First-use consent: a cloud provider is about to receive the schema.
	// DBeaver treats this as mandatory. Show exactly where it goes and which
	// tables are in scope, and send nothing until the user confirms.
	if aiConsentNeeded(key.provider, m.settings.AIConsent) {
		m.aiPending = &key
		m.aiConsentText = aiConsentSummary(key.provider, key.base,
			m.aiTarget.Label(), used)
		m.requestRepaint()
		return
	}
	m.aiArmGeneration(key)
	m.requestRepaint()
}

// aiArmGeneration records the request in the audit log and arms the effect.
// Both the direct path and the consent-confirmed path go through here, so a
// request can never be sent without appearing in the log.
func (m *model) aiArmGeneration(key aiGenKey) {
	m.aiAudit.add(aiAuditEntry{
		At:       time.Now(),
		Provider: key.provider,
		Base:     key.base,
		Model:    key.model,
		Target:   m.aiTarget.Label(),
		Refs:     append([]string(nil), m.aiLastRefs...),
		Prompt:   key.prompt,
	})
	m.aiGenKey = key
	m.aiBusy = true
	m.aiErr = ""
	m.aiSQL = ""
	m.aiRaw = ""
}

// aiConfirmSend grants this provider first-use consent and sends the pending
// request. The grant is remembered in settings (a boolean, no secret) so the
// user is asked once per provider, not once per question.
func (m *model) aiConfirmSend() {
	if m.aiPending == nil {
		return
	}
	key := *m.aiPending
	if m.settings.AIConsent == nil {
		m.settings.AIConsent = map[string]bool{}
	}
	m.settings.AIConsent[string(key.provider)] = true
	saveSettings(m.settings)
	m.aiPending = nil
	m.aiArmGeneration(key)
	m.requestRepaint()
}

// aiDenySend cancels a pending request without sending anything.
func (m *model) aiDenySend() {
	m.aiPending = nil
	m.aiErr = tr("已取消发送：未向 AI 服务传送任何内容")
	m.requestRepaint()
}

// aiRevokeConsent forgets a provider's grant, so the next generation asks
// again. Nothing is sent by revoking.
func (m *model) aiRevokeConsent(provider aiProviderKind) {
	if m.settings.AIConsent != nil {
		delete(m.settings.AIConsent, string(provider))
	}
	saveSettings(m.settings)
	m.requestRepaint()
}

// aiRecallTurn puts a past turn back into view: its question into the input
// and its SQL into the result pane, so it can be refined or copied again.
func (m *model) aiRecallTurn(t aiTurn) {
	m.aiQuestion = t.Question
	m.aiSQL = t.SQL
	m.aiRaw = t.Raw
	m.aiErr = t.Err
	m.requestRepaint()
}

// aiRetry re-asks the most recent question. It goes through aiRun, so the
// prompt, provider and cancellation path are identical to the first ask.
func (m *model) aiRetry() {
	if q := m.aiHist.lastQuestion(); q != "" {
		m.aiQuestion = q
		m.aiRun()
	}
}

// aiFollowUp seeds a follow-up with the last SQL that actually worked: the
// user can phrase "add a WHERE on that" and the previous statement is right
// there in the input for reference.
func (m *model) aiFollowUp() {
	sql := m.aiHist.lastSuccessfulSQL()
	if sql == "" {
		m.toast.Show(tr("没有可追问的结果"), "", ui.ToastWarning)
		return
	}
	m.aiQuestion = tr("基于以下 SQL 继续：\n") + sql + "\n\n"
	m.requestRepaint()
}

// aiCancel stops an in-flight generation. The framework's EffectState has a
// cancel that is driven by the page, but a user button needs to reach it too,
// hence the exported Cancel on the local framework.
func (m *model) aiCancel() {
	if !m.aiBusy {
		return
	}
	m.aiGen.Cancel()
	m.aiGenKey.gen = 0
	m.aiBusy = false
	m.aiErr = tr("已取消生成")
	m.requestRepaint()
}

// copyAIRaw puts the model's unextracted answer on the clipboard.
func (m *model) copyAIRaw() {
	if m.aiRaw == "" {
		return
	}
	if err := app.SetClipboardText(m.aiRaw); err != nil {
		m.toast.Show(tr("复制失败"), err.Error(), ui.ToastError)
	} else {
		m.toast.Show(tr("已复制原文"), "", ui.ToastSuccess)
	}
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
