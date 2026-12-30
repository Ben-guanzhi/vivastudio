package main

// favorites.go — bookmarked tables (DBeaver's Favorites). A favourite is a
// connection + schema + table triple: the same table name on two connections
// is two different places. The list lives in settings and survives restarts.

import "github.com/vivaui/viva/ui"

// isFavorite reports whether a table is bookmarked on the named connection.
func (m *model) isFavorite(conn, schema, table string) bool {
	for _, f := range m.settings.Favorites {
		if f.Conn == conn && f.Schema == schema && f.Table == table {
			return true
		}
	}
	return false
}

// toggleFavorite adds or removes a table and persists the choice.
func (m *model) toggleFavorite(conn, schema, table string) {
	out := m.settings.Favorites[:0]
	found := false
	for _, f := range m.settings.Favorites {
		if f.Conn == conn && f.Schema == schema && f.Table == table {
			found = true
			continue
		}
		out = append(out, f)
	}
	if !found {
		out = append(out, favorite{Conn: conn, Schema: schema, Table: table})
	}
	m.settings.Favorites = out
	saveSettings(m.settings)
	m.requestRepaint()
}

// favoriteLabel names a bookmark in the toolbar menu. The connection is
// included only when more than one is configured, matching the tree's
// schema-qualified names.
func (m *model) favoriteLabel(f favorite) string {
	if len(m.conns) > 1 && f.Conn != "" {
		return f.Conn + " · " + f.Schema + "." + f.Table
	}
	if f.Schema != "" {
		return f.Schema + "." + f.Table
	}
	return f.Table
}

// openFavorite jumps to a bookmark: switch connections when needed (the
// favourite names one other than the active one), then open its data page.
func (m *model) openFavorite(f favorite) {
	if f.Conn == "" || f.Table == "" {
		return
	}
	if _, ok := m.conns[f.Conn]; !ok {
		m.toast.Show(tr("收藏的连接未打开"), f.Conn, ui.ToastWarning)
		return
	}
	if m.activeKey != f.Conn {
		m.activeKey = f.Conn
		m.schemas, m.schemaErr = nil, ""
		m.result, m.results = nil, nil
		m.browseData, m.browseTable = nil, ""
		m.armTxProbe(m.activeTxConn())
	}
	m.openTable(f.Schema, f.Table)
}
