package main

// sessions_ui.go — the session-manager pane (Phase 4): list the live
// connection's other sessions and kill one after an inline two-step
// confirmation. Engine support (sessions.go sessionListSQL): MySQL / PostgreSQL /
// MSSQL / Oracle / DM8 / ClickHouse / Trino; SQLite and Redis have no session
// model — they show an explicit reason instead of an empty grid.

import (
	"errors"
	"fmt"

	"github.com/vivaui/viva/ui"
)

// errSessionsUnsupported marks engines whose session catalog this client
// does not read (SQLite/Redis: no session model; other non-SQL engines).
var errSessionsUnsupported = errors.New("此引擎不支持会话查看")

// errLocksUnsupported marks engines whose lock view this client does not read
// (SQLite locks at the database level only; lockListSQL covers PG/MySQL/MSSQL/Oracle/DM8).
var errLocksUnsupported = errors.New("此引擎不支持锁监视")

// sessionViewLabels names the three sub-views of the 会话 tab. The keys are
// already in the i18n dictionary.
var sessionViewLabels = map[string]string{
	"sessions": "会话视图",
	"locks":    "锁视图",
	"monitor":  "监控视图",
}

// sessionsPane renders the 会话/锁 views for the active connection.
func (m *model) sessionsPane(c ui.C) {
	theme := c.Theme()
	kind := ""
	if conn := m.activeConn(); conn != nil {
		kind = conn.Profile.Kind
	}
	// A view that was selected on a previous connection may be unsupported on
	// the new one; fall back to the first view this engine offers.
	if kind != "" && !visibleSessionView(kind, m.sessMode) {
		if def := defaultSessionView(kind); def != "" {
			m.sessMode = def
		}
	}
	loading := m.sessLoading
	if m.sessMode == "locks" {
		loading = m.lockLoading
	}
	if m.sessMode == "monitor" {
		loading = m.monLoading
	}
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, tr("会话")).FontSize(14).Bold()
			// Hide rather than grey out: only views with a verified engine
			// recipe appear (capSession / capLocks / capMonitor).
			for _, v := range sessionViewCapabilities {
				if visibleSessionView(kind, v.Mode) {
					m.sessModeButton(c, v.Mode, tr(sessionViewLabels[v.Mode]))
				}
			}
			if conn := m.activeConn(); conn != nil {
				ui.Text(c, engineLabel(conn.Profile.Kind)).FontSize(11).Muted()
			}
			if loading {
				ui.Spinner(c)
			}
			ui.Spacer(c)
			if m.activeConn() != nil {
				if ui.Button(c, tr("↻ 刷新")).Ghost().Small().Clicked() {
					c.After(func() {
						switch m.sessMode {
						case "locks":
							m.startLocks()
						case "monitor":
							m.startMonitor()
						default:
							m.startSessions()
						}
					})
				}
			}
		})
		switch {
		case m.activeConn() == nil:
			ui.Text(c, tr("连接后查看此数据库的活动会话。")).FontSize(12).Muted()
		case m.sessErr != "":
			ui.Text(c, m.sessErr).FontSize(12).Color(theme.Danger)
		case loading:
			// The spinner in the header says it; keep the space quiet.
		case m.sessMode == "locks":
			m.locksSection(c)
		case m.sessMode == "monitor":
			m.monitorSection(c)
		case len(m.sessRows) == 0:
			ui.Text(c, tr("没有其他活动会话。")).FontSize(12).Muted()
		default:
			ui.Text(c, fmt.Sprintf(tr("共 %d 个其他会话"), len(m.sessRows))).FontSize(11).Muted()
			ui.Scroll(c).Fill().Gap(2).Children(func() {
				for i := range m.sessRows {
					i := i
					s := &m.sessRows[i]
					ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(3).Children(func() {
						ui.Text(c, s.ID).FontSize(11).Mono().Width(110)
						ui.Text(c, s.User).FontSize(11).Width(110)
						ui.Text(c, s.Host).FontSize(11).Muted().Width(140)
						ui.Text(c, s.DB).FontSize(11).Muted().Width(110)
						ui.Text(c, s.State).FontSize(11).Width(100)
						ui.Text(c, firstLine(s.Query)).FontSize(11).Muted().Grow(1)
						m.sessionKillControls(c, s.ID)
					})
				}
			})
			ui.Text(c, tr("结束会话会中断该连接正在执行的工作；确认前请核对 ID 与语句。")).FontSize(10).Muted()
		}
	})
}

// sessionKillControls draws the two-step kill: 结束 arms the row, 确认结束
// fires, 取消 backs out. Only one row may be armed at a time. The same
// controls end a lock-holding session in the 锁 view.
func (m *model) sessionKillControls(c ui.C, id string) {
	if m.sessKillPending == id {
		if ui.Button(c, tr("确认结束")).Destructive().XSmall().Clicked() {
			c.After(func() { m.confirmKillSession(id) })
		}
		if ui.Button(c, tr("取消")).Ghost().XSmall().Clicked() {
			m.sessKillPending = ""
		}
		return
	}
	if ui.Button(c, tr("结束")).Ghost().XSmall().Tooltip(tr("结束此会话")).Clicked() {
		m.sessKillPending = id
	}
}

// sessModeButton draws one view toggle; the active view reads solid. Clicking
// a view arms its read (the same gesture DBeaver's monitor views use).
func (m *model) sessModeButton(c ui.C, mode, label string) {
	btn := ui.Button(c, label)
	if m.sessMode == mode {
		btn = btn.Small()
	} else {
		btn = btn.Ghost().XSmall()
	}
	if btn.Clicked() {
		c.After(func() {
			if mode == "locks" {
				m.startLocks()
			} else {
				m.startSessions()
			}
		})
	}
}

// locksSection renders the lock/blocking list for the active connection.
func (m *model) locksSection(c ui.C) {
	theme := c.Theme()
	if len(m.lockRows) == 0 {
		ui.Text(c, tr("没有待处理的锁或阻塞。")).FontSize(12).Muted()
		return
	}
	waiting := 0
	for i := range m.lockRows {
		if m.lockRows[i].Granted == "no" {
			waiting++
		}
	}
	summary := fmt.Sprintf(tr("共 %d 条锁记录 · %d 条等待"), len(m.lockRows), waiting)
	ui.Text(c, summary).FontSize(11).Muted()
	ui.Scroll(c).Fill().Gap(2).Children(func() {
		for i := range m.lockRows {
			i := i
			l := &m.lockRows[i]
			ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(3).Children(func() {
				ui.Text(c, l.ID).FontSize(11).Mono().Width(90)
				ui.Text(c, l.User).FontSize(11).Width(110)
				ui.Text(c, l.LockType).FontSize(11).Muted().Width(120)
				ui.Text(c, l.Mode).FontSize(11).Width(110)
				ui.Text(c, l.Target).FontSize(11).Muted().Width(130)
				if l.Granted == "no" {
					ui.Text(c, tr("等待中")).FontSize(11).Color(theme.Danger).Width(70)
				} else {
					ui.Text(c, tr("已授予")).FontSize(11).Muted().Width(70)
				}
				ui.Text(c, firstLine(l.Query)).FontSize(11).Muted().Grow(1)
				m.sessionKillControls(c, l.ID)
			})
		}
	})
	ui.Text(c, tr("结束持锁会话会释放其锁并中断该连接的工作；确认前请核对 ID。")).FontSize(10).Muted()
}
