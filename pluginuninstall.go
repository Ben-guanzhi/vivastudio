package main

// pluginuninstall.go — removing an installed plugin and exporting its user data.
//
// Status: active. Stage: added 2026-12-27 (docs/evolution-plan-2.md F1/F2).
//
// AGENTS.md rule 10 requires four things of an uninstall: zero core references
// left, zero orphan processes, an empty registry entry, and exportable user
// data. The order here matters: stop the shared child first so a later
// dbConn.Close() on a stale handle cannot hang on a 5s closeConn timeout,
// then close every model connection and console session that pointed at that
// binary, then clear the settings/registry, then delete only files this app
// manages inside pluginInstallDir(). External paths chosen by the user and
// the bundled runtime plugin are never deleted by an uninstall.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// pluginUninstallReport is the honest outcome of one uninstall. Every count
// is what the code actually did, not what it hoped to do.
type pluginUninstallReport struct {
	Engine       string
	Path         string
	Stopped      int // shared plugin processes killed and reaped
	ClosedConns  int // model connections closed
	ClosedSess   int // dedicated console sessions closed
	RemovedFiles int // managed binaries deleted from pluginInstallDir()
	KeptExternal bool
}

// uninstallTarget decides whether an engine's registration can be uninstalled
// and which binary file (if any) the app is allowed to delete.
//
// A bundled plugin or an env-declared path is not owned by the settings, so
// uninstall refuses rather than deleting a release file or lying about it.
func (m *model) uninstallTarget(engine string) (path string, args []string, err error) {
	engine = strings.ToLower(strings.TrimSpace(engine))
	if engine == "" {
		return "", nil, errors.New("引擎名为空")
	}
	path = strings.TrimSpace(m.settings.PluginPaths[engine])
	if path == "" {
		return "", nil, fmt.Errorf("%s 没有通过插件管理器安装的注册项；随包或环境变量声明的插件请在偏好设置/环境中调整", engineLabel(engine))
	}
	if env := strings.TrimSpace(os.Getenv(engineEnvKey(engine))); env != "" {
		return "", nil, fmt.Errorf("%s 的环境变量 %s 覆盖了该注册项，卸载前请先移除环境变量", engineLabel(engine), engineEnvKey(engine))
	}
	if bundled := bundledPluginPath(); bundled != "" && samePluginPath(bundled, path) {
		return "", nil, fmt.Errorf("%s 使用的是随包插件，不可卸载", engineLabel(engine))
	}
	return path, argsFor(engine, m.settings.PluginArgs), nil
}

// samePluginPath compares two plugin executable paths without assuming the
// spelling survives a round-trip through settings on Windows.
func samePluginPath(a, b string) bool {
	a, b = filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && strings.EqualFold(aa, bb)
}

// managedPluginFile reports whether path is a regular file that lives
// directly inside pluginInstallDir(). Only such files may be deleted by an
// uninstall; a user-supplied binary elsewhere is unregistered, not removed.
func managedPluginFile(path string) bool {
	dir, err := pluginInstallDir()
	if err != nil {
		return false
	}
	clean := filepath.Clean(path)
	if !strings.EqualFold(filepath.Dir(clean), filepath.Clean(dir)) {
		return false
	}
	info, err := os.Stat(clean)
	return err == nil && !info.IsDir()
}

// uninstallPlugin removes one engine's plugin installation:
// stops its shared process, closes all connections and sessions bound to it
// (or to the same binary path), clears the registry, and deletes managed files.
func (m *model) uninstallPlugin(engine string) (pluginUninstallReport, error) {
	rep := pluginUninstallReport{Engine: strings.ToLower(strings.TrimSpace(engine))}
	path, args, err := m.uninstallTarget(engine)
	if err != nil {
		return rep, err
	}
	rep.Path = path

	// 1. Stop the shared child first: reaping it makes every later closeConn
	// fail fast on a broken pipe instead of waiting for a wedged plugin.
	rep.Stopped = pluginHosts.stopForKey(path, args)

	// 2. Close every model connection and console session using this binary
	// or declared for this engine. A single binary can serve several engines
	// via argv; killing the child closes all of them, so their handles must
	// not be left in the model pointing at a dead process.
	for name, conn := range m.conns {
		if conn == nil {
			continue
		}
		if !samePluginPath(conn.pluginPath, path) && !strings.EqualFold(conn.Profile.Kind, rep.Engine) {
			continue
		}
		m.closeSessionsForContainer(name)
		conn.mu.Lock()
		conn.dead = true
		conn.mu.Unlock()
		conn.Close()
		delete(m.conns, name)
		rep.ClosedConns++
	}
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.sessionConn == nil {
			continue
		}
		if !samePluginPath(con.sessionConn.pluginPath, path) && !strings.EqualFold(con.sessionConn.Profile.Kind, rep.Engine) {
			continue
		}
		if con.exec != nil {
			con.exec.Cancel()
		}
		con.running = false
		con.sessionConn.Close()
		con.sessionConn = nil
		rep.ClosedSess++
	}
	if _, still := m.conns[m.activeKey]; !still {
		m.activeKey = ""
		m.result, m.results, m.resultIdx, m.messages = nil, nil, 0, nil
		m.runErr, m.running, m.browseData = "", false, nil
		m.endRun()
	}
	m.refreshDerivedViews()

	// 3. Clear the registration and reload the registry from the remaining
	// settings/env/bundled declarations.
	delete(m.settings.PluginPaths, rep.Engine)
	delete(m.settings.PluginArgs, rep.Engine)
	saveSettings(m.settings)
	plugins.loadWithArgs(m.settings.PluginPaths, m.settings.PluginArgs)

	// 4. Delete only files this app downloaded into its own plugin directory.
	// Also clean older versioned builds of the same engine so an upgrade
	// does not leave orphan binaries behind.
	if managedPluginFile(path) {
		if err := os.Remove(filepath.Clean(path)); err == nil {
			rep.RemovedFiles++
		}
	} else {
		rep.KeptExternal = true
	}
	if dir, err := pluginInstallDir(); err == nil {
		prefix := "viva-sqlplugin-" + rep.Engine + "-"
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
					continue
				}
				old := filepath.Join(dir, e.Name())
				if err := os.Remove(old); err == nil {
					rep.RemovedFiles++
				}
			}
		}
	}
	return rep, nil
}

// pluginUserData is the exportable, non-secret state belonging to one engine:
// its saved connection profiles and the plugin registration it was using.
// Passwords and SSH/proxy secrets are never part of connProfile — they live
// in the OS secret store under "<name>", "<name>:ssh", "<name>:proxy".
type pluginUserData struct {
	Engine        string        `json:"engine"`
	PluginPath    string        `json:"pluginPath,omitempty"`
	PluginArgs    string        `json:"pluginArgs,omitempty"`
	Profiles      []connProfile `json:"profiles"`
	PasswordsNote string        `json:"note"`
}

// exportPluginUserDataJSON builds the JSON document for one engine's user
// data. The profile list is always present (as an empty array when there are
// none), so "no profiles" is distinguishable from "failed to export".
func exportPluginUserDataJSON(profiles []connProfile, engine string, pluginPath, argsJSON string) ([]byte, error) {
	mine := make([]connProfile, 0)
	for _, p := range profiles {
		if strings.EqualFold(p.Kind, engine) {
			mine = append(mine, p)
		}
	}
	doc := pluginUserData{
		Engine:        strings.ToLower(strings.TrimSpace(engine)),
		PluginPath:    pluginPath,
		PluginArgs:    argsJSON,
		Profiles:      mine,
		PasswordsNote: "密码/SSH/代理凭据保存在操作系统凭据库中，未包含在导出文件中。",
	}
	return json.MarshalIndent(doc, "", "  ")
}

// exportPluginUserData writes the JSON document to path. The caller picks the
// destination with the native save dialog; cancellation is not an error here.
func exportPluginUserData(path string, profiles []connProfile, engine, pluginPath, argsJSON string) error {
	data, err := exportPluginUserDataJSON(profiles, engine, pluginPath, argsJSON)
	if err != nil {
		return err
	}
	return atomicWrite(path, data)
}

// uninstallReportText states what actually happened, including the kept
// external binary when there is one — never claim a file was deleted unless
// os.Remove succeeded.
func uninstallReportText(rep pluginUninstallReport) string {
	parts := []string{
		fmt.Sprintf(tr("已注销 %s 插件"), engineLabel(rep.Engine)),
		fmt.Sprintf(tr("关闭连接 %d"), rep.ClosedConns),
	}
	if rep.ClosedSess > 0 {
		parts = append(parts, fmt.Sprintf(tr("关闭独立会话 %d"), rep.ClosedSess))
	}
	if rep.Stopped > 0 {
		parts = append(parts, fmt.Sprintf(tr("停止子进程 %d"), rep.Stopped))
	}
	if rep.RemovedFiles > 0 {
		parts = append(parts, fmt.Sprintf(tr("删除文件 %d"), rep.RemovedFiles))
	}
	if rep.KeptExternal {
		parts = append(parts, tr("外部插件文件已保留"))
	}
	return strings.Join(parts, " · ")
}
