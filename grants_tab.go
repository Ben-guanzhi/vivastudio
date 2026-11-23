package main

// grants_tab.go — the structure page's 授权 tab: who can do what to this
// table, plus the connection's user/role catalog. Read-only: granting and
// revoking belong to the server's own tooling, and a wrong GRANT is the kind
// of write a viewer should not make easy.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// detailGrantsTab renders the privilege list and the user catalog. Both
// halves degrade to an explanatory line on an engine without a privilege
// system, the way the CHECK tab does for SQLite.
func (m *model) detailGrantsTab(c ui.C) {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	if !grantsSupported(conn.Profile.Kind) {
		ui.Text(c, tr("此引擎没有权限系统（SQLite 与 KV 引擎）：没有可显示的授权。")).FontSize(11).Muted()
		return
	}
	if m.detail == nil {
		return
	}
	// The privilege rows.
	ui.Text(c, tr("此表的授权")).FontSize(12).Bold().Muted()
	if len(m.detail.Grants) == 0 {
		ui.Text(c, tr("没有授权记录（或当前用户看不到别人的授权）。")).FontSize(11).Muted()
	} else {
		for _, g := range m.detail.Grants {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, g.Grantee).FontSize(12).Mono().Width(140)
				ui.Text(c, g.Privilege).FontSize(11).Width(110)
				ui.Text(c, tr("可转授: ")+normalizeGrantable(g.Grantable)).FontSize(10).Muted().Width(90)
				ui.Text(c, tr("授予者: ")+g.Grantor).FontSize(10).Muted().Grow(1)
			})
		}
	}
	// The user catalog.
	ui.Text(c, tr("用户与角色")).FontSize(12).Bold().Muted()
	if !usersSupported(conn.Profile.Kind) {
		ui.Text(c, tr("此引擎没有用户目录。")).FontSize(11).Muted()
		return
	}
	if len(m.detail.Users) == 0 {
		ui.Text(c, tr("没有用户记录。")).FontSize(11).Muted()
		return
	}
	for _, u := range m.detail.Users {
		detail := ""
		if u.Detail != "" && u.Detail != "-" {
			detail = fmt.Sprintf(" (%s)", u.Detail)
		}
		ui.Text(c, u.Name+detail).FontSize(11).Mono()
	}
}
