package main

// mongo_live_test.go — the host's side of MongoDB: the plugin process, the
// engine table, and the catalog the navigator shows.
//
// Skipped unless VIVASTUDIO_PLUGIN_MONGO points at the plugin binary. The
// server is the WSL container:
//
//	wsl docker start viva-mongo
//	$env:VIVASTUDIO_PLUGIN_MONGO = "cmd\viva-sqlplugin\viva-sqlplugin.exe;mongo"
//	go test -run TestMongoLive -v
//
// The Windows host reaches the WSL-forwarded port only for short-lived
// connections, and MongoDB's handshake is a long-lived one, so the server's
// address comes from MONGO_HOST when the default loopback does not answer.

import (
	"context"
	"os"
	"testing"
	"time"
)

// mongoLiveURL is the server the live test talks to.
func mongoLiveURL() string {
	if u := os.Getenv("MONGO_HOST"); u != "" {
		return u
	}
	return "127.0.0.1:27017"
}

// TestMongoLiveThroughThePlugin reads the catalog through the plugin process:
// the engine is registered, the connection opens, and the collections of a
// database arrive.
func TestMongoLiveThroughThePlugin(t *testing.T) {
	if os.Getenv("VIVASTUDIO_PLUGIN_MONGO") == "" {
		t.Skip("set VIVASTUDIO_PLUGIN_MONGO to run the MongoDB live test")
	}
	plugins.loadWith(nil)
	if _, ok := pluginFor("mongo"); !ok {
		t.Fatal("the mongo engine is not registered")
	}
	host, port := splitHostPort(t, mongoLiveURL())
	profile := connProfile{
		Name: "mongo-live", Kind: "mongo", Host: host, Port: port,
		User: "", Database: "novelgen",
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
	var found, chapters bool
	for _, s := range schemas {
		if s.Name != "novelgen" {
			continue
		}
		found = true
		for _, tb := range s.Tables {
			if tb.Name == "chapters" {
				chapters = true
			}
		}
	}
	if !found {
		t.Fatalf("the novelgen database is missing from %+v", schemas)
	}
	if !chapters {
		t.Fatal("the chapters collection is missing from the catalog")
	}
}

// splitHostPort splits an "host:port" address for the connection profile.
func splitHostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			port := 0
			for _, c := range addr[i+1:] {
				if c < '0' || c > '9' {
					t.Fatalf("bad address %q", addr)
				}
				port = port*10 + int(c-'0')
			}
			return addr[:i], port
		}
	}
	t.Fatalf("bad address %q", addr)
	return "", 0
}
