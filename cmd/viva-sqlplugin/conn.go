// conn.go — connection lookup, closeConn, transaction scope and ConnSpec translation.
//
// Status: stable. Stage: moved verbatim out of main.go on 2026-12-26
// (docs/evolution-plan-2.md C2); no logic changed.

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

func (s *server) driverOf(req plugindriver.Request, send func(any, string, string)) (*dbcore.Driver, bool) {
	var p plugindriver.ConnRef
	_ = json.Unmarshal(req.Params, &p)
	s.mu.Lock()
	d, ok := s.conns[p.ConnID]
	s.mu.Unlock()
	if !ok {
		send(nil, "unknown connection "+p.ConnID, "ERR_INVALID_ARG")
		return nil, false
	}
	return d, true
}

func (s *server) closeConn(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tx, ok := s.txs[id]; ok {
		delete(s.txs, id)
		// Roll back with a background context: the connection is being dropped,
		// so there is no caller context left to honor.
		_ = tx.Rollback()
	}
	if d, ok := s.conns[id]; ok {
		_ = (*d).Close()
		delete(s.conns, id)
	}
	delete(s.scopes, id)
	delete(s.specs, id)
	delete(s.catalogVersions, id)
	// A metadata slot belongs to this primary: close it with the primary so
	// no background driver survives a disconnect (defect 6 / Stage 3).
	slotID := id + slotSuffix
	if d, ok := s.conns[slotID]; ok {
		_ = (*d).Close()
		delete(s.conns, slotID)
		delete(s.scopes, slotID)
		delete(s.specs, slotID)
		delete(s.catalogVersions, slotID)
	}
}

func (s *server) txOf(connID string) *sql.Tx {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.txs[connID]
}

// scopeOf reads the connection id out of a request and returns that
// connection's catalog scope ("" for the engines that resolve it themselves).
func (s *server) scopeOf(req plugindriver.Request) string {
	var p plugindriver.ConnRef
	_ = json.Unmarshal(req.Params, &p)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scopes[p.ConnID]
}

// scopeFor resolves the catalog scope for a tables/columns/indexes request
// (dbcore v0.22.0 carries ConnRef.Schema / ConnTableRef.Schema). The caller's
// schema is honored when it names a real schema; "" and the connection's
// database label still mean "the connection's default scope", because the
// host's tree passes ListSchemas' answer — the database label (e.g. "dbcore"
// on PostgreSQL) — as the schema name, which is not a schema on engines where
// database != schema. ConnBrowseParams carries no schema, so browse keeps
// scopeOf.
func (s *server) scopeFor(req plugindriver.Request, schema string) string {
	var p plugindriver.ConnRef
	_ = json.Unmarshal(req.Params, &p)
	s.mu.Lock()
	db := s.specs[p.ConnID].Database
	scope := s.scopes[p.ConnID]
	s.mu.Unlock()
	if schema != "" && schema != db {
		return schema
	}
	return scope
}

// catalogScope is the scope a connection's catalog queries must name explicitly
// when the caller passes "" or the database label (see scopeFor).
//
// Passing "" down to the driver works for the engines whose ListX resolves an
// empty name to the connection's default (PostgreSQL's current_schema, MySQL's
// current database, MSSQL's dbo, Oracle's login schema, DM8's login schema). It
// does NOT work for three engines, measured on live servers 2026-12-16:
//
//   - DuckDB: information_schema.tables filtered on an EMPTY table_schema returns
//     no rows. Its default scope is "main".
//   - ClickHouse: system.tables filtered on an EMPTY database returns no rows. Its
//     scope is the connection's database ("default" here).
//   - Trino: ListTables REQUIRES a catalog ("trino: 需要一个 catalog 名") and
//     builds `catalog.information_schema.columns`, so "" cannot even run.
//
// All three then reported an empty catalog — structure panel, designer draft and
// grid editing all dead — while the same live server plainly had the table. This
// plugin is where the scope is still known (it opened the connection), so it
// substitutes it instead of forwarding the empty name.
//
// Engines not listed here keep "" — changing what they receive would be an
// unmeasured change to paths that already work.
func catalogScope(spec dbcore.ConnSpec) string {
	switch spec.Kind {
	case dbcore.KindDuckDB:
		// DuckDB's default schema. Its catalog has no per-connection schema to
		// resolve, and "main" is where an unqualified CREATE lands.
		return "main"
	case dbcore.KindClickHouse:
		// The database the connection opened (the kernel reads it from the DSN's
		// path); "default" is ClickHouse's own default when the DSN omits it.
		if db := strings.TrimSpace(spec.Database); db != "" {
			return db
		}
		return "default"
	case dbcore.KindTrino:
		// Trino addresses "catalog" or "catalog.schema"; the kernel puts the
		// catalog in Database and the schema in Params["schema"].
		cat := strings.TrimSpace(spec.Database)
		sch := strings.TrimSpace(spec.Params["schema"])
		if cat == "" {
			return "" // nothing to name: let the driver report its own error
		}
		if sch != "" {
			return cat + "." + sch
		}
		return cat
	}
	return ""
}

// connSpec translates the host's connection params into the kernel's spec.
// SSLMode rides separately; the rest go into Params (already escaped by the
// caller, per the ConnSpec contract).
func (s *server) connSpec(p plugindriver.ConnectParams) (dbcore.ConnSpec, error) {
	port := 0
	if strings.TrimSpace(p.Port) != "" {
		v, err := strconv.Atoi(p.Port)
		if err != nil {
			return dbcore.ConnSpec{}, fmt.Errorf("bad port %q: %w", p.Port, err)
		}
		port = v
	}
	params := map[string]string{}
	for k, v := range p.Options {
		if k == "sslmode" {
			continue
		}
		params[k] = v
	}
	// The client-certificate trio rides the Options map too; lift it into
	// the kernel's ConnSpec fields so the engine's DSN builder reads the
	// right place (the Postgres builder looks at sslcert/sslkey/sslrootcert
	// on the ConnSpec, not in the query params). "file" is the embedded
	// engines' address (SQLite/DuckDB): the plugin protocol has no File
	// field, so the host sends it as an option and it must be lifted here.
	file := p.Options["file"]
	delete(params, "file")
	return dbcore.ConnSpec{
		Name:           p.Name,
		Kind:           s.kind,
		Host:           p.Host,
		Port:           port,
		User:           p.User,
		Password:       p.Password,
		Database:       p.Database,
		File:           file,
		SSLMode:        p.Options["sslmode"],
		Params:         params,
		ClientCert:     p.Options["sslcert"],
		ClientKey:      p.Options["sslkey"],
		RootCert:       p.Options["sslrootcert"],
		ConnectTimeout: 10 * time.Second,
	}, nil
}

// toConnResult renders a kernel result in the wire shape. Tagged cells keep
// big integers and exact decimals intact across JSON — the same fidelity the
// built-in SQLite path has, so a plugin connection is not a second-class grid.
