package main

// trino_live_test.go — the host's side of Trino: the engine table, the plugin
// process, and the catalog the navigator shows.
//
// Skipped unless VIVASTUDIO_PLUGIN_TRINO points at the plugin binary and a
// coordinator is reachable:
//
//	wsl sh zz_trino_keep.sh
//	$env:VIVASTUDIO_PLUGIN_TRINO = "cmd\viva-sqlplugin\viva-sqlplugin.exe;trino"
//	$env:TRINO_HOST = "127.0.0.1:8080"
//	go test -run TestTrinoLive -v

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestTrinoLiveThroughThePlugin reads the catalog through the plugin
// process. Trino speaks HTTP, so the Windows->WSL forward is reliable here
// unlike the native protocols.
func TestTrinoLiveThroughThePlugin(t *testing.T) {
	if os.Getenv("VIVASTUDIO_PLUGIN_TRINO") == "" {
		t.Skip("set VIVASTUDIO_PLUGIN_TRINO to run the Trino live test")
	}
	plugins.loadWith(nil)
	if _, ok := pluginFor("trino"); !ok {
		t.Fatal("the trino engine is not registered")
	}
	addr := os.Getenv("TRINO_HOST")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, port := splitHostPort(t, addr)
	profile := connProfile{
		Name: "trino-live", Kind: "trino", Host: host, Port: port,
		// Trino addresses catalog.schema on the connection. The profile has
		// no schema box, so the schema rides Params — which is exactly why
		// the DSN builder reads it from there too.
		User: "root", Database: "tpch", Params: "schema=tiny",
	}
	conn, err := openConnection(context.Background(), profile, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	schemas, err := conn.listSchemas(ctx)
	if err != nil {
		t.Fatalf("schemas: %v", err)
	}
	var sawTPCH bool
	for _, s := range schemas {
		if s.Name == "tpch" {
			sawTPCH = true
		}
	}
	if !sawTPCH {
		t.Fatalf("the tpch catalog is missing from %+v", schemas)
	}
	// A query proves the SQL surface across the process boundary.
	res, err := conn.execOne(ctx, "SELECT 1 AS one")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("SELECT 1 returned %d rows", len(res.Rows))
	}
}
