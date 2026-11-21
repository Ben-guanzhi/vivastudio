package main

// virtualfk.go — user-defined logical foreign keys. A virtual FK is stored in
// VivaStudio's profile directory (not in the database) and participates in the
// ER diagram exactly like a real FK. It is the answer to "these two tables are
// related, but the schema has no constraint" — common with legacy or sharded
// schemas. It never emits DDL and never changes data.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
)

// virtualFK is one persisted logical relationship.
type virtualFK struct {
	Name       string   `json:"name"`
	Schema     string   `json:"schema,omitempty"`
	Table      string   `json:"table"`
	Columns    []string `json:"columns"`
	RefSchema  string   `json:"refSchema,omitempty"`
	RefTable   string   `json:"refTable"`
	RefColumns []string `json:"refColumns"`
}

// virtualFKsPath is the per-profile store for logical relationships.
func virtualFKsPath() (string, error) {
	dir, err := profileDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "virtual_fks.json"), nil
}

// loadVirtualFKs reads the persisted list. A missing file is an empty list; a
// corrupt file is ignored rather than taking the app down (same rule as the
// profile store).
func loadVirtualFKs() []virtualFK {
	path, err := virtualFKsPath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []virtualFK
	if json.Unmarshal(data, &out) != nil {
		return nil
	}
	return out
}

// saveVirtualFKs writes the list atomically.
func saveVirtualFKs(list []virtualFK) error {
	path, err := virtualFKsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, data)
}

// addVirtualFK validates and appends one relationship, persisting the result.
func addVirtualFK(list []virtualFK, vf virtualFK) ([]virtualFK, error) {
	vf.Name = strings.TrimSpace(vf.Name)
	vf.Table = strings.TrimSpace(vf.Table)
	vf.RefTable = strings.TrimSpace(vf.RefTable)
	if vf.Table == "" || vf.RefTable == "" || len(vf.Columns) == 0 || len(vf.RefColumns) == 0 {
		return list, errInvalidVirtualFK
	}
	if vf.Name == "" {
		vf.Name = vf.Table + "_" + vf.RefTable + "_vfk"
	}
	if len(vf.Columns) != len(vf.RefColumns) {
		return list, errVirtualFKArity
	}
	list = append(list, vf)
	if err := saveVirtualFKs(list); err != nil {
		return list[:len(list)-1], err
	}
	return list, nil
}

// removeVirtualFK drops one by index and persists.
func removeVirtualFK(list []virtualFK, i int) ([]virtualFK, error) {
	if i < 0 || i >= len(list) {
		return list, nil
	}
	out := append(append([]virtualFK{}, list[:i]...), list[i+1:]...)
	if err := saveVirtualFKs(out); err != nil {
		return list, err
	}
	return out, nil
}

// asForeignKey converts a virtual FK to dbcore's shape so buildERD's FK lookup
// can consume it uniformly.
func (v virtualFK) asForeignKey() dbcore.ForeignKeyInfo {
	return dbcore.ForeignKeyInfo{
		Name: v.Name, Columns: v.Columns, RefSchema: v.RefSchema,
		RefTable: v.RefTable, RefColumns: v.RefColumns,
	}
}

// virtualFKsForTable returns the logical FKs owned by one table.
func virtualFKsForTable(list []virtualFK, schema, table string) []dbcore.ForeignKeyInfo {
	var out []dbcore.ForeignKeyInfo
	for _, v := range list {
		if strings.EqualFold(v.Schema, schema) && strings.EqualFold(v.Table, table) {
			out = append(out, v.asForeignKey())
		}
	}
	return out
}

// splitColumnList parses a comma/space separated user input into column names.
func splitColumnList(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	return fields
}

// virtualFKError is a small typed error for the dialog's inline validation.
type virtualFKError string

func (e virtualFKError) Error() string { return string(e) }

const (
	errInvalidVirtualFK = virtualFKError("表、目标表、列与目标列都不能为空")
	errVirtualFKArity   = virtualFKError("列与目标列的数量必须一致")
)
