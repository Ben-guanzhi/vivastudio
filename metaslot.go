package main

// metaslot.go — Stage 3 host side of the query/metadata split.
//
// RSQL uses separate query (<=8) and metadata (<=4) pools; PostgreSQL gives
// each backend its own process; SQLite's WAL shows how one long reader can
// starve checkpoint/background work. In VivaStudio every plugin connection
// already has a bounded dbcore pool, but all host requests used one connID,
// so a long user query and a catalog refresh shared the same server session.
//
// A metaSlot opens a second independent wire driver ("<primary>:meta")
// through viva.openSlot and exposes its SQLDriver through a small adapter.
// It is used ONLY for non-transactional, read-only metadata/background work;
// user statements, writes and manual transactions stay on the primary
// connID. A catalog-version change retires the slot through viva.closeSlot;
// dbConn.Close closes the slot and the primary via closeConn (never the
// process-wide "close"), so defect 6 cannot recur.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

const (
	methodOpenSlot  = "viva.openSlot"
	methodCloseSlot = "viva.closeSlot"
	slotSuffix      = ":meta"
)

// metaSlot wraps the plugin's second driver as a dbcore.SQLDriver. It
// forwards all read/catalog methods to the slot's own driver so a long user
// query on the primary connID cannot block catalog expansion.
// There is intentionally no Begin/ExecuteIn (no manual transactions).
type metaSlot struct {
	connID string
	sqlD   dbcore.SQLDriver
}

func openMetaSlot(ctx context.Context, host *plugindriver.ConnDriver, primaryID, catalogVersion string) (*metaSlot, error) {
	var res plugindriver.OpenResult
	params := map[string]string{"connId": primaryID, "catalogVersion": catalogVersion}
	if err := host.Call(ctx, methodOpenSlot, params, &res); err != nil {
		return nil, err
	}
	bound := host.Bind(res.ConnID, "")
	sqlD, ok := bound.AsSQL()
	if !ok {
		return nil, errors.New("metadata slot has no SQL capability")
	}
	return &metaSlot{connID: res.ConnID, sqlD: sqlD}, nil
}

func (s *metaSlot) Kind() dbcore.DatabaseKind       { return s.sqlD.Kind() }
func (s *metaSlot) Ping(ctx context.Context) error  { return s.sqlD.Ping(ctx) }
func (s *metaSlot) Close() error                    { return nil }
func (s *metaSlot) AsSQL() (dbcore.SQLDriver, bool) { return s, true }
func (s *metaSlot) AsKV() (dbcore.KVDriver, bool)   { return s.sqlD.AsKV() }

func (s *metaSlot) ListSchemas(ctx context.Context) ([]dbcore.SchemaInfo, error) {
	return s.sqlD.ListSchemas(ctx)
}

func (s *metaSlot) ListTables(ctx context.Context, schema string) ([]dbcore.TableInfo, error) {
	return s.sqlD.ListTables(ctx, schema)
}

func (s *metaSlot) ListColumns(ctx context.Context, schema, table string) ([]dbcore.ColumnInfo, error) {
	return s.sqlD.ListColumns(ctx, schema, table)
}

func (s *metaSlot) CreateTableSQL(ctx context.Context, schema, table string) (string, error) {
	return s.sqlD.CreateTableSQL(ctx, schema, table)
}

func (s *metaSlot) ListIndexes(ctx context.Context, schema, table string) ([]dbcore.IndexInfo, error) {
	return s.sqlD.ListIndexes(ctx, schema, table)
}

func (s *metaSlot) ListForeignKeys(ctx context.Context, schema, table string) ([]dbcore.ForeignKeyInfo, error) {
	return s.sqlD.ListForeignKeys(ctx, schema, table)
}

func (s *metaSlot) BrowseRows(ctx context.Context, schema, table string, req *dbcore.TableRowsRequest) (*dbcore.TableRowsResult, error) {
	return s.sqlD.BrowseRows(ctx, schema, table, req)
}

func (s *metaSlot) BrowseRowsCount(ctx context.Context, schema, table string, req *dbcore.TableRowsRequest) (uint64, error) {
	return s.sqlD.BrowseRowsCount(ctx, schema, table, req)
}

func (s *metaSlot) Execute(ctx context.Context, query string, args ...dbcore.Value) (*dbcore.QueryResult, error) {
	return s.sqlD.Execute(ctx, query, args...)
}

// metaSlotState is the lazily opened slot on a dbConn. The first metadata
// request opens it; failures are cached so a broken slot does not spawn a
// new wire driver on every tree click. A manual transaction on the primary
// never touches this slot.
type metaSlotState struct {
	mu      sync.Mutex
	slot    *metaSlot
	err     error
	version string // the catalog generation the slot was opened with
	// invalid means the host's catalog generation changed: the next metadata
	// request must close this stale slot and open a fresh one.
	invalid bool
}

// setCatalogVersion records the host's current content-derived catalog
// generation. A mismatch with the slot's generation marks the slot stale so
// the next metadata read reopens it; "no version known" leaves the slot alone.
func (c *dbConn) setCatalogVersion(version string) {
	if c.pluginHost == nil || c.pluginID == "" || version == "" {
		return
	}
	c.meta.mu.Lock()
	defer c.meta.mu.Unlock()
	if c.meta.version != version {
		c.meta.version = version
		c.meta.invalid = true
	}
}

// retireMetaSlot drops the stale slot (closing it on the plugin side) so the
// next metadata() call opens a fresh one with the current catalog version.
func (c *dbConn) retireMetaSlot() {
	c.meta.mu.Lock()
	slot := c.meta.slot
	c.meta.slot, c.meta.err, c.meta.invalid = nil, nil, false
	c.meta.mu.Unlock()
	if slot != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.pluginHost.Call(ctx, methodCloseSlot, map[string]string{"connId": slot.connID}, nil)
		cancel()
	}
}

func (c *dbConn) metadata() (*metaSlot, error) {
	if c.pluginHost == nil || c.pluginID == "" {
		return nil, nil // builtin SQLite/Redis: no wire slot needed
	}
	c.meta.mu.Lock()
	defer c.meta.mu.Unlock()
	if c.meta.invalid && c.meta.slot != nil {
		// Close the stale slot outside the lock, then re-open below.
		stale := c.meta.slot
		c.meta.slot, c.meta.err, c.meta.invalid = nil, nil, false
		c.meta.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.pluginHost.Call(ctx, methodCloseSlot, map[string]string{"connId": stale.connID}, nil)
		cancel()
		c.meta.mu.Lock()
	}
	if c.meta.slot != nil || c.meta.err != nil {
		return c.meta.slot, c.meta.err
	}
	ctx, cancel := context.WithTimeout(context.Background(), slotOpenTimeout)
	defer cancel()
	slot, err := openMetaSlot(ctx, c.pluginHost, c.pluginID, c.meta.version)
	if err != nil && isUnknownWireMethod(err) {
		// A third-party/older plugin without viva.openSlot keeps the original
		// single-wire behavior: no slot, no protocol breakage. Banner version
		// equality still requires a paired host/plugin for this repo's binary.
		c.meta.slot, c.meta.err = nil, nil
		return nil, nil
	}
	c.meta.slot, c.meta.err = slot, err
	return slot, err
}
