package main

// app.go — the UI model, effect wiring, and the actions the page calls. The
// page is a pure function of the model; background work is ui.Effect (never a
// hand-started goroutine), and results land on the window thread through Take.
//
// Status: stable. Since 2026-12-26 (docs/evolution-plan-2.md C1) this file
// holds only the entry points and the tab enums. Everything else moved out
// verbatim, by domain: app_effects.go (effect keys and outcomes),
// app_model.go (the model struct and its state types), app_init.go
// (construction and derived state), app_adopt.go (adopting finished effects),
// app_connect.go, app_console.go, app_run.go, app_browse.go, app_grid.go,
// app_datatools.go, app_kv.go, app_sessions.go, app_complete.go, app_io.go,
// app_prefs.go.

import (
	"log"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// tabKind is which pane the right side shows.
type tabKind int

const (
	tabQuery tabKind = iota
	tabData
	tabStructure
	tabER
	tabPlan
	tabSearch
	tabScripts
	tabDiff
	tabSessions
	tabKV
	tabHistory
	tabAbout
)

var tabNames = []string{"SQL", tr("数据"), tr("结构"), tr("ER 图"), tr("计划"), tr("搜索"), tr("脚本"), tr("对比"), tr("会话"), tr("键"), tr("历史"), tr("关于")}

// detailTab is the structure pane's sub-tab: the object detail's sections are
// separated instead of stacked, so a wide index list never buries the DDL.
type detailTab int

const (
	detailColumns detailTab = iota
	detailIndexes
	detailForeigns
	detailTriggers
	detailChecks
	detailGrants
	detailDDL
)

var detailTabValues = []detailTab{detailColumns, detailIndexes, detailForeigns, detailTriggers, detailChecks, detailGrants, detailDDL}

func detailTabLabel(t detailTab) string {
	switch t {
	case detailColumns:
		return tr("属性")
	case detailIndexes:
		return tr("索引")
	case detailForeigns:
		return tr("外键")
	case detailTriggers:
		return tr("触发器")
	case detailChecks:
		return tr("约束")
	case detailGrants:
		return tr("授权")
	default:
		return "DDL"
	}
}

// newTestPage builds the page with the model's invalidator wired, so a key
// armed inside one paint gets its declaring repaint.
func newTestPage(m *model) *ui.Page {
	// The page reads the theme through this pointer every frame, so flipping
	// *m.themePtr in place switches light/dark at runtime (currentTheme
	// notices the value changed and bumps its epoch). The light preset is the
	// default; applyStoredTheme puts a persisted dark choice on it.
	m.themeValue = gfx.LightTheme()
	m.themePtr = &m.themeValue
	// The model owns the identity tree: the drag callbacks decode a source
	// id through it (nameOf) — gfx.Tree.Text renders the Hit's word.
	m.idTree = &gfx.Tree{}
	return ui.NewPage(ui.PageConfig{View: m.page, Invalidator: &m.inv, Theme: m.themePtr, Tree: m.idTree})
}

// --- flags and entry ---

// flagConnect reads -connect from the command line.
func flagConnect() string {
	for i := 1; i < len(os.Args)-1; i++ {
		if os.Args[i] == "-connect" {
			return os.Args[i+1]
		}
	}
	return ""
}

func config() app.Config {
	cfg := app.Config{Title: "VivaStudio", Width: 1120, Height: 720, MinWidth: 820, MinHeight: 560}
	// A generated product icon: a database stack with a query caret. Viva
	// uses it for the taskbar/window on Windows and the Dock outside a bundle.
	cfg.Icon = productWindowIcon()
	// Restore the last session's window frame. A zero frame lets the system
	// place the window; maximized geometry is deliberately not restored — the
	// framework suppresses frame reports while maximized, so the saved frame
	// is the floating one, and reapplying it floating is the honest behavior.
	if m_lastSettings != nil && m_lastSettings.Frame.W > 0 && m_lastSettings.Frame.H > 0 {
		cfg.Origin = &ui.Point{X: m_lastSettings.Frame.X, Y: m_lastSettings.Frame.Y}
		cfg.Width, cfg.Height = int(m_lastSettings.Frame.W), int(m_lastSettings.Frame.H)
	}
	// OnFrameChange records the floating frame; the save is a tiny JSON
	// rename, cheap enough to run on every report.
	cfg.OnFrameChange = func(frame gfx.Rect) {
		if m_lastSettings != nil {
			m_lastSettings.Frame = frameRect{X: frame.X, Y: frame.Y, W: frame.Width, H: frame.Height}
			saveSettings(*m_lastSettings)
		}
	}
	return cfg
}

// m_lastSettings carries the loaded settings into config(); set in main
// before the window opens.
var m_lastSettings *settings

// m_current is the one model of the running window: the drag callbacks in
// layout.go read it (they are declared per paint, but the profile-name decode
// happens outside one). Tests set it through newTestModel's open().
var m_current *model

func main() {
	// A native-boundary panic must leave a trace: the user reported a crash
	// during "保存并连接" with MySQL, and a GUI process has no console.
	if dir, err := profileDir(); err == nil {
		_ = os.MkdirAll(dir, 0o700)
		if f, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil {
			log.SetOutput(os.Stderr) // the file could not open: do not lose the trace
		} else {
			// Name the build first: a crash report that cannot be tied to a
			// commit cannot be fixed.
			_, _ = f.WriteString(crashLogHeader())
			log.SetOutput(f)
			defer f.Close()
		}
	}
	app.SetFaultHandler(func(f app.Fault) {
		log.Printf("FAULT where=%s message=%s\n%s", f.Where, f.Message, f.Stack)
	})

	m := newModel()
	m_current = m
	page := newTestPage(m)
	// The persisted appearance lands on the theme pointer before the window
	// paints: a saved dark session opens dark.
	m.applyStoredTheme()

	if name := flagConnect(); name != "" {
		m.deferConnect(name)
	} else if m.settings.LastConnect != "" {
		// Opt-in pre-connect of the last session's connection.
		m.deferConnect(m.settings.LastConnect)
	}

	// Run the model's own page — not ui.Run, which would wrap the view in a
	// fresh Page without the model's Theme pointer, identity tree and
	// invalidator (the runtime theme switch and drag decode hang off those).
	var canvas gfx.Canvas
	if err := app.RunCanvas(page.Config(config()), &canvas); err != nil {
		log.Fatal(err)
	}
	// The editor is session state: persist the consoles before the settings.
	m.saveEditorSession()
	saveSettings(m.settings)
}
