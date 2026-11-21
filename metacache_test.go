package main

import (
	"os"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

func TestCatalogSignature(t *testing.T) {
	a := connProfile{Kind: "sqlite", File: "a.db"}
	b := connProfile{Kind: "sqlite", File: "b.db"}
	if catalogSignature(a) == catalogSignature(b) {
		t.Fatal("different files must have different signatures")
	}
	// Password is not part of the signature (fields don't even carry it).
	c := connProfile{Kind: "sqlite", File: "a.db", User: "x"}
	if catalogSignature(a) == catalogSignature(c) {
		t.Fatal("user change should invalidate the cache")
	}
}

func TestCatalogCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	defer func() { profileDirOverride = old }()

	p := connProfile{Name: "dev", Kind: "sqlite", File: "x.db"}
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{{Schema: "main", Name: "t", Type: "table", Columns: []dbcore.ColumnInfo{{Name: "id", Type: "int"}}}}}}
	if err := rememberSchemas(p, schemas); err != nil {
		t.Fatal(err)
	}
	got := cachedSchemas(p)
	if len(got) != 1 || len(got[0].Tables) != 1 || got[0].Tables[0].Name != "t" {
		t.Fatalf("round trip = %+v", got)
	}
	// A changed signature invalidates the entry.
	q := p
	q.File = "y.db"
	if cachedSchemas(q) != nil {
		t.Fatal("stale signature was accepted")
	}
	if err := clearCatalogCache(); err != nil {
		t.Fatal(err)
	}
	if cachedSchemas(p) != nil {
		t.Fatal("cleared cache still returns entries")
	}
	// Corrupt file is tolerated.
	path, _ := catalogCacheFile()
	_ = os.WriteFile(path, []byte("not json"), 0o600)
	if cachedSchemas(p) != nil {
		t.Fatal("corrupt cache should be ignored")
	}
}

func TestCloneSchemas(t *testing.T) {
	orig := []schemaNode{{Name: "main", Tables: []tableNode{{Name: "t"}}}}
	clone := cloneSchemas(orig)
	clone[0].Tables[0].Name = "changed"
	if orig[0].Tables[0].Name != "t" {
		t.Fatal("clone mutated the original")
	}
}
