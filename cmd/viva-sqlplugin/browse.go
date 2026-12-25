package main

// browse.go — paged table browsing for the VivaStudio plugin channel
// viva.browse (status: implemented; stage: post-M15 protocol-gap closure).
//
// Why this exists (upstream-dbcore-issues.md defect 5): the kernel's
// connection-oriented BrowseRows (plugindriver/conndriver.go) sends only
// {connId, table, limit, filter, sort, after} — no page, no offset, no schema.
// A host that pages by page number therefore re-reads page 1 forever through
// that wire. viva.browse carries page/pageSize/schema explicitly and runs on
// the plugin's own SQLDriver, which already implements paging per engine.
//
// Trino is the one exception to delegating straight to BrowseRows: the kernel's
// TrinoDialect.LimitOffset renders `LIMIT n OFFSET m`, which Trino rejects when
// m > 0 (measured on a live Trino: "mismatched input 'OFFSET' expecting <EOF>").
// Trino wants `OFFSET m ROWS FETCH FIRST n ROWS ONLY`. We render the query with
// the kernel's own TrinoDialect (identifiers, bound WHERE, ORDER BY) and replace
// only the trailing paging clause, then count with its BuildCountQuery.

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
	"github.com/Ben-guanzhi/dbcore/trino"
)

type browseReply struct {
	Result     *plugindriver.ConnQueryResult `json:"result"`
	Total      uint64                        `json:"total,omitempty"`
	TotalFound bool                          `json:"totalFound"`
}

type browsePageArgs struct {
	Page     int
	PageSize int
	Sort     []plugindriver.SortArg
	Filter   []plugindriver.FilterArg
	After    []plugindriver.CellPayload
}

func (a browsePageArgs) request() (*dbcore.TableRowsRequest, error) {
	r := &dbcore.TableRowsRequest{Page: a.Page, PageSize: a.PageSize}
	if r.Page <= 0 {
		r.Page = 1
	}
	if r.PageSize <= 0 {
		r.PageSize = 200
	}
	for _, sk := range a.Sort {
		r.Sort = append(r.Sort, dbcore.SortKey{Column: sk.Column, Desc: sk.Desc})
	}
	for _, f := range a.Filter {
		v, err := plugindriver.DecodeValue(f.Value)
		if err != nil {
			return nil, err
		}
		r.Filter = append(r.Filter, dbcore.FilterExpr{Column: f.Column, Op: dbcore.FilterOp(f.Op), Value: v})
	}
	for _, a := range a.After {
		v, err := plugindriver.DecodeValue(a)
		if err != nil {
			return nil, err
		}
		r.After = append(r.After, v)
	}
	return r, nil
}

func browsePage(ctx context.Context, drv dbcore.Driver, kind dbcore.DatabaseKind, scope, table string, a browsePageArgs) (*dbcore.TableRowsResult, error) {
	sqlD, ok := drv.AsSQL()
	if !ok {
		return nil, &dbcore.Error{Code: dbcore.ErrCodeNotSupported, Message: "engine is not SQL"}
	}
	r, err := a.request()
	if err != nil {
		return nil, err
	}
	if kind != dbcore.KindTrino {
		return sqlD.BrowseRows(ctx, scope, table, r)
	}
	return trinoBrowsePage(ctx, sqlD, scope, table, r)
}

// trinoOffsetFetch renders Trino's paging tail for limit/offset, replacing the
// `LIMIT n OFFSET m` that BuildRowsQuery appends last.
func trinoOffsetFetch(query string, limit, offset int) string {
	limitSuffix := fmt.Sprintf(" LIMIT %d", limit)
	if offset > 0 {
		limitSuffix = fmt.Sprintf(" LIMIT %d OFFSET %d", limit, offset)
	}
	if strings.HasSuffix(query, limitSuffix) {
		query = strings.TrimSuffix(query, limitSuffix)
	}
	return fmt.Sprintf("%s OFFSET %d ROWS FETCH FIRST %d ROWS ONLY", query, offset, limit)
}

func trinoBrowsePage(ctx context.Context, sqlD dbcore.SQLDriver, scope, table string, r *dbcore.TableRowsRequest) (*dbcore.TableRowsResult, error) {
	dial := trino.TrinoDialect{}
	// Keyset cursors suppress OFFSET in the kernel's AppendSortLimit, but
	// Trino's BuildRowsQuery ignores req.After — so drop the cursor and use
	// OFFSET, which always lands on the requested page number.
	r.After = nil
	limit := r.PageSize
	if limit <= 0 {
		limit = 200
	}
	offset := 0
	if r.Page > 1 {
		offset = (r.Page - 1) * limit
	}
	q, args := dial.BuildRowsQuery(scope, table, r)
	q = trinoOffsetFetch(q, limit, offset)
	res, err := sqlD.Execute(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out := &dbcore.TableRowsResult{Columns: res.Columns, Rows: res.Rows}
	cq, cargs := dial.BuildCountQuery(scope, table, r)
	cres, cerr := sqlD.Execute(ctx, cq, cargs...)
	if cerr == nil && len(cres.Rows) == 1 && len(cres.Rows[0]) > 0 {
		cell := cres.Rows[0][0]
		if cell.Kind == dbcore.ValInt {
			out.Total = uint64(cell.I)
			out.TotalFound = true
		} else if n, perr := strconv.ParseUint(strings.TrimSpace(cell.String()), 10, 64); perr == nil {
			out.Total = n
			out.TotalFound = true
		}
	}
	return out, nil
}
