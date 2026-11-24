package main

// shortcuts_test.go — a rebind changes the chord an action checks, defaults
// stay live when no override exists, and two actions cannot share one chord.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vivaui/viva/ui"
)

func TestShortcutTextRendersChords(t *testing.T) {
	if got := shortcutText(shortcutChord{ui.Primary, "f"}); got == "" || !strings.Contains(got, "F") {
		t.Fatalf("shortcut text = %q", got)
	}
	if got := shortcutText(shortcutChord{ui.Alt, "up"}); !strings.Contains(got, "↑") {
		t.Fatalf("arrow key not rendered as a glyph: %q", got)
	}
}

// TestEveryDefaultMatchesTheOriginalHardcoding guards the rewiring: each
// action's default chord must be exactly what the call site declared before
// customization, or an untouched keymap would silently change behaviour.
func TestEveryDefaultMatchesTheOriginalHardcoding(t *testing.T) {
	m := newTestModel(t)
	want := map[string]shortcutChord{
		"new_console": {ui.Primary, "t"}, "find": {ui.Primary, "f"},
		"templates": {ui.Primary | ui.Shift, "t"}, "replace": {ui.Primary | ui.Shift, "h"},
		"multicaret": {ui.Primary, "d"}, "undo": {ui.Primary, "z"}, "redo": {ui.Primary, "y"},
		"indent": {0, "tab"}, "outdent": {ui.Shift, "tab"}, "comment": {ui.Ctrl, "/"},
		"move_up": {ui.Alt, "up"}, "move_down": {ui.Alt, "down"},
		"next_console": {ui.Primary, "tab"}, "prev_console": {ui.Primary | ui.Shift, "tab"},
		"close_console": {ui.Primary, "w"}, "format": {ui.Primary | ui.Shift, "f"},
		"run_current": {ui.Primary, "l"}, "complete": {ui.Ctrl, " "},
		"copy": {ui.Primary, "c"}, "run": {ui.Primary, "enter"},
		"paste":      {ui.Primary, "v"},
		"ai_command": {ui.Primary | ui.Shift, "a"},
	}
	if len(shortcutDefaults) != len(want) {
		t.Fatalf("%d actions defined, %d expected", len(shortcutDefaults), len(want))
	}
	for name, chord := range want {
		if got := m.shortcutOf(name); got != chord {
			t.Errorf("%s = %+v, want %+v", name, got, chord)
		}
	}
}

func TestShortcutDefaultsMatchTheBuiltins(t *testing.T) {
	m := newTestModel(t)
	if got := m.shortcutOf("run"); got.Mods != ui.Primary || got.Key != "enter" {
		t.Fatalf("run default = %+v", got)
	}
	if got := m.shortcutOf("multicaret"); got.Mods != ui.Primary || got.Key != "d" {
		t.Fatalf("multicaret default = %+v", got)
	}
}

func TestSetShortcutOverridesAndResets(t *testing.T) {
	m := newTestModel(t)
	if !m.setShortcut("run", shortcutChord{ui.Primary, "r"}) {
		t.Fatal("a free chord was refused")
	}
	if got := m.shortcutOf("run"); got.Key != "r" {
		t.Fatalf("override did not take: %+v", got)
	}
	// Setting the default back removes the override rather than storing it.
	if !m.setShortcut("run", shortcutChord{ui.Primary, "enter"}) {
		t.Fatal("restoring the default was refused")
	}
	if _, has := m.settings.Shortcuts["run"]; has {
		t.Fatal("the default was kept as an override")
	}
}

func TestSetShortcutRejectsDuplicates(t *testing.T) {
	m := newTestModel(t)
	// "find" is Primary+F; giving "run" the same chord must fail.
	if m.setShortcut("run", shortcutChord{ui.Primary, "f"}) {
		t.Fatal("two actions were allowed to share a chord")
	}
	if got := m.shortcutOf("run"); got.Key != "enter" {
		t.Fatalf("a rejected rebind still changed the action: %+v", got)
	}
}

func TestInvalidShortcutIsIgnored(t *testing.T) {
	m := newTestModel(t)
	if m.setShortcut("run", shortcutChord{}) {
		t.Fatal("an empty chord was accepted")
	}
	if m.setShortcut("run", shortcutChord{ui.Primary, "not-a-key"}) {
		t.Fatal("an unknown key name was accepted")
	}
	if got := m.shortcutOf("run"); got.Key != "enter" {
		t.Fatalf("the invalid chord changed the action: %+v", got)
	}
}

func TestResetShortcutsRestoresAllDefaults(t *testing.T) {
	m := newTestModel(t)
	m.setShortcut("run", shortcutChord{ui.Primary, "r"})
	m.setShortcut("undo", shortcutChord{ui.Primary, "u"})
	m.resetShortcuts()
	for _, a := range shortcutDefaults {
		if got := m.shortcutOf(a.Name); got != a.Default {
			t.Fatalf("%s = %+v after reset, want %+v", a.Name, got, a.Default)
		}
	}
}

func TestOverrideSurvivesSettingsRoundTrip(t *testing.T) {
	m := newTestModel(t)
	m.setShortcut("run", shortcutChord{ui.Primary, "r"})
	// Serialize and reload through the same JSON the app persists.
	data, err := json.Marshal(m.settings)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	var loaded settings
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := loaded.Shortcuts["run"]; got.Key != "r" {
		t.Fatalf("the rebind did not survive a save: %+v", got)
	}
}

func TestCorruptOverrideFallsBackToDefault(t *testing.T) {
	m := newTestModel(t)
	m.settings.Shortcuts = map[string]shortcutChord{"run": {Key: "nonsense"}}
	if got := m.shortcutOf("run"); got.Key != "enter" {
		t.Fatalf("a corrupt override broke the action: %+v", got)
	}
}
