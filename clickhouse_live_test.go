package main

// clickhouse_live_test.go — the host's side of ClickHouse: the engine table,
// the plugin process, and the catalog the navigator shows.
//
// Skipped unless VIVASTUDIO_PLUGIN_CLICKHOUSE points at the plugin binary and
// a server is reachable:
//
//	wsl docker start ch-probe
//	$env:VIVASTUDIO_PLUGIN_CLICKHOUSE = "cmd\viva-sqlplugin\viva-sqlplugin.exe;clickhouse"
//	$env:CLICKHOUSE_HOST = "127.0.0.1:9000"
//	go test -run TestClickHouseLive -v

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestClickHouseLiveThroughThePlugin reads the catalog through the plugin
// process: the engine is registered, the connection opens, and the databases
// arrive.
//
// Known environment limit: the Windows host reaches the WSL-forwarded port
// only for the HTTP port — the native port (9000) answers a handshake packet
// the driver rejects ("unexpected packet [72]", the H of HTTP/1.1). The
// driver itself is verified against a real server inside WSL
// (dbcore/clickhouse_live_test.go), so this test is for a host that can
// reach a native port directly (a native install, or a forwarded SSH tunnel).
func TestClickHouseLiveThroughThePlugin(t *testing.T) {
	if os.Getenv("VIVASTUDIO_PLUGIN_CLICKHOUSE") == "" {
		t.Skip("set VIVASTUDIO_PLUGIN_CLICKHOUSE to run the ClickHouse live test")
	}
	plugins.loadWith(nil)
	if _, ok := pluginFor("clickhouse"); !ok {
		t.Fatal("the clickhouse engine is not registered")
	}
	addr := os.Getenv("CLICKHOUSE_HOST")
	if addr == "" {
		addr = "127.0.0.1:9000"
	}
	host, port := splitHostPort(t, addr)
	profile := connProfile{
		Name: "ch-live", Kind: "clickhouse", Host: host, Port: port,
		User: "default", Database: "default",
	}
	conn, err := openConnection(context.Background(), profile, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	schemas, err := conn.listSchemas(ctx)
	if err != nil {
		t.Fatalf("schemas: %v", err)
	}
	if len(schemas) == 0 {
		t.Fatal("the server listed no databases")
	}
	var found bool
	for _, s := range schemas {
		if s.Name == "default" || s.Name == "system" {
			found = true
		}
	}
	if !found {
		t.Fatalf("neither default nor system is in %+v", schemas)
	}
	// A query through the plugin proves the SQL surface too.
	res, err := conn.execOne(ctx, "SELECT 1 AS one")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("SELECT 1 returned %d rows", len(res.Rows))
	}
}
