package main

// er.go — pure layout logic for the ER diagram. It turns the loaded catalog
// (tables + their lazy-loaded foreign keys) into positioned entity boxes and
// FK edges. It has no UI dependency: the renderer in er_ui.go only reads these
// values. Coordinates are logical pixels in the diagram's own space; the UI
// scales/translates them into the visible canvas.

import (
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// erEntity is one table box. X/Y/W/H are in diagram space.
type erEntity struct {
	Schema  string
	Name    string
	X, Y    float32
	W, H    float32
	Columns []dbcore.ColumnInfo
	PK      bool // has at least one primary-key column
}

// erEdge is one foreign-key relationship between two entities (indices into
// the entity slice). From==To is a self-reference.
type erEdge struct {
	From, To         int
	FromCols, ToCols []string
	Label            string
}

// ERDOptions controls the grid layout and how many columns an entity shows.
type ERDOptions struct {
	Cols                      int
	EntityW, RowH, GapX, GapY float32
	HeaderH                   float32
	MaxCols                   int
}

func defaultERDOptions() ERDOptions {
	return ERDOptions{Cols: 3, EntityW: 220, RowH: 20, GapX: 60, GapY: 50, HeaderH: 28, MaxCols: 8}
}

// erdEntityHeight is the box height for a table with n shown columns.
func erdEntityHeight(n int, opts ERDOptions) float32 {
	return opts.HeaderH + float32(n)*opts.RowH
}

// buildERD lays out all real tables (views are skipped) on a grid and derives
// FK edges. Both tables' columns and foreign keys are only present in the
// catalog node after the navigator expanded them; unexpanded tables still get
// a box, just without an FK edge.
func buildERD(schemas []schemaNode, opts ERDOptions) ([]erEntity, []erEdge) {
	if opts.Cols < 1 {
		opts.Cols = 1
	}
	if opts.EntityW <= 0 {
		opts.EntityW = 220
	}
	if opts.RowH <= 0 {
		opts.RowH = 20
	}
	if opts.HeaderH <= 0 {
		opts.HeaderH = 28
	}
	if opts.MaxCols < 0 {
		opts.MaxCols = 0
	}

	var entities []erEntity
	for _, s := range schemas {
		for _, t := range s.Tables {
			if strings.EqualFold(t.Type, "view") || strings.EqualFold(t.Type, "materialized_view") {
				continue
			}
			schema := t.Schema
			if schema == "" {
				schema = s.Name
			}
			cols := t.Columns
			shown := cols
			truncated := false
			if opts.MaxCols > 0 && len(shown) > opts.MaxCols {
				shown = shown[:opts.MaxCols]
				truncated = true
			}
			_ = truncated // the renderer shows an ellipsis row when cols > shown
			pk := false
			for _, c := range cols {
				if c.IsPrimaryKey {
					pk = true
					break
				}
			}
			entities = append(entities, erEntity{
				Schema: schema, Name: t.Name,
				W: opts.EntityW, H: erdEntityHeight(len(shown), opts),
				Columns: shown, PK: pk,
			})
		}
	}

	// First pass: uniform row height keeps the grid tidy.
	maxH := float32(opts.HeaderH)
	for _, e := range entities {
		if e.H > maxH {
			maxH = e.H
		}
	}
	for i := range entities {
		col := i % opts.Cols
		row := i / opts.Cols
		entities[i].X = float32(col) * (opts.EntityW + opts.GapX)
		entities[i].Y = float32(row) * (maxH + opts.GapY)
		// Give every box the same height so FK lines meet at consistent rows.
		entities[i].H = maxH
	}

	// Second pass: FK edges. Fill columns/foreigns are the node's introspected
	// metadata; look up the referenced table by name (case-insensitive), same
	// schema first.
	var edges []erEdge
	for i, e := range entities {
		// Find the source table node again to read its Foreigns.
		fks := findTableForeigns(schemas, e.Schema, e.Name)
		for _, fk := range fks {
			to := erdFindEntityPreferSchema(entities, e.Schema, fk.RefTable)
			if to < 0 {
				continue // referenced table not in the diagram (e.g. another schema)
			}
			edges = append(edges, erEdge{
				From: i, To: to, FromCols: fk.Columns, ToCols: fk.RefColumns, Label: fk.Name,
			})
		}
	}
	return entities, edges
}

// buildERDWithVirtual is buildERD plus user-defined virtual FKs: the logical
// relationships from virtualfk.go are appended to each table's real FKs before
// edges are derived, so they render as ordinary relationship lines.
func buildERDWithVirtual(schemas []schemaNode, opts ERDOptions, vfks []virtualFK) ([]erEntity, []erEdge) {
	entities, edges := buildERD(schemas, opts)
	if len(vfks) == 0 {
		return entities, edges
	}
	// Rebuild edges from scratch so virtual FKs can also reach tables that
	// buildERD skipped (it only skips views, which virtual FKs shouldn't target).
	edges = edges[:0]
	for i, e := range entities {
		fks := findTableForeigns(schemas, e.Schema, e.Name)
		fks = append(fks, virtualFKsForTable(vfks, e.Schema, e.Name)...)
		for _, fk := range fks {
			to := erdFindEntityPreferSchema(entities, fk.RefSchema, fk.RefTable)
			if to < 0 {
				to = erdFindEntityPreferSchema(entities, e.Schema, fk.RefTable)
			}
			if to < 0 {
				continue
			}
			edges = append(edges, erEdge{
				From: i, To: to, FromCols: fk.Columns, ToCols: fk.RefColumns, Label: fk.Name,
			})
		}
	}
	return entities, edges
}

// findTableForeigns returns the foreign keys recorded on one catalog table.
func findTableForeigns(schemas []schemaNode, schema, table string) []dbcore.ForeignKeyInfo {
	for _, s := range schemas {
		for _, t := range s.Tables {
			ts := t.Schema
			if ts == "" {
				ts = s.Name
			}
			if strings.EqualFold(ts, schema) && strings.EqualFold(t.Name, table) {
				return t.Foreigns
			}
		}
	}
	return nil
}

// erdFindEntity looks up an entity by table name, case-insensitively, ignoring
// schema. Kept as a small public helper for callers/tests.
func erdFindEntity(entities []erEntity, schema, table string) int {
	return erdFindEntityPreferSchema(entities, schema, table)
}

// erdFindEntityPreferSchema looks up by table name; a same-schema match wins,
// otherwise the first case-insensitive name match.
func erdFindEntityPreferSchema(entities []erEntity, schema, table string) int {
	fallback := -1
	for i, e := range entities {
		if !strings.EqualFold(e.Name, table) {
			continue
		}
		if schema != "" && strings.EqualFold(e.Schema, schema) {
			return i
		}
		if fallback < 0 {
			fallback = i
		}
	}
	return fallback
}
