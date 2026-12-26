package main

// pluginbrowse.go — wire shapes for the plugin's viva.browse channel (status:
// implemented; stage: post-M15 protocol-gap closure, upstream defect 5).
//
// Why a separate method instead of widening MethodConnBrowse: the kernel's
// plugindriver.Conn.BrowseRows (dbcore v0.21.0) constructs ConnBrowseParams
// itself and never sends Page or Schema, so its requests can only read page 1.
// VivaStudio owns both sides of viva.browse — host (db.go browseRows) and plugin
// (cmd/viva-sqlplugin/dispatch.go) — so page/pageSize/schema ride explicitly and
// the wire method stays untouched for any third-party caller.

import (
	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

// pluginBrowseParams asks the plugin for one page of one table. Schema is the
// caller's schema when given, otherwise the plugin substitutes the connection's
// own catalog scope (catalogScope) — never a hardcoded "".
type pluginBrowseParams struct {
	ConnID   string                     `json:"connID"`
	Schema   string                     `json:"schema,omitempty"`
	Table    string                     `json:"table"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"pageSize"`
	Sort     []plugindriver.SortArg     `json:"sort,omitempty"`
	Filter   []plugindriver.FilterArg   `json:"filter,omitempty"`
	After    []plugindriver.CellPayload `json:"after,omitempty"`
}

// pluginBrowseResult mirrors dbcore.TableRowsResult's totals alongside the
// kernel's ConnQueryResult payload, so a caller gets the real page count when
// the engine counted rows and an honest absence when it did not (铁律二).
type pluginBrowseResult struct {
	Result     plugindriver.ConnQueryResult `json:"result"`
	Total      uint64                       `json:"total,omitempty"`
	TotalFound bool                         `json:"totalFound"`
}

func sortArgsOf(keys []dbcore.SortKey) []plugindriver.SortArg {
	if len(keys) == 0 {
		return nil
	}
	out := make([]plugindriver.SortArg, 0, len(keys))
	for _, k := range keys {
		out = append(out, plugindriver.SortArg{Column: k.Column, Desc: k.Desc})
	}
	return out
}

func filterArgsOf(filters []dbcore.FilterExpr) []plugindriver.FilterArg {
	if len(filters) == 0 {
		return nil
	}
	out := make([]plugindriver.FilterArg, 0, len(filters))
	for _, f := range filters {
		out = append(out, plugindriver.FilterArg{
			Column: f.Column, Op: string(f.Op), Value: plugindriver.EncodeValue(f.Value),
		})
	}
	return out
}

func afterPayloads(vals []dbcore.Value) []plugindriver.CellPayload {
	if len(vals) == 0 {
		return nil
	}
	out := make([]plugindriver.CellPayload, 0, len(vals))
	for _, v := range vals {
		out = append(out, plugindriver.EncodeValue(v))
	}
	return out
}
