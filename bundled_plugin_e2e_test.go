package main

// bundled_plugin_e2e_test.go — launches the compiled generic SQL plugin as a
// real child process and speaks the connection-oriented protocol to it. This
// proves the "MySQL is a dead end" bug is fixed: the plugin process starts,
// banners its engine, and answers open/query — the connection itself may fail
// without a server, but that is a clean database error, not "no plugin".

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func TestBundledPluginLaunchesAndBanners(t *testing.T) {
	bin := filepath.Join("build", "vivastudio-sqlplugin.exe")
	if _, err := os.Stat(bin); err != nil {
		t.Skipf("bundled plugin not built yet: %v", t.Name())
	}
	// An artifact older than the plugin sources proves nothing about this
	// checkout — testing a stale binary is a false comfort (铁律三). CI builds
	// the plugin before the tests; locally, rebuild it with build-release.ps1
	// (or by hand in cmd/viva-sqlplugin) to make this test run.
	if stale, name := pluginArtifactStale(); stale {
		t.Skipf("bundled plugin is older than %s; rebuild before running this e2e", name)
	}

	// The banner wait must survive a loaded machine: this 109MB binary is
	// cold-started while the rest of the suite runs in parallel, and Windows
	// Defender scans it on first exec. 5s passed alone and failed in the
	// full run — a timing assumption, not a protocol gap (铁律三).
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// StartWithOpts verifies the banner (proto/version/kind) before returning —
	// a wrong engine or protocol fails here, exactly as the host would see.
	proc, err := plugindriver.StartWithOpts(ctx, bin, []string{"mysql"}, plugindriver.StartOpts{
		HideWindow:    true,
		BannerTimeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatalf("plugin did not launch: %v", err)
	}
	defer func() { _ = proc.Close() }()

	if got := string(proc.Kind()); got != "mysql" {
		t.Fatalf("banner kind = %q, want mysql", got)
	}

	// Ping round-trips over the real pipe.
	if err := proc.Call(ctx, plugindriver.MethodPing, nil, nil); err != nil {
		t.Fatalf("ping failed: %v", err)
	}

	// open with a dead endpoint: the plugin must answer with a real connection
	// error (not "unknown method"), proving the driver is actually invoked.
	var out plugindriver.OpenResult
	err = proc.Call(ctx, plugindriver.MethodOpen, plugindriver.ConnectParams{
		Name: "t", Host: "127.0.0.1", Port: "1", User: "x", Database: "x",
		Options: map[string]string{"sslmode": "disable"},
	}, &out)
	if err == nil {
		// A server might exist on port 1 in a bizarre environment; accept a
		// returned connection id as a valid "engine reachable" outcome.
		if out.ConnID == "" {
			t.Fatal("open returned no connection id")
		}
		return
	}
	// The failure must be a database connection failure, not a protocol gap.
	msg := err.Error()
	if contains(msg, "unknown method", "not supported") {
		t.Fatalf("plugin did not implement open: %v", err)
	}
	// A clean refusal from the real driver is the expected result.
	t.Logf("plugin answered open with the expected connection failure: %v", err)
}

func contains(s string, parts ...string) bool {
	for _, p := range parts {
		if len(p) > 0 && len(s) >= len(p) {
			for i := 0; i+len(p) <= len(s); i++ {
				if s[i:i+len(p)] == p {
					return true
				}
			}
		}
	}
	return false
}

// pluginArtifactStale reports whether the built plugin predates any file in
// the plugin module (source, go.mod, go.sum) — and which one, so the skip
// names the reason instead of silently skipping.
func pluginArtifactStale() (bool, string) {
	bin, err := os.Stat(filepath.Join("build", "vivastudio-sqlplugin.exe"))
	if err != nil {
		return false, ""
	}
	var newest time.Time
	var name string
	entries, err := os.ReadDir(filepath.Join("cmd", "viva-sqlplugin"))
	if err != nil {
		return false, ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(newest) {
			newest, name = info.ModTime(), e.Name()
		}
	}
	return newest.After(bin.ModTime()), name
}
