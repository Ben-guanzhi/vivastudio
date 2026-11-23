package main

// findbar_ui.go — the editor's find/replace bar and the SQL template
// picker. Both act on the query editor's own text editor, so a replacement
// keeps the caret where it belongs and lands in the undo history as one unit.

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// openFind shows the find bar and seeds it with the current selection (so
// Ctrl+F on a selected word searches for that word).
func (m *model) openFind() {
	if m.queryEditor != nil {
		sel := m.queryEditor.Selection()
		if sel.End > sel.Start {
			m.findText = string([]rune(m.queryEditor.String())[sel.Start:sel.End])
		}
	}
	m.findOpen = true
	m.findMsg = ""
	m.requestRepaint()
}

// closeFind hides the find bar.
func (m *model) closeFind() {
	m.findOpen = false
	m.findMsg = ""
	m.requestRepaint()
}

// findMatches returns the editor's matches for the find bar's needle.
func (m *model) findMatches() []findMatch {
	if m.queryEditor == nil {
		return nil
	}
	return findAll(m.queryEditor.String(), m.findText, m.findIgnoreCase)
}

// findNext moves the caret to the next match after the current one and
// selects it, so the editor scrolls to it.
func (m *model) findNext() {
	if m.queryEditor == nil || m.findText == "" {
		return
	}
	matches := m.findMatches()
	if len(matches) == 0 {
		m.findMsg = tr("未找到")
		m.requestRepaint()
		return
	}
	// The caret of a selection is its END, but the match under it starts at
	// the selection's START: stepping forward from a selected match must
	// land on the next one.
	caret := m.queryEditor.Selection().Start
	next := matches[0]
	for _, mt := range matches {
		if mt.Start > caret {
			next = mt
			break
		}
	}
	m.queryEditor.SetSelection(text.Range{Start: next.Start, End: next.End})
	m.findMsg = findStatus(m.queryEditor.String(), m.findText, m.findIgnoreCase, next.Start)
	m.requestRepaint()
}

// findPrev moves the caret to the match before the current one.
func (m *model) findPrev() {
	if m.queryEditor == nil || m.findText == "" {
		return
	}
	matches := m.findMatches()
	if len(matches) == 0 {
		m.findMsg = tr("未找到")
		m.requestRepaint()
		return
	}
	// The caret of a selection is its END, but the match under it starts at
	// the selection's START: stepping back from a selected match must land
	// on the previous one.
	caret := m.queryEditor.Selection().Start
	prev := matches[len(matches)-1]
	for i := len(matches) - 1; i >= 0; i-- {
		if matches[i].Start < caret {
			prev = matches[i]
			break
		}
	}
	m.queryEditor.SetSelection(text.Range{Start: prev.Start, End: prev.End})
	m.findMsg = findStatus(m.queryEditor.String(), m.findText, m.findIgnoreCase, prev.Start)
	m.requestRepaint()
}

// replaceCurrent replaces the match under the caret (or the next one) and
// moves on to the following match.
func (m *model) replaceCurrent() {
	if m.queryEditor == nil || m.findText == "" {
		return
	}
	current := m.queryEditor.String()
	from := m.queryEditor.Caret()
	// A selection that equals the needle is the match to replace.
	sel := m.queryEditor.Selection()
	if sel.End > sel.Start && string([]rune(current)[sel.Start:sel.End]) == m.findText {
		from = sel.Start
	}
	newText, replaced, caret := replaceOne(current, m.findText, m.findReplace, m.findIgnoreCase, from)
	if !replaced {
		m.findMsg = tr("未找到")
		m.requestRepaint()
		return
	}
	m.queryEditor.SetSelection(text.Range{Start: 0, End: m.queryEditor.RuneCount()})
	m.queryEditor.Insert(newText)
	m.queryEditor.SetSelection(text.Range{Start: caret, End: caret})
	m.findMsg = fmt.Sprintf(tr("已替换 %d 处"), 1)
	m.requestRepaint()
}

// replaceEvery replaces every match in the editor and reports the count.
func (m *model) replaceEvery() {
	if m.queryEditor == nil || m.findText == "" {
		return
	}
	current := m.queryEditor.String()
	newText, count := replaceAll(current, m.findText, m.findReplace, m.findIgnoreCase)
	if count == 0 {
		m.findMsg = tr("未找到")
		m.requestRepaint()
		return
	}
	m.queryEditor.SetSelection(text.Range{Start: 0, End: m.queryEditor.RuneCount()})
	m.queryEditor.Insert(newText)
	m.findMsg = fmt.Sprintf(tr("已替换 %d 处"), count)
	m.requestRepaint()
}

// findBar renders the find/replace strip above the editor.
func (m *model) findBar(c ui.C) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).PadX(8).PadY(4).Children(func() {
		ui.TextField(c, &m.findText, tr("查找"), tr("要查找的内容")).Width(180)
		ui.TextField(c, &m.findReplace, tr("替换为"), tr("替换成")).Width(180)
		if ui.Checkbox(c, &m.findIgnoreCase, tr("忽略大小写")).Clicked() {
			m.findMsg = ""
		}
		if ui.Button(c, "◂").Ghost().XSmall().Tooltip(tr("上一个")).Clicked() {
			c.After(func() { m.findPrev() })
		}
		if ui.Button(c, "▸").Ghost().XSmall().Tooltip(tr("下一个")).Clicked() {
			c.After(func() { m.findNext() })
		}
		if ui.Button(c, tr("替换")).Outline().XSmall().Clicked() {
			c.After(func() { m.replaceCurrent() })
		}
		if ui.Button(c, tr("全部替换")).Outline().XSmall().Clicked() {
			c.After(func() { m.replaceEvery() })
		}
		ui.Spacer(c)
		if m.findMsg != "" {
			ui.Text(c, m.findMsg).FontSize(10).Color(theme.MutedForeground)
		}
		if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("关闭")).Clicked() {
			c.After(func() { m.closeFind() })
		}
	})
	// The live match count, as the user types.
	if m.findText != "" && m.findMsg == "" {
		count := countMatches(m.queryEditorText(), m.findText, m.findIgnoreCase)
		if count == 0 {
			ui.Text(c, tr("未找到")).FontSize(10).Color(theme.Danger)
		} else {
			ui.Text(c, fmt.Sprintf(tr("%d 处匹配"), count)).FontSize(10).Color(theme.MutedForeground)
		}
	}
}

// queryEditorText is the editor's current text, or the field's when no
// editor is bound.
func (m *model) queryEditorText() string {
	if m.queryEditor != nil {
		return m.queryEditor.String()
	}
	return m.query.Text()
}

// openTemplates opens the SQL template picker.
func (m *model) openTemplates() {
	m.tmplOpen = true
	m.tmplPicked = 0
	m.requestRepaint()
}

// closeTemplates closes the template picker.
func (m *model) closeTemplates() {
	m.tmplOpen = false
	m.requestRepaint()
}

// templateDialog shows the template list and, once one is picked, its
// placeholders.
func (m *model) templateDialog(c ui.C) {
	if !m.tmplOpen {
		return
	}
	ui.Modal(c, &m.tmplOpen, tr("SQL 模板"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			if m.tmplPicked == 0 && m.tmplEditing == 0 {
				ui.Text(c, tr("选择一个模板展开到光标处。")).FontSize(11).Muted()
				if ui.Button(c, tr("＋ 新建模板")).Outline().Small().Clicked() {
					m.tmplDraft = sqlTemplate{}
					m.tmplDraftIndex = -1
					m.tmplEditErr = ""
					m.tmplEditing = 1
					m.requestRepaint()
				}
				for i, t := range sqlTemplates {
					i, t := i, t
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(c, t.Prefix).FontSize(11).Mono().Muted().Width(50)
						ui.Text(c, t.Name).FontSize(12).Grow(1)
						if m.isUserTemplate(i) {
							if ui.Button(c, tr("编辑")).Ghost().XSmall().Clicked() {
								m.tmplDraft = t
								m.tmplDraftIndex = m.userTemplateIndex(i)
								m.tmplEditErr = ""
								m.tmplEditing = 1
								m.requestRepaint()
							}
						}
						if ui.Button(c, tr("展开")).Ghost().XSmall().Clicked() {
							c.After(func() {
								m.tmplIndex = i
								m.tmplPicked = 1
								m.tmplValues = m.tmplValuesFor(t)
								m.requestRepaint()
							})
						}
					})
				}
				return
			}
			if m.tmplEditing == 1 {
				// The editor: prefix, display name and the SQL body. The
				// body uses {{name}} placeholders, the same as the built-ins.
				ui.Text(c, tr("前缀")).FontSize(11).Muted().Width(60)
				ui.TextField(c, &m.tmplDraft.Prefix, "", "sel").Grow(1)
				ui.Text(c, tr("名称")).FontSize(11).Muted().Width(60)
				ui.TextField(c, &m.tmplDraft.Name, "", "SELECT").Grow(1)
				ui.Text(c, tr("内容（用 {{占位符}}）")).FontSize(11).Muted()
				ui.TextField(c, &m.tmplDraft.Body, "", "SELECT {{columns}} FROM {{table}};").Grow(1)
				if m.tmplEditErr != "" {
					ui.Text(c, m.tmplEditErr).FontSize(11).Color(c.Theme().Danger)
				}
				return
			}
			if m.tmplIndex < 0 || m.tmplIndex >= len(sqlTemplates) {
				return
			}
			t := sqlTemplates[m.tmplIndex]
			ui.Text(c, t.Name).FontSize(13).Bold()
			ui.Text(c, templatePreview(t)).FontSize(11).Mono().Muted()
			for i := range m.tmplValues {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, m.tmplValues[i].Name).FontSize(11).Muted().Width(110)
					ui.TextField(c, &m.tmplValues[i].Value, m.tmplValues[i].Name, "").Grow(1)
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if m.tmplPicked == 1 || m.tmplEditing == 1 {
				if ui.Button(c, tr("← 返回列表")).Outline().Clicked() {
					m.tmplPicked = 0
					m.tmplEditing = 0
					m.tmplEditErr = ""
					m.requestRepaint()
				}
			}
			ui.Spacer(c)
			if m.tmplEditing == 1 {
				if m.tmplDraftIndex >= 0 {
					if ui.Button(c, tr("删除")).Outline().Destructive().Clicked() {
						m.deleteUserTemplate(m.tmplDraftIndex)
						m.tmplEditing = 0
						m.requestRepaint()
					}
				}
				if ui.Button(c, tr("保存模板")).Clicked() {
					err := m.saveUserTemplate(m.tmplDraftIndex, m.tmplDraft)
					if err != nil {
						m.tmplEditErr = err.Error()
					} else {
						m.tmplEditing = 0
						m.tmplEditErr = ""
					}
					m.requestRepaint()
				}
			}
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.closeTemplates()
			}
			if m.tmplPicked == 1 {
				if ui.Button(c, tr("展开")).Clicked() {
					c.After(func() { m.applyTemplate() })
				}
			}
		})
	})
}

// applyTemplate expands the picked template at the caret.
func (m *model) applyTemplate() {
	if m.queryEditor == nil || m.tmplIndex < 0 || m.tmplIndex >= len(sqlTemplates) {
		m.closeTemplates()
		return
	}
	t := sqlTemplates[m.tmplIndex]
	values := map[string]string{}
	for _, v := range m.tmplValues {
		values[v.Name] = v.Value
	}
	current := m.queryEditor.String()
	caret := m.queryEditor.Caret()
	newText, newCaret := expandTemplateAt(current, caret, t, values)
	m.queryEditor.SetSelection(text.Range{Start: 0, End: m.queryEditor.RuneCount()})
	m.queryEditor.Insert(newText)
	m.queryEditor.SetSelection(text.Range{Start: newCaret, End: newCaret})
	m.closeTemplates()
}

// tmplValuesFor seeds the placeholder values of a template, keeping the
// values the user already typed for the same names.
func (m *model) tmplValuesFor(t sqlTemplate) []tmplValue {
	previous := map[string]string{}
	for _, v := range m.tmplValues {
		previous[v.Name] = v.Value
	}
	var out []tmplValue
	for _, name := range templatePlaceholders(t.Body) {
		out = append(out, tmplValue{Name: name, Value: previous[name]})
	}
	return out
}

// locateRunError maps the failed statement back to the editor. A run whose
// error carries no statement (a cancellation, a connection failure) clears
// the location: the message is shown, but no wrong place is pointed at.
func (m *model) locateRunError(messages []messageLine, runErr error) {
	m.errLocSet = false
	m.errStmtIndex = -1
	if runErr == nil {
		return
	}
	// The failed statement is the last error line the run produced.
	idx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Kind == "error" && messages[i].StmtIndex >= 0 {
			idx = messages[i].StmtIndex
			break
		}
	}
	if idx < 0 {
		return
	}
	loc := locateError(m.lastExecutedSQL, idx, runErr.Error())
	if !loc.Found {
		return
	}
	m.errLoc = loc
	m.errStmtIndex = idx
	m.errLocSet = true
}

// jumpToError moves the editor's caret to the failing statement and selects
// the offending fragment when the engine named one.
func (m *model) jumpToError() {
	if !m.errLocSet || m.queryEditor == nil {
		return
	}
	content := m.queryEditor.String()
	offset := lineStartOffset(content, m.errLoc.Line)
	// The snippet, when there is one, is selected so the user sees it.
	if m.errLoc.Snippet != "" {
		lower := strings.ToLower(content)
		if at := strings.Index(lower[offset:], strings.ToLower(m.errLoc.Snippet)); at >= 0 {
			// The editor counts runes, not bytes: the byte offset becomes
			// a rune offset here.
			start := offset + len([]rune(content[offset:offset+at]))
			end := start + len([]rune(m.errLoc.Snippet))
			m.queryEditor.SetSelection(text.Range{Start: start, End: end})
			m.requestRepaint()
			return
		}
	}
	m.queryEditor.SetSelection(text.Range{Start: offset, End: offset})
	m.requestRepaint()
}

// templatePrefixAt is the word before the caret — what a template expansion
// would match.
func templatePrefixAt(textValue string, caret int) string {
	runes := []rune(textValue)
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	start := caret
	for start > 0 && isIdentRune(rune(runes[start-1])) {
		start--
	}
	return strings.ToLower(string(runes[start:caret]))
}
