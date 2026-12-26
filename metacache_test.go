package main

import (
	"os"
	"strings"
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

func TestCatalogGenerationStableAndSensitive(t *testing.T) {
	a := []schemaNode{{Name: "main", Tables: []tableNode{
		{Schema: "main", Name: "t", Type: "table", Columns: []dbcore.ColumnInfo{{Name: "id", Type: "int"}}},
	}}}
	// Volatile row estimates must not change the generation.
	b := cloneSchemas(a)
	b[0].Tables[0].Rows = 9999
	b[0].Tables[0].RowsText = "9,999"
	if catalogGeneration(a) != catalogGeneration(b) {
		t.Fatal("row estimate changed the catalog generation")
	}
	// A structural change must change the generation.
	c := cloneSchemas(a)
	c[0].Tables[0].Columns[0].Type = "bigint"
	if catalogGeneration(a) == catalogGeneration(c) {
		t.Fatal("column type change did not change the generation")
	}
	// Delimiter collision: field boundaries must be length-delimited.
	x := []schemaNode{{Name: "a", Tables: []tableNode{{Name: "bc"}}}}
	y := []schemaNode{{Name: "ab", Tables: []tableNode{{Name: "c"}}}}
	if catalogGeneration(x) == catalogGeneration(y) {
		t.Fatal("field boundary collision in catalog generation")
	}
	if !strings.HasPrefix(catalogGeneration(a), "sha256:") {
		t.Fatal("generation is not content-addressed")
	}
}

func TestCatalogCacheStoresGeneration(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	defer func() { profileDirOverride = old }()

	p := connProfile{Name: "dev", Kind: "sqlite", File: "x.db"}
	schemas := []schemaNode{{Name: "main", Tables: []tableNode{{Name: "t"}}}}
	if err := rememberSchemas(p, schemas); err != nil {
		t.Fatal(err)
	}
	want := catalogGeneration(schemas)
	if got := catalogGenerationFor(p); got != want {
		t.Fatalf("generation = %q, want %q", got, want)
	}
	// A changed signature invalidates the generation as well.
	q := p
	q.File = "y.db"
	if catalogGenerationFor(q) != "" {
		t.Fatal("stale signature still returned a generation")
	}
	// Credentials live outside connProfile; a non-signature profile change
	// (color) must not invalidate the generation of the same catalog.
	r := p
	r.Color = "red"
	if catalogGenerationFor(r) != want {
		t.Fatal("non-signature change invalidated the generation")
	}
	// Older cache files without generation treat it as unknown (""), never
	// as "unchanged".
	cache := loadCatalogCache()
	entry := cache[p.Name]
	entry.Generation = ""
	cache[p.Name] = entry
	if err := saveCatalogCache(cache); err != nil {
		t.Fatal(err)
	}
	if catalogGenerationFor(p) != "" {
		t.Fatal("legacy cache should report unknown generation")
	}
}
