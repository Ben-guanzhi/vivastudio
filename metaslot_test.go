package main

// metaslot_test.go — Stage 3 gate for the host-side metadata slot contract.
// The real wire path is exercised by TestBundledPluginMetadataSlotContract;
// here we verify the builtin path, caching, and explicit error propagation.

import (
	"context"
	"errors"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func TestMetaSQLBuiltinUsesPrimaryDriver(t *testing.T) {
	drv, err := dbcore.Open(context.Background(), dbcore.ConnSpec{Kind: dbcore.KindSQLite, File: ":memory:"}, dbcore.DefaultPoolConfig())
	if err != nil {
		t.Fatal(err)
	}
	c := &dbConn{Driver: drv}
	defer c.Close()
	sqlD, err := c.metaSQL(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlD.Execute(context.Background(), "CREATE TABLE t (id INT)"); err != nil {
		t.Fatal(err)
	}
	view, err := c.metaExecute(context.Background(), "SELECT count(*) AS n FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Rows) != 1 || view.Rows[0][0] != "0" {
		t.Fatalf("unexpected metaExecute result: %+v", view)
	}
	cid, err := c.metaCallID(context.Background())
	if err != nil || cid != "" {
		t.Fatalf("metaCallID = %q, %v; want empty for builtin", cid, err)
	}
}

func TestMetaSlotCachesOpenError(t *testing.T) {
	// A dbConn with a pluginHost but no live plugin must report the slot
	// error explicitly (not silently fall back to the primary connID) and
	// must not re-open on every call.
	c := &dbConn{pluginHost: &plugindriver.ConnDriver{}, pluginID: "p1"}
	c.meta.err = errors.New("slot unavailable")
	if _, err := c.metaCallID(context.Background()); err == nil || err.Error() != "slot unavailable" {
		t.Fatalf("metaCallID = %v, want cached error", err)
	}
	if _, err := c.metaSQL(context.Background()); err == nil || err.Error() != "slot unavailable" {
		t.Fatalf("metaSQL = %v, want cached error", err)
	}
}
