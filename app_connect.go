package main

// app_connect.go — connection profiles and lifecycle: the connect dialog
// (new, edit, test), save and connect, switch, reconnect, disconnect.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

// persistLastConnect records the pre-connect name when the setting is on.
func (m *model) persistLastConnect(name string) {
	if m.settings.LastConnect != "" {
		m.settings.LastConnect = name
		saveSettings(m.settings)
	}
}

// reconnect drops the dead connection and re-arms its profile. The password
// is re-read from the OS store (the model never kept it).
func (m *model) reconnect(name string) {
	m.closeSessionsForContainer(name)
	if conn := m.conns[name]; conn != nil {
		conn.Close()
		delete(m.conns, name)
	}
	m.activeKey = ""
	m.connectSaved(name)
}

// closeAllSessions closes every dedicated session owned by any console.
func (m *model) closeAllSessions() {
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.sessionConn != nil {
			if con.exec != nil && con.running {
				con.exec.Cancel()
			}
			con.running = false
			con.sessionConn.Close()
			con.sessionConn = nil
		}
	}
}

// closeSessionsForContainer rolls back and closes every dedicated session
// bound to the named connection container (or all containers when name=="").
func (m *model) closeSessionsForContainer(name string) {
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.sessionConn == nil {
			continue
		}
		if name == "" || con.pinnedTo == name || (con.pinnedTo == "" && m.activeKey == name) {
			if con.exec != nil {
				con.exec.Cancel()
			}
			con.running = false
			con.sessionConn.Close()
			con.sessionConn = nil
		}
	}
}

func (m *model) activeConn() *dbConn { return m.conns[m.activeKey] }

// switchConnection is the connection picker's reaction: the panes now address
// a different connection. Clear everything owned by the previous one and load
// the new one's catalog, so a tree row never browses on the wrong connection.
func (m *model) switchConnection(name string) {
	if m.activeKey != name {
		return // a newer switch already happened; do not load a stale choice
	}
	conn := m.conns[name]
	if conn == nil {
		return
	}
	m.schemas, m.schemaErr = nil, ""
	m.catalogGeneration = ""
	m.catalogVersion++
	m.tree.rebuild(nil, m.catalogVersion)
	m.result, m.results, m.messages, m.runErr = nil, nil, nil, ""
	m.browseData, m.browseErr, m.browsing = nil, "", false
	m.browseSchema, m.browseTable, m.browsePage = "", "", 1
	m.detail, m.detailErr = nil, ""
	// Seed from this connection's cached catalog so the tree paints at once,
	// then refresh from the server.
	if cached := cachedSchemas(conn.Profile); len(cached) > 0 {
		m.schemas = cached
		m.catalogGeneration = catalogGenerationFor(conn.Profile)
		conn.setCatalogVersion(m.catalogGeneration)
		m.catalogVersion++
		m.tree.rebuild(m.schemas, m.catalogVersion)
	}
	m.startLoad()
	m.armTxProbe(m.activeTxConn())
	m.requestRepaint()
}

func (m *model) disconnect() {
	conn := m.activeConn()
	if conn == nil {
		return
	}
	m.closeSessionsForContainer(conn.Profile.Name)
	conn.Close()
	m.forgetTxProbe(conn)
	delete(m.conns, conn.Profile.Name)
	// Move to another live connection if there is one.
	for k := range m.conns {
		m.activeKey = k
		break
	}
	if len(m.conns) == 0 {
		m.activeKey = ""
	}
	m.result, m.runErr, m.running = nil, "", false
	m.results, m.resultIdx = nil, 0
	if m.activeKey != "" {
		// Moving to another live connection has the same stale-catalog risk as
		// the picker: reuse the one switch path rather than a partial clear.
		m.switchConnection(m.activeKey)
	} else {
		m.schemas, m.schemaErr = nil, ""
		m.browseData, m.browseErr, m.browsing = nil, "", false
		m.browseSchema, m.browseTable, m.browsePage = "", "", 1
	}
}

func (m *model) startLoadIfConnected() {
	if m.activeConn() != nil {
		m.startLoad()
	} else {
		m.schemas, m.schemaErr = nil, ""
	}
}

// --- actions ---

func (m *model) openDialog() {
	m.editIndex = -1
	m.editing = connProfile{Kind: builtInKind}
	m.portText = ""
	m.password = ""
	m.sshPassword = ""
	m.sshPortText = ""
	m.proxyPortText = ""
	m.proxyPassword = ""
	m.dialogErr = ""
	m.editOpen = true
}

func (m *model) startEdit(i int) {
	if i < 0 || i >= len(m.profiles) {
		return
	}
	p := m.profiles[i]
	m.editIndex = i
	m.editing = p
	m.portText = ""
	if p.Port > 0 {
		m.portText = strconv.Itoa(p.Port)
	}
	m.password = loadStoredSecret(p.Name)
	m.sshPassword = loadStoredSSHSecret(p.Name)
	m.sshPortText = ""
	if p.SSHPort > 0 {
		m.sshPortText = strconv.Itoa(p.SSHPort)
	}
	m.proxyPortText = ""
	if p.ProxyPort > 0 {
		m.proxyPortText = strconv.Itoa(p.ProxyPort)
	}
	if m.editing.SSHAuth == "" {
		m.editing.SSHAuth = "password"
	}
	if m.editing.ProxyType == "" {
		m.editing.ProxyType = proxyTypeSocks5
	}
	m.dialogErr = ""
	m.editOpen = true
}

func (m *model) saveAndConnect() {
	p := m.editing
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		m.dialogErr = "给连接起个名字"
		return
	}
	if fileEngine(p.Kind) {
		// SQLite and DuckDB are embedded: their address is a file path.
		// Blank the network fields so a stale host cannot confuse the UI,
		// but keep File — it is the whole address.
		p.Host, p.Port, p.User, p.Database, p.SSLMode = "", 0, "", "", ""
	} else {
		p.Host = strings.TrimSpace(p.Host)
		if p.Host == "" {
			m.dialogErr = "主机地址必填"
			return
		}
		port := p.Port
		if strings.TrimSpace(m.portText) != "" {
			v, err := strconv.Atoi(strings.TrimSpace(m.portText))
			if err != nil || v < 1 || v > 65535 {
				m.dialogErr = "端口必须是 1..65535 的数字"
				return
			}
			port = v
		}
		if port == 0 {
			port = dbcore.DefaultPort(dbcore.DatabaseKind(p.Kind))
		}
		p.Port = port
		// SSH tunnel fields: validate when enabled (the bastion's port
		// defaults to 22; user and host are required, as in DBeaver).
		if p.SSHEnabled {
			p.SSHHost = strings.TrimSpace(p.SSHHost)
			p.SSHUser = strings.TrimSpace(p.SSHUser)
			if p.SSHHost == "" {
				m.dialogErr = "SSH 主机必填"
				return
			}
			if p.SSHUser == "" {
				m.dialogErr = "SSH 用户必填"
				return
			}
			if p.SSHAuth == "" {
				p.SSHAuth = "password"
			}
			if p.SSHAuth == "key" && strings.TrimSpace(p.SSHKeyPath) == "" {
				m.dialogErr = "SSH 私钥路径必填"
				return
			}
			p.SSHPort = 22
			if strings.TrimSpace(m.sshPortText) != "" {
				v, err := strconv.Atoi(strings.TrimSpace(m.sshPortText))
				if err != nil || v < 1 || v > 65535 {
					m.dialogErr = "SSH 端口必须是 1..65535 的数字"
					return
				}
				p.SSHPort = v
			}
		} else {
			p.SSHHost, p.SSHPort, p.SSHUser, p.SSHAuth, p.SSHKeyPath, p.SSHAgentSocket = "", 0, "", "", "", ""
		}
		// Proxy fields: validated when enabled. The proxy has no default
		// port, so a missing port is a real error, not a fallback.
		if p.ProxyEnabled {
			p.ProxyType = strings.TrimSpace(p.ProxyType)
			if p.ProxyType != proxyTypeSocks5 && p.ProxyType != proxyTypeHTTP {
				m.dialogErr = "代理类型只能是 socks5 或 http"
				return
			}
			p.ProxyHost = strings.TrimSpace(p.ProxyHost)
			if p.ProxyHost == "" {
				m.dialogErr = "代理主机必填"
				return
			}
			if strings.TrimSpace(m.proxyPortText) == "" {
				m.dialogErr = "代理端口必填（无默认值）"
				return
			}
			v, err := strconv.Atoi(strings.TrimSpace(m.proxyPortText))
			if err != nil || v < 1 || v > 65535 {
				m.dialogErr = "代理端口必须是 1..65535 的数字"
				return
			}
			p.ProxyPort = v
		} else {
			p.ProxyType, p.ProxyHost, p.ProxyPort, p.ProxyUser = "", "", 0, ""
		}
	}
	if !sslModeAllowed(p.Kind, p.SSLMode) {
		m.dialogErr = "此引擎不支持该 SSL 模式"
		return
	}
	if m.editIndex >= 0 && m.editIndex < len(m.profiles) {
		old := m.profiles[m.editIndex].Name
		if old != p.Name {
			deleteStoredSecret(old)
		}
		m.profiles[m.editIndex] = p
	} else {
		for _, existing := range m.profiles {
			if existing.Name == p.Name {
				m.dialogErr = "同名连接已存在"
				return
			}
		}
		m.profiles = append(m.profiles, p)
	}
	warned := saveProfiles(m.profiles, map[string]string{p.Name: m.password}, map[string]string{p.Name: m.sshPassword}, map[string]string{p.Name: m.proxyPassword})
	// A failure to write connections.json is fatal for this action: the user
	// would otherwise "connect" with no saved profile and lose the config on
	// the next launch. Surface it and keep the dialog open for a retry.
	for _, w := range warned {
		if strings.HasPrefix(w, tr("无法保存连接配置")) {
			m.dialogErr = w
			return
		}
	}
	if len(warned) > 0 {
		m.toast.Show(tr("已保存（无密码）"), tr("系统凭据库拒绝存储，下次会话需重输"), ui.ToastWarning)
	}
	m.dialogErr = ""
	m.editOpen = false
	m.gen++
	m.connectKey = connectKey{profile: p, password: m.password, sshPassword: m.sshPassword, proxyPassword: m.proxyPassword, gen: m.gen}
	m.requestRepaint()
}

func (m *model) deleteProfile() {
	if m.editIndex >= 0 && m.editIndex < len(m.profiles) {
		name := m.profiles[m.editIndex].Name
		deleteStoredSecret(name)
		m.profiles = append(m.profiles[:m.editIndex], m.profiles[m.editIndex+1:]...)
		saveProfiles(m.profiles, nil, nil, nil)
	}
	m.editOpen = false
}

// deleteProfileAt deletes the profile a navigator row named (the context
// menu's action): same store write as the dialog's 删除, minus the dialog.
func (m *model) deleteProfileAt(i int) {
	if i < 0 || i >= len(m.profiles) {
		return
	}
	name := m.profiles[i].Name
	deleteStoredSecret(name)
	m.profiles = append(m.profiles[:i], m.profiles[i+1:]...)
	saveProfiles(m.profiles, nil, nil, nil)
	m.requestRepaint()
}

// duplicateProfile opens the connection dialog pre-filled with a copy: the
// name suffixed "副本", everything else identical (DBeaver's "create a copy").
func (m *model) duplicateProfile(i int) {
	if i < 0 || i >= len(m.profiles) {
		return
	}
	m.editing = m.profiles[i]
	m.editing.Name = m.profiles[i].Name + "副本"
	m.editIndex = -1 // a new profile, not an edit
	m.password = loadStoredSecret(m.profiles[i].Name)
	m.dialogErr = ""
	m.editOpen = true
	m.requestRepaint()
}

// testConnection arms the dialog's probe with the form's current parameters
// (DBeaver's "Test Connection"): nothing is saved, the outcome lands back in
// the dialog as a message.
func (m *model) testConnection() {
	if m.testing {
		return
	}
	if !sslModeAllowed(m.editing.Kind, m.editing.SSLMode) {
		m.dialogErr = "此引擎不支持该 SSL 模式"
		m.requestRepaint()
		return
	}
	// The dialog edits the ports as TEXT (m.portText and friends) while the
	// profile keeps numbers. Save normalizes them; the probe must do the same,
	// or "test connection" runs with the port the profile had BEFORE the user
	// typed a new one — which is exactly how a probe fails against a form that
	// looks correct.
	p := m.editing
	m.applyPortFields(&p)
	if strings.TrimSpace(p.Name) == "" {
		p.Name = "probe"
	}
	m.gen++
	m.testGen = m.gen
	m.testConnKey = connectKey{profile: p, password: m.password, sshPassword: m.sshPassword, proxyPassword: m.proxyPassword, gen: m.gen}
	m.testing = true
	m.dialogErr = ""
	m.requestRepaint()
}

// applyPortFields copies the dialog's text ports into the profile. An
// unparseable value is left as-is: save reports the error properly, and the
// probe then fails on the real connection rather than on a parse the user
// cannot see.
//
// It also normalizes the disabled-tunnel fields. The dialog keeps a default
// proxy TYPE selected even when the checkbox is off; save clears it, but a
// probe that skips that normalization would try to open a proxy with no host
// and report "代理主机未填" for a connection with no proxy at all.
func (m *model) applyPortFields(p *connProfile) {
	if v := strings.TrimSpace(m.portText); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			p.Port = n
		}
	}
	if p.Port == 0 {
		p.Port = dbcore.DefaultPort(dbcore.DatabaseKind(p.Kind))
	}
	if !p.SSHEnabled {
		p.SSHHost, p.SSHPort, p.SSHUser = "", 0, ""
	} else if v := strings.TrimSpace(m.sshPortText); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			p.SSHPort = n
		}
	}
	if !p.ProxyEnabled {
		p.ProxyType, p.ProxyHost, p.ProxyPort, p.ProxyUser = "", "", 0, ""
	} else if v := strings.TrimSpace(m.proxyPortText); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			p.ProxyPort = n
		}
	}
}

// validateForm is the connection dialog's live hint: what is wrong with the
// form as typed, before the user reaches for save (DBeaver's inline
// validation). It returns "" when the form would save. This is a hint, not
// the gate — saveAndConnect re-validates and reports into dialogErr.
func (m *model) validateForm() string {
	p := m.editing
	if strings.TrimSpace(p.Name) == "" {
		return "给连接起个名字"
	}
	if fileEngine(p.Kind) {
		// Both embedded engines address a file, not a host. An empty path
		// means an in-memory database and needs no directory check.
		if f := strings.TrimSpace(p.File); f != "" && f != ":memory:" {
			if _, err := os.Stat(filepath.Dir(f)); err != nil {
				return "数据库文件所在目录不存在"
			}
		}
		return ""
	}
	if strings.TrimSpace(p.Host) == "" {
		return "主机地址必填"
	}
	if p.Port < 1 || p.Port > 65535 {
		return "端口必须是 1..65535 的数字"
	}
	if strings.TrimSpace(p.User) == "" && !connFieldsFor(p.Kind).UserEmpty {
		return "用户名必填"
	}
	if !sslModeAllowed(p.Kind, p.SSLMode) {
		return "此引擎不支持该 SSL 模式"
	}
	return ""
}

func (m *model) connectSaved(name string) {
	for _, p := range m.profiles {
		if p.Name == name {
			m.gen++
			m.connectKey = connectKey{profile: p, password: loadStoredSecret(name), sshPassword: loadStoredSSHSecret(name), proxyPassword: loadStoredProxySecret(name), gen: m.gen}
			m.requestRepaint()
			return
		}
	}
}

func (m *model) deferConnect(name string) {
	for _, p := range m.profiles {
		if p.Name == name {
			log.Printf("[defer] arming %q gen=%d", name, m.gen+1)
			m.gen++
			m.connectKey = connectKey{profile: p, password: loadStoredSecret(name), sshPassword: loadStoredSSHSecret(name), proxyPassword: loadStoredProxySecret(name), gen: m.gen}
			return
		}
	}
	log.Printf("[defer] profile %q not found (%d profiles)", name, len(m.profiles))
}

func (m *model) startLoad() {
	if m.activeConn() == nil {
		return
	}
	m.gen++
	m.loadKey = loadKey{conn: m.activeConn(), gen: m.gen}
	m.requestRepaint()
}

// --- persistence ---

func (m *model) switchConn(name string) {
	if _, ok := m.conns[name]; ok {
		m.activeKey = name
		m.schemas, m.schemaErr = nil, ""
		m.result, m.messages, m.runErr, m.running = nil, nil, "", false
		m.results, m.resultIdx = nil, 0
		m.browseData, m.browseErr, m.browsing = nil, "", false
		m.browseColFilter, m.browseColValue = "", ""
		m.detail, m.detailErr, m.detailLoading = nil, "", false
		m.startLoad()
		m.armTxProbe(m.activeTxConn())
	}
}
