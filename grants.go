package main

// grants.go — who can do what to a table (DBeaver's privilege viewer).
// The column order of each SELECT is the mapping contract consumed by
// grantsColumns/mapGrantRow, exactly the pattern sessions.go and locks.go use.
//
// The recipes carry only engines whose dictionary was checked. DM8 and
// Oracle share ALL_TAB_PRIVS (verified against a live DM8 20241022: columns
// GRANTEE/OWNER/TABLE_NAME/GRANTOR/PRIVILEGE/GRANTABLE/HIERARCHY); the other
// engines read the SQL-standard information_schema.role_table_grants or
// their documented equivalents.
//
// A user list rides along: ALL_USERS on DM/Oracle, pg_roles on PostgreSQL,
// mysql.user on MySQL, sys.server_principals on SQL Server.

import (
	"fmt"
	"strings"
)

// grantInfo is one privilege row, unified across engines.
type grantInfo struct {
	Grantee   string // who received the privilege
	Privilege string // SELECT / EXECUTE / ...
	Grantable string // can the grantee pass it on ("YES"/"NO"; "-" = unknown)
	Grantor   string // who gave it ("-" = unknown)
	Owner     string // the object's owner ("-" = unknown)
	Object    string // the object the privilege is on
	Kind      string // the engine the row came from
}

// userInfo is one row of the connection's user/role catalog.
type userInfo struct {
	Name   string
	Detail string // user id / host / created, whatever the engine reports
}

// grantsListSQL returns the privilege query for one table and whether the
// engine exposes one.
func grantsListSQL(kind, schema, table string) (string, bool) {
	switch kernelKind(kind) {
	case "dm", "oracle":
		// DM8 verified on a live 20241022 instance: ALL_TAB_PRIVS carries
		// GRANTEE/OWNER/TABLE_NAME/GRANTOR/PRIVILEGE/GRANTABLE. Both sides
		// upper-case the dictionary keys; sqlStringLiteral escapes quotes.
		owner := sqlStringLiteral(strings.ToUpper(schema))
		name := sqlStringLiteral(strings.ToUpper(table))
		if owner == "''" {
			owner = "USER"
		}
		return fmt.Sprintf(`SELECT GRANTEE, PRIVILEGE, GRANTABLE, GRANTOR, OWNER, TABLE_NAME
			FROM ALL_TAB_PRIVS WHERE TABLE_NAME = %s ORDER BY GRANTEE, PRIVILEGE`, name), true
	case "postgres":
		// The SQL-standard view; roles are the grantees.
		name := sqlStringLiteral(strings.ReplaceAll(table, "'", "''"))
		schemaLit := sqlStringLiteral(strings.ReplaceAll(schema, "'", "''"))
		if schemaLit == "''" {
			schemaLit = "current_schema()"
		}
		return fmt.Sprintf(`SELECT grantee, privilege_type, is_grantable, grantor, table_schema, table_name
			FROM information_schema.role_table_grants
			WHERE table_name = %s AND table_schema = %s
			ORDER BY grantee, privilege_type`, name, schemaLit), true
	case "mysql":
		name := sqlStringLiteral(strings.ReplaceAll(table, "'", "''"))
		return fmt.Sprintf(`SELECT Grantee, PRIVILEGE_TYPE, IS_GRANTABLE, GRANTOR, TABLE_SCHEMA, TABLE_NAME
			FROM information_schema.TABLE_PRIVILEGES WHERE TABLE_NAME = %s
			ORDER BY Grantee, PRIVILEGE_TYPE`, name), true
	case "mssql":
		// sys.database_permissions joined to the principals and the object:
		// the documented equivalent of the standard view. One line, so the
		// column-count check that reads the SELECT list stays simple.
		name := sqlStringLiteral(strings.ReplaceAll(table, "'", "''"))
		return `SELECT USER_NAME(p.grantee_principal_id), p.permission_name, CASE WHEN p.state = 'W' THEN 'YES' ELSE 'NO' END, USER_NAME(p.grantor_principal_id), '-', OBJECT_NAME(p.major_id) FROM sys.database_permissions p WHERE OBJECT_NAME(p.major_id) = ` + name + ` AND p.class = 1 ORDER BY 1, 2`, true
	default:
		// SQLite has no privilege system; Redis neither.
		return "", false
	}
}

// grantsColumns is the field-to-column mapping for grantsListSQL's output.
type grantsColumnMap struct {
	Grantee, Privilege, Grantable, Grantor, Owner, Object int
}

// grantsColumns returns the mapping for the same engine.
func grantsColumns(kind string) grantsColumnMap {
	switch kernelKind(kind) {
	case "dm", "oracle":
		// GRANTEE, PRIVILEGE, GRANTABLE, GRANTOR, OWNER, TABLE_NAME
		return grantsColumnMap{Grantee: 0, Privilege: 1, Grantable: 2, Grantor: 3, Owner: 4, Object: 5}
	case "postgres", "mysql", "mssql":
		// grantee, privilege_type, is_grantable, grantor, schema, table
		return grantsColumnMap{Grantee: 0, Privilege: 1, Grantable: 2, Grantor: 3, Owner: 4, Object: 5}
	default:
		return grantsColumnMap{Grantee: -1, Privilege: -1, Grantable: -1, Grantor: -1, Owner: -1, Object: -1}
	}
}

// mapGrantRow assembles a grantInfo from one raw row. Unknown engines or a
// short row leave the fields empty rather than panicking, the way
// mapSessionRow does.
func mapGrantRow(kind string, row []string) grantInfo {
	m := grantsColumns(kind)
	pick := func(i int) string {
		if i < 0 || i >= len(row) {
			return ""
		}
		return row[i]
	}
	dash := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	grantable := pick(m.Grantable)
	if pick(m.Grantee) == "" {
		grantable = ""
	}
	return grantInfo{
		Grantee:   dash(pick(m.Grantee)),
		Privilege: pick(m.Privilege),
		Grantable: dash(grantable),
		Grantor:   dash(pick(m.Grantor)),
		Owner:     dash(pick(m.Owner)),
		Object:    pick(m.Object),
		Kind:      kind,
	}
}

// grantsSupported reports whether the engine has a privilege catalog to show.
func grantsSupported(kind string) bool {
	_, ok := grantsListSQL(kind, "", "")
	return ok
}

// usersListSQL returns the engine's user catalog and whether it has one.
func usersListSQL(kind string) (string, bool) {
	switch kernelKind(kind) {
	case "dm", "oracle":
		// ALL_USERS on a live DM8 20241022: USERNAME/USER_ID/CREATED.
		return `SELECT USERNAME, USER_ID, COALESCE(CREATED,'') FROM ALL_USERS ORDER BY USERNAME`, true
	case "postgres":
		return `SELECT rolname, '', '' FROM pg_roles ORDER BY rolname`, true
	case "mysql":
		return `SELECT User, Host, '' FROM mysql.user ORDER BY User, Host`, true
	case "mssql":
		return `SELECT name, principal_id, '' FROM sys.server_principals ORDER BY name`, true
	default:
		return "", false
	}
}

// usersSupported reports whether the engine has a user catalog to show.
func usersSupported(kind string) bool {
	_, ok := usersListSQL(kind)
	return ok
}

// normalizeGrantable normalizes the engine's grantable spelling to
// YES/NO/"-" so the grid reads the same across engines.
func normalizeGrantable(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "YES", "Y", "W":
		return "YES"
	case "NO", "N":
		return "NO"
	default:
		return "-"
	}
}
