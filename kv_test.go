package main

// kv_test.go — the Redis keyspace browser against a stub KV driver: the scan
// page path (enriched preferred), bounded value reads, the admin operations'
// arming, and the pane's cursor back-stack.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// kvStubDriver is a canned KV driver: fixed keys, fixed bounded values, and
// recorded admin calls.
type kvStubDriver struct {
	keys    []dbcore.RedisKeyEntry
	values  map[string]dbcore.BoundedRedisValue
	deleted []string
	renamed [][2]string
	ttls    map[string]int64

	// element-level capability recording
	sets    []dbcore.RedisElement
	elems   []dbcore.RedisElement
	appends []dbcore.RedisRow

	// raw command console recording
	cmds [][]string
}

func (d *kvStubDriver) Kind() dbcore.DatabaseKind           { return dbcore.KindRedis }
func (d *kvStubDriver) Ping(context.Context) error          { return nil }
func (d *kvStubDriver) Close() error                        { return nil }
func (d *kvStubDriver) AsSQL() (dbcore.SQLDriver, bool)     { return nil, false }
func (d *kvStubDriver) AsKV() (dbcore.KVDriver, bool)       { return d, true }
func (d *kvStubDriver) SelectDB(context.Context, int) error { return nil }
func (d *kvStubDriver) ScanKeys(context.Context, uint64, string, int) (*dbcore.RedisScanPage, error) {
	return &dbcore.RedisScanPage{}, nil
}
func (d *kvStubDriver) ScanKeysEnriched(context.Context, uint64, string, int) (*dbcore.EnrichedScanPage, error) {
	return &dbcore.EnrichedScanPage{Cursor: 0, Keys: d.keys}, nil
}
func (d *kvStubDriver) KeyType(_ context.Context, _ string) (dbcore.RedisKeyType, error) {
	return dbcore.RedisStr, nil
}
func (d *kvStubDriver) GetValue(_ context.Context, key string) (dbcore.RedisValue, error) {
	return d.values[key].Value, nil
}
func (d *kvStubDriver) GetValueBounded(_ context.Context, key string, _ dbcore.RedisValueLimit) (dbcore.BoundedRedisValue, error) {
	return d.values[key], nil
}
func (d *kvStubDriver) SetValue(context.Context, string, dbcore.RedisValue) error { return nil }
func (d *kvStubDriver) ExecCommand(_ context.Context, args []string) (dbcore.RedisReply, error) {
	d.cmds = append(d.cmds, args)
	return dbcore.RedisReply{Raw: "OK " + strings.Join(args, " ")}, nil
}
func (d *kvStubDriver) KeyMeta(context.Context, string) (dbcore.KeyMeta, error) {
	return dbcore.KeyMeta{}, nil
}
func (d *kvStubDriver) DeleteKeys(_ context.Context, keys ...string) error {
	d.deleted = append(d.deleted, keys...)
	return nil
}
func (d *kvStubDriver) RenameKey(_ context.Context, oldKey, newKey string) error {
	d.renamed = append(d.renamed, [2]string{oldKey, newKey})
	return nil
}
func (d *kvStubDriver) SetTTL(_ context.Context, key string, ttl time.Duration) error {
	d.ttls[key] = int64(ttl / time.Second)
	return nil
}
func (d *kvStubDriver) SetElement(_ context.Context, elem dbcore.RedisElement) error {
	d.sets = append(d.sets, elem)
	return nil
}
func (d *kvStubDriver) DeleteElement(_ context.Context, elem dbcore.RedisElement) error {
	d.elems = append(d.elems, elem)
	return nil
}
func (d *kvStubDriver) AppendRow(_ context.Context, row dbcore.RedisRow) (string, error) {
	d.appends = append(d.appends, row)
	return row.Member, nil
}

func kvTestModel(t *testing.T) (*model, *kvStubDriver) {
	t.Helper()
	m := newTestModel(t)
	drv := &kvStubDriver{
		keys: []dbcore.RedisKeyEntry{
			{Key: "user:1", Kind: dbcore.RedisHash},
			{Key: "queue", Kind: dbcore.RedisList},
		},
		values: map[string]dbcore.BoundedRedisValue{
			"user:1": {Value: dbcore.RedisValue{Type: dbcore.RedisHash, Hash: map[string]string{"name": "ann"}}},
			"queue":  {Value: dbcore.RedisValue{Type: dbcore.RedisList, Items: []string{"j1", "j2"}}, Total: 2},
		},
		ttls: map[string]int64{},
	}
	conn := &dbConn{Profile: connProfile{Name: "kv", Kind: builtInKVKind}, Driver: drv}
	conn.resetScope()
	m.conns[conn.Profile.Name] = conn
	m.activeKey = conn.Profile.Name
	return m, drv
}

func TestRedisEngineRegistration(t *testing.T) {
	kind, ok := dbcoreKind("redis")
	if !ok || kind != dbcore.KindRedis {
		t.Fatalf("dbcoreKind(redis) = %q %v", kind, ok)
	}
	if engineLabel("redis") != "Redis" || !isBuiltInKind("redis") {
		t.Fatalf("label=%q builtin=%v", engineLabel("redis"), isBuiltInKind("redis"))
	}
	found := false
	for _, k := range engineChoices() {
		if k == "redis" {
			found = true
		}
	}
	if !found {
		t.Fatal("redis missing from engineChoices")
	}
}

func TestKVScanPagePrefersEnriched(t *testing.T) {
	m, drv := kvTestModel(t)
	page, err := m.activeConn().kvScanPage(context.Background(), "*", 0, 100)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(page.Keys) != 2 || page.Keys[0].Key != "user:1" || page.Keys[0].Kind != dbcore.RedisHash {
		t.Fatalf("page = %+v", page)
	}
	_ = drv
}

func TestKVValueReadBounded(t *testing.T) {
	m, _ := kvTestModel(t)
	v, err := m.activeConn().kvValue(context.Background(), "queue", dbcore.RedisValueLimit{})
	if err != nil {
		t.Fatalf("value: %v", err)
	}
	if v.Value.Type != dbcore.RedisList || len(v.Value.Items) != 2 {
		t.Fatalf("value = %+v", v)
	}
}

func TestKVAdminOpsRecorded(t *testing.T) {
	m, drv := kvTestModel(t)
	ctx := context.Background()
	ka, err := m.activeConn().kvAdmin(ctx)
	if err != nil {
		t.Fatalf("admin: %v", err)
	}
	if err := ka.DeleteKeys(ctx, "user:1"); err != nil || len(drv.deleted) != 1 || drv.deleted[0] != "user:1" {
		t.Fatalf("delete: err=%v deleted=%v", err, drv.deleted)
	}
	if err := ka.RenameKey(ctx, "queue", "jobs"); err != nil || drv.renamed[0] != [2]string{"queue", "jobs"} {
		t.Fatalf("rename: err=%v renamed=%v", err, drv.renamed)
	}
	if err := ka.SetTTL(ctx, "queue", 3600*time.Second); err != nil || drv.ttls["queue"] != 3600 {
		t.Fatalf("ttl: err=%v ttls=%v", err, drv.ttls)
	}
	// Non-KV connections refuse the admin surface with a clear error.
	sqlConn := &dbConn{Profile: connProfile{Name: "sql", Kind: builtInKind}, Driver: &stubDriver{kind: dbcore.KindSQLite}}
	if _, err := sqlConn.kvAdmin(ctx); err == nil {
		t.Fatal("a SQL connection should refuse kvAdmin")
	}
}

func TestKVPaneStateMachine(t *testing.T) {
	m, _ := kvTestModel(t)

	// A scan arms the effect and pushes cursors on forward navigation.
	m.startKVScan(0, false)
	if !m.kvLoading || m.kvScanKey.conn == nil || m.kvScanKey.pattern != "*" {
		t.Fatalf("scan not armed: loading=%v key=%+v", m.kvLoading, m.kvScanKey)
	}
	m.kvLoading = false // simulate the effect landing
	m.kvNextCursor = 7
	m.startKVScan(7, true)
	if len(m.kvPrevCursor) != 1 || m.kvPrevCursor[0] != 0 {
		t.Fatalf("back stack = %v", m.kvPrevCursor)
	}

	// The value read arms with the selected key.
	m.kvLoading = false
	m.kvSelectKey("user:1")
	if m.kvSel != "user:1" || !m.kvValueLoading || m.kvValueKey.key != "user:1" {
		t.Fatalf("value read not armed: sel=%q loading=%v key=%+v", m.kvSel, m.kvValueLoading, m.kvValueKey)
	}

	// The admin ops arm through their dialogs.
	m.kvValueLoading = false
	m.kvRenameText = "user:2"
	m.submitKVRename()
	if m.kvRenameOpen || m.kvAdminKey.op != "rename" || m.kvAdminKey.arg != "user:2" {
		t.Fatalf("rename: open=%v key=%+v", m.kvRenameOpen, m.kvAdminKey)
	}
	m.kvTTLText = "3600"
	m.submitKVTTL()
	if m.kvTTLOpen || m.kvAdminKey.op != "ttl" || m.kvAdminKey.arg != "3600" {
		t.Fatalf("ttl: open=%v key=%+v", m.kvTTLOpen, m.kvAdminKey)
	}

	// A back step pops the stack and re-arms from the stored cursor.
	m.kvLoading = false
	m.kvPrevPage()
	if m.kvScanKey.cursor != 0 || len(m.kvPrevCursor) != 0 {
		t.Fatalf("prev page: cursor=%d stack=%v", m.kvScanKey.cursor, m.kvPrevCursor)
	}
}

// TestKVElementCapabilities checks the capability accessors: the stub answers
// all three element surfaces, a plain SQL connection refuses them.
func TestKVElementCapabilities(t *testing.T) {
	m, _ := kvTestModel(t)
	conn := m.activeConn()
	ctx := context.Background()
	if _, err := conn.kvElementWriter(ctx); err != nil {
		t.Fatalf("writer: %v", err)
	}
	if _, err := conn.kvElementDeleter(ctx); err != nil {
		t.Fatalf("deleter: %v", err)
	}
	if _, err := conn.kvRowAppender(ctx); err != nil {
		t.Fatalf("appender: %v", err)
	}
	// A SQL-only connection has no KV surface at all.
	sqlConn := &dbConn{Profile: connProfile{Name: "sql", Kind: builtInKind}, Driver: &stubDriver{kind: dbcore.KindSQLite}}
	if _, err := sqlConn.kvElementWriter(ctx); err == nil {
		t.Fatal("a SQL connection should refuse kvElementWriter")
	}
}

// TestKVElementDispatch walks the element-edit state machine end to end: edit,
// add (per key type), and two-step delete, recording each against the stub.
func TestKVElementDispatch(t *testing.T) {
	m, drv := kvTestModel(t)
	conn := m.activeConn()
	m.kvSel = "user:1"
	m.kvSelKind = dbcore.RedisHash

	// Edit a hash field: the dialog pre-seeds the current value and the
	// submit arms a "set" with identity "field".
	m.openKVElementEdit("field", "name", "ann")
	if !m.kvElemOpen || m.kvElemOp != "edit" || m.kvElemValue != "ann" {
		t.Fatalf("edit dialog not seeded: open=%v op=%q value=%q", m.kvElemOpen, m.kvElemOp, m.kvElemValue)
	}
	m.kvElemValue = "bob"
	m.submitKVElement()
	if m.kvElemOpen || m.kvElemKey.op != "set" || m.kvElemKey.identity != "field" || m.kvElemKey.id != "name" || m.kvElemKey.value != "bob" {
		t.Fatalf("edit not armed: open=%v key=%+v", m.kvElemOpen, m.kvElemKey)
	}

	// Run the armed effect against the live stub and confirm the write.
	m.kvElemApplying = false
	ctx := context.Background()
	ew, _ := conn.kvElementWriter(ctx)
	_ = ew.SetElement(ctx, dbcore.RedisElement{Key: m.kvElemKey.key, Identity: m.kvElemKey.identity, ID: m.kvElemKey.id, Column: m.kvElemKey.column, Value: m.kvElemKey.value})
	if len(drv.sets) != 1 || drv.sets[0].ID != "name" || drv.sets[0].Value != "bob" {
		t.Fatalf("set not recorded: %+v", drv.sets)
	}

	// Add a hash field: add mode keeps the identity editable.
	m.kvElemApplying = false
	m.openKVElementAdd()
	if m.kvElemOp != "add" || !m.kvElemOpen {
		t.Fatalf("add dialog not opened")
	}
	m.kvElemID = "age"
	m.kvElemValue = "33"
	m.submitKVElementAdd()
	if m.kvElemKey.op != "set" || m.kvElemKey.identity != "field" || m.kvElemKey.id != "age" {
		t.Fatalf("hash add not armed: key=%+v", m.kvElemKey)
	}

	// Add a set member: routed to AppendRow with the set kind.
	m.kvElemApplying = false
	m.kvSel = "tags"
	m.kvSelKind = dbcore.RedisSet
	m.openKVElementAdd()
	m.kvElemID = "go"
	m.submitKVElementAdd()
	if m.kvElemKey.op != "append" || m.kvElemKey.rowKind != "set" || m.kvElemKey.id != "go" {
		t.Fatalf("set add not armed: key=%+v", m.kvElemKey)
	}

	// Add a stream entry: fields parse into name=value pairs.
	m.kvElemApplying = false
	m.kvSel = "events"
	m.kvSelKind = dbcore.RedisStream
	m.openKVElementAdd()
	m.kvElemID = "*"
	m.kvElemFields = "type=login, ok=true"
	m.submitKVElementAdd()
	if m.kvElemKey.op != "append" || m.kvElemKey.rowKind != "stream" || m.kvElemKey.fields != "type=login, ok=true" {
		t.Fatalf("stream add not armed: key=%+v", m.kvElemKey)
	}
	fields := parseStreamFields(m.kvElemKey.fields)
	if len(fields) != 2 || fields[0] != (dbcore.RedisField{Name: "type", Value: "login"}) || fields[1] != (dbcore.RedisField{Name: "ok", Value: "true"}) {
		t.Fatalf("stream fields parsed = %+v", fields)
	}

	// Two-step delete: arm only on the confirm click.
	m.kvElemApplying = false
	m.kvSel = "user:1"
	m.kvSelKind = dbcore.RedisHash
	m.kvElemDeletePending = "field\x00name"
	m.armKVElementDelete("field", "name")
	if m.kvElemDeletePending != "" || m.kvElemKey.op != "delete" || m.kvElemKey.identity != "field" || m.kvElemKey.id != "name" {
		t.Fatalf("delete not armed: pending=%q key=%+v", m.kvElemDeletePending, m.kvElemKey)
	}

	// Run the delete and the appends against the stub to confirm recording.
	ed, _ := conn.kvElementDeleter(ctx)
	_ = ed.DeleteElement(ctx, dbcore.RedisElement{Key: m.kvElemKey.key, Identity: m.kvElemKey.identity, ID: m.kvElemKey.id})
	if len(drv.elems) != 1 || drv.elems[0].ID != "name" {
		t.Fatalf("delete not recorded: %+v", drv.elems)
	}
	ra, _ := conn.kvRowAppender(ctx)
	if _, err := ra.AppendRow(ctx, dbcore.RedisRow{Key: "tags", Kind: dbcore.RedisSet, Member: "go"}); err != nil {
		t.Fatalf("append set: %v", err)
	}
	if _, err := ra.AppendRow(ctx, dbcore.RedisRow{Key: "events", Kind: dbcore.RedisStream, ID: "*", Fields: fields}); err != nil {
		t.Fatalf("append stream: %v", err)
	}
	if len(drv.appends) != 2 || drv.appends[0].Member != "go" || drv.appends[1].Kind != dbcore.RedisStream {
		t.Fatalf("appends recorded = %+v", drv.appends)
	}
}

// TestTokenizeCommand checks the console's quote-aware splitting: quoted runs
// stay one arg, whitespace separates, quotes are stripped.
func TestTokenizeCommand(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"GET key", []string{"GET", "key"}},
		{"SET name ann", []string{"SET", "name", "ann"}},
		{`SET name "ann lee"`, []string{"SET", "name", "ann lee"}},
		{`HSET user:1 "full name" ann`, []string{"HSET", "user:1", "full name", "ann"}},
		{`  PING  `, []string{"PING"}},
		{`SET v 'x y'`, []string{"SET", "v", "x y"}},
		{`SET v "unterminated`, []string{"SET", "v", "unterminated"}},
	}
	for _, c := range cases {
		got := tokenizeCommand(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("tokenize(%q) = %v, want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("tokenize(%q) = %v, want %v", c.in, got, c.want)
			}
		}
	}
}

// TestKVCommandConsole checks the console's arming and its execution path: the
// command runs through the driver's raw command surface and the reply lands.
func TestKVCommandConsole(t *testing.T) {
	m, drv := kvTestModel(t)

	// An empty command is ignored (no effect armed).
	m.kvCmdInput = "   "
	m.submitKVCommand()
	if m.kvCmdRunning || m.kvCmdKey.gen != 0 {
		t.Fatalf("empty command armed: running=%v key=%+v", m.kvCmdRunning, m.kvCmdKey)
	}

	// A real command arms the effect.
	m.kvCmdInput = `GET user:1`
	m.submitKVCommand()
	if !m.kvCmdRunning || m.kvCmdKey.cmd != "GET user:1" || m.kvCmdKey.conn == nil {
		t.Fatalf("command not armed: running=%v key=%+v", m.kvCmdRunning, m.kvCmdKey)
	}

	// Run it against the stub: the args are tokenized and forwarded.
	kv, ok := m.activeConn().Driver.AsKV()
	if !ok {
		t.Fatal("stub should expose the KV surface")
	}
	reply, err := kv.ExecCommand(context.Background(), tokenizeCommand(m.kvCmdKey.cmd))
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if reply.Raw != "OK GET user:1" {
		t.Fatalf("reply = %q", reply.Raw)
	}
	if len(drv.cmds) != 1 || len(drv.cmds[0]) != 2 || drv.cmds[0][0] != "GET" {
		t.Fatalf("recorded commands = %v", drv.cmds)
	}

	// A SQL-only connection cannot run console commands.
	sqlModel := newTestModel(t)
	sqlConn := &dbConn{Profile: connProfile{Name: "sql", Kind: builtInKind}, Driver: &stubDriver{kind: dbcore.KindSQLite}}
	sqlModel.conns[sqlConn.Profile.Name] = sqlConn
	sqlModel.activeKey = sqlConn.Profile.Name
	sqlModel.kvCmdInput = "PING"
	sqlModel.submitKVCommand()
	if !sqlModel.kvCmdRunning {
		t.Fatal("the console should still arm; the driver answers the error")
	}
	skv, ok := sqlConn.Driver.AsKV()
	if ok {
		t.Fatal("a SQL driver must not expose the KV surface")
	}
	_ = skv
}
