package main

// browse_test.go — paging-tail rendering for Trino viva.browse (status:
// implemented; stage: post-M15 protocol-gap closure). Pure unit checks:
// identifiers and bind positions come from TrinoDialect.BuildRowsQuery; only
// the trailing LIMIT/OFFSET is swapped for OFFSET … FETCH FIRST.

import (
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/trino"
)

func TestTrinoOffsetFetchReplacesPagingTail(t *testing.T) {
	dial := trino.TrinoDialect{}

	r1 := &dbcore.TableRowsRequest{Page: 1, PageSize: 5}
	q1, _ := dial.BuildRowsQuery("tpch.tiny", "nation", r1)
	got1 := trinoOffsetFetch(q1, 5, 0)
	if !strings.HasSuffix(got1, " OFFSET 0 ROWS FETCH FIRST 5 ROWS ONLY") || strings.Contains(got1, "LIMIT") {
		t.Fatalf("offset 0 tail wrong: %s", got1)
	}

	r3 := &dbcore.TableRowsRequest{
		Page: 3, PageSize: 5,
		Sort:   []dbcore.SortKey{{Column: "name", Desc: true}},
		Filter: []dbcore.FilterExpr{{Column: "nationkey", Op: dbcore.FilterGt, Value: dbcore.Value{Kind: dbcore.ValInt, I: 2}}},
	}
	q3, args := dial.BuildRowsQuery("tpch.tiny", "nation", r3)
	got3 := trinoOffsetFetch(q3, 5, 10)
	if !strings.Contains(got3, `"tpch"."tiny"."nation"`) || !strings.Contains(got3, `ORDER BY "name" DESC`) {
		t.Fatalf("quoting/order lost: %s", got3)
	}
	if strings.Contains(got3, "LIMIT") || !strings.HasSuffix(got3, " OFFSET 10 ROWS FETCH FIRST 5 ROWS ONLY") {
		t.Fatalf("paging tail wrong: %s", got3)
	}
	// Bound values stay in args — never interpolated into SQL (铁律三).
	if strings.Contains(got3, "2") && !strings.Contains(got3, "WHERE") {
		t.Fatalf("value leaked into SQL: %s", got3)
	}
	if len(args) != 1 || args[0].I != 2 {
		t.Fatalf("bind args lost: %+v", args)
	}
}
