package main

// driverparams_ui.go — the driver-property editor dialog: the profile's
// Params as editable rows, with hints for the options the bundled drivers
// actually read.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// openDriverParams loads the profile's params into the editor rows.
func (m *model) openDriverParams() {
	if m.editIndex < 0 || m.editIndex >= len(m.profiles) {
		m.toast.Show(tr("先保存连接"), tr("编辑属性需要已存在的连接"), ui.ToastWarning)
		return
	}
	pairs, err := parseParamsText(m.profiles[m.editIndex].Params)
	if err != nil {
		// A malformed stored value still opens: the error is shown inside the
		// dialog where the user can fix it, not as a dead end.
		pairs = nil
		m.dpErr = err.Error()
	} else {
		m.dpErr = ""
	}
	m.dpPairs = sortParams(pairs)
	m.dpOpen = true
	m.requestRepaint()
}

// addDriverParam appends a blank row (the user names it).
func (m *model) addDriverParam() {
	m.dpPairs = append(m.dpPairs, paramPair{Key: "", Value: ""})
}

// removeDriverParam deletes one row.
func (m *model) removeDriverParam(i int) {
	if i < 0 || i >= len(m.dpPairs) {
		return
	}
	m.dpPairs = append(m.dpPairs[:i], m.dpPairs[i+1:]...)
}

// saveDriverParams writes the rows back into the profile's Params and
// persists it. The registry reload is what makes the change reachable: a
// saved-but-unregistered edit would look like it did nothing.
func (m *model) saveDriverParams() {
	text, err := serializeParamsText(m.dpPairs)
	if err != nil {
		m.dpErr = err.Error()
		m.requestRepaint()
		return
	}
	if m.editIndex < 0 || m.editIndex >= len(m.profiles) {
		m.dpErr = tr("先保存连接")
		m.requestRepaint()
		return
	}
	m.profiles[m.editIndex].Params = text
	if warned := saveProfiles(m.profiles, nil, nil, nil); len(warned) > 0 {
		m.dpErr = strings.Join(warned, "; ")
		m.requestRepaint()
		return
	}
	plugins.loadWith(m.settings.PluginPaths)
	m.dpOpen = false
	m.toast.Show(tr("驱动参数已保存"), m.profiles[m.editIndex].Name, ui.ToastSuccess)
}

// driverParamsDialog renders the editor.
func (m *model) driverParamsDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.dpOpen, tr("驱动属性"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("每个参数一行：键与值直接传给该引擎的 Go 驱动。")).FontSize(11).Muted()
			if m.dpErr != "" {
				ui.Text(c, m.dpErr).FontSize(11).Color(theme.Danger)
			}
			ui.Scroll(c).Height(260).FillWidth().Gap(6).Children(func() {
				for i := range m.dpPairs {
					i := i
					p := &m.dpPairs[i]
					ui.Row(c.KeyInt(i)).FillWidth().Gap(6).Items(ui.Center).PadY(2).Children(func() {
						ui.TextField(c, &p.Key, tr("参数名"), "connect_timeout").Width(170)
						ui.TextField(c, &p.Value, tr("值"), "").Grow(1)
						if d, ok := paramDocOf(p.Key); ok {
							ui.Text(c, d.Note).FontSize(10).Muted().Grow(2)
						}
						if ui.Button(c, "✕").Ghost().XSmall().Tooltip(tr("移除此参数")).Clicked() {
							c.After(func() { m.removeDriverParam(i) })
						}
					})
					if d, ok := paramDocOf(p.Key); ok && d.Engines != "" {
						ui.Text(c, d.Engines).FontSize(10).Muted()
					}
				}
			})
			if ui.Button(c, tr("＋ 添加参数")).Outline().Small().Clicked() {
				c.After(func() { m.addDriverParam() })
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.dpOpen = false
			}
			if ui.Button(c, tr("保存")).Clicked() {
				c.After(func() { m.saveDriverParams() })
			}
		})
	})
}
