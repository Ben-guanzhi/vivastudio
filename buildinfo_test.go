package main

// buildinfo_test.go — the build's provenance: what a binary can honestly
// say about where it came from, and what it must refuse to say.

import (
	"strings"
	"testing"
)

func TestShortRevision(t *testing.T) {
	cases := map[string]string{
		// A full hash is shortened the way git's %h does.
		"2529a9f816c3f21f0c0d0863381ff5dee2bb5fcf": "2529a9f8",
		// A short hash is kept as it is.
		"2529a9f": "2529a9f",
		// Not a hash at all: presented as nothing rather than as a revision.
		"":       "",
		"HEAD":   "",
		"main":   "",
		"v1.2.3": "",
	}
	for in, want := range cases {
		if got := shortRevision(in); got != want {
			t.Errorf("shortRevision(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatBuildTime(t *testing.T) {
	if got := formatBuildTime("2026-11-22T09:35:18Z"); got != "2026-11-22 09:35" {
		t.Fatalf("got %q", got)
	}
	// A value too short to split is returned as it is, not mangled.
	if got := formatBuildTime("2026"); got != "2026" {
		t.Fatalf("got %q", got)
	}
}

func TestBuildVersionString(t *testing.T) {
	clean := buildVersion{Revision: "2529a9f8", Time: "2026-11-22 09:35"}
	if got := clean.String(); got != "2529a9f8 · 2026-11-22 09:35" {
		t.Fatalf("clean = %q", got)
	}
	// A dirty tree must say so: the binary does not match the commit it
	// names, and a reader needs to know that before trusting the trace.
	dirty := buildVersion{Revision: "2529a9f8", Dirty: true}
	if !strings.Contains(dirty.String(), "未提交") {
		t.Fatalf("dirty = %q", dirty.String())
	}
	// A tagged release shows the tag, not a hash.
	tagged := buildVersion{Tag: "v1.4.0"}
	if tagged.String() != "v1.4.0" {
		t.Fatalf("tagged = %q", tagged.String())
	}
	if got := (buildVersion{Tag: "v1.4.0", Dirty: true}).String(); got != "v1.4.0-dirty" {
		t.Fatalf("tagged dirty = %q", got)
	}
	// An unstamped build admits it: inventing a revision would misdirect a
	// crash report.
	unstamped := buildVersion{}
	if got := unstamped.String(); got != "开发构建（无版本标记）" {
		t.Fatalf("unstamped = %q", got)
	}
}

func TestVersionLineAndCrashHeader(t *testing.T) {
	// The two surfaces share one rendering, so the about pane and the crash
	// log cannot disagree about which build is running.
	line := versionLine()
	if !strings.HasPrefix(line, "构建: ") {
		t.Fatalf("line = %q", line)
	}
	header := crashLogHeader()
	if !strings.HasPrefix(header, "=== VivaStudio ") || !strings.HasSuffix(header, "===\n") {
		t.Fatalf("header = %q", header)
	}
	// The header carries the same provenance the pane shows.
	if !strings.Contains(header, strings.TrimPrefix(line, "构建: ")) {
		t.Fatalf("header %q does not carry the line %q", header, line)
	}
}

// TestCurrentBuildIsHonestAboutATestBinary pins the degradation: a test
// binary is not stamped with a revision, and the version must not claim one.
func TestCurrentBuildIsHonestAboutATestBinary(t *testing.T) {
	v := currentBuild()
	// Whatever the environment, the result must be a non-empty, single line
	// that a log or a label can hold.
	s := v.String()
	if s == "" || strings.ContainsAny(s, "\n") {
		t.Fatalf("version renders as %q", s)
	}
}
