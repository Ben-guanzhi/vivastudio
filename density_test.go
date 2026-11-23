package main

// density_test.go — UI size is a persistable choice that reaches the theme's
// font metrics, independent of the light/dark palette.

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestApplyDensityChangesFontMetrics(t *testing.T) {
	std := gfxTheme("standard")
	compact := gfxTheme("compact")
	large := gfxTheme("large")
	if compact.Metrics.FontSizeM >= std.Metrics.FontSizeM {
		t.Fatalf("compact font %v is not smaller than standard %v",
			compact.Metrics.FontSizeM, std.Metrics.FontSizeM)
	}
	if large.Metrics.FontSizeM <= std.Metrics.FontSizeM {
		t.Fatalf("large font %v is not bigger than standard %v",
			large.Metrics.FontSizeM, std.Metrics.FontSizeM)
	}
}

func TestUnknownDensityKeepsStandard(t *testing.T) {
	std := gfxTheme("standard")
	odd := gfxTheme("nonsense")
	if odd.Metrics.FontSizeM != std.Metrics.FontSizeM {
		t.Fatalf("an unknown density changed the font: %v vs %v",
			odd.Metrics.FontSizeM, std.Metrics.FontSizeM)
	}
}

func TestDensitySurvivesThemeToggle(t *testing.T) {
	m := newTestModel(t)
	theme := gfxTheme("compact")
	m.themePtr = &theme
	m.setDensityChoice("compact")
	// Flipping the palette must not undo the size choice.
	m.toggleTheme()
	applyDensity(m.themePtr, m.settings.Density)
	standard := gfxTheme("standard")
	if m.themePtr.Metrics.FontSizeM != theme.Metrics.FontSizeM ||
		m.themePtr.Metrics.FontSizeM == standard.Metrics.FontSizeM {
		t.Fatalf("the size choice was lost on a theme toggle: %v",
			m.themePtr.Metrics.FontSizeM)
	}
}

func TestSetDensityChoicePersists(t *testing.T) {
	m := newTestModel(t)
	theme := gfxTheme("standard")
	m.themePtr = &theme
	m.setDensityChoice("large")
	if m.settings.Density != "large" {
		t.Fatalf("density not persisted: %q", m.settings.Density)
	}
	// "standard" clears the override.
	m.setDensityChoice("standard")
	if m.settings.Density != "" {
		t.Fatalf("standard left an override: %q", m.settings.Density)
	}
}

// gfxTheme builds a theme with a density applied, the same way the real app
// does in applyStoredTheme.
func gfxTheme(density string) (out gfx.Theme) {
	out = gfx.LightTheme()
	applyDensity(&out, density)
	return out
}
