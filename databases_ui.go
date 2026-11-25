package main

// databases_ui.go — the database browser: list the databases a server hosts
// and open one as its own connection.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// dbKey names one database-list read.
type dbKey struct {
	conn *dbConn
	gen  int
}

// connDBsKey names one navigator database-list request.
type connDBsKey struct {
	profile connProfile
	gen     int
}

// errDatabasesUnsupported is the answer for an engine with no database list.
var errDatabasesUnsupported = errString(tr("该引擎没有数据库列表"))

// startConnDatabases loads one connection's database list in the background.
// It runs through its own effect rather than the browser dialog's, so opening
// the navigator node and opening the dialog cannot cancel each other.
func (m *model) startConnDatabases(name string) {
	p, ok := m.profileByName(name)
	if !ok {
		return
	}
	if !databaseSupported(p.Kind) {
		m.setConnDatabases(name, nil, databaseUnsupportedNote(p.Kind))
		return
	}
	m.connDBsGen++
	m.connDBsKey = connDBsKey{profile: p, gen: m.connDBsGen}
	m.requestRepaint()
}

// setConnDatabases stores a list (or an error) for one connection.
func (m *model) setConnDatabases(name string, names []string, errText string) {
	if m.connDBs == nil {
		m.connDBs = map[string]*connDatabases{}
	}
	m.connDBs[name] = &connDatabases{Names: names, Err: errText, Loaded: true}
}

// useConnDatabase reconnects the profile to another database without cloning
// it: ONE profile reaches every database on the server, which is the shape
// DBeaver presents. The connection target changes; the profile does not.
func (m *model) useConnDatabase(name, db string) {
	p, ok := m.profileByName(name)
	if !ok || db == "" {
		return
	}
	if strings.EqualFold(p.Database, db) {
		return
	}
	p.Database = db
	// The profile is remembered where it is, so the choice survives the
	// session without a second entry in the list.
	for i := range m.profiles {
		if m.profiles[i].Name == name {
			m.profiles[i].Database = db
		}
	}
	saveProfiles(m.profiles, nil, nil, nil)
	// Reconnect onto the new database. The old connection is closed first:
	// leaving it open would keep the previous database's catalog in memory
	// under the same name.
	if conn := m.conns[name]; conn != nil {
		conn.Close()
		delete(m.conns, name)
	}
	m.connectSaved(name)
}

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

// connDatabases is the per-connection list the navigator shows under a
// connection, so ONE profile reaches every database on the server — DBeaver's
// shape — instead of cloning a profile per database.
type connDatabases struct {
	Names []string
	Err   string
	// Loaded distinguishes "not fetched yet" from "fetched, none here": the
	// tree asks once and then never spins on an engine without a list.
	Loaded bool
}

// toggleConnDatabases expands or collapses a connection's database list,
// loading it the first time. Engines with one database per instance report no
// list at all: the row then says why instead of showing an empty node.
func (m *model) toggleConnDatabases(name string) {
	if m.connDBsOpen == nil {
		m.connDBsOpen = map[string]bool{}
	}
	if m.connDBsOpen[name] {
		m.connDBsOpen[name] = false
		m.requestRepaint()
		return
	}
	m.connDBsOpen[name] = true
	if m.connDBs == nil {
		m.connDBs = map[string]*connDatabases{}
	}
	if m.connDBs[name] == nil {
		m.connDBs[name] = &connDatabases{}
	}
	m.requestRepaint()
	if m.connDBs[name].Loaded {
		return
	}
	// The list is read through the same query path the database browser uses,
	// so the two cannot disagree about what a "database" is on this engine.
	m.startConnDatabases(name)
}

// databasesFor reads one connection's database list into the cache. It is
// synchronous on purpose: the list is one small query, and the row shows a
// spinner until it returns.
func (m *model) databasesFor(name string) []string {
	if m.connDBs == nil || m.connDBs[name] == nil {
		return nil
	}
	return m.connDBs[name].Names
}

// dbNodeDN is unused placeholder removed.
