package main

// databases.go — browsing the databases a server hosts.
//
// The kernel's ListSchemas answers the schemas INSIDE the connected database
// (PostgreSQL: information_schema.schemata). That is not the same question:
// a PostgreSQL or SQL Server instance hosts many databases, and DBeaver's
// navigator shows them. This asks the server directly, the way the session
// and lock panels already do — one engine-specific SELECT per engine.
//
// Opening one of those databases is a separate CONNECTION for PostgreSQL
// (its protocol pins one database per connection); MySQL and SQL Server also
// take a database on connect, so the same "clone the profile, pin the
// database" action is correct for all three. Oracle and DM8 expose a single
// database per instance, so they have nothing to list.

import (
	"fmt"
	"strings"
)

// databaseInfo is one database on the server.
type databaseInfo struct {
	Name  string
	Owner string
	// Extra is engine-specific detail shown after the owner: PostgreSQL's
	// encoding, SQL Server's collation. Empty when the query has no third
	// column.
	Extra string
}

// databaseListSQL returns the SELECT that lists the server's databases, and
// whether the engine has such a list at all.
//
// The column order is fixed — name, owner, extra — and parseDatabaseRows
// depends on it, exactly as sessionListSQL/sessionColumns do.
func databaseListSQL(kind string) (string, bool) {
	kind = kernelKind(kind)
	switch kind {
	case "postgres":
		return `SELECT datname, COALESCE(pg_get_userbyid(datdba),''), pg_encoding_to_char(encoding) FROM pg_database WHERE datistemplate = false ORDER BY 1`, true
	case "mysql":
		// MySQL's database IS its schema, so schemata is the database list.
		return `SELECT SCHEMA_NAME, '' AS owner, '' AS extra FROM information_schema.SCHEMATA ORDER BY 1`, true
	case "mssql":
		return `SELECT name, COALESCE(SUSER_SNAME(owner_sid),''), COALESCE(collation_name,'') FROM sys.databases ORDER BY 1`, true
	default:
		// Oracle and DM8 present one database per instance, and the
		// document/key-value engines have no such concept at all.
		return "", false
	}
}

// databaseUnsupportedNote explains why an engine has no database list — a
// control that does nothing is worse than no control.
func databaseUnsupportedNote(kind string) string {
	switch kernelKind(kind) {
	case "oracle", "dm":
		return tr("该引擎一个实例只有一个数据库：请在连接里直接选 schema。")
	}
	if kind == builtInKind || kind == builtInKVKind {
		return tr("该引擎没有数据库列表。")
	}
	return tr("该引擎不支持浏览数据库列表。")
}

// parseDatabaseRows turns the query result into the list. Rows shorter than
// three cells are tolerated: a column the engine does not report is empty.
func parseDatabaseRows(rows [][]string) []databaseInfo {
	out := make([]databaseInfo, 0, len(rows))
	for _, row := range rows {
		if len(row) == 0 || strings.TrimSpace(row[0]) == "" {
			continue
		}
		d := databaseInfo{Name: strings.TrimSpace(row[0])}
		if len(row) > 1 {
			d.Owner = strings.TrimSpace(row[1])
		}
		if len(row) > 2 {
			d.Extra = strings.TrimSpace(row[2])
		}
		out = append(out, d)
	}
	return out
}

// databaseProfileName is the connection name a database opens under. The
// source name plus the database keeps the relation visible, and the name is
// made unique against the profiles already saved so two databases of one
// server never collide.
func databaseProfileName(source string, db string, existing []connProfile) string {
	base := strings.TrimSpace(source) + " · " + strings.TrimSpace(db)
	if base == " · " {
		base = strings.TrimSpace(db)
	}
	taken := make(map[string]bool, len(existing))
	for _, p := range existing {
		taken[p.Name] = true
	}
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s (%d)", base, i)
		if !taken[candidate] {
			return candidate
		}
	}
}

// cloneProfileForDatabase copies a profile and pins it to another database.
// The password is not part of the profile (it rides the secret store), so
// the clone inherits the source's stored secret by keeping the same name —
// which is why the caller stores the new name's secret after cloning.
func cloneProfileForDatabase(p connProfile, db string, existing []connProfile) connProfile {
	out := p
	out.Database = db
	out.Name = databaseProfileName(p.Name, db, existing)
	return out
}
