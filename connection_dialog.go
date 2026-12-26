package main

// connection_dialog.go - the new/edit connection dialog and its per-engine
// field gating.
//
// Status: active. Stage: extracted from page.go (2026-12-26) and wired to
// connFieldCapabilities (docs/evolution-plan-2.md F3). Which SSL modes and
// connection fields an engine actually consumes is a fact from dbcore's
// spec.go / DSN builders, not a single global list.

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

// connectionModal is the new/edit connection dialog.
func (m *model) connectionModal(c ui.C) {
	theme := c.Theme()
	if m.dlgKindPrev != m.editing.Kind {
		m.dlgKindPrev = m.editing.Kind
		// Switching engines can land on an SSL mode the new driver ignores
		// or rejects (e.g. MySQL require -> DM, which hides the SSL row).
		// Reset to the new engine's default rather than trapping the user.
		if !sslModeAllowed(m.editing.Kind, m.editing.SSLMode) {
			m.editing.SSLMode = ""
		}
	}
	ui.Modal(c, &m.editOpen, dialogTitle(m.editIndex), func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(10).Items(ui.End).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, tr("名称")).FontSize(11).Muted()
					ui.TextField(c, &m.editing.Name, tr("名称"), "local dev")
				})
				ui.Column(c).Width(180).Gap(4).Children(func() {
					ui.Text(c, tr("引擎")).FontSize(11).Muted()
					ui.Select(c, &m.editing.Kind, engineChoices(), engineLabel)
				})
			})
			if m.editing.Kind == builtInKind || m.editing.Kind == "duckdb" {
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("数据库文件")).FontSize(11).Muted()
						hint := tr("C:\\data\\app.db（空 = :memory:）")
						if m.editing.Kind == "duckdb" {
							hint = tr("C:\\data\\app.duckdb（空 = 内存数据库）")
						}
						ui.TextField(c, &m.editing.File, tr("文件"), hint)
					})
					if ui.Button(c, tr("浏览…")).Outline().Clicked() {
						m.pickDBFile()
					}
				})
			} else {
				declared, hasPlugin := pluginFor(m.editing.Kind)
				switch {
				case isBuiltInKind(m.editing.Kind):
					ui.Text(c, tr("内置引擎，无需插件。")).FontSize(11).Muted()
				case !hasPlugin:
					ui.Text(c, fmt.Sprintf(tr("此引擎需要插件：设置 %s 后重启"), engineEnvKey(m.editing.Kind))).
						FontSize(12).Color(theme.Danger)
				default:
					ui.Text(c, tr("插件: ")+declared.Path).FontSize(11).Muted().Mono()
				}
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Column(c).Grow(2).Gap(4).Children(func() {
						ui.Text(c, tr("主机")).FontSize(11).Muted()
						ui.TextField(c, &m.editing.Host, tr("主机"), "localhost")
					})
					ui.Column(c).Width(100).Gap(4).Children(func() {
						ui.Text(c, tr("端口")).FontSize(11).Muted()
						ui.TextField(c, &m.portText, tr("端口"), portDefault(m.editing.Kind))
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("数据库")).FontSize(11).Muted()
						ui.TextField(c, &m.editing.Database, tr("数据库"), "")
					})
				})
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("用户")).FontSize(11).Muted()
						ui.TextField(c, &m.editing.User, tr("用户"), "")
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, tr("密码")).FontSize(11).Muted()
						ui.TextField(c, &m.password, tr("密码"), "").Secure()
					})
				})
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					if modes := sslModesFor(m.editing.Kind); len(modes) > 0 {
						ui.Text(c, "SSL").FontSize(11).Muted()
						ui.Select(c, &m.editing.SSLMode, modes, sslModeLabel).Grow(1)
					}
					// The driver-property editor (DBeaver's JDBC properties):
					// named options handed straight to the engine's Go driver.
					if ui.Button(c, tr("驱动属性…")).Ghost().Small().Clicked() {
						c.After(func() { m.openDriverParams() })
					}
				})
				// Client certificates only reach the server for drivers that
				// read them (postgres spec.go, mysql tls.go) and never under
				// SSL disable. The paths are typed (or pasted) as PEM paths.
				if certFieldVisible(m.editing.Kind, m.editing.SSLMode) {
					ui.Text(c, tr("客户端证书（PEM 路径，引擎直接读取）")).FontSize(10).Muted()
					certRow := func(label string, target *string) {
						ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
							ui.Text(c, label).FontSize(11).Muted().Width(64)
							ui.TextField(c, target, "", `C:\certs\client.pem`).Grow(1)
						})
					}
					certRow(tr("证书"), &m.editing.SSLCert)
					certRow(tr("私钥"), &m.editing.SSLKey)
					certRow(tr("CA"), &m.editing.SSLRoot)
				}
				// The transaction isolation level: how strict the server is
				// when a transaction reads rows another one is changing. The
				// choice is offered only to the engines this client can set it
				// for — a control that does nothing is worse than no control.
				if isolationSupported(m.editing.Kind) {
					ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
						ui.Text(c, tr("隔离级别")).FontSize(11).Muted()
						ui.Select(c, &m.editing.Isolation, isolationIDs(), isolationLabel).Grow(1)
						ui.Text(c, isolationNote(m.editing.Isolation, m.editing.Kind)).FontSize(10).Muted()
					})
				}
				// Read-only connection: a single switch whose effect is
				// enforced on the connection itself, not just in the dialogs
				// that happen to ask first.
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Checkbox(c, &m.editing.ReadOnly, tr("只读连接（拒绝所有写语句）")).Clicked()
					ui.Text(c, tr("在连接层拦截写入：编辑器、设计器、导入、传输与维护动作都受此限。")).FontSize(10).Muted()
				})
				// The connection's color: the band that marks its rows and its
				// console (DBeaver's connection color). 无色 is a valid choice.
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(c, tr("颜色")).FontSize(11).Muted()
					band := func(color string) ui.Box {
						r := ui.Row(c).Width(20).Height(18).Radius(4).Children(func() {})
						if color == "" {
							r = r.Border(1, theme.Border)
						} else {
							switch color {
							case "chart1":
								r = r.Background(theme.Chart[0])
							case "chart2":
								r = r.Background(theme.Chart[1])
							case "chart3":
								r = r.Background(theme.Chart[2])
							case "chart4":
								r = r.Background(theme.Chart[3])
							case "chart5":
								r = r.Background(theme.Chart[4])
							}
						}
						return r
					}
					if band("").Clicked() {
						c.After(func() { m.editing.Color = "" })
					}
					for _, cc := range connectionColors {
						cc := cc
						if band(cc).Clicked() {
							c.After(func() { m.editing.Color = cc })
						}
					}
					ui.Spacer(c)
					ui.Text(c, func() string {
						if m.editing.Color == "" {
							return tr("无色")
						}
						return m.editing.Color
					}()).FontSize(10).Muted()
				})
				// The SSH tunnel section (DBeaver's SSH tab): off by default;
				// enabled shows the bastion fields. The database's host/port
				// stay as-is — they are the endpoint AS SEEN FROM the bastion.
				if connFieldsFor(m.editing.Kind).Tunnel {
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if ui.Checkbox(c, &m.editing.SSHEnabled, tr("SSH 隧道")).Clicked() {
							c.After(func() {})
						}
						ui.Spacer(c)
						ui.Text(c, tr("经跳板机转发数据库端口")).FontSize(10).Muted()
					})
					if m.editing.SSHEnabled {
						ui.Row(c).FillWidth().Gap(10).Children(func() {
							ui.Column(c).Grow(2).Gap(4).Children(func() {
								ui.Text(c, tr("SSH 主机")).FontSize(11).Muted()
								ui.TextField(c, &m.editing.SSHHost, tr("跳板机"), "bastion.example.com")
							})
							ui.Column(c).Width(100).Gap(4).Children(func() {
								ui.Text(c, tr("SSH 端口")).FontSize(11).Muted()
								ui.TextField(c, &m.sshPortText, "22", "22")
							})
							ui.Column(c).Grow(1).Gap(4).Children(func() {
								ui.Text(c, tr("SSH 用户")).FontSize(11).Muted()
								ui.TextField(c, &m.editing.SSHUser, tr("用户"), "")
							})
						})
						ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(c, tr("认证")).FontSize(11).Muted()
							ui.Select(c, &m.editing.SSHAuth, sshAuthChoices(), sshAuthLabel).Grow(1)
							ui.Column(c).Grow(2).Gap(4).Children(func() {
								switch m.editing.SSHAuth {
								case "key":
									ui.Text(c, tr("私钥文件")).FontSize(11).Muted()
									ui.TextField(c, &m.editing.SSHKeyPath, tr("OpenSSH 私钥"), `C:\Users\me\.ssh\id_ed25519`)
								case "agent":
									// The socket is optional: empty means the
									// platform default, which is what most
									// users want.
									ui.Text(c, tr("Agent 套接字（留空 = 系统默认）")).FontSize(11).Muted()
									ui.TextField(c, &m.editing.SSHAgentSocket, tr("SSH_AUTH_SOCK 或 tcp://host:port"), "")
								default:
									ui.Text(c, tr("SSH 密码")).FontSize(11).Muted()
									ui.TextField(c, &m.sshPassword, tr("SSH 密码"), "").Secure()
								}
							})
						})
					}
				}
				// The connection proxy section: route the database connection
				// through a SOCKS5 or HTTP proxy. Same shape as SSH — one
				// toggle, then the proxy's fields; the database's host/port
				// stay as the endpoint AS SEEN FROM the proxy.
				if connFieldsFor(m.editing.Kind).Tunnel {
					ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if ui.Checkbox(c, &m.editing.ProxyEnabled, tr("连接代理")).Clicked() {
							c.After(func() {})
						}
						ui.Spacer(c)
						ui.Text(c, tr("经 SOCKS5 / HTTP 代理转发数据库连接")).FontSize(10).Muted()
					})
					if m.editing.ProxyEnabled {
						ui.Row(c).FillWidth().Gap(10).Children(func() {
							ui.Text(c, tr("代理类型")).FontSize(11).Muted().Width(80)
							ui.Select(c, &m.editing.ProxyType, proxyTypeChoices(), proxyTypeLabel).Grow(1)
						})
						ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(c, tr("代理主机")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.editing.ProxyHost, tr("代理地址"), "proxy.example.com").Grow(1)
							ui.Text(c, tr("代理端口")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.proxyPortText, tr("端口"), "1080")
						})
						ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(c, tr("代理用户名")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.editing.ProxyUser, tr("用户名"), "").Grow(1)
							ui.Text(c, tr("代理密码")).FontSize(11).Muted().Width(80)
							ui.TextField(c, &m.proxyPassword, tr("密码"), "").Secure().Grow(1)
						})
					}
				}
				// The navigator folder (DBeaver's connection folders): one
				// folder groups the profile under a collapsible branch.
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.Text(c, tr("文件夹")).FontSize(11).Muted()
					ui.TextField(c, &m.editing.Folder, tr("文件夹"), tr("生产 / 本地")).Grow(1)
				})
			}
			if m.dialogErr != "" {
				ui.Text(c, m.dialogErr).FontSize(12).Color(theme.Danger)
			} else if hint := m.validateForm(); hint != "" {
				// The live hint: what is missing, before the user tries to
				// save. It replaces the error slot when nothing errored yet.
				ui.Text(c, tr("提示：")+hint).FontSize(11).Color(theme.MutedForeground)
			}
			if m.testOk != "" && m.dialogErr == "" && !m.testing {
				ui.Text(c, m.testOk).FontSize(12).Color(theme.Success)
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if m.editIndex >= 0 {
				if ui.Button(c, tr("删除")).DestructiveOutline().Clicked() {
					c.After(func() { m.deleteProfile() })
				}
			}
			ui.Spacer(c)
			if ui.Button(c, tr("测试连接")).Outline().Small().Disabled(m.testing).Tooltip(tr("用当前表单的参数试连（不保存）")).Clicked() {
				c.After(func() { m.testConnection() })
			}
			if m.testing {
				ui.Spinner(c)
			}
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.editOpen = false
			}
			if ui.Button(c, tr("保存并连接")).Clicked() {
				c.After(func() { m.saveAndConnect() })
			}
		})
	})
}

func sslModeLabel(mode string) string {
	if mode == "" {
		return tr("默认")
	}
	return mode
}
