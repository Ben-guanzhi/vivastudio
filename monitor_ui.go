package main

// monitor_ui.go — the monitoring view: the server's own counters.
//
// The headline numbers come from the engine's variables (the kernel's
// ServerVariablesReader), not from guesses: a metric the engine does not
// report is shown as a dash, never as a zero. The full variable list is
// below, searchable, for the counters this client does not know by name.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// startMonitor arms the monitoring read for the active connection.
func (m *model) startMonitor() {
	conn := m.activeConn()
	if conn == nil || m.monLoading {
		return
	}
	m.gen++
	m.monKey = monKey{conn: conn, gen: m.gen}
	m.monLoading = true
	m.monErr = ""
	m.requestRepaint()
}

// monitorSection renders the monitoring view.
func (m *model) monitorSection(c ui.C) {
	theme := c.Theme()
	conn := m.activeConn()
	if conn == nil {
		ui.Text(c, tr("连接后查看此数据库的运行指标。")).FontSize(12).Muted()
		return
	}
	if m.monErr != "" {
		ui.Text(c, m.monErr).FontSize(12).Color(theme.Danger)
		ui.Text(c, tr("此引擎不提供服务器变量，监控视图需要引擎支持。")).FontSize(11).Muted()
		return
	}
	metrics := monitorMetrics(conn.Profile.Kind)
	if len(metrics) == 0 {
		ui.Text(c, tr("此引擎不提供服务器变量，监控视图需要引擎支持。")).FontSize(12).Muted()
		return
	}
	// The headline numbers, in a grid of tiles.
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, tr("运行指标")).FontSize(12).Bold().Muted()
		ui.Spacer(c)
		ui.TextField(c, &m.monFilter, tr("过滤"), tr("按变量名或值过滤…")).Width(220)
	})
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		for i := 0; i < len(metrics); i += 3 {
			row := metrics[i:minInt(i+3, len(metrics))]
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				for _, metric := range row {
					value, found := monitorMetricValue(metric, m.monVars)
					text := "—"
					color := theme.MutedForeground
					if found {
						text = value
						color = theme.Foreground
					}
					ui.Column(c).Grow(1).Gap(2).Pad(8).Radius(6).Background(theme.Card).Children(func() {
						// M12 遗留③：标签此前直接上屏，没过 tr()——词典里
						// 有词条也永远不生效。这里补上，否则「已翻译」是假的。
						ui.Text(c, tr(metric.Label)).FontSize(10).Muted()
						ui.Text(c, text).FontSize(14).Bold().Mono().Color(color)
					})
				}
			})
		}
	})
	// The full list: every variable the server reports, searchable.
	vars := filterMonitorVariables(m.monVars, m.monFilter)
	if len(vars) == 0 {
		if len(m.monVars) == 0 {
			ui.Text(c, tr("尚未读取指标，点右上角刷新。")).FontSize(12).Muted()
			return
		}
		ui.Text(c, tr("没有匹配的变量。")).FontSize(12).Muted()
		return
	}
	ui.Text(c, fmt.Sprintf(tr("服务器变量：%d 项"), len(vars))).FontSize(11).Muted()
	ui.Scroll(c).Fill().Gap(1).Children(func() {
		for i, v := range vars {
			v := v
			ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
				ui.Text(c, v.Name).FontSize(11).Mono().Width(240)
				ui.Text(c, v.Value).FontSize(11).Muted().Width(200)
				if v.Default != "" {
					ui.Text(c, tr("默认: ")+v.Default).FontSize(10).Muted().Width(160)
				}
				if v.Desc != "" {
					ui.Text(c, firstLine(v.Desc)).FontSize(10).Muted().Grow(1)
				}
			})
		}
	})
}
