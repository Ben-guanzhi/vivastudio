package main

// metacache.go — persistent catalog cache. A successful catalog load is saved
// under the connection's identity so the next launch can paint the navigator
// immediately, then refresh from the server in the background. Stale entries
// (a changed host/database/file) are ignored, never trusted.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// cachedCatalog is one persisted snapshot. Generation is a content-derived
// fingerprint of the catalog's structural identity: TiDB/Cockroach maintain
// an explicit schema version for the same reason, but a desktop client cannot
// require a server-side version API across 12 engines. A fingerprint computed
// from the catalog itself is available everywhere, needs no extra probe, and
// lets the UI state whether the structure changed (or merely reloaded).
// Older cache files without generation still load: generation "" is treated
// as unknown, never as "unchanged".
type cachedCatalog struct {
	Signature  string       `json:"signature"`
	Generation string       `json:"generation,omitempty"`
	SavedAt    time.Time    `json:"savedAt"`
	Schemas    []schemaNode `json:"schemas"`
}

// catalogGeneration computes a deterministic, content-addressed generation
// for a catalog snapshot. It hashes schema/table/view/column/index/foreign-key
// names and types — the structural identity a user sees in the navigator —
// and deliberately ignores row counts and volatile statistics, so a refresh
// that changes no structure keeps the same generation.
func catalogGeneration(schemas []schemaNode) string {
	h := sha256.New()
	for _, s := range schemas {
		writeCatalogPart(h, "schema", s.Name)
		for _, t := range s.Tables {
			writeCatalogPart(h, "table", t.Schema, t.Name, t.Type)
			for _, c := range t.Columns {
				writeCatalogPart(h, "column", c.Name, c.Type)
			}
			for _, idx := range t.Indexes {
				writeCatalogPart(h, "index", idx.Name)
			}
			for _, fk := range t.Foreigns {
				writeCatalogPart(h, "fk", fk.Name)
			}
		}
		for _, seq := range s.Sequences {
			writeCatalogPart(h, "sequence", seq.Name)
		}
		for _, r := range s.Routines {
			writeCatalogPart(h, "routine", r.Name)
		}
		for _, e := range s.EnumTypes {
			writeCatalogPart(h, "enum", e.Name)
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// writeCatalogPart feeds length-delimited fields into a hash so no delimiter
// collision can make two different catalogs share a generation.
func writeCatalogPart(h interface{ Write([]byte) (int, error) }, fields ...string) {
	for _, f := range fields {
		var b [10]byte
		n := putUint(b[:], uint64(len(f)))
		_, _ = h.Write(b[:n])
		_, _ = h.Write([]byte(f))
	}
}

func putUint(b []byte, v uint64) int {
	i := len(b)
	for {
		i--
		b[i] = byte(v & 0xff)
		v >>= 8
		if v == 0 {
			break
		}
	}
	copy(b, b[i:])
	return len(b) - i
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

// rememberSchemas saves a freshly loaded catalog under the profile's name,
// stamped with its content-derived generation.
func rememberSchemas(p connProfile, schemas []schemaNode) error {
	cache := loadCatalogCache()
	cache[p.Name] = cachedCatalog{
		Signature:  catalogSignature(p),
		Generation: catalogGeneration(schemas),
		SavedAt:    time.Now(),
		Schemas:    schemas,
	}
	return saveCatalogCache(cache)
}

// catalogGenerationFor returns the stored generation for a profile's valid
// cache entry, or "" when there is no valid entry / no generation recorded.
// An empty generation means unknown, never "unchanged".
func catalogGenerationFor(p connProfile) string {
	entry, ok := loadCatalogCache()[p.Name]
	if !ok || entry.Signature != catalogSignature(p) {
		return ""
	}
	return entry.Generation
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
		for j := range s.Tables {
			out[i].Tables[j].Columns = append([]dbcore.ColumnInfo(nil), s.Tables[j].Columns...)
			out[i].Tables[j].Indexes = append([]dbcore.IndexInfo(nil), s.Tables[j].Indexes...)
			out[i].Tables[j].Foreigns = append([]dbcore.ForeignKeyInfo(nil), s.Tables[j].Foreigns...)
		}
		out[i].Sequences = append([]dbcore.SequenceInfo(nil), s.Sequences...)
		out[i].Routines = append([]dbcore.RoutineInfo(nil), s.Routines...)
	}
	return out
}
