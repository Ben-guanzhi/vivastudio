package main

// plugin_test.go — the plugin engine path end-to-end: a real child process
// speaking the kernel's connection-oriented protocol, built by the test
// itself. The fake plugin declares itself "fakesql" and answers the calls the
// client makes: open, tables, columns, query, browse, begin/commit/rollback.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakePluginSource mirrors the kernel's own fake plugin, shaped for the
// connection-oriented protocol VivaStudio drives.
const fakePluginSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func main() {
	out := bufio.NewWriter(os.Stdout)
	banner, _ := json.Marshal(plugindriver.Banner{
		Proto:   plugindriver.ProtocolName,
		Version: plugindriver.ProtocolVersion,
		Kind:    "fakesql",
		Name:    "Fake SQL",
	})
	fmt.Fprintf(out, "%s\n", banner)
	out.Flush()

	in := bufio.NewReader(os.Stdin)
	var wmu sync.Mutex
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			var req plugindriver.Request
			if json.Unmarshal(line, &req) == nil {
				go func(req plugindriver.Request) { reply(out, &wmu, req) }(req)
			}
		}
		if err != nil {
			return
		}
	}
}

func reply(out *bufio.Writer, wmu *sync.Mutex, req plugindriver.Request) {
	send := func(result interface{}, errText, code string) {
		payload, _ := json.Marshal(result)
		resp := plugindriver.Response{ID: req.ID, Result: payload, Error: errText, Code: code}
		frame, _ := json.Marshal(resp)
		wmu.Lock()
		fmt.Fprintf(out, "%s\n", frame)
		out.Flush()
		wmu.Unlock()
	}
	switch req.Method {
	case plugindriver.MethodPing:
		send("pong", "", "")
	case plugindriver.MethodOpen:
		send(plugindriver.OpenResult{ConnID: "c1", Server: "Fake SQL 1.0"}, "", "")
	case plugindriver.MethodClose:
		send(nil, "", "")
		os.Exit(0)
	case plugindriver.MethodCloseConn:
		send(nil, "", "")
	case plugindriver.MethodListConnTables:
		send([]plugindriver.ConnObject{{Name: "parts", Kind: "table", Rows: 2}}, "", "")
	case plugindriver.MethodListConnColumns:
		send([]plugindriver.ConnColumn{{Name: "id", Type: "INTEGER", Key: "PK"}, {Name: "name", Type: "TEXT"}}, "", "")
	case plugindriver.MethodConnQuery:
		var p plugindriver.ConnQueryParams
		json.Unmarshal(req.Params, &p)
		if strings.Contains(p.SQL, "BOOM") {
			send(nil, "the fake exploded", dbcore.ErrCodeNotSupported)
			return
		}
		send(plugindriver.ConnQueryResult{
			Columns: []plugindriver.ConnColumn{{Name: "id", Type: "INTEGER"}, {Name: "name", Type: "TEXT"}},
			Rows: [][]any{
				{map[string]any{"k": "int", "i": 1}, map[string]any{"k": "text", "s": "one"}},
				{map[string]any{"k": "int", "i": 2}, map[string]any{"k": "null"}},
			},
		}, "", "")
	case plugindriver.MethodConnBrowse:
		send(plugindriver.ConnQueryResult{
			Columns: []plugindriver.ConnColumn{{Name: "id", Type: "INTEGER"}},
			Rows:    [][]any{{map[string]any{"k": "int", "i": 1}}},
		}, "", "")
	case plugindriver.MethodConnBegin:
		send(nil, "", "")
	case plugindriver.MethodConnCommit:
		send(nil, "", "")
	case plugindriver.MethodConnRollback:
		send(nil, "", "")
	default:
		send(nil, "unknown method "+req.Method, dbcore.ErrCodeNotSupported)
	}
}
`

func buildFakePlugin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := fakePluginSource
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatalf("write plugin: %v", err)
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "dbcore"))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err != nil {
		// Not inside the workspace checkout; rely on the published module.
		goMod := "module fakeplugin\n\ngo 1.26\n\nrequire github.com/Ben-guanzhi/dbcore v0.16.0\n"
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
			t.Fatalf("write go.mod: %v", err)
		}
	} else {
		goMod := "module fakeplugin\n\ngo 1.26\n\nrequire github.com/Ben-guanzhi/dbcore v0.0.0\n\nreplace github.com/Ben-guanzhi/dbcore => " + filepath.ToSlash(repoRoot) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
			t.Fatalf("write go.mod: %v", err)
		}
	}
	binary := filepath.Join(dir, "fakeplugin")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", binary, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build plugin: %v\n%s", err, out)
	}
	return binary
}

func TestPluginEngineEndToEnd(t *testing.T) {
	binary := buildFakePlugin(t)

	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	// Declare the plugin the way a user does.
	t.Setenv("VIVASTUDIO_PLUGIN_FAKESQL", binary)

	m := newTestModel(t)
	if len(m.pluginErrs) != 0 {
		t.Fatalf("plugin registry errors: %v", m.pluginErrs)
	}
	if _, ok := pluginFor("fakesql"); !ok {
		t.Fatal("the declared plugin was not registered")
	}

	driver := open(t, m)

	// Connect through the UI path: the dialog saves, the effect arms.
	clickName(t, driver, "连接…")
	m.editing.Name = "fake"
	m.editing.Kind = "fakesql"
	m.editing.Host = "localhost"
	// Changing Kind rebuilds the dialog body (SQLite file field out, host and
	// friends in): repaint first so the click lands on the moved button.
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "保存并连接")
	settle(t, driver, func() bool { return m.activeConn() != nil || m.connectErr != "" })
	if m.activeConn() == nil {
		t.Fatalf("the plugin connection never adopted (err=%q)", m.connectErr)
	}

	// The catalog arrives from the plugin.
	settle(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	if m.schemaErr != "" {
		t.Fatalf("catalog error: %s", m.schemaErr)
	}
	if len(m.schemas) != 1 || len(m.schemas[0].Tables) != 1 || m.schemas[0].Tables[0].Name != "parts" {
		t.Fatalf("plugin catalog wrong: %+v", m.schemas)
	}

	// A query through the plugin surfaces its rows, NULL marked.
	m.query.SetText("SELECT id, name FROM parts")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.result != nil })
	if m.result == nil || len(m.result.Rows) != 2 || m.result.Rows[1][1] != NULLMark {
		t.Fatalf("plugin rows wrong: %+v", m.result)
	}

	// A plugin error surfaces inline.
	m.query.SetText("SELECT BOOM")
	m.runEditor()
	settle(t, driver, func() bool { return !m.running && m.runErr != "" })
	if !strings.Contains(m.runErr, "exploded") {
		t.Fatalf("plugin error wrong: %q", m.runErr)
	}

	// Disconnect releases the shared process.
	m.disconnect()
	if len(m.conns) != 0 {
		t.Fatal("disconnect left a live connection")
	}
	// The host reference dropped to zero with the last connection; the next
	// connection re-launches the child (a fresh process proves the release).
	driver2, err := pluginHosts.acquireHost(context.Background(), binary, nil)
	if err != nil {
		t.Fatalf("re-acquire: %v", err)
	}
	_ = driver2
	pluginHosts.releaseHost(binary, nil)
}

var _ = context.Background
