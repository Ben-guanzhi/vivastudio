package main

// shortcuts.go — customizable keyboard chords.
//
// The framework consumes a chord as (gfx.Modifiers, key name) at paint time.
// This file keeps that pair in settings under a stable action name, so a user
// can rebind an action without touching the code that performs it. Every
// call site asks hitShortcut(c, action) instead of declaring a fixed chord.

import (
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// bindableAction is one action whose chord the user may change. The name is
// the persistence key; renaming one drops the saved override, which is the
// right outcome for an action that no longer exists.
type bindableAction struct {
	Name  string
	Label string
	// Default is the built-in chord in the framework's spelling.
	Default shortcutChord
}

// shortcutChord is the persisted form of a chord. Mods uses the framework's
// modifier bits; Key uses its key name ("t", "tab", "enter", " ").
type shortcutChord struct {
	Mods gfx.Modifiers `json:"mods"`
	Key  string        `json:"key"`
}

// shortcutDefaults is the built-in keymap. It mirrors the chords the app
// shipped with before customization, so an empty override changes nothing.
var shortcutDefaults = []bindableAction{
	{"new_console", "新建控制台", shortcutChord{ui.Primary, "t"}},
	{"ai_command", "@ai 生成 SQL", shortcutChord{ui.Primary | ui.Shift, "a"}},
	{"find", "查找", shortcutChord{ui.Primary, "f"}},
	{"templates", "SQL 模板", shortcutChord{ui.Primary | ui.Shift, "t"}},
	{"replace", "替换", shortcutChord{ui.Primary | ui.Shift, "h"}},
	{"multicaret", "下一个光标", shortcutChord{ui.Primary, "d"}},
	{"undo", "撤销", shortcutChord{ui.Primary, "z"}},
	{"redo", "重做", shortcutChord{ui.Primary, "y"}},
	{"indent", "缩进", shortcutChord{0, "tab"}},
	{"outdent", "反缩进", shortcutChord{ui.Shift, "tab"}},
	{"comment", "切换注释", shortcutChord{ui.Ctrl, "/"}},
	{"move_up", "上移行", shortcutChord{ui.Alt, "up"}},
	{"move_down", "下移行", shortcutChord{ui.Alt, "down"}},
	{"next_console", "下一个控制台", shortcutChord{ui.Primary, "tab"}},
	{"prev_console", "上一个控制台", shortcutChord{ui.Primary | ui.Shift, "tab"}},
	{"close_console", "关闭控制台", shortcutChord{ui.Primary, "w"}},
	{"format", "格式化 SQL", shortcutChord{ui.Primary | ui.Shift, "f"}},
	{"run_current", "执行当前语句", shortcutChord{ui.Primary, "l"}},
	{"complete", "补全", shortcutChord{ui.Ctrl, " "}},
	{"copy", "复制结果", shortcutChord{ui.Primary, "c"}},
	{"run", "运行", shortcutChord{ui.Primary, "enter"}},
	{"paste", "粘贴单元格块", shortcutChord{ui.Primary, "v"}},
}

// shortcutDefault finds an action's built-in chord.
func shortcutDefault(name string) (shortcutChord, bool) {
	for _, a := range shortcutDefaults {
		if a.Name == name {
			return a.Default, true
		}
	}
	return shortcutChord{}, false
}

// shortcutOf resolves an action's active chord: the saved override when it is
// valid, otherwise the built-in default. An invalid override never blanks a
// shortcut — the default keeps the app usable.
func (m *model) shortcutOf(name string) shortcutChord {
	def, ok := shortcutDefault(name)
	if !ok {
		return shortcutChord{}
	}
	if saved, has := m.settings.Shortcuts[name]; has && validShortcut(saved) {
		return saved
	}
	return def
}

// hitShortcut reports whether the user pressed the chord bound to an action.
func (m *model) hitShortcut(c ui.C, name string) bool {
	ch := m.shortcutOf(name)
	if ch.Key == "" {
		return false
	}
	return ui.Shortcut(c, ch.Mods, ch.Key)
}

// validShortcut rejects the zero chord (an empty key would match nothing and
// silently disable the action) and keys that are not one rune or a known
// named key. Modifier bits outside the four real ones are ignored.
func validShortcut(ch shortcutChord) bool {
	if ch.Key == "" {
		return false
	}
	if len(ch.Key) == 1 {
		return true
	}
	switch ch.Key {
	case "tab", "enter", "escape", "up", "down", "left", "right",
		"home", "end", "page_up", "page_down", "backspace", "delete":
		return true
	}
	return false
}

// setShortcut saves a binding; the default is removed from settings so a
// later reset of defaults is a single map clear. A duplicate chord is
// rejected: two actions firing on one keypress is worse than a kept default.
func (m *model) setShortcut(name string, ch shortcutChord) bool {
	if _, ok := shortcutDefault(name); !ok || !validShortcut(ch) {
		return false
	}
	for _, other := range shortcutDefaults {
		if other.Name == name {
			continue
		}
		if bound := m.shortcutOf(other.Name); bound.Mods == ch.Mods && bound.Key == ch.Key {
			return false
		}
	}
	def, _ := shortcutDefault(name)
	if ch == def {
		delete(m.settings.Shortcuts, name)
	} else {
		if m.settings.Shortcuts == nil {
			m.settings.Shortcuts = map[string]shortcutChord{}
		}
		m.settings.Shortcuts[name] = ch
	}
	saveSettings(m.settings)
	m.requestRepaint()
	return true
}

// resetShortcuts drops all overrides.
func (m *model) resetShortcuts() {
	m.settings.Shortcuts = nil
	saveSettings(m.settings)
	m.requestRepaint()
}

// shortcutText renders a chord for a menu or the preferences row: Ctrl+K,
// Ctrl+Shift+T, Alt+↑. Primary is Command on macOS, Control elsewhere.
func shortcutText(ch shortcutChord) string {
	var parts []string
	if ch.Mods&ui.Primary != 0 {
		parts = append(parts, "Primary")
	}
	if ch.Mods&gfx.ModifierControl != 0 && ch.Mods&ui.Primary == 0 {
		parts = append(parts, "Ctrl")
	}
	if ch.Mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if ch.Mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	label := ch.Key
	switch ch.Key {
	case "up":
		label = "↑"
	case "down":
		label = "↓"
	case "left":
		label = "←"
	case "right":
		label = "→"
	case " ":
		label = "Space"
	}
	return strings.Join(parts, "+") + "+" + strings.ToUpper(label)
}

// shortcutActions returns the bindable actions in a stable order for the
// preferences dialog (the declaration order is already the useful one).
func shortcutActions() []bindableAction {
	out := make([]bindableAction, len(shortcutDefaults))
	copy(out, shortcutDefaults)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}
