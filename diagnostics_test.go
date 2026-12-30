package main

// diagnostics_test.go — the About pane's diagnostics expose cache signature
// hash, protocol and declared capabilities, and never SQL text, hosts, users,
// database names, file paths or credentials.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func TestDiagnosticsExposeSafeFactsOnly(t *testing.T) {
	m := newTestModel(t)
	p := connProfile{
		Name: "prod", Kind: "postgres", Host: "secret.host", Port: 5432,
		User: "secretuser", Database: "secretdb", File: "C:\\secret\\path.db",
	}
	schemas := []schemaNode{{Name: "public", Tables: []tableNode{{
		Schema: "public", Name: "t", Type: "table",
		Columns: []dbcore.ColumnInfo{{Name: "id", Type: "int"}},
	}}}}
	if err := rememberSchemas(p, schemas); err != nil {
		t.Fatal(err)
	}
	m.conns["prod"] = &dbConn{Profile: p}
	m.activeKey = "prod"
	// User SQL in the editor and a pending AI answer must not leak either.
	m.query.SetText("SELECT password FROM secret_table WHERE token='xyz'")
	m.aiSQL = "SELECT secret FROM secret_table"

	text := strings.Join(diagnosticsLines(m), "\n")
	for _, want := range []string{"协议: 内置驱动", "缓存签名: ", "缓存代: ", "命中", "能力: ", "会话管理", "锁监视"} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostics missing %q:\n%s", want, text)
		}
	}
	for _, secret := range []string{
		"secret.host", "secretuser", "secretdb", "C:\\secret", "path.db",
		"SELECT password", "secret_table", "xyz", "SELECT secret",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("diagnostics leaked %q:\n%s", secret, text)
		}
	}
}

func TestDiagnosticsUnknownAndUnsupportedAreExplicit(t *testing.T) {
	m := newTestModel(t)
	m.conns["x"] = &dbConn{Profile: connProfile{Name: "x", Kind: "weirdengine"}}
	m.activeKey = "x"
	text := strings.Join(diagnosticsLines(m), "\n")
	if !strings.Contains(text, "未验证") {
		t.Fatalf("unknown engine was not reported as unverified:\n%s", text)
	}
	// An engine with a declared zero row reports explicit "unsupported",
	// not an empty list (mongo has a row, all false).
	m.conns["r"] = &dbConn{Profile: connProfile{Name: "r", Kind: "mongo"}}
	m.activeKey = "r"
	text = strings.Join(diagnosticsLines(m), "\n")
	if !strings.Contains(text, "不支持") {
		t.Fatalf("mongo was not reported as unsupported:\n%s", text)
	}
	// Redis's KV browser is a declared capability (capKV), so diagnostics
	// names it instead of claiming unsupported.
	m.conns["r"] = &dbConn{Profile: connProfile{Name: "r", Kind: "redis"}}
	m.activeKey = "r"
	text = strings.Join(diagnosticsLines(m), "\n")
	if !strings.Contains(text, "键值浏览") {
		t.Fatalf("redis capability was not listed:\n%s", text)
	}
}

func TestDiagnosticsPluginProtocolUsesBaseName(t *testing.T) {
	m := newTestModel(t)
	m.conns["p"] = &dbConn{
		Profile:    connProfile{Name: "p", Kind: "postgres", Host: "secret.host"},
		pluginPath: "C:\\Users\\secretuser\\plugins\\vivastudio-sqlplugin.exe",
		pluginConn: &plugindriver.Conn{},
	}
	m.activeKey = "p"
	text := strings.Join(diagnosticsLines(m), "\n")
	if !strings.Contains(text, plugindriver.ProtocolName) {
		t.Fatalf("plugin protocol not named:\n%s", text)
	}
	if !strings.Contains(text, "vivastudio-sqlplugin.exe") {
		t.Fatalf("plugin base name missing:\n%s", text)
	}
	for _, secret := range []string{"secretuser", "Users", "secret.host"} {
		if strings.Contains(text, secret) {
			t.Fatalf("plugin diagnostics leaked %q:\n%s", secret, text)
		}
	}
}

func TestDiagnosticsNoConnection(t *testing.T) {
	m := newTestModel(t)
	text := strings.Join(diagnosticsLines(m), "\n")
	for _, want := range []string{"未连接", "无连接"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no-connection diagnostics missing %q:\n%s", want, text)
		}
	}
}

func TestAboutPaneRendersDiagnostics(t *testing.T) {
	m := newTestModel(t)
	m.tab = tabAbout
	driver := open(t, m)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"关于", "诊断", "协议: 未连接"} {
		if !shows(driver, want) {
			t.Fatalf("About pane does not show %q", want)
		}
	}
}
