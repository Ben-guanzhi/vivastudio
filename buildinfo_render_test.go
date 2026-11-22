package main

// buildinfo_render_test.go — the about pane shows the build it is running
// from, and no longer points at a control that has been renamed.

import (
	"strings"
	"testing"
)

func TestAboutPaneShowsTheBuild(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.tab = tabAbout
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	// The provenance line is on screen: a user reporting a crash can read
	// the commit off the window.
	if !shows(driver, "构建: ") {
		t.Fatal("the about pane does not show the build line")
	}
	// Redis is listed as built in, because it is: the engine is linked into
	// the binary rather than reached through a plugin.
	if !shows(driver, "SQLite · Redis") {
		t.Fatal("the about pane does not list Redis as built in")
	}
}

// TestAboutPaneDoesNotReferenceTheRenamedSwitch guards the drift this
// session introduced: the toolbar's 高亮 switch became 着色 plus a separate
// 高亮视图, and the about pane's hint kept pointing at a control that no
// longer exists by that name.
func TestAboutPaneDoesNotReferenceTheRenamedSwitch(t *testing.T) {
	m := newTestModel(t)
	driver := open(t, m)
	m.tab = tabAbout
	if err := driver.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	var labels []string
	for _, label := range driver.Snapshot().Labels {
		labels = append(labels, label.Value)
	}
	joined := strings.Join(labels, "\n")
	if strings.Contains(joined, "“高亮”开关") {
		t.Fatal("the about pane still points at the old 高亮 switch")
	}
	// The hint names the switches the toolbar actually shows.
	if !strings.Contains(joined, "「着色」") || !strings.Contains(joined, "「高亮视图」") {
		t.Fatalf("the hint does not name the current switches:\n%s", joined)
	}
}
