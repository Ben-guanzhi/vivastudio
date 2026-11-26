package main

// editorfont.go — the SQL editor's independent font family.
//
// The framework already draws Mono text in a selectable fixed-pitch face
// (gfx.MonoFace), but the client never exposed it: the editor used the
// default like every other control. This keeps the choice in settings and
// applies it ONLY to the editor via Box.MonoFace, leaving the UI chrome
// untouched — a developer's preference about their SQL font should not
// resize the toolbar.

import (
	"strings"

	"github.com/vivaui/viva/gfx"
)

// editorFontChoices are the families offered in Preferences. The two built-in
// ones need no installed font; the named ones are registered with MonoFamily
// and fall back to the platform's mono if not installed.
var editorFontChoices = []string{
	"", "MonoSystem", "MonoClassic", "Cascadia Code", "JetBrains Mono",
	"Consolas", "Source Code Pro", "DejaVu Sans Mono", "Menlo",
}

// editorFontLabel names a choice for the UI; the empty choice is the default.
func editorFontLabel(code string) string {
	switch code {
	case "":
		return tr("默认")
	case "MonoSystem", "MonoClassic":
		return code
	}
	return code
}

// editorFont is the family the user chose, from settings.
func (m *model) editorFont() string { return m.settings.EditorFont }

// setEditorFontChoice persists a font selection. MonoFamily registration is
// deterministic for a name, so choosing the same face twice is a no-op.
func (m *model) setEditorFontChoice(code string) {
	if code == m.settings.EditorFont {
		return
	}
	m.settings.EditorFont = code
	saveSettings(m.settings)
	m.requestRepaint()
}

// editorMonoFace maps a saved choice to the framework's face. Two built-in
// names are handled directly; anything else is an installed family name.
func editorMonoFace(code string) gfx.MonoFace {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "monosystem":
		return gfx.MonoSystem
	case "monoclassic":
		return gfx.MonoClassic
	}
	return gfx.MonoFamily(code)
}
