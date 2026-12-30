package main

// plugindl_ui.go — the plugin manager dialog: read a catalog, download a
// build, and register it so the engine becomes usable.

import (
	"encoding/json"
	"os"
	"sort"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// plugCatKey names one catalog read.
type plugCatKey struct {
	url        string
	gen        int
	requireSig bool // 抓取时的兼容窗口状态：关窗后缺信任包的条目不进列表
}

// catalogLanding 是一次目录读取的**完整**结果：可下载的插件条目 + 扩展条目。
//
// 2026-12-17（M13）：此前 plugCat 与 plugExt 是两个独立 effect，同一 URL
// 各发一次 GET（旧注释原话"合并成一个请求需要共享缓存，留待市场专项"）。
// 合并的正确做法不是加缓存，而是让**一次读取带回两半**：一个 effect、一次
// 请求，两半在同一个结果里落地——天然同进同退，也不会出现"插件列表已刷新、
// 扩展列表还是旧的"这种半新半旧状态。
type catalogLanding struct {
	plugins    []catalogEntry
	extensions []catalogComponent
}

// plugDlKey names one plugin download. Every field is comparable — strings
// plus the entry's attestation POINTER (a catalogEntry carries a slice and
// cannot be a key). The attestation rides in the key, not in model state:
// the effect worker reads its OWN key snapshot, so two queued downloads
// cannot race the model field (the window thread writes, the worker reads).
type plugDlKey struct {
	engine, version, os, arch, url, sha string
	// argsJSON is the catalog entry's argv, JSON-encoded. A key must be
	// comparable, so the []string itself cannot ride here; encode once when the
	// download is armed and decode in entry().
	argsJSON string
	att      *catalogAttestation
	trust    *pluginTrust
	gen      int
}

// pluginProvenanceText 格式化一条目录项的溯源/SBOM 信息，供"查看溯源"展示。
// 纯函数、不碰 UI 状态；缺字段如实写"—"，不编造。
func pluginProvenanceText(e catalogEntry) string {
	a := e.Attestation
	if a == nil {
		return tr("该插件未附信任包（UNSIGNED，兼容窗口内）")
	}
	lines := []string{
		tr("状态") + ": " + a.Status,
		tr("构建者") + ": " + orDash(a.Provenance.BuilderID),
		tr("源码仓库") + ": " + orDash(a.Provenance.SourceRepository),
		tr("源码引用") + ": " + orDash(a.Provenance.SourceRef),
		tr("构建指令") + ": " + orDash(a.Provenance.BuildInvocation),
		tr("SBOM") + ": " + orDash(a.SBOM.Format) + " · " + orDash(a.SBOM.URI),
		tr("SBOM 摘要") + ": " + orDash(a.SBOM.Digest),
		tr("签名算法") + ": " + orDash(a.Signature.Algorithm),
		tr("制品摘要") + ": " + orDash(a.Signature.ArtifactDigest),
		// L0 契约里 directoryDigest 由 publishgate 最后一步算在**发布方的构建目录**
		// 上（workspace-spec/schema/supply-chain-attestation.schema.json、
		// plugin-runtime/conformance/publishgate/v2.go），客户端只拿到一个文件，
		// 按契约无法复算。所以这里如实标注为溯源展示，不把它说成已校验。
		tr("目录摘要（发布方构建目录，客户端无法复算）") + ": " + orDash(a.DirectoryDigest),
	}
	if len(a.Provenance.MaterialDigests) > 0 {
		lines = append(lines, tr("构建材料")+": "+strings.Join(a.Provenance.MaterialDigests, ", "))
	}
	return strings.Join(lines, "\n")
}

// orDash 把空值如实显示为"—"，而不是 0 或空串。
func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

// entry rebuilds the catalog entry the download key describes.
func (k plugDlKey) entry() catalogEntry {
	args := []string{k.engine}
	if k.argsJSON != "" {
		if err := json.Unmarshal([]byte(k.argsJSON), &args); err == nil && args != nil {
			// The catalog is trusted after signature/hash checks; a malformed
			// args JSON falls back to the engine name rather than aborting an
			// install whose bytes are already verified.
			args = []string{k.engine}
		}
	}
	return catalogEntry{
		Engine: k.engine, Version: k.version, OS: k.os, Arch: k.arch,
		URL: k.url, SHA256: k.sha, Args: args,
		Attestation: k.att,
	}
}

// openPluginManager opens the manager and reads the catalog.
func (m *model) openPluginManager() {
	m.plugOpen = true
	m.plugErr = ""
	m.plugEntries = nil
	m.plugInstalling = ""
	// 即便还没有目录地址，也要把当前实际生效的校验策略显示出来：
	// 「有没有验签」不该等点了读取目录才说。
	m.plugTrust = capturePluginTrust(m.settings.PluginTrustRoot, m.settings.PluginRequireSignature)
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
	m.plugTrust = capturePluginTrust(m.settings.PluginTrustRoot, m.settings.PluginRequireSignature)
	m.plugCatKey = plugCatKey{url: url, gen: m.gen, requireSig: m.settings.PluginRequireSignature}
	// M13：插件的两半（plugin 条目与 extension 条目）由同一次读取带回，
	// 不再有第二个 effect 需要在这里布防。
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
	// 信任策略在窗口线程抓取，随 key 进 worker：兼容窗口与信任根以点按钮
	// 那一刻的设置为准，effect 之间不抢模型字段。
	m.plugTrust = capturePluginTrust(m.settings.PluginTrustRoot, m.settings.PluginRequireSignature)
	argsJSON, _ := json.Marshal(e.Args)
	m.plugDlKey = plugDlKey{
		engine: e.Engine, version: e.Version, os: e.OS, arch: e.Arch,
		url: e.URL, sha: e.SHA256, att: e.Attestation, argsJSON: string(argsJSON),
		gen:   m.gen,
		trust: m.plugTrust,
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
			// 市场专项：把安装链**实际**做了哪些校验摊开说，不让人以为装了签名链。
			ui.Text(c, tr("校验策略")).FontSize(11).Muted()
			ui.Text(c, trustStatusText(m.plugTrust)).FontSize(10).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("信任根（Ed25519 公钥白名单文件）")).FontSize(11).Muted()
				ui.TextField(c, &m.settings.PluginTrustRoot, "", `C:\keys\vivastudio-trust.json`).Grow(1)
			})
			if ui.Checkbox(c, &m.settings.PluginRequireSignature, tr("要求签名（关闭兼容窗口：缺信任包的条目拒装）")).Clicked() {
				c.After(func() {
					saveSettings(m.settings)
					m.plugTrust = capturePluginTrust(m.settings.PluginTrustRoot, m.settings.PluginRequireSignature)
				})
			}
			// 已注册插件的卸载与用户数据导出（F1/F2）：即使引擎不在当前目录里，
			// 手动注册的第三方插件也必须能注销并导出配置，不能只靠目录行。
			if len(m.settings.PluginPaths) > 0 {
				ui.Text(c, tr("已安装的插件")).FontSize(12).Bold()
				ui.Scroll(c).Height(110).FillWidth().Gap(4).Children(func() {
					engines := make([]string, 0, len(m.settings.PluginPaths))
					for eng := range m.settings.PluginPaths {
						engines = append(engines, eng)
					}
					sort.Strings(engines)
					for _, eng := range engines {
						eng := eng
						ui.Row(c).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
							ui.Text(c, engineLabel(eng)).FontSize(11).Grow(1)
							ui.Text(c, m.settings.PluginPaths[eng]).FontSize(10).Mono().Muted()
							if ui.Button(c, tr("导出数据")).Ghost().XSmall().Clicked() {
								c.After(func() { m.pickPluginUserDataExport(eng) })
							}
							if ui.Button(c, tr("卸载")).Ghost().XSmall().Clicked() {
								c.After(func() {
									if _, _, err := m.uninstallTarget(eng); err != nil {
										m.plugErr = err.Error()
										m.requestRepaint()
										return
									}
									m.plugConfirmU = eng
									m.plugErr = ""
									m.requestRepaint()
								})
							}
						})
					}
				})
			}
			if m.plugConfirmU != "" {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Pad(8).Children(func() {
					ui.Text(c, tr("确认卸载 %s 插件？将停止其子进程并关闭相关连接。")).FontSize(11).Color(theme.Danger).Grow(1)
					if ui.Button(c, tr("取消")).Ghost().Small().Clicked() {
						m.plugConfirmU = ""
					}
					if ui.Button(c, tr("确认卸载")).Destructive().Small().Clicked() {
						eng := m.plugConfirmU
						c.After(func() {
							rep, err := m.uninstallPlugin(eng)
							m.plugConfirmU = ""
							if err != nil {
								m.plugErr = err.Error()
							} else {
								m.plugErr = ""
								m.toast.Show(tr("插件已卸载"), uninstallReportText(rep), ui.ToastSuccess)
							}
							m.requestRepaint()
						})
					}
				})
			}
			// T5.1：扩展条目（kind=extension）——不可下载，随宿主编译；
			// 展开看版本历史与权限。显示在可下载插件列表之前：扩展是
			// 目录文档的一部分，先看有什么扩展再看可装什么。
			if len(m.plugExts) > 0 {
				ui.Text(c, tr("扩展（随宿主编译，不可单独下载）")).FontSize(12).Bold()
				ui.Scroll(c).Height(150).FillWidth().Gap(4).Children(func() {
					for i := range m.plugExts {
						i := i
						ext := m.plugExts[i]
						ui.Row(c.KeyInt(1000 + i)).FillWidth().Gap(8).Items(ui.Center).PadY(2).Children(func() {
							ui.Text(c, ext.Manifest.Metadata.Name).FontSize(12).Grow(1)
							ui.Text(c, ext.Manifest.Metadata.Version).FontSize(10).Mono().Muted().Width(70)
							// 版本历史：同一 id 的多个条目归为一个组件的历史，
							// 详情里 newest first 列出。
							ui.Text(c, tr("扩展")).FontSize(10).Color(theme.Accent).Width(50)
							if ui.Button(c, tr("详情")).Ghost().XSmall().Clicked() {
								m.plugExtDetail = i
							}
							if m.plugExtDetail == i {
								ui.Text(c, extensionDetailText(ext, m.plugExts)).FontSize(10).
									Color(theme.Muted).Width(320)
							}
						})
					}
				})
			}
			if len(m.plugEntries) == 0 {
				if !m.plugLoading && m.plugErr == "" && len(m.plugExts) == 0 {
					ui.Text(c, tr("目录里没有可用的组件。")).FontSize(12).Muted()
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
						// v4 #13：查看溯源——把信任包里的构建者/源码/SBOM 信息如实展示。
						if ui.Button(c, tr("查看溯源")).Ghost().XSmall().Clicked() {
							m.toast.Show(tr("插件溯源"), pluginProvenanceText(e), ui.ToastInfo)
						}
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

// extensionDetailText 把一个扩展条目的详情格式化成 UI 行：版本历史
// （同一 metadata.id 的全部条目 newest first）+ 权限（封闭词表，如实列出，
// 未声明即无——ADR-001 R8）。纯函数，不碰 UI 状态；缺字段如实写「—」，
// 不编造。
func extensionDetailText(ext catalogComponent, all []catalogComponent) string {
	var lines []string
	// 版本历史：同一 id 的条目按 semver 降序。
	hist := make([]string, 0)
	for _, c := range all {
		if c.Manifest != nil && c.Manifest.Metadata.ID == ext.Manifest.Metadata.ID {
			hist = append(hist, c.Manifest.Metadata.Version)
		}
	}
	sort.Slice(hist, func(i, j int) bool { return isNewerVersion(hist[j], hist[i]) })
	lines = append(lines, tr("版本历史")+": "+strings.Join(hist, " · "))
	// 权限：manifest 声明的权限如实列出；一个都没有就写「无（默认拒绝）」，
	// 不冒充有权限。
	perms := ext.Manifest.Spec.Permissions
	if len(perms) == 0 {
		lines = append(lines, tr("权限")+": "+tr("无（默认拒绝）"))
	} else {
		lines = append(lines, tr("权限")+": "+strings.Join(perms, ", "))
	}
	// 入口点：扩展挂在哪些宿主扩展点上。
	for _, ep := range ext.Manifest.Spec.Entrypoints {
		lines = append(lines, tr("入口")+": "+ep.Type+" · "+ep.ID)
	}
	return strings.Join(lines, "\n")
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
func (m *model) registerDownloadedPlugin(engine, path string, argsJSON string) {
	if m.settings.PluginPaths == nil {
		m.settings.PluginPaths = map[string]string{}
	}
	if m.settings.PluginArgs == nil {
		m.settings.PluginArgs = map[string]string{}
	}
	m.settings.PluginPaths[engine] = path
	m.settings.PluginArgs[engine] = argsJSON
	saveSettings(m.settings)
	plugins.loadWithArgs(m.settings.PluginPaths, m.settings.PluginArgs)
	m.toast.Show(tr("插件已安装并注册"), engineLabel(engine), ui.ToastSuccess)
}

// pickPluginUserDataExport lets the user save the engine's connection
// profiles before uninstalling (AGENTS.md rule 10: user data exportable).
func (m *model) pickPluginUserDataExport(engine string) {
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            tr("导出插件用户数据"),
		SuggestedName:    "vivastudio-" + engine + "-profiles.json",
		DefaultExtension: "json",
	})
	if err != nil {
		if err != app.ErrUnsupported {
			m.plugErr = err.Error()
			m.requestRepaint()
		}
		return
	}
	if path == "" {
		return // cancelled
	}
	if err := exportPluginUserData(path, m.profiles, engine,
		m.settings.PluginPaths[engine], m.settings.PluginArgs[engine]); err != nil {
		m.plugErr = err.Error()
		m.requestRepaint()
		return
	}
	m.toast.Show(tr("用户数据已导出"), path, ui.ToastSuccess)
}
