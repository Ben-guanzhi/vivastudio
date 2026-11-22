package main

// kv_ui.go — the Redis keyspace browser: pattern-driven SCAN pages with a
// cursor back-stack, one selected key's bounded value rendered by type, and
// the key admin ops (delete with a two-step confirm, rename, TTL).

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

// kvPane is the 键 tab: the keyspace browser for KV connections (Redis).
func (m *model) kvPane(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("键空间")).FontSize(14).Bold()
			if m.kvLoading {
				ui.Spinner(c)
			}
			ui.Spacer(c)
			if ui.Button(c, tr("重命名")).Ghost().Small().Disabled(m.kvSel == "").Clicked() {
				c.After(func() { m.kvRenameText = m.kvSel; m.kvRenameOpen = true })
			}
			if ui.Button(c, tr("TTL")).Ghost().Small().Disabled(m.kvSel == "").Clicked() {
				c.After(func() { m.kvTTLText = ""; m.kvTTLOpen = true })
			}
			if m.kvDeletePending == m.kvSel && m.kvSel != "" {
				if ui.Button(c, tr("确认删除")).Destructive().Small().Clicked() {
					c.After(func() { m.armKVAdmin("delete", m.kvSel, "") })
				}
			} else {
				if ui.Button(c, tr("删除")).Ghost().Small().Disabled(m.kvSel == "").Tooltip(tr("删除选中的键（两段确认）")).Clicked() {
					m.kvDeletePending = m.kvSel
				}
			}
		})
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("模式")).FontSize(11).Muted()
			ui.TextField(c, &m.kvPattern, "pattern", "*").Grow(1)
			if m.kvLoading {
				ui.Spinner(c)
			} else if ui.Button(c, tr("SCAN")).Small().Clicked() {
				c.After(func() { m.startKVScan(0, false) })
			}
			// Enter in the pattern field rescans from the top.
			if ui.Shortcut(c, 0, "enter") {
				c.After(func() { m.startKVScan(0, false) })
			}
		})
		if m.kvErr != "" {
			ui.Text(c, m.kvErr).FontSize(12).Color(theme.Danger)
		}
		m.kvKeyList(c)
		m.kvValuePane(c, theme)
	})
}

// kvKeyList renders the current SCAN page and its pager.
func (m *model) kvKeyList(c ui.C) {
	theme := c.Theme()
	if len(m.kvKeys) > 0 {
		ui.Text(c, fmt.Sprintf(tr("本页 %d 个键"), len(m.kvKeys))).FontSize(11).Muted()
	}
	ui.Scroll(c).Height(220).FillWidth().Gap(2).Children(func() {
		for i := range m.kvKeys {
			i := i
			entry := &m.kvKeys[i]
			row := ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(3).
				Radius(6).Hover(ui.Look{}.Background(theme.Hover)).Children(func() {
				ui.Text(c, entry.Key).FontSize(11).Mono().Grow(1)
				ui.Text(c, redisKindLabel(string(entry.Kind))).FontSize(10).Muted().Width(70)
				if entry.TTL != nil && *entry.TTL > 0 {
					ui.Text(c, fmt.Sprintf(tr("TTL %ds"), *entry.TTL)).FontSize(10).Muted().Mono().Width(80)
				}
			})
			if row.Clicked() {
				c.After(func() { m.kvSelectKey(entry.Key) })
			}
		}
		if len(m.kvKeys) == 0 && !m.kvLoading {
			ui.Text(c, tr("没有匹配的键。")).FontSize(12).Muted()
		}
	})
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		if ui.Button(c, "◂ "+tr("上一页")).Outline().Small().Disabled(len(m.kvPrevCursor) == 0 || m.kvLoading).Clicked() {
			c.After(func() { m.kvPrevPage() })
		}
		ui.Text(c, fmt.Sprintf("cursor: %d", m.kvNextCursor)).FontSize(10).Muted().Mono()
		if ui.Button(c, tr("下一页")+" ▸").Outline().Small().Disabled(m.kvNextCursor == 0 || m.kvLoading).Clicked() {
			c.After(func() { m.startKVScan(m.kvNextCursor, true) })
		}
	})
}

// kvValuePane renders the selected key's value by its type.
func (m *model) kvValuePane(c ui.C, theme *ui.Theme) {
	if m.kvSel == "" {
		ui.Text(c, tr("点击一个键查看它的值。")).FontSize(12).Muted()
		return
	}
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, m.kvSel).FontSize(12).Bold().Mono().Grow(1)
		if m.kvValueLoading {
			ui.Spinner(c)
		}
	})
	switch {
	case m.kvErr != "":
		ui.Text(c, m.kvErr).FontSize(12).Color(theme.Danger)
		return
	case m.kvValueLoading:
		return
	}
	v := m.kvValue.Value
	totalNote := ""
	if m.kvValue.Truncated {
		totalNote = fmt.Sprintf(tr("（已截断，完整大小 %d）"), m.kvValue.Total)
	}
	switch v.Type {
	case "string":
		ui.Text(c, tr("string")+totalNote).FontSize(10).Muted().Mono()
		ui.Scroll(c).Height(220).FillWidth().Children(func() {
			ui.Paragraph(c, v.Str, 500).FontSize(11).Mono()
		})
	case "list", "set", "zset":
		ui.Text(c, string(v.Type)+fmt.Sprintf(tr(" · %d 项"), len(v.Items))+totalNote).FontSize(10).Muted().Mono()
		m.kvItemsTable(c, v.Items, v.Scores)
	case "hash":
		ui.Text(c, tr("hash")+fmt.Sprintf(tr(" · %d 字段"), len(v.Hash))+totalNote).FontSize(10).Muted().Mono()
		m.kvHashTable(c, v.Hash)
	case "stream":
		ui.Text(c, tr("stream")+fmt.Sprintf(tr(" · %d 条"), len(v.Stream))+totalNote).FontSize(10).Muted().Mono()
		ui.Scroll(c).Height(220).FillWidth().Gap(2).Children(func() {
			for i, entry := range v.Stream {
				ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
					ui.Text(c, entry.ID).FontSize(11).Mono().Width(140)
					ui.Text(c, redisFieldsText(entry.Fields)).FontSize(11).Muted().Grow(1)
				})
			}
		})
	case "none":
		ui.Text(c, tr("键不存在（可能已过期或被删除）。")).FontSize(12).Muted()
	default:
		ui.Text(c, string(v.Type)).FontSize(11).Muted()
	}
}

// kvItemsTable renders list/set/zset members (zset adds its score column).
func (m *model) kvItemsTable(c ui.C, items []string, scores []float64) {
	headers := []string{"#", tr("成员")}
	withScore := len(scores) == len(items)
	if withScore {
		headers = append(headers, tr("分数"))
	}
	rows := ui.TableRows{}
	for i, item := range items {
		cells := []string{strconv.Itoa(i + 1), item}
		if withScore {
			cells = append(cells, strconv.FormatFloat(scores[i], 'f', -1, 64))
		}
		rows = append(rows, cells)
	}
	cols := []components.TableColumn{{Width: 60}, {}}
	if withScore {
		cols = append(cols, components.TableColumn{Width: 120})
	}
	ui.Table(c, &m.kvGrid, ui.TableSpec{
		Headers: headers, Columns: cols, Source: &rows, Striped: true,
	}).Height(float32(minInt(220, 30*(len(rows)+1))))
}

// kvHashTable renders a hash's field/value pairs.
func (m *model) kvHashTable(c ui.C, hash map[string]string) {
	rows := ui.TableRows{}
	for name, value := range hash {
		rows = append(rows, []string{name, value})
	}
	ui.Table(c, &m.kvGrid, ui.TableSpec{
		Headers: []string{tr("字段"), tr("值")},
		Columns: []components.TableColumn{{Width: 200}, {}},
		Source:  &rows, Striped: true,
	}).Height(float32(minInt(220, 30*(len(rows)+1))))
}

func redisFieldsText(fields []dbcore.RedisField) string {
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, f.Name+"="+f.Value)
	}
	return strings.Join(parts, " · ")
}

func redisKindLabel(kind string) string {
	switch kind {
	case "string":
		return tr("字符串")
	case "list":
		return tr("列表")
	case "set":
		return tr("集合")
	case "zset":
		return tr("有序集合")
	case "hash":
		return tr("哈希")
	case "stream":
		return tr("流")
	case "none":
		return tr("无")
	default:
		return kind
	}
}

// kvRenameDialog renames the selected key.
func (m *model) kvRenameDialog(c ui.C) {
	ui.Modal(c, &m.kvRenameOpen, tr("重命名键"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("原键名：")+m.kvSel).FontSize(11).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("新键名")).FontSize(11).Muted().Width(70)
				ui.TextField(c, &m.kvRenameText, tr("新键名"), "").Grow(1)
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.kvRenameOpen = false
			}
			if ui.Button(c, tr("重命名")).Clicked() {
				c.After(func() { m.submitKVRename() })
			}
		})
	})
}

// kvTTLDialog sets the selected key's TTL in seconds; 0 persists it.
func (m *model) kvTTLDialog(c ui.C) {
	ui.Modal(c, &m.kvTTLOpen, tr("设置 TTL"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("键：")+m.kvSel).FontSize(11).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("TTL（秒）")).FontSize(11).Muted().Width(80)
				ui.TextField(c, &m.kvTTLText, tr("秒"), "3600").Grow(1)
			})
			ui.Text(c, tr("0 或负数 = 持久化（移除过期时间）。")).FontSize(10).Muted()
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.kvTTLOpen = false
			}
			if ui.Button(c, tr("应用")).Clicked() {
				c.After(func() { m.submitKVTTL() })
			}
		})
	})
}
