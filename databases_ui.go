package main

// databases_ui.go — the database browser: list the databases a server hosts
// and open one as its own connection.

import (
	"github.com/vivaui/viva/ui"
)

// dbKey names one database-list read.
type dbKey struct {
	conn *dbConn
	gen  int
}

// errDatabasesUnsupported is the answer for an engine with no database list.
var errDatabasesUnsupported = errString(tr("该引擎没有数据库列表"))

// errString is a plain error built from a translated message.
type errString string

func (e errString) Error() string { return string(e) }

// openDatabaseBrowser opens the list for the named connection, connecting
// first when it is not live yet.
func (m *model) openDatabaseBrowser(name string) {
	p, ok := m.profileByName(name)
	if !ok {
		return
	}
	m.dbListOpen = true
	m.dbListSrc = name
	m.dbListItems = nil
	m.dbListErr = ""
	m.dbListLoading = false
	// The list needs a live connection; arm the connect first and the list
	// follows on the next paint (see the Take handling).
	if m.conns[name] == nil {
		m.connectSaved(name)
		return
	}
	m.startDatabases()
	if !databaseSupported(p.Kind) {
		m.dbListErr = databaseUnsupportedNote(p.Kind)
	}
}

// databaseSupported reports whether the engine has a database list.
func databaseSupported(kind string) bool {
	_, ok := databaseListSQL(kind)
	return ok
}

// startDatabases arms the list read for the browser's source connection.
func (m *model) startDatabases() {
	conn := m.conns[m.dbListSrc]
	if conn == nil || m.dbListLoading {
		return
	}
	if !databaseSupported(conn.Profile.Kind) {
		m.dbListErr = databaseUnsupportedNote(conn.Profile.Kind)
		return
	}
	m.gen++
	m.dbListKey = dbKey{conn: conn, gen: m.gen}
	m.dbListLoading = true
	m.dbListErr = ""
	m.requestRepaint()
}

// databaseBrowserDialog renders the list. Each row opens that database as a
// connection of its own: PostgreSQL, MySQL and SQL Server all pin one
// database per connection, so a new profile is the honest way to reach
// another one.
func (m *model) databaseBrowserDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.dbListOpen, tr("浏览数据库"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, m.dbListSrc).FontSize(13).Bold()
				if m.dbListLoading {
					ui.Spinner(c)
				}
				ui.Spacer(c)
				if ui.Button(c, tr("↻ 刷新")).Ghost().Small().Clicked() {
					c.After(func() { m.startDatabases() })
				}
			})
			switch {
			case m.dbListErr != "":
				ui.Text(c, m.dbListErr).FontSize(12).Color(theme.Danger)
			case m.dbListLoading:
				ui.Text(c, tr("正在读取数据库列表…")).FontSize(12).Muted()
			case len(m.dbListItems) == 0:
				ui.Text(c, tr("服务器没有报告任何数据库。")).FontSize(12).Muted()
			default:
				ui.Scroll(c).Height(300).FillWidth().Gap(4).Children(func() {
					for i := range m.dbListItems {
						i := i
						d := m.dbListItems[i]
						ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
							ui.Text(c, d.Name).FontSize(12).Mono().Grow(1)
							if d.Owner != "" {
								ui.Text(c, d.Owner).FontSize(10).Muted().Width(110)
							}
							if d.Extra != "" {
								ui.Text(c, d.Extra).FontSize(10).Muted().Width(90)
							}
							if m.conns[m.dbListSrc] != nil {
								if ui.Button(c, tr("打开")).Ghost().XSmall().Clicked() {
									c.After(func() { m.openDatabase(m.dbListSrc, d.Name) })
								}
							}
						})
					}
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.dbListOpen = false
			}
		})
	})
}

// openDatabase clones the source profile, pins it to the chosen database and
// connects. The stored secrets are copied to the new name so the clone
// authenticates without asking again.
func (m *model) openDatabase(srcName, db string) {
	src, ok := m.profileByName(srcName)
	if !ok || db == "" {
		return
	}
	existing := m.profiles
	clone := cloneProfileForDatabase(src, db, existing)
	m.profiles = append(m.profiles, clone)
	warned := saveProfiles(m.profiles,
		map[string]string{clone.Name: loadStoredSecret(srcName)},
		map[string]string{clone.Name: loadStoredSSHSecret(srcName)},
		map[string]string{clone.Name: loadStoredProxySecret(srcName)})
	if len(warned) > 0 {
		m.toast.Show(tr("已添加连接（凭据未全部保存）"), "", ui.ToastWarning)
	}
	m.dbListOpen = false
	m.connectSaved(clone.Name)
}

// profileByName finds a saved profile.
func (m *model) profileByName(name string) (connProfile, bool) {
	for _, p := range m.profiles {
		if p.Name == name {
			return p, true
		}
	}
	return connProfile{}, false
}
