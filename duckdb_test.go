package main

// duckdb_test.go — the host's half of the embedded engine: the file path must
// survive the plugin protocol and reach the kernel's ConnSpec.File, because
// for an embedded engine the file IS the address.

import (
	"path/filepath"
	"testing"
)

func TestPluginParamsCarryEmbeddedFilePath(t *testing.T) {
	p := connProfile{
		Name: "analytics", Kind: "duckdb",
		File: `D:\data\analytics.duckdb`,
	}
	params := plugindriverConnectParams(p, "")
	if got := params.Options["file"]; got != p.File {
		t.Fatalf("the plugin options carry file %q, want %q", got, p.File)
	}
	// A server engine has no file, so no fabricated option should appear.
	server := plugindriverConnectParams(connProfile{Name: "pg", Kind: "postgresql", Host: "h", Port: 5432}, "")
	if _, ok := server.Options["file"]; ok {
		t.Fatal("a server profile fabricated a file option")
	}
}

func TestValidateFormEmbeddedEngine(t *testing.T) {
	m := newTestModel(t)
	m.editing = connProfile{Name: "scratch", Kind: "duckdb", File: ""}
	// An empty path is an in-memory database: valid, with no host/user needed.
	if hint := m.validateForm(); hint != "" {
		t.Fatalf("an in-memory DuckDB profile was refused: %s", hint)
	}
	// A file path whose directory exists is valid. Use a temp dir: a hardcoded
	// absolute path (D:\data\...) only existed on one developer's machine and
	// made this test red on a clean runner.
	m.editing.File = filepath.Join(t.TempDir(), "analytics.duckdb")
	if hint := m.validateForm(); hint != "" {
		t.Fatalf("a DuckDB file profile was refused: %s", hint)
	}
	// A path in a directory that does not exist is a typo, not a connection.
	m.editing.File = filepath.Join(t.TempDir(), "no-such-subdir", "no.duckdb")
	if hint := m.validateForm(); hint == "" {
		t.Fatal("a bad directory was accepted")
	}
}
