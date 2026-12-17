package main

// redis_linked_test.go — Redis is the second built-in engine (CLAUDE.md §2:
// 宿主进程直连). The declaration lived in engines.go and the browser in
// kv_ui.go, but the factory registration lives in dbcore/redis's init — and
// nothing ever imported that package, so openConnection(kind=redis) failed
// with "no factory for redis". The KV tests all passed because they run
// against a stub driver. This test pins the LINKAGE: the real dial path must
// reach a real Redis client, not the kernel's factory registry.

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRedisBuiltinFactoryIsLinked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Port 1 on localhost: nothing listens. The point is the ERROR, not the
	// connection: a factory error ("no factory", "not supported") means the
	// engine is not linked; a dial error means it is and a client tried.
	_, err := openConnection(ctx, connProfile{
		Name: "link-probe", Kind: builtInKVKind, Host: "127.0.0.1", Port: 1,
	}, "", "", "")
	if err == nil {
		t.Fatal("a redis server answered on port 1?")
	}
	msg := err.Error()
	if strings.Contains(msg, "no factory") || strings.Contains(msg, "ERR_NOT_SUPPORTED") {
		t.Fatalf("the redis factory is not linked into the host: %v", err)
	}
	if !strings.Contains(msg, "connection refused") && !strings.Contains(msg, "connectex") &&
		!strings.Contains(msg, "refused") && !strings.Contains(msg, "dial") {
		t.Fatalf("unexpected failure shape (want a dial error): %v", err)
	}
}
