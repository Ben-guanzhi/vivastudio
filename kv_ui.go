package main

// kv_ui.go — the Redis keyspace browser: pattern-driven SCAN pages with a
// cursor back-stack, one selected key's bounded value rendered by type, and
// the key admin ops (delete with a two-step confirm, rename, TTL).

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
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
		m.kvConsole(c, theme)
	})
}

// kvConsole is the raw Redis command console: a command line with a history of
// what ran and what the server answered.
func (m *model) kvConsole(c ui.C, theme *ui.Theme) {
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("命令控制台")).FontSize(12).Bold()
		if m.kvCmdRunning {
			ui.Spinner(c)
		}
		ui.Spacer(c)
		if ui.Button(c, tr("清空历史")).Ghost().Small().Disabled(len(m.kvCmdHistory) == 0).Clicked() {
			m.kvCmdHistory = nil
			m.kvCmdErr = ""
		}
	})
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.TextField(c, &m.kvCmdInput, tr("命令"), "GET key").Grow(1)
		if m.kvCmdRunning {
			ui.Spinner(c)
		} else if ui.Button(c, tr("执行")).Small().Clicked() {
			c.After(func() { m.submitKVCommand() })
		}
		// Enter runs the command.
		if ui.Shortcut(c, 0, "enter") {
			c.After(func() { m.submitKVCommand() })
		}
	})
	if len(m.kvCmdHistory) > 0 || m.kvCmdErr != "" {
		ui.Scroll(c).Height(140).FillWidth().Gap(2).Children(func() {
			for i, e := range m.kvCmdHistory {
				color := theme.Success
				if e.IsErr {
					color = theme.Danger
				}
				ui.Column(c.KeyInt(i)).FillWidth().Gap(1).PadY(2).Children(func() {
					ui.Text(c, "> "+e.Cmd).FontSize(11).Mono().Muted()
					ui.Text(c, e.Reply).FontSize(11).Mono().Color(color)
				})
			}
		})
	}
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
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("string")+totalNote).FontSize(10).Muted().Mono().Grow(1)
			if ui.Button(c, tr("编辑值")).Outline().Small().Clicked() {
				c.After(func() { m.openKVElementEdit("key", m.kvSel, v.Str) })
			}
		})
		ui.Scroll(c).Height(220).FillWidth().Children(func() {
			ui.Paragraph(c, v.Str, 500).FontSize(11).Mono()
		})
	case "list", "set", "zset":
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, string(v.Type)+fmt.Sprintf(tr(" · %d 项"), len(v.Items))+totalNote).FontSize(10).Muted().Mono().Grow(1)
			m.kvElementAddButton(c)
		})
		m.kvItemsRows(c, v)
	case "hash":
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("hash")+fmt.Sprintf(tr(" · %d 字段"), len(v.Hash))+totalNote).FontSize(10).Muted().Mono().Grow(1)
			m.kvElementAddButton(c)
		})
		m.kvHashRows(c, v.Hash)
	case "stream":
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("stream")+fmt.Sprintf(tr(" · %d 条"), len(v.Stream))+totalNote).FontSize(10).Muted().Mono().Grow(1)
			m.kvElementAddButton(c)
		})
		ui.Scroll(c).Height(220).FillWidth().Gap(2).Children(func() {
			for i, entry := range v.Stream {
				ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
					ui.Text(c, entry.ID).FontSize(11).Mono().Width(140)
					ui.Text(c, redisFieldsText(entry.Fields)).FontSize(11).Muted().Grow(1)
					// Streams delete by entry id; entries have no writable
					// value cell, so there is no edit control here.
					m.kvElementDeleteControls(c, "id", entry.ID)
				})
			}
		})
	case "none":
		ui.Text(c, tr("键不存在（可能已过期或被删除）。")).FontSize(12).Muted()
	default:
		ui.Text(c, string(v.Type)).FontSize(11).Muted()
	}
}

// kvItemsRows renders list/set/zset members with their element controls: list
// items overwrite by index (no per-element delete — Redis deletes lists by
// value), set members delete by member, zset members edit their score.
func (m *model) kvItemsRows(c ui.C, v dbcore.RedisValue) {
	theme := c.Theme()
	zset := v.Type == "zset"
	ui.Scroll(c).Height(220).FillWidth().Gap(2).Children(func() {
		for i, item := range v.Items {
			i, item := i, item
			ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(3).
				Radius(6).Hover(ui.Look{}.Background(theme.Hover)).Children(func() {
				ui.Text(c, strconv.Itoa(i+1)).FontSize(10).Muted().Mono().Width(48)
				ui.Text(c, item).FontSize(11).Mono().Grow(1)
				if zset && i < len(v.Scores) {
					ui.Text(c, strconv.FormatFloat(v.Scores[i], 'f', -1, 64)).FontSize(10).Muted().Mono().Width(100)
				}
				switch {
				case v.Type == "list":
					if ui.Button(c, "✎").Ghost().XSmall().Tooltip(tr("按索引覆盖此项")).Clicked() {
						c.After(func() { m.openKVElementEdit("index", strconv.Itoa(i), item) })
					}
				case v.Type == "zset":
					if ui.Button(c, "✎").Ghost().XSmall().Tooltip(tr("编辑分数")).Clicked() {
						score := ""
						if i < len(v.Scores) {
							score = strconv.FormatFloat(v.Scores[i], 'f', -1, 64)
						}
						c.After(func() { m.openKVElementEdit("member", item, score) })
					}
					m.kvElementDeleteControls(c, "member", item)
				case v.Type == "set":
					m.kvElementDeleteControls(c, "member", item)
				}
			})
		}
	})
}

// kvHashRows renders a hash's field/value pairs with edit and delete controls.
func (m *model) kvHashRows(c ui.C, hash map[string]string) {
	theme := c.Theme()
	names := make([]string, 0, len(hash))
	for name := range hash {
		names = append(names, name)
	}
	sort.Strings(names)
	ui.Scroll(c).Height(220).FillWidth().Gap(2).Children(func() {
		for i, name := range names {
			i, name, value := i, name, hash[name]
			ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(3).
				Radius(6).Hover(ui.Look{}.Background(theme.Hover)).Children(func() {
				ui.Text(c, name).FontSize(11).Mono().Width(200)
				ui.Text(c, value).FontSize(11).Muted().Grow(1)
				if ui.Button(c, "✎").Ghost().XSmall().Tooltip(tr("编辑字段值")).Clicked() {
					c.After(func() { m.openKVElementEdit("field", name, value) })
				}
				m.kvElementDeleteControls(c, "field", name)
			})
		}
	})
}

// kvElementAddButton opens the add dialog when the key's type accepts rows.
func (m *model) kvElementAddButton(c ui.C) {
	switch m.kvSelKind {
	case dbcore.RedisSet, dbcore.RedisStream, dbcore.RedisHash, dbcore.RedisZSet:
		label := tr("＋ 添加")
		switch m.kvSelKind {
		case dbcore.RedisSet:
			label = tr("＋ 成员")
		case dbcore.RedisHash:
			label = tr("＋ 字段")
		case dbcore.RedisZSet:
			label = tr("＋ 成员")
		}
		if ui.Button(c, label).Outline().Small().Clicked() {
			c.After(func() { m.openKVElementAdd() })
		}
	}
}

// kvElementDeleteControls is the two-step confirm for one element row.
func (m *model) kvElementDeleteControls(c ui.C, identity, id string) {
	pending := m.kvElemDeletePending == identity+"\x00"+id
	if pending {
		if ui.Button(c, tr("确认删除")).Destructive().XSmall().Clicked() {
			c.After(func() { m.armKVElementDelete(identity, id) })
		}
		return
	}
	if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("删除此元素（两段确认）")).Clicked() {
		m.kvElemDeletePending = identity + "\x00" + id
	}
}

// openKVElementEdit seeds the element dialog for an overwrite.
func (m *model) openKVElementEdit(identity, id, value string) {
	m.kvElemOp = "edit"
	m.kvElemID = id
	m.kvElemValue = value
	m.kvElemFields = ""
	m.kvElemErr = ""
	m.kvElemOpen = true
	m.requestRepaint()
}

// openKVElementAdd seeds the add dialog for the selected key's type.
func (m *model) openKVElementAdd() {
	m.kvElemOp = "add"
	m.kvElemID = ""
	m.kvElemValue = ""
	m.kvElemFields = ""
	m.kvElemErr = ""
	m.kvElemOpen = true
	m.requestRepaint()
}

// kvElementDialog serves both edit and add; the labels follow the key's type
// and the operation.
func (m *model) kvElementDialog(c ui.C) {
	theme := c.Theme()
	if !m.kvElemOpen {
		return
	}
	title := tr("编辑元素")
	if m.kvElemOp == "add" {
		title = tr("添加元素")
	}
	ui.Modal(c, &m.kvElemOpen, title, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("键：")+m.kvSel+" · "+redisKindLabel(string(m.kvSelKind))).FontSize(11).Muted()
			// The identity cell: editable only when the operation ADDS a
			// named element (hash field, zset member); stream appends carry
			// an optional entry id plus fields.
			switch {
			case m.kvElemOp == "add" && m.kvSelKind == dbcore.RedisHash:
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("字段名")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemID, tr("字段名"), "").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("值")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemValue, tr("值"), "").Grow(1)
				})
			case m.kvElemOp == "add" && m.kvSelKind == dbcore.RedisZSet:
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("成员")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemID, tr("成员"), "").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("分数")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemValue, tr("分数"), "1").Grow(1)
				})
			case m.kvElemOp == "add" && m.kvSelKind == dbcore.RedisSet:
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("成员")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemID, tr("成员"), "").Grow(1)
				})
			case m.kvElemOp == "add" && m.kvSelKind == dbcore.RedisStream:
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("ID")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemID, tr("ID"), "*").Grow(1)
				})
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("字段")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemFields, tr("字段"), "name=value, tag=x").Grow(1)
				})
				ui.Text(c, tr("字段用 name=value 描述，逗号分隔；解析失败的项会被跳过。")).FontSize(10).Muted()
			default:
				ui.Text(c, tr("标识：")+m.kvElemID).FontSize(11).Mono()
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("新值")).FontSize(11).Muted().Width(80)
					ui.TextField(c, &m.kvElemValue, tr("新值"), "").Grow(1)
				})
			}
			if m.kvElemErr != "" {
				ui.Text(c, m.kvElemErr).FontSize(12).Color(theme.Danger)
			}
			if m.kvElemApplying {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在执行…")).FontSize(11).Muted()
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.kvElemOpen = false
			}
			if m.kvElemApplying {
				ui.Spinner(c)
			} else if ui.Button(c, tr("应用")).Clicked() {
				c.After(func() {
					if m.kvElemOp == "add" {
						m.submitKVElementAdd()
					} else {
						m.submitKVElement()
					}
				})
			}
		})
	})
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
