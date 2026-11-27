package main

// plugindl_ui.go — the plugin manager dialog: read a catalog, download a
// build, and register it so the engine becomes usable.

import (
	"os"

	"github.com/vivaui/viva/ui"
)

// plugCatKey names one catalog read.
type plugCatKey struct {
	url string
	gen int
}

// plugDlKey names one plugin download. Every field is a comparable string so
// the whole key can be an effect key (a catalogEntry carries a slice and
// cannot be one).
type plugDlKey struct {
	engine, version, os, arch, url, sha string
	gen                                 int
}

// entry rebuilds the catalog entry the download key describes.
func (k plugDlKey) entry() catalogEntry {
	return catalogEntry{
		Engine: k.engine, Version: k.version, OS: k.os, Arch: k.arch,
		URL: k.url, SHA256: k.sha, Args: []string{k.engine},
	}
}

// openPluginManager opens the manager and reads the catalog.
func (m *model) openPluginManager() {
	m.plugOpen = true
	m.plugErr = ""
	m.plugEntries = nil
	m.plugInstalling = ""
	if m.settings.PluginCatalogURL == "" {
		m.plugErr = tr("先设置插件目录地址（例如 https://example.com/vivastudio-plugins.json）。")
		return
	}
	if m.plugLoading {
		return
	}
	m.startPluginCatalog()
}

// startPluginCatalog arms the catalog read.
func (m *model) startPluginCatalog() {
	url := m.settings.PluginCatalogURL
	if url == "" || m.plugLoading {
		return
	}
	m.gen++
	m.plugCatKey = plugCatKey{url: url, gen: m.gen}
	m.plugLoading = true
	m.plugErr = ""
	m.requestRepaint()
}

// startPluginDownload arms the download of one catalog entry.
func (m *model) startPluginDownload(e catalogEntry) {
	// Fail early on a directory the process cannot create, rather than in
	// the worker where the message would arrive much later.
	if _, err := pluginInstallDir(); err != nil {
		m.plugErr = err.Error()
		return
	}
	m.gen++
	m.plugDlKey = plugDlKey{
		engine: e.Engine, version: e.Version, os: e.OS, arch: e.Arch,
		url: e.URL, sha: e.SHA256, gen: m.gen,
	}
	m.plugInstalling = e.Engine
	m.plugErr = ""
	m.requestRepaint()
}

// pluginManagerDialog renders the catalog.
func (m *model) pluginManagerDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.plugOpen, tr("插件管理"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("插件目录地址")).FontSize(11).Muted()
				ui.TextField(c, &m.settings.PluginCatalogURL, "", "https://…/plugins.json").Grow(1)
				if ui.Button(c, tr("读取目录")).Outline().Small().Clicked() {
					c.After(func() {
						saveSettings(m.settings)
						m.openPluginManager()
					})
				}
				if m.plugLoading {
					ui.Spinner(c)
				}
			})
			if m.plugErr != "" {
				ui.Text(c, m.plugErr).FontSize(11).Color(theme.Danger)
			}
			if len(m.plugEntries) == 0 {
				if !m.plugLoading && m.plugErr == "" {
					ui.Text(c, tr("目录里没有可用的插件。")).FontSize(12).Muted()
				}
				return
			}
			ui.Scroll(c).Height(300).FillWidth().Gap(4).Children(func() {
				for i := range m.plugEntries {
					i := i
					e := m.plugEntries[i]
					ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
						ui.Text(c, engineLabel(e.Engine)).FontSize(12).Grow(1)
						ui.Text(c, e.Version).FontSize(10).Mono().Muted().Width(70)
						statusText := tr("未安装")
						statusColor := theme.Muted
						if path := m.installedPluginPath(e.Engine); path != "" {
							installed := versionFromPluginPath(path)
							if installed != "" && isNewerVersion(installed, e.Version) {
								statusText = tr("有更新")
								statusColor = theme.Danger
							} else {
								statusText = tr("已注册")
								statusColor = theme.Success
							}
						}
						ui.Text(c, statusText).FontSize(10).Color(statusColor).Width(60)
						if m.plugInstalling == e.Engine {
							ui.Spinner(c)
						} else if ui.Button(c, tr("下载并注册")).Ghost().XSmall().Clicked() {
							c.After(func() { m.startPluginDownload(e) })
						}
					})
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.plugOpen = false
			}
		})
	})
}

// installedPluginPath reports the plugin path already registered for an
// engine, or "" when there is none.
func (m *model) installedPluginPath(engine string) string {
	path := m.settings.PluginPaths[engine]
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// registerDownloadedPlugin points the engine at a freshly installed build
// and reloads the registry, so the engine becomes usable immediately.
func (m *model) registerDownloadedPlugin(engine, path string) {
	if m.settings.PluginPaths == nil {
		m.settings.PluginPaths = map[string]string{}
	}
	m.settings.PluginPaths[engine] = path
	saveSettings(m.settings)
	plugins.loadWith(m.settings.PluginPaths)
	m.toast.Show(tr("插件已安装并注册"), engineLabel(engine), ui.ToastSuccess)
}
