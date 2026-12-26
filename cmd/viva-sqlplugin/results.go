// results.go — catalog flattening, wire result encoding and DM8 catalog readers.
//
// Status: stable. Stage: moved verbatim out of main.go on 2026-12-26
// (docs/evolution-plan-2.md C2); no logic changed.

package main

import (
	"context"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

// tableGroup is one schema's table list, tagged with the schema it came
// from (drivers often leave TableInfo.Schema empty).
type tableGroup struct {
	schema string
	tables []dbcore.TableInfo
}

// catalogObjectsTagged flattens per-schema table lists into one deduplicated
// set of bare names, keeping the first occurrence of each.
func catalogObjectsTagged(groups []tableGroup, multiSchema bool) []plugindriver.ConnObject {
	seen := map[string]bool{}
	var out []plugindriver.ConnObject
	for _, g := range groups {
		for _, t := range g.tables {
			// Bare names: the browse and query paths address the table by
			// the connection's own scope, where the bare name is what SQL
			// accepts. A qualified display name would be a name nothing can
			// be queried by.
			if seen[t.Name] {
				continue
			}
			seen[t.Name] = true
			out = append(out, plugindriver.ConnObject{
				Name: t.Name, Kind: t.Type, Rows: t.Rows, ApproxRows: t.ApproxRows,
			})
		}
	}
	return out
}

func toConnResult(res *dbcore.QueryResult) *plugindriver.ConnQueryResult {
	out := &plugindriver.ConnQueryResult{RowsAffected: res.AffectedRows}
	for _, c := range res.Columns {
		key := ""
		if c.IsPrimaryKey {
			key = "PK"
		}
		out.Columns = append(out.Columns, plugindriver.ConnColumn{
			Name: c.Name, Type: c.Type, Nullable: c.Nullable, Key: key,
		})
	}
	for _, row := range res.Rows {
		cells := make([]any, len(row))
		for i, v := range row {
			cells[i] = plugindriver.EncodeValue(v)
		}
		out.Rows = append(out.Rows, cells)
	}
	return out
}

// dmChecks reads one table's CHECK constraints from DM8's Oracle-compatible
// dictionary. Verified on a live 20241022 instance: CONSTRAINT_NAME and
// SEARCH_CONDITION are present and hold the user's predicate. System-named
// constraints whose predicate is just IS NOT NULL are column nullability,
// not user checks — the same filter Oracle's recipe applies.
func dmChecks(ctx context.Context, drv *dbcore.Driver, schema, table string) ([]dbcore.CheckConstraintInfo, error) {
	sqlD, ok := (*drv).AsSQL()
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	// The names come from the navigator, but a table can legitimately carry
	// a quote in its name: double it so the catalog lookup stays literal.
	owner := "'" + strings.ToUpper(strings.ReplaceAll(schema, "'", "''")) + "'"
	name := "'" + strings.ToUpper(strings.ReplaceAll(table, "'", "''")) + "'"
	q := `SELECT CONSTRAINT_NAME, SEARCH_CONDITION FROM ALL_CONSTRAINTS
		WHERE OWNER = ` + owner + ` AND TABLE_NAME = ` + name + `
		AND CONSTRAINT_TYPE = 'C'
		AND NOT (CONSTRAINT_NAME LIKE 'SYS\_C%' ESCAPE '\' AND SEARCH_CONDITION LIKE '%" IS NOT NULL')
		ORDER BY CONSTRAINT_NAME`
	res, err := sqlD.Execute(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]dbcore.CheckConstraintInfo, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) < 2 {
			continue
		}
		out = append(out, dbcore.CheckConstraintInfo{
			Name: row[0].String(), Expression: row[1].String(),
		})
	}
	return out, nil
}

// dmPartitions reads one table's partitions from DM8's USER_TAB_PARTITIONS.
// The view exists on a live 20241022 instance (a non-partitioned table simply
// returns no rows). The bound is upper-cased like every DM dictionary key.
func dmPartitions(ctx context.Context, drv *dbcore.Driver, schema, table string) ([]dbcore.PartitionInfo, error) {
	sqlD, ok := (*drv).AsSQL()
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	// A quote in a table name is legal; keep it a literal in the catalog query.
	name := "'" + strings.ToUpper(strings.ReplaceAll(table, "'", "''")) + "'"
	q := `SELECT PARTITION_NAME FROM USER_TAB_PARTITIONS
		WHERE TABLE_NAME = ` + name + ` ORDER BY PARTITION_NAME`
	res, err := sqlD.Execute(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]dbcore.PartitionInfo, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) > 0 && row[0].String() != "" {
			out = append(out, dbcore.PartitionInfo{Name: row[0].String()})
		}
	}
	return out, nil
}

// cellText maps one catalog cell to the variable's display value: a NULL is
// empty, everything else is its plain text.
func dmCell(v dbcore.Value) string {
	if v.Kind == dbcore.ValNull {
		return ""
	}
	return v.String()
}

// dmServerVariables reads DM8's two live catalogs the monitor panel needs:
// v$sysstat holds cumulative statistics (NAME/STAT_VAL) and v$parameter the
// server settings (NAME/VALUE/DEFAULT_VALUE/DESCRIPTION). Column names and
// values were confirmed against a live 20241022 instance.
func dmServerVariables(ctx context.Context, drv *dbcore.Driver) ([]dbcore.ServerVariable, error) {
	sqlD, ok := (*drv).AsSQL()
	if !ok {
		return nil, dbcore.ErrNotSupported
	}
	var out []dbcore.ServerVariable
	for _, q := range []string{
		`SELECT NAME, STAT_VAL FROM v$sysstat`,
		`SELECT NAME, VALUE, DEFAULT_VALUE, DESCRIPTION FROM v$parameter`,
	} {
		res, err := sqlD.Execute(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, row := range res.Rows {
			if len(row) == 0 || dmCell(row[0]) == "" {
				continue
			}
			v := dbcore.ServerVariable{Name: dmCell(row[0]), Value: dmCell(row[1])}
			if len(row) >= 4 {
				v.Default, v.Desc = dmCell(row[2]), dmCell(row[3])
			}
			out = append(out, v)
		}
	}
	return out, nil
}
