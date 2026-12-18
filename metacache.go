package main

// metacache.go — persistent catalog cache. A successful catalog load is saved
// under the connection's identity so the next launch can paint the navigator
// immediately, then refresh from the server in the background. Stale entries
// (a changed host/database/file) are ignored, never trusted.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// cachedCatalog is one persisted snapshot.
type cachedCatalog struct {
	Signature string       `json:"signature"`
	SavedAt   time.Time    `json:"savedAt"`
	Schemas   []schemaNode `json:"schemas"`
}

// catalogCacheFile is the on-disk store, one JSON object keyed by a safe name.
func catalogCacheFile() (string, error) {
	dir, err := profileDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "catalog_cache.json"), nil
}

// catalogSignature identifies the data source, not the credentials: a change
// of host/port/database/file invalidates the cache; a password change does not.
func catalogSignature(p connProfile) string {
	parts := []string{
		p.Kind, p.Host, itoa(p.Port), p.User, p.Database, p.File,
	}
	return strings.Join(parts, "|")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// loadCatalogCache reads the whole cache map (missing/corrupt -> empty).
func loadCatalogCache() map[string]cachedCatalog {
	path, err := catalogCacheFile()
	if err != nil {
		return map[string]cachedCatalog{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]cachedCatalog{}
	}
	var out map[string]cachedCatalog
	if json.Unmarshal(data, &out) != nil || out == nil {
		return map[string]cachedCatalog{}
	}
	return out
}

// saveCatalogCache writes the whole map atomically.
func saveCatalogCache(cache map[string]cachedCatalog) error {
	path, err := catalogCacheFile()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, data)
}

// cachedSchemas returns a valid cached catalog for a profile, or nil.
func cachedSchemas(p connProfile) []schemaNode {
	cache := loadCatalogCache()
	entry, ok := cache[p.Name]
	if !ok || entry.Signature != catalogSignature(p) {
		return nil
	}
	return entry.Schemas
}

// rememberSchemas saves a freshly loaded catalog under the profile's name.
func rememberSchemas(p connProfile, schemas []schemaNode) error {
	cache := loadCatalogCache()
	cache[p.Name] = cachedCatalog{Signature: catalogSignature(p), SavedAt: time.Now(), Schemas: schemas}
	return saveCatalogCache(cache)
}

// clearCatalogCache drops all cached snapshots (the "刷新" action can call it
// when the user wants a guaranteed fresh catalog).
func clearCatalogCache() error {
	return saveCatalogCache(map[string]cachedCatalog{})
}

// cloneSchemas makes a deep-enough copy of a catalog for a cache entry: the
// slices are copied so later in-place metadata updates on the live tree do not
// mutate what was persisted.
func cloneSchemas(schemas []schemaNode) []schemaNode {
	out := make([]schemaNode, len(schemas))
	for i, s := range schemas {
		out[i] = s
		out[i].Tables = make([]tableNode, len(s.Tables))
		copy(out[i].Tables, s.Tables)
		out[i].Sequences = append([]dbcore.SequenceInfo(nil), s.Sequences...)
		out[i].Routines = append([]dbcore.RoutineInfo(nil), s.Routines...)
	}
	return out
}
