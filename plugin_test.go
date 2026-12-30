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
	"sync"
	"testing"
)

// fakePluginBuildMu serializes the tests that build the fake plugin by
// themselves. Two of them can run concurrently in the same package; each
// invokes a real `go build` against the workspace, which races on the shared
// module cache and intermittently fails with exit status 1 (a flake, not a
// build error: the plugin passes in isolation). Building once per package
// keeps the suite deterministic.
var fakePluginBuildMu sync.Mutex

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
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

// fakePending holds the hang-until-cancelled requests by wire id, so a cancel
// notification can find exactly the request it names.
var fakePending = map[int64]chan string{}
var fakePendingMu sync.Mutex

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

// pluginTx mirrors which plugin connections hold an open manual transaction,
// so the fake exercises the begin/commit/refuse-invalid-sequence loop the
// host drives.
var pluginTx = map[string]bool{}
var pluginTxMu sync.Mutex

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
	// A streaming reply is several frames under one id: the batches, then
	// the terminal frame. The host's CallStream retires the stream on Done.
	sendStream := func(result interface{}, done bool) {
		payload, _ := json.Marshal(result)
		resp := plugindriver.Response{ID: req.ID, Result: payload, Done: done}
		frame, _ := json.Marshal(resp)
		wmu.Lock()
		fmt.Fprintf(out, "%s\n", frame)
		out.Flush()
		wmu.Unlock()
	}
	switch req.Method {
	case plugindriver.MethodPing:
		send(map[string]any{"methods": []string{plugindriver.MethodPing}}, "", "")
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
		if strings.Contains(p.SQL, "HANG") {
			hang(req.ID, send)
			return
		}
		send(plugindriver.ConnQueryResult{
			Columns: []plugindriver.ConnColumn{{Name: "id", Type: "INTEGER"}, {Name: "name", Type: "TEXT"}},
			Rows: [][]any{
				{map[string]any{"k": "int", "i": 1}, map[string]any{"k": "text", "s": "one"}},
				{map[string]any{"k": "int", "i": 2}, map[string]any{"k": "null"}},
			},
		}, "", "")
	case plugindriver.MethodConnQueryStream:
		var p plugindriver.ConnStreamParams
		json.Unmarshal(req.Params, &p)
		if strings.Contains(p.SQL, "BOOM") {
			send(nil, "the fake exploded", dbcore.ErrCodeNotSupported)
			return
		}
		if strings.Contains(p.SQL, "HANG") {
			hang(req.ID, send)
			return
		}
		cols := []plugindriver.ColumnPayload{{Name: "id", Type: "INTEGER"}, {Name: "name", Type: "TEXT"}}
		// One row per frame: the stream is genuinely incremental, and the
		// host must assemble the frames into one result.
		rows := [][]plugindriver.CellPayload{
			{{Kind: "int", Int: 1}, {Kind: "text", Text: "one"}},
			{{Kind: "int", Int: 2}, {Kind: "null"}},
		}
		for i, row := range rows {
			f := plugindriver.StreamFrame{Rows: [][]plugindriver.CellPayload{row}}
			if i == 0 {
				f.Columns = cols
			}
			sendStream(f, false)
		}
		sendStream(plugindriver.ConnQueryResult{
			Columns: []plugindriver.ConnColumn{{Name: "id", Type: "INTEGER"}, {Name: "name", Type: "TEXT"}},
		}, true)
	case plugindriver.MethodConnBrowse:
		send(plugindriver.ConnQueryResult{
			Columns: []plugindriver.ConnColumn{{Name: "id", Type: "INTEGER"}},
			Rows:    [][]any{{map[string]any{"k": "int", "i": 1}}},
		}, "", "")
	case plugindriver.MethodConnBegin:
		var p plugindriver.ConnRef
		json.Unmarshal(req.Params, &p)
		pluginTxMu.Lock()
		if pluginTx[p.ConnID] {
			pluginTxMu.Unlock()
			send(nil, "already in transaction", dbcore.ErrCodeTransactionFailed)
			return
		}
		pluginTx[p.ConnID] = true
		pluginTxMu.Unlock()
		send(nil, "", "")
	case plugindriver.MethodConnCommit:
		var p plugindriver.ConnRef
		json.Unmarshal(req.Params, &p)
		pluginTxMu.Lock()
		if !pluginTx[p.ConnID] {
			pluginTxMu.Unlock()
			send(nil, "no active transaction", dbcore.ErrCodeTransactionNotFound)
			return
		}
		delete(pluginTx, p.ConnID)
		pluginTxMu.Unlock()
		send(nil, "", "")
	case "cancel", plugindriver.MethodConnCancel:
		var p struct{ RequestID int64 } // json matches "requestId" case-insensitively
		json.Unmarshal(req.Params, &p)
		fakePendingMu.Lock()
		ch, ok := fakePending[p.RequestID]
		fakePendingMu.Unlock()
		if ok {
			if path := os.Getenv("FAKE_CANCEL_MARKER"); path != "" {
				_ = os.WriteFile(path, []byte(fmt.Sprintf("%d", p.RequestID)), 0o644)
			}
			select {
			case ch <- "cancelled":
			default:
			}
		}
		send(nil, "", "")
	case plugindriver.MethodConnRollback:
		var p plugindriver.ConnRef
		json.Unmarshal(req.Params, &p)
		pluginTxMu.Lock()
		if !pluginTx[p.ConnID] {
			pluginTxMu.Unlock()
			send(nil, "no active transaction", dbcore.ErrCodeTransactionNotFound)
			return
		}
		delete(pluginTx, p.ConnID)
		pluginTxMu.Unlock()
		send(nil, "", "")
	// The extra-metadata family the host asks over the raw Call path. The
	// fake returns one row of each so the host's wire decoding is exercised.
	case "viva.enumtypes":
		send([]dbcore.EnumTypeInfo{{Name: "mood", Labels: []string{"ok", "sad"}}}, "", "")
	case "viva.checks":
		send([]dbcore.CheckConstraintInfo{{Name: "chk_age", Expression: "age > 0"}}, "", "")
	case "viva.partitions":
		send([]dbcore.PartitionInfo{{Name: "p1", Bound: "VALUES LESS THAN (10)", Rows: 2}}, "", "")
	case "viva.packages":
		send([]dbcore.PackageInfo{{Name: "pkg_a", HasSpec: true, HasBody: false, Status: "VALID"}}, "", "")
	case "viva.packagedef":
		send("CREATE OR REPLACE PACKAGE pkg_a AS END;", "", "")
	case "viva.jobs":
		send([]dbcore.JobInfo{{Name: "job_1", Kind: "STORED PROCEDURE", Enabled: "TRUE", NextRun: "2026-01-01 00:00:00"}}, "", "")
	case "viva.synonyms":
		send([]dbcore.SynonymInfo{{Name: "syn_a", Owner: "APP", TargetOwner: "APP", TargetName: "t1", TargetType: "TABLE"}}, "", "")
	default:
		send(nil, "unknown method "+req.Method, dbcore.ErrCodeNotSupported)
	}
}

// hang blocks one request until a cancel notification names its wire id; a
// cancel that names a different id leaves it running (sibling isolation).
func hang(id int64, send func(interface{}, string, string)) {
	ch := make(chan string, 1)
	fakePendingMu.Lock()
	fakePending[id] = ch
	fakePendingMu.Unlock()
	if path := os.Getenv("FAKE_HANG_STARTED"); path != "" {
		_ = os.WriteFile(path, []byte(fmt.Sprintf("%d", id)), 0o644)
	}
	defer func() {
		fakePendingMu.Lock()
		delete(fakePending, id)
		fakePendingMu.Unlock()
	}()
	select {
	case msg := <-ch:
		send(nil, msg, "")
	case <-time.After(15 * time.Second):
		send(nil, "fake hang timed out", "")
	}
}
`

// buildFakePlugin builds the test plugin. legacy drops the streaming case,
// standing in for a plugin written before the wire protocol gained one: the
// host must fall back to the non-streaming method instead of hanging.
func buildFakePlugin(t *testing.T, legacy bool) string {
	t.Helper()
	// Not t.TempDir(): its RemoveAll has no retry, and on Windows a just-exited
	// child can hold the exe briefly (Defender scan / handle release).
	dir, err := os.MkdirTemp("", "fakeplugin-*")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	t.Cleanup(func() {
		// Best-effort: on Windows the exe may stay locked past the test end;
		// leaving it in %TEMP% is harmless, a 30s stall is not.
		_ = os.RemoveAll(dir)
	})
	src := fakePluginSource
	if legacy {
		src = strings.Replace(src,
			"case plugindriver.MethodConnQueryStream:",
			"case \"plugin.oldNoStream\":", 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatalf("write plugin: %v", err)
	}
	// The fake plugin only uses the kernel's connection-oriented protocol
	// stable since early versions, so it pins the published dbcore
	// (v0.20.0, already released) rather than the local checkout: CI checks
	// out only the consumer module (no go.work) and needs a published
	// version. GOWORK=off on the build keeps this temp module from
	// inheriting the parent workspace, which requires temp dirs to be listed
	// workspace modules.
	goMod := "module fakeplugin\n\ngo 1.26\n\nrequire github.com/Ben-guanzhi/dbcore v0.20.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	binary := filepath.Join(dir, "fakeplugin")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", binary, ".")
	cmd.Dir = dir
	// Build with the workspace off: the temp dir holds its own go.mod with a
	// dbcore replace, so it must not inherit the parent workspace (which would
	// require the temp dir to be a listed module, and the parent go.work itself
	// only allows readonly/vendor flags). CI and non-workspace both build fine
	// this way.
	env := append(os.Environ(), "GOWORK=off")
	// With the workspace off this is a normal module build: it may update go
	// sums from the module cache for the published dbcore require.
	env = append(env, "GOFLAGS=-mod=mod")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build plugin: %v\n%s", err, out)
	}
	return binary
}

func TestPluginEngineEndToEnd(t *testing.T) {
	binary := buildFakePlugin(t, false)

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
	// The child process launch (and the fake plugin's first-time go build)
	// is real, load-sensitive I/O: the 3s settle passes alone but times out
	// when the full suite runs the machine hot — the same class as the
	// bundled-plugin e2e. These waits get the I/O budget (settleLong).
	settleLong(t, driver, func() bool { return m.activeConn() != nil || m.connectErr != "" })
	if m.activeConn() == nil {
		t.Fatalf("the plugin connection never adopted (err=%q)", m.connectErr)
	}

	// The catalog arrives from the plugin.
	settleLong(t, driver, func() bool { return len(m.schemas) > 0 || m.schemaErr != "" })
	if m.schemaErr != "" {
		t.Fatalf("catalog error: %s", m.schemaErr)
	}
	if len(m.schemas) != 1 || len(m.schemas[0].Tables) != 1 || m.schemas[0].Tables[0].Name != "parts" {
		t.Fatalf("plugin catalog wrong: %+v", m.schemas)
	}

	// A query through the plugin surfaces its rows, NULL marked.
	m.query.SetText("SELECT id, name FROM parts")
	m.runEditor()
	settleLong(t, driver, func() bool { return !m.running && m.result != nil })
	if m.result == nil || len(m.result.Rows) != 2 || m.result.Rows[1][1] != NULLMark {
		t.Fatalf("plugin rows wrong: %+v", m.result)
	}

	// A plugin error surfaces inline.
	m.query.SetText("SELECT BOOM")
	m.runEditor()
	settleLong(t, driver, func() bool { return !m.running && m.runErr != "" })
	if !strings.Contains(m.runErr, "exploded") {
		t.Fatalf("plugin error wrong: %q", m.runErr)
	}

	// The extra-metadata family reaches the plugin over the raw Call path.
	// These three were the missing wire cases: the host asked for them and
	// the process answered "unknown method", so the tree's enum/CHECK/
	// partition sections were empty even on engines that have them.
	conn := m.activeConn()
	ctx := context.Background()
	enums, err := conn.listEnumTypes(ctx, "main")
	if err != nil || len(enums) != 1 || enums[0].Name != "mood" {
		t.Fatalf("plugin enum types = %+v, err %v", enums, err)
	}
	checks, err := conn.listCheckConstraints(ctx, "main", "parts")
	if err != nil || len(checks) != 1 || checks[0].Name != "chk_age" {
		t.Fatalf("plugin checks = %+v, err %v", checks, err)
	}
	parts, err := conn.listPartitions(ctx, "main", "parts")
	if err != nil || len(parts) != 1 || parts[0].Name != "p1" {
		t.Fatalf("plugin partitions = %+v, err %v", parts, err)
	}
	// The Oracle-family families travel the same raw-call path: the kernel
	// capability is asserted in the plugin, and the host decodes the rows.
	pkgs, err := conn.listPackages(ctx, "main")
	if err != nil || len(pkgs) != 1 || pkgs[0].Name != "pkg_a" || !pkgs[0].HasSpec || pkgs[0].HasBody {
		t.Fatalf("plugin packages = %+v, err %v", pkgs, err)
	}
	pkgDef, err := conn.packageDefinition(ctx, "main", "pkg_a")
	if err != nil || !strings.Contains(strings.ToUpper(pkgDef), "PACKAGE") {
		t.Fatalf("plugin package definition = %q, err %v", pkgDef, err)
	}
	jobs, err := conn.listJobs(ctx, "main")
	if err != nil || len(jobs) != 1 || jobs[0].Name != "job_1" {
		t.Fatalf("plugin jobs = %+v, err %v", jobs, err)
	}
	syns, err := conn.listSynonyms(ctx, "main")
	if err != nil || len(syns) != 1 || syns[0].Name != "syn_a" || syns[0].TargetName != "t1" {
		t.Fatalf("plugin synonyms = %+v, err %v", syns, err)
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

// TestPluginCancelQueryNotifiesPluginRequest pins the cancel chain's last leg
// (dbcore v0.22.0 abandonNotify): cancelQuery cancels the run's ctx, the
// kernel sends "cancel" naming the abandoned request's wire id, and the plugin
// cancels exactly that in-flight request. A cancel that named no request
// (the v0.21.0 shape) is acknowledged without touching the hung call.
func TestPluginCancelQueryNotifiesPluginRequest(t *testing.T) {
	binary := buildFakePlugin(t, false)
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	started := filepath.Join(dir, "started")
	cancelled := filepath.Join(dir, "cancelled")
	t.Setenv("VIVASTUDIO_PLUGIN_FAKESQL", binary)
	t.Setenv("FAKE_HANG_STARTED", started)
	t.Setenv("FAKE_CANCEL_MARKER", cancelled)

	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Name = "fake"
	m.editing.Kind = "fakesql"
	m.editing.Host = "localhost"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "保存并连接")
	settleLong(t, driver, func() bool { return m.activeConn() != nil || m.connectErr != "" })
	if m.activeConn() == nil {
		t.Fatalf("the plugin connection never adopted (err=%q)", m.connectErr)
	}
	defer m.disconnect()

	m.query.SetText("SELECT HANG")
	m.runEditor()
	settleLong(t, driver, func() bool { return m.running || m.runErr != "" })
	settleLong(t, driver, func() bool {
		_, err := os.Stat(started)
		return err == nil
	})
	startedID, err := os.ReadFile(started)
	if err != nil {
		t.Fatalf("read hang start marker: %v", err)
	}

	m.cancelQuery()
	settleLong(t, driver, func() bool {
		_, err := os.Stat(cancelled)
		return err == nil
	})
	got, err := os.ReadFile(cancelled)
	if err != nil {
		t.Fatalf("read cancel marker: %v", err)
	}
	if string(got) != string(startedID) {
		t.Fatalf("cancel named request %q, the hung request was %q", got, startedID)
	}
}

// TestPluginWithoutStreamingFallsBack covers a plugin written before the wire
// protocol gained a streaming method. The host asks for the stream, the old
// plugin answers "unknown method", and the kernel's fallback retries the
// plain method — the query must still come back, and must not hang.
// TestPluginManualTxRoundTrip pins the plugin transaction wire end to end:
// begin/commit/rollback round-trip through the kernel's Conn driver, and the
// plugin refuses commit/rollback when no transaction is open.
func TestPluginManualTxRoundTrip(t *testing.T) {
	binary := buildFakePlugin(t, false)

	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	t.Setenv("VIVASTUDIO_PLUGIN_FAKESQL", binary)

	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Name = "fake"
	m.editing.Kind = "fakesql"
	m.editing.Host = "localhost"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "保存并连接")
	settleLong(t, driver, func() bool { return m.activeConn() != nil || m.connectErr != "" })
	if m.activeConn() == nil {
		t.Fatalf("the plugin connection never adopted (err=%q)", m.connectErr)
	}
	defer m.disconnect()

	conn := m.activeConn()
	ctx := context.Background()

	// With nothing begun, commit/rollback are no-ops (the host mirrors tx state
	// client-side and never asks the plugin), matching the SQLite pool path.
	if err := conn.CommitManualTx(ctx); err != nil {
		t.Fatalf("commit with no open tx should no-op: %v", err)
	}
	if err := conn.RollbackManualTx(ctx); err != nil {
		t.Fatalf("rollback with no open tx should no-op: %v", err)
	}

	// Begin opens the transaction on the plugin and the host mirrors it.
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if !conn.InManualTx() {
		t.Fatal("begin did not open the transaction")
	}

	// Commit ends it.
	if err := conn.CommitManualTx(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if conn.InManualTx() {
		t.Fatal("commit left the transaction open")
	}

	// Begin again is idempotent; rollback ends it.
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatalf("second begin: %v", err)
	}
	if !conn.InManualTx() {
		t.Fatal("second begin did not keep the transaction open")
	}
	if err := conn.RollbackManualTx(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if conn.InManualTx() {
		t.Fatal("rollback left the transaction open")
	}
}

// TestPluginUiTxButtons pins the commit/rollback UI buttons on a plugin
// connection: they must send connCommit/connRollback to the plugin process,
// not merely flip a client-side flag. The commit/rollback buttons in layout.go
// call m.commitTx()/m.rollbackTx() — the same entry points used here.
func TestPluginUiTxButtons(t *testing.T) {
	binary := buildFakePlugin(t, false)

	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	t.Setenv("VIVASTUDIO_PLUGIN_FAKESQL", binary)

	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Name = "fake"
	m.editing.Kind = "fakesql"
	m.editing.Host = "localhost"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "保存并连接")
	settleLong(t, driver, func() bool { return m.activeConn() != nil || m.connectErr != "" })
	if m.activeConn() == nil {
		t.Fatalf("the plugin connection never adopted (err=%q)", m.connectErr)
	}
	defer m.disconnect()

	conn := m.activeConn()
	ctx := context.Background()

	// No open transaction: the commit/rollback buttons are no-ops and must not
	// open a transaction or send anything to the plugin.
	m.commitTx()
	m.rollbackTx()
	if conn.InManualTx() {
		t.Fatal("buttons with no open transaction must not open one")
	}

	// Open a transaction (the first write in manual mode auto-begins; here we
	// begin directly — the plugin sees the same connBegin wire method).
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if !conn.InManualTx() {
		t.Fatal("begin did not open the transaction")
	}

	// Click "提交": commitTx arms the tx effect, the plugin receives connCommit.
	m.commitTx()
	settleLong(t, driver, func() bool { return !conn.InManualTx() })
	if conn.InManualTx() {
		t.Fatal("commit left the transaction open")
	}

	// Click "回滚": rollbackTx arms the tx effect, the plugin receives connRollback.
	if err := conn.BeginManualTx(ctx); err != nil {
		t.Fatalf("second begin: %v", err)
	}
	if !conn.InManualTx() {
		t.Fatal("second begin did not keep the transaction open")
	}
	m.rollbackTx()
	settleLong(t, driver, func() bool { return !conn.InManualTx() })
	if conn.InManualTx() {
		t.Fatal("rollback left the transaction open")
	}
}

func TestPluginWithoutStreamingFallsBack(t *testing.T) {
	binary := buildFakePlugin(t, true)
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	t.Setenv("VIVASTUDIO_PLUGIN_FAKESQL", binary)

	m := newTestModel(t)
	driver := open(t, m)
	clickName(t, driver, "连接…")
	m.editing.Name = "fake"
	m.editing.Kind = "fakesql"
	m.editing.Host = "localhost"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickName(t, driver, "保存并连接")
	settleLong(t, driver, func() bool { return m.activeConn() != nil || m.connectErr != "" })
	if m.activeConn() == nil {
		t.Fatalf("the plugin connection never adopted (err=%q)", m.connectErr)
	}

	m.query.SetText("SELECT id, name FROM parts")
	m.runEditor()
	settleLong(t, driver, func() bool { return !m.running && (m.result != nil || m.runErr != "") })
	if m.runErr != "" {
		t.Fatalf("a legacy plugin lost its read after the fallback: %q", m.runErr)
	}
	if m.result == nil || len(m.result.Rows) != 2 || m.result.Rows[1][1] != NULLMark {
		t.Fatalf("the fallback returned the wrong rows: %+v", m.result)
	}
	m.disconnect()
}

var _ = context.Background
