package main

// buildinfo.go — what build this binary came from.
//
// A GUI process has no console, so the only trace a crash leaves is
// crash.log. Without the build in that trace, a report cannot be tied to a
// commit: "it crashed" and "it crashed at 2529a9f, built from a dirty tree"
// are different amounts of information.
//
// Go stamps vcs.revision, vcs.time and vcs.modified into a binary built
// inside a repository, so no linker flags are needed — the cost is that the
// stamping is absent in a test build and in a build from an export, both of
// which must degrade to something honest rather than claim a revision the
// binary does not have.

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// buildVersion describes the binary's provenance.
type buildVersion struct {
	// Revision is the commit the binary was built from, short form. Empty
	// when the build carries no VCS stamp.
	Revision string
	// Time is the commit time, RFC3339 to the second. Empty when unknown.
	Time string
	// Dirty marks a tree with uncommitted changes at build time: the binary
	// does not correspond to the revision it names.
	Dirty bool
	// Tag is the released version, when the build came from one.
	Tag string
}

// currentBuild reads the stamp Go embeds. It is a function, not a package
// variable, so a test can ask what the test binary claims about itself.
func currentBuild() buildVersion {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return buildVersion{}
	}
	var v buildVersion
	// A tagged build reports the tag as the main module's version. A pseudo
	// version (v0.0.0-<date>-<hash>) is not a tag, and "(devel)" is a test
	// or an unversioned build: neither is worth showing.
	if tag := info.Main.Version; tag != "" && tag != "(devel)" && !strings.HasPrefix(tag, "v0.0.0-") {
		v.Tag = tag
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			v.Revision = shortRevision(s.Value)
		case "vcs.time":
			v.Time = formatBuildTime(s.Value)
		case "vcs.modified":
			v.Dirty = s.Value == "true"
		}
	}
	return v
}

// shortRevision keeps the leading characters of a commit hash, the way git's
// --pretty=format:%h does, and returns "" for a value that is not a hash.
func shortRevision(rev string) string {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return ""
	}
	for _, r := range rev {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return "" // not a hex hash: do not present it as one
		}
	}
	if len(rev) > 8 {
		return rev[:8]
	}
	return rev
}

// formatBuildTime trims an RFC3339 timestamp to date and time, dropping the
// zone and the seconds so the line stays short.
func formatBuildTime(value string) string {
	value = strings.TrimSpace(value)
	if len(value) < 16 {
		return value
	}
	// 2026-11-22T09:35:18Z -> 2026-11-22 09:35
	return value[:10] + " " + value[11:16]
}

// String renders the provenance for a human. An unstamped build says so
// rather than inventing a revision: a binary that claims 2529a9f and was not
// built from it is worse than one that admits it does not know.
func (v buildVersion) String() string {
	if v.Tag != "" {
		if v.Dirty {
			return v.Tag + "-dirty"
		}
		return v.Tag
	}
	if v.Revision == "" {
		return tr("开发构建（无版本标记）")
	}
	out := v.Revision
	if v.Time != "" {
		out += " · " + v.Time
	}
	if v.Dirty {
		out += tr(" · 工作树有未提交改动")
	}
	return out
}

// versionLine is the single line the about pane and the crash log share.
func versionLine() string {
	return tr("构建: ") + currentBuild().String()
}

// crashLogHeader is written once per process, before any fault, so a log
// that spans several runs can still be attributed to a build.
func crashLogHeader() string {
	return fmt.Sprintf("=== VivaStudio %s ===\n", currentBuild().String())
}
