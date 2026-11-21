package main

// engines_bundle_test.go — the bundled-plugin auto-discovery contract: the
// dialog's non-SQLite engines must map to a real plugin, or they are dead ends.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestDbcoreKindMapping(t *testing.T) {
	// Every host engine spelling maps to a kernel enum; "postgresql" is the
	// alias the dialog/env uses for "postgres".
	cases := map[string]string{
		"postgresql": "postgres",
		"postgres":   "postgres",
		"mysql":      "mysql",
		"mssql":      "mssql",
		"oracle":     "oracle",
		"dm":         "dm",
		"sqlite":     "sqlite", // a valid kernel kind; just built-in, not a plugin
	}
	for in, want := range cases {
		k, ok := dbcoreKind(in)
		if !ok {
			t.Fatalf("dbcoreKind(%q) missed", in)
		}
		if string(k) != want {
			t.Fatalf("dbcoreKind(%q) = %q, want %q", in, k, want)
		}
	}
	if _, ok := engineFor("sqlite"); ok {
		t.Fatal("sqlite must not be advertised as an external/plugin engine")
	}
	if _, ok := dbcoreKind("nonsense"); ok {
		t.Fatal("unknown engine must be rejected")
	}
}

// engineFor reports whether a kind is one of the plugin-provided engines.
func engineFor(kind string) (string, bool) {
	for _, e := range externalEngines {
		if e.Env == kind {
			return e.Env, true
		}
	}
	return "", false
}

func TestBundledPluginAutoRegistration(t *testing.T) {
	// Put a fake bundled plugin next to a fake executable path by overriding
	// the discovery helper through the filesystem: we create the plugin name
	// in the current dir (bundledPluginPath checks "."), then load() must
	// register it for every external engine with the engine as argv.
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	fake := filepath.Join(dir, bundledPluginName)
	if err := os.WriteFile(fake, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Clear any env declarations so the bundled path is the only source.
	for _, e := range externalEngines {
		t.Setenv(engineEnvKey(e.Env), "")
	}
	reg := &pluginRegistry{specs: map[string]pluginSpec{}}
	errs := reg.load()
	if len(errs) != 0 {
		t.Fatalf("load errors: %v", errs)
	}
	for _, e := range externalEngines {
		spec, ok := reg.specs[e.Env]
		if !ok {
			t.Fatalf("engine %s not auto-registered", e.Env)
		}
		if len(spec.Args) != 1 || spec.Args[0] != e.Env {
			t.Fatalf("engine %s argv wrong: %v", e.Env, spec.Args)
		}
		if !strings.HasSuffix(spec.Path, bundledPluginName) {
			t.Fatalf("engine %s path wrong: %s", e.Env, spec.Path)
		}
	}
}

func showsLabel(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func TestMySQLDialogShowsBundledPlugin(t *testing.T) {
	// The bug this fixes: selecting MySQL showed "此引擎需要插件" because the
	// host advertised engines it had no plugin for. With the bundled plugin
	// auto-discovered, the dialog shows the plugin path and offers to connect.
	m := newTestModel(t)
	if _, ok := pluginFor("mysql"); !ok {
		t.Skip("bundled SQL plugin not built; run BUILD.md to produce build/vivastudio-sqlplugin.exe")
	}
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Kind = "mysql"
	m.editing.Name = "mysql-test"
	m.editing.Host = "127.0.0.1"
	// Repaint so the dialog swaps the SQLite file field for the MySQL fields.
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	spec, has := pluginFor(m.editing.Kind)
	if !has {
		t.Fatal("MySQL lost its plugin after selecting it")
	}
	// The dialog must render the plugin path, not the "needs plugin" warning.
	if !showsLabel(driver, "插件: "+spec.Path) {
		t.Fatalf("dialog does not show the bundled plugin path %q", spec.Path)
	}
	if showsLabel(driver, "此引擎需要插件") {
		t.Fatal("dialog still warns that MySQL needs a plugin")
	}
}

func TestBundledPluginPathFindsBuiltBinary(t *testing.T) {
	// With the release layout (host exe and plugin side-by-side in build/),
	// bundledPluginPath must find the real compiled plugin. The test binary
	// lives in a temp dir, so "next to exe" won't find it;
	// "." (the package dir) must. build/ is relative to the package dir.
	if _, err := os.Stat(filepath.Join("build", bundledPluginName)); err != nil {
		t.Skipf("plugin not built: %v", err)
	}
	got := bundledPluginPath()
	if got == "" {
		t.Fatal("bundledPluginPath found nothing from the package dir")
	}
	if !strings.HasSuffix(got, bundledPluginName) {
		t.Fatalf("bundledPluginPath = %q", got)
	}
}

func TestExplicitPluginOverridesBundled(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	// Bundled plugin present...
	if err := os.WriteFile(filepath.Join(dir, bundledPluginName), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	// ...but an explicit declaration for mysql must win.
	explicit := filepath.Join(dir, "my-mysql-plugin.exe")
	if err := os.WriteFile(explicit, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIVASTUDIO_PLUGIN_MYSQL", explicit)

	reg := &pluginRegistry{specs: map[string]pluginSpec{}}
	_ = reg.load()
	spec, ok := reg.specs["mysql"]
	if !ok || spec.Path != explicit {
		t.Fatalf("explicit plugin did not win: %+v", spec)
	}
	// Another engine still gets the bundled fallback.
	if _, ok := reg.specs["postgresql"]; !ok {
		t.Fatal("postgresql did not get the bundled fallback")
	}
}
