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
	"strings"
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

// TestBundledPluginMetadataSlotIsDistinct proves Stage 3's wire contract on a
// real plugin process: opening the metadata slot returns a distinct connID
// whose catalog scope matches the primary, and closing the primary removes
// the slot as well (defect 6). It does not require a live server: openSlot
// fails cleanly on the dead endpoint, and the unknown-method check proves the
// method is implemented by this plugin binary.
func TestBundledPluginMetadataSlotContract(t *testing.T) {
	bin := filepath.Join("build", "vivastudio-sqlplugin.exe")
	if _, err := os.Stat(bin); err != nil {
		t.Skipf("bundled plugin not built yet: %v", t.Name())
	}
	if stale, name := pluginArtifactStale(); stale {
		t.Skipf("bundled plugin is older than %s; rebuild before running this e2e", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start, err := plugindriver.StartWithOpts(ctx, bin, []string{"duckdb"}, plugindriver.StartOpts{
		HideWindow: true, BannerTimeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatalf("plugin did not launch: %v", err)
	}
	defer func() { _ = start.Close() }()
	d := plugindriver.NewConnDriver(start)

	// DuckDB opens an in-memory database with no server, so both primary and
	// slot are real dbcore.SQLDrivers on a single engine process. The wire
	// has no File field: the host sends it in Options["file"] (see
	// server.connSpec). ":memory:" avoids touching the test user's profile.
	var out plugindriver.OpenResult
	err = d.Call(ctx, plugindriver.MethodOpen, plugindriver.ConnectParams{
		Name: "slot-test", Options: map[string]string{"file": ":memory:"},
	}, &out)
	if err != nil {
		t.Fatalf("open duckdb failed: %v", err)
	}
	if out.ConnID == "" {
		t.Fatal("open returned no connID")
	}
	openSlot := func(version string) plugindriver.OpenResult {
		var slot plugindriver.OpenResult
		if err := d.Call(ctx, methodOpenSlot, map[string]string{
			"connId": out.ConnID, "catalogVersion": version,
		}, &slot); err != nil {
			t.Fatalf("viva.openSlot(%q) failed: %v", version, err)
		}
		return slot
	}
	slot := openSlot("gen-1")
	if slot.ConnID != out.ConnID+slotSuffix {
		t.Fatalf("slot connID = %q, want %q", slot.ConnID, out.ConnID+slotSuffix)
	}
	// Both drivers are usable: a schema list over the slot must succeed.
	sqlD, ok := d.Bind(slot.ConnID, "").AsSQL()
	if !ok {
		t.Fatal("slot has no SQL capability")
	}
	if _, err := sqlD.ListTables(ctx, ""); err != nil {
		t.Fatalf("slot ListTables failed: %v", err)
	}
	if again := openSlot("gen-1"); again.ConnID != slot.ConnID {
		t.Fatalf("same-version openSlot returned %q, want %q", again.ConnID, slot.ConnID)
	}
	// A changed catalog generation retires the old slot and opens a fresh one,
	// and the host's closeSlot never closes a primary connID (Stage 2.2).
	if err := d.Call(ctx, methodCloseSlot, plugindriver.ConnRef{ConnID: out.ConnID}, nil); err == nil {
		t.Fatal("viva.closeSlot accepted a primary connection ID")
	}
	if newer := openSlot("gen-2"); newer.ConnID != slot.ConnID {
		t.Fatalf("new-version openSlot returned %q, want %q", newer.ConnID, slot.ConnID)
	}
	if err := d.Call(ctx, methodCloseSlot, plugindriver.ConnRef{ConnID: slot.ConnID}, nil); err != nil {
		t.Fatalf("viva.closeSlot failed: %v", err)
	}
	if _, err := sqlD.ListTables(ctx, ""); err == nil {
		t.Fatal("retired slot still answered after viva.closeSlot")
	}
	// Reopening with the new generation brings the slot back.
	if reopened := openSlot("gen-2"); reopened.ConnID != slot.ConnID {
		t.Fatalf("reopened slot ID = %q, want %q", reopened.ConnID, slot.ConnID)
	}
	sqlD, ok = d.Bind(slot.ConnID, "").AsSQL()
	if !ok {
		t.Fatal("reopened slot has no SQL capability")
	}
	if _, err := sqlD.ListTables(ctx, ""); err != nil {
		t.Fatalf("reopened slot ListTables failed: %v", err)
	}
	// Closing the primary must close its slot too: a later wire call on the
	// slot cannot succeed (defect 6 / Stage 3 teardown invariant).
	if err := d.Call(ctx, plugindriver.MethodCloseConn, plugindriver.ConnRef{ConnID: out.ConnID}, nil); err != nil {
		t.Fatalf("closeConn failed: %v", err)
	}
	if _, err := sqlD.ListTables(ctx, ""); err == nil {
		t.Fatal("metadata slot survived primary closeConn")
	}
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

// pluginBinPath resolves the bundled plugin binary for tests: an explicit
// VIVASTUDIO_PLUGIN_BIN override wins, otherwise build/vivastudio-sqlplugin.exe
// relative to the package directory (never an absolute path from one machine).
func pluginBinPath() string {
	if p := strings.TrimSpace(os.Getenv("VIVASTUDIO_PLUGIN_BIN")); p != "" {
		return p
	}
	return filepath.Join("build", "vivastudio-sqlplugin.exe")
}
