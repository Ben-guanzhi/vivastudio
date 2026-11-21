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

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// StartWithOpts verifies the banner (proto/version/kind) before returning —
	// a wrong engine or protocol fails here, exactly as the host would see.
	proc, err := plugindriver.StartWithOpts(ctx, bin, []string{"mysql"}, plugindriver.StartOpts{
		HideWindow:    true,
		BannerTimeout: 5 * time.Second,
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
