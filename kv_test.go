package main

// kv_test.go — the Redis keyspace browser against a stub KV driver: the scan
// page path (enriched preferred), bounded value reads, the admin operations'
// arming, and the pane's cursor back-stack.

import (
	"context"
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
}

func (d *kvStubDriver) Kind() dbcore.DatabaseKind      { return dbcore.KindRedis }
func (d *kvStubDriver) Ping(context.Context) error     { return nil }
func (d *kvStubDriver) Close() error                   { return nil }
func (d *kvStubDriver) AsSQL() (dbcore.SQLDriver, bool) { return nil, false }
func (d *kvStubDriver) AsKV() (dbcore.KVDriver, bool)   { return d, true }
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
func (d *kvStubDriver) ExecCommand(context.Context, []string) (dbcore.RedisReply, error) {
	return dbcore.RedisReply{Raw: "OK"}, nil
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
