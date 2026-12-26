package main

// runpanel_ui.go — the running-query panel.
//
// A statement that takes a minute says nothing about itself: the spinner
// spins and the user waits. The panel names the statement, the connection it
// runs on and how long it has been running, and offers the stop button
// next to it — the thing a person actually wants while a query hangs.

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

// runElapsed is how long the statement has been running.
func (m *model) runElapsed() time.Duration {
	if m.runStarted.IsZero() {
		return 0
	}
	return time.Since(m.runStarted)
}

// runPanel renders the running-query panel. It is empty when nothing runs.
func (m *model) runPanel(c ui.C) {
	if !m.running {
		return
	}
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).PadX(8).PadY(4).
		Radius(6).Background(theme.Card).Children(func() {
		ui.Spinner(c)
		label := tr("正在执行")
		if m.runCancelled {
			label = tr("正在取消")
		}
		ui.Text(c, label).FontSize(11).Bold().Color(theme.Foreground)
		if purpose := m.getRunPurpose(); purpose != "" {
			ui.Text(c, tr(purposeLabel(purpose))).FontSize(11).Color(theme.Accent)
		}
		if m.runConn != "" {
			ui.Text(c, m.runConn).FontSize(11).Muted()
		}
		ui.Text(c, fmt.Sprintf(tr("已用时 %s"), formatElapsed(m.runElapsed()))).
			FontSize(11).Muted().Mono()
		ui.Spacer(c)
		if m.runSQL != "" {
			// The statement itself, on one line: what is running is the
			// first thing a user wants to know.
			ui.Text(c, oneLineSQL(m.runSQL)).FontSize(11).Mono().Muted().Grow(1)
		}
		if !m.runCancelled {
			if ui.Button(c, tr("停止")).Outline().XSmall().Clicked() {
				c.After(func() { m.cancelQuery() })
			}
		}
	})
}

// formatElapsed renders a duration the way a person reads it: seconds under
// a minute, then minutes and seconds.
func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// oneLineSQL collapses a statement to a single line, so the panel stays one
// row tall whatever the script looks like.
func oneLineSQL(sql string) string {
	text := strings.Join(strings.Fields(sql), " ")
	if len(text) > 120 {
		return text[:120] + "…"
	}
	return text
}
