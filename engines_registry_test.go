package main

// engines_registry_test.go — the engine registry's path precedence (env >
// settings > bundled), the MariaDB alias, and the default-port mapping.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestMariaDBRidesMySQLKind(t *testing.T) {
	kind, ok := dbcoreKind("mariadb")
	if !ok || kind != dbcore.KindMySQL {
		t.Fatalf("dbcoreKind(mariadb) = %q, %v", kind, ok)
	}
	if engineLabel("mariadb") != "MariaDB" {
		t.Fatalf("label = %q", engineLabel("mariadb"))
	}
	// The dialog offers it and the default port is MySQL's 3306.
	found := false
	for _, e := range externalEngines {
		if e.Env == "mariadb" {
			found = true
		}
	}
	if !found {
		t.Fatal("mariadb missing from externalEngines")
	}
	if got := portDefault("mariadb"); got != "3306" {
		t.Fatalf("portDefault(mariadb) = %q, want 3306", got)
	}
}

func TestPluginRegistryPathPrecedence(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "from-settings.exe")
	envPath := filepath.Join(dir, "from-env.exe")
	for _, p := range []string{settingsPath, envPath} {
		if err := os.WriteFile(p, []byte("plugin"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Keep the environment clean for this test, then restore.
	t.Setenv("VIVASTUDIO_PLUGIN_MYSQL", "")
	custom := map[string]string{"mysql": settingsPath}

	errs := plugins.loadWith(custom)
	if len(errs) != 0 {
		t.Fatalf("load errors: %v", errs)
	}
	spec, ok := pluginFor("mysql")
	if !ok || spec.Path != settingsPath {
		t.Fatalf("settings path not registered: %+v", spec)
	}

	// An env declaration wins over the settings path.
	t.Setenv("VIVASTUDIO_PLUGIN_MYSQL", envPath)
	errs = plugins.loadWith(custom)
	if len(errs) != 0 {
		t.Fatalf("load with env: %v", errs)
	}
	spec, ok = pluginFor("mysql")
	if !ok || spec.Path != envPath {
		t.Fatalf("env path should win: %+v", spec)
	}

	// Reset the registry for the other tests (the env is restored by t.Setenv).
	t.Setenv("VIVASTUDIO_PLUGIN_MYSQL", "")
	plugins.loadWith(nil)
}

func TestPluginRegistryReportsMissingPath(t *testing.T) {
	t.Setenv("VIVASTUDIO_PLUGIN_POSTGRESQL", "")
	broken := filepath.Join("Z:\\nope", "gone.exe")
	errs := plugins.loadWith(map[string]string{"postgresql": broken})
	if len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), "postgresql") {
		t.Fatalf("missing path not reported: %v", errs)
	}
	// The broken path must not register. (The bundled plugin may still
	// auto-register for engines with no working declaration.)
	if spec, ok := pluginFor("postgresql"); ok && spec.Path == broken {
		t.Fatalf("a broken path registered: %+v", spec)
	}
	plugins.loadWith(nil)
}
