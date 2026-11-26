package main

// editorfont_test.go — the editor's font choice maps to a framework MonoFace
// without touching the UI chrome, and persists in settings.

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestEditorMonoFace(t *testing.T) {
	if got := editorMonoFace(""); got != gfx.MonoSystem {
		t.Fatalf("default face = %d", got)
	}
	if got := editorMonoFace("MonoSystem"); got != gfx.MonoSystem {
		t.Fatalf("MonoSystem = %d", got)
	}
	if got := editorMonoFace("MonoClassic"); got != gfx.MonoClassic {
		t.Fatalf("MonoClassic = %d", got)
	}
	// An installed family is a registered face, never the built-in default.
	if got := editorMonoFace("JetBrains Mono"); got == gfx.MonoSystem {
		t.Fatal("a named family was not registered")
	}
	// Registration is deterministic for the same name.
	if a, b := editorMonoFace("Consolas"), editorMonoFace("Consolas"); a != b {
		t.Fatal("the same family got two different faces")
	}
}

func TestEditorFontLabels(t *testing.T) {
	if editorFontLabel("") == "" {
		t.Fatal("the default choice has no label")
	}
	for _, name := range editorFontChoices {
		if name != "" && editorFontLabel(name) == "" {
			t.Errorf("choice %q has no label", name)
		}
	}
}

func TestSetEditorFontChoice(t *testing.T) {
	m := newTestModel(t)
	m.setEditorFontChoice("JetBrains Mono")
	if m.editorFont() != "JetBrains Mono" {
		t.Fatalf("font = %q", m.editorFont())
	}
	// Re-choosing the same font is a no-op (no spurious repaint/save).
	m.setEditorFontChoice("JetBrains Mono")
	if m.editorFont() != "JetBrains Mono" {
		t.Fatal("the no-op changed the font")
	}
}
