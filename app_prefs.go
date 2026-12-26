package main

// app_prefs.go — preferences applied at runtime: theme, density, language.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"github.com/vivaui/viva/gfx"
)

// toggleTheme flips light/dark in place: the page reads the theme through
// the model's pointer every frame, so the window repaints in the other
// appearance on the next frame (the lastTheme cache follows too, since the
// tree's row content reads it between paints). The choice persists.
func (m *model) toggleTheme() {
	if m.themePtr == nil {
		return
	}
	if m.settings.DarkTheme {
		*m.themePtr = gfx.LightTheme()
		m.settings.DarkTheme = false
	} else {
		*m.themePtr = gfx.DarkTheme()
		m.settings.DarkTheme = true
	}
	// The density is a size choice independent of the light/dark palette;
	// reapply it after either theme swap so toggling the theme keeps the size.
	applyDensity(m.themePtr, m.settings.Density)
	if m.lastTheme != nil {
		t := *m.themePtr
		m.lastTheme = &t
	}
	saveSettings(m.settings)
	m.requestRepaint()
}

// applyDensity puts the persisted size tokens on a theme. The framework
// supplies the three densities; an empty or unknown value leaves the theme's
// own metrics alone.
func applyDensity(theme *gfx.Theme, density string) {
	if theme == nil {
		return
	}
	switch density {
	case "compact":
		theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	case "large":
		theme.Metrics = theme.Metrics.WithDensity(gfx.DensityLarge)
	}
}

// applyStoredTheme puts the persisted choice on the theme pointer before the
// window paints (main, after newTestPage): a saved dark session opens dark.
func (m *model) applyStoredTheme() {
	if m.themePtr == nil {
		return
	}
	if m.settings.DarkTheme {
		*m.themePtr = gfx.DarkTheme()
	} else {
		*m.themePtr = gfx.LightTheme()
	}
	applyDensity(m.themePtr, m.settings.Density)
	if m.lastTheme != nil {
		t := *m.themePtr
		m.lastTheme = &t
	}
}

// toggleLanguage switches between zh and en and persists the choice. The
// translated chrome uses tr(); strings without a translation stay in Chinese.
func (m *model) toggleLanguage() {
	// Cycle through the selectable languages in order, wrapping around. The
	// preferences dialog offers the full list; this toolbar button is the
	// one-click tour through them.
	codes := languageCodes()
	next := codes[0]
	for i, code := range codes {
		if code == uiLang {
			if i+1 < len(codes) {
				next = codes[i+1]
			}
			break
		}
	}
	if setLanguage(next) {
		m.settings.Language = next
		saveSettings(m.settings)
		m.requestRepaint()
	}
}
