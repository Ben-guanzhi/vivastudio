package main

// market_e2e_test.go — end-to-end proof of the plugin marketplace chain
// (docs/evolution-plan-2.md F1/F2, AGENTS.md rule 10).
//
// A fresh profile fetches a static catalog, downloads a real bundled plugin
// binary, verifies SHA-256 and the v1 wire gate, registers it by writing
// settings, opens a real connection and reads back a query result, exports
// user data, then uninstalls and checks the registry, managed files and
// child processes. Tampering with the hash must reject the build before it
// ever reaches the registry.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// freshMarketProfile points profileDir() at a brand-new empty directory so
// settings, plugin installs and connections all start from zero.
func freshMarketProfile(t *testing.T) {
	t.Helper()
	old := profileDirOverride
	profileDirOverride = t.TempDir()
	t.Cleanup(func() { profileDirOverride = old })
}

// marketBinary picks the real plugin executable built alongside the host.
func marketBinary(t *testing.T) (string, []byte) {
	t.Helper()
	path := bundledPluginPath()
	if path == "" {
		path = filepath.Join("build", "vivastudio-sqlplugin.exe")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read plugin binary %q: %v", path, err)
	}
	return path, body
}

func catalogDocFor(t *testing.T, url, sha string) []byte {
	t.Helper()
	doc := map[string]any{
		"formatVersion": "1",
		"plugins": []map[string]any{{
			"engine":  "duckdb",
			"version": "1.0.0",
			"os":      "windows",
			"arch":    "amd64",
			"url":     url,
			"sha256":  sha,
			"args":    []string{"duckdb"},
		}},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMarketInstallConnectExportUninstall(t *testing.T) {
	freshMarketProfile(t)
	srcPath, body := marketBinary(t)
	goodSHA := sha256Hex(body)
	var catalog []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			_, _ = w.Write(catalog)
		case "/plugin.exe":
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	catalog = catalogDocFor(t, srv.URL+"/plugin.exe", goodSHA)

	// Step 1: fresh profile -> catalog read -> download + gate + install.
	entries, _, err := fetchPluginCatalog(context.Background(), srv.Client(), srv.URL+"/catalog.json", false)
	if err != nil || len(entries) != 1 {
		t.Fatalf("catalog: %d entries, err=%v", len(entries), err)
	}
	dir, err := pluginInstallDir()
	if err != nil {
		t.Fatal(err)
	}
	installed, err := downloadPlugin(context.Background(), srv.Client(), entries[0], dir, &pluginTrust{compatOpen: true})
	if err != nil {
		t.Fatalf("downloadPlugin: %v", err)
	}
	if installed == srcPath {
		t.Fatal("installed into the source binary path")
	}
	m := newModel()
	m.registerDownloadedPlugin("duckdb", installed, `["duckdb"]`)
	if got := loadSettings().PluginPaths["duckdb"]; got != installed {
		t.Fatalf("settings did not persist installed path: %q", got)
	}
	if _, ok := plugins.specs["duckdb"]; !ok {
		t.Fatal("registry did not pick up the downloaded plugin")
	}

	// Step 2: real connection through the installed plugin -> read back a query.
	m.profiles = append(m.profiles, connProfile{Name: "market-duck", Kind: "duckdb"})
	conn, err := openConnection(context.Background(), m.profiles[0], "", "", "")
	if err != nil {
		t.Fatalf("openConnection via installed plugin: %v", err)
	}
	sq, _ := conn.Driver.AsSQL()
	res, err := sq.Execute(context.Background(), "SELECT 42 AS answer")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) == 0 || res.Rows[0][0].Kind == dbcore.ValNull || res.Rows[0][0].S != "42" && res.Rows[0][0].I != 42 {
		t.Fatalf("unexpected query result: %+v", res.Rows)
	}
	m.conns["market-duck"] = conn
	m.activeKey = "market-duck"
	rep := pluginUninstallReport{}

	// Step 3: export user data before uninstall -> profiles persist, no secrets.
	exportPath := filepath.Join(t.TempDir(), "profiles.json")
	if err := exportPluginUserData(exportPath, m.profiles, "duckdb", installed, `["duckdb"]`); err != nil {
		t.Fatalf("exportPluginUserData: %v", err)
	}
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	var exported pluginUserData
	if err := json.Unmarshal(data, &exported); err != nil {
		t.Fatalf("decode exported data: %v", err)
	}
	if exported.Engine != "duckdb" || len(exported.Profiles) != 1 || exported.Profiles[0].Name != "market-duck" {
		t.Fatalf("exported data did not include the profile: %+v", exported)
	}
	if strings.Contains(string(data), "password") && strings.Contains(string(data), "\"password\"") {
		t.Fatal("exported data leaked a password field")
	}

	// Step 4: uninstall -> closed connection, empty registry, managed binary gone.
	if _, _, err := m.uninstallTarget("duckdb"); err != nil {
		t.Fatalf("uninstallTarget refused its own install: %v", err)
	}
	rep, err = m.uninstallPlugin("duckdb")
	if err != nil {
		t.Fatalf("uninstallPlugin: %v", err)
	}
	if rep.ClosedConns != 1 || rep.RemovedFiles < 1 {
		t.Fatalf("uninstall did its work: %+v", rep)
	}
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Fatalf("managed binary still exists after uninstall: %v", err)
	}
	if loadSettings().PluginPaths["duckdb"] != "" || loadSettings().PluginArgs["duckdb"] != "" {
		t.Fatal("settings still hold uninstalled plugin")
	}
	if spec, ok := plugins.specs["duckdb"]; ok && samePluginPath(spec.Path, installed) {
		t.Fatal("registry still points at the uninstalled plugin binary")
	}
	if len(pluginHosts.hosts) != 0 {
		t.Fatalf("pluginHosts still holds %d children", len(pluginHosts.hosts))
	}
	if !conn.Dead() {
		t.Fatal("connection's plugin child is still alive after uninstall")
	}
	_ = rep
}

func TestMarketRejectsTamperedHash(t *testing.T) {
	freshMarketProfile(t)
	_, body := marketBinary(t)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/catalog.json" {
			_, _ = w.Write(catalogDocFor(t, srv.URL+"/plugin.exe", sha256Hex([]byte("wrong"))))
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	entries, _, err := fetchPluginCatalog(context.Background(), srv.Client(), srv.URL+"/catalog.json", false)
	if err != nil || len(entries) != 1 {
		t.Fatalf("catalog: %v, %d", err, len(entries))
	}
	dir, err := pluginInstallDir()
	if err != nil {
		t.Fatal(err)
	}
	_, err = downloadPlugin(context.Background(), srv.Client(), entries[0], dir, &pluginTrust{compatOpen: true})
	if err == nil || !strings.Contains(err.Error(), "SHA-256 不匹配") {
		t.Fatalf("tampered hash must be rejected, got: %v", err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 0 {
		t.Fatalf("failed download left %d files behind", len(files))
	}
	if loadSettings().PluginPaths["duckdb"] != "" {
		t.Fatal("tampered build was registered")
	}
}

func TestCheckDownloadedPluginRejectsMismatchedEngine(t *testing.T) {
	bin := bundledPluginPath()
	if bin == "" {
		t.Skip("plugin binary not built")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A generic argv-driven plugin banners the entry's engine and passes.
	if err := checkDownloadedPlugin(ctx, bin, catalogEntry{Engine: "duckdb", Args: []string{"duckdb"}}); err != nil {
		t.Fatalf("matching argv-driven plugin rejected: %v", err)
	}
	// A fixed-banner plugin that banners "postgres" must be rejected for a
	// catalog entry claiming "duckdb" — the wire gate checks engine identity.
	fixed := filepath.Join(t.TempDir(), "fixed-banner.exe")
	src := "package main\nimport (\"bufio\"; \"encoding/json\"; \"fmt\"; \"os\")\nfunc main() {\n w := bufio.NewWriter(os.Stdout)\n b, _ := json.Marshal(map[string]any{\"proto\": \"dbcore-plugin\", \"version\": 1, \"kind\": \"postgres\", \"name\": \"fixed\"})\n fmt.Fprintln(w, string(b))\n w.Flush()\n sc := bufio.NewScanner(os.Stdin)\n for sc.Scan() {\n  var r struct{ ID any `json:\"id\"`; Method string `json:\"method\"` }\n  if json.Unmarshal(sc.Bytes(), &r) != nil { continue }\n  switch r.Method {\n  case \"ping\":\n   p, _ := json.Marshal(map[string]any{\"id\": r.ID, \"result\": map[string]any{\"methods\": []string{\"ping\", \"close\"}}})\n   fmt.Fprintln(w, string(p)); w.Flush()\n  case \"listIndexes\":\n   p, _ := json.Marshal(map[string]any{\"id\": r.ID, \"error\": \"not supported\", \"code\": \"ERR_NOT_SUPPORTED\"})\n   fmt.Fprintln(w, string(p)); w.Flush()\n  case \"close\":\n   return\n  }\n }\n}\n"
	if err := os.WriteFile("main.go", []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove("main.go")
	cmd := exec.Command("go", "build", "-o", fixed, "main.go")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixed-banner plugin: %v: %s", err, out)
	}
	if err := checkDownloadedPlugin(ctx, fixed, catalogEntry{Engine: "duckdb"}); err == nil ||
		!strings.Contains(err.Error(), "不一致") {
		t.Fatalf("fixed banner mismatch was accepted: %v", err)
	}
	_ = dbcore.ErrNotSupported
}
