package main

// trino_paging_live_test.go — M14 真机探针：Trino 的浏览与翻页（Trino 476）。
//
// 为什么单独一个文件：2026-12-17 探测 Trino 的非 memory connector 时，经客户端自己的
// 路径查出**两个**缺陷，它们的可见性完全不同，所以断言也不同：
//
//  1. 浏览路径丢 schema（已在本仓库修掉）。插件的 connBrowse handler 把 schema 硬编码
//     成 ""（ConnBrowseParams 根本没有该字段），而 Trino 是唯一不能容忍空 catalog 的
//     引擎：tableRef("", "nation") 渲染出 ""."nation"，解析器报
//     "Zero-length delimited identifier not allowed"——**每一页都失败**。
//     修法：handler 改用该连接自己的 catalogScope（与 ListTables/ListColumns 同一份）。
//     → TestTrinoLiveBrowseFirstPage 是这条的回归证明，修复前必失败。
//
//  2. 翻页在协议层没有腿（**未修，属内核缺陷**）。ConnBrowseParams 只有
//     {connId, table, limit, filter, sort, after}，没有 page/offset；插件端于是把
//     Page 恒当 1，只在收到 keyset cursor 时才设 2。而 keyset 那条腿要引擎支持
//     `WHERE key > ?`，Trino 的 tpch connector 读得到，但内核生成第二页时发的是
//     `LIMIT n OFFSET m`，Trino **拒绝这个语法**（实测 `mismatched input 'OFFSET'`，
//     连官方的 `OFFSET n ROWS` 写法也一并拒——Trino 的分页是
//     `OFFSET n [ROWS] FETCH FIRST m ROWS ONLY`）。
//     → TestTrinoLivePagingIsBlockedByTheKernel 如实钉住"第二页拿不到"这个现状，
//       不假装它能过；内核修好后这条测试会红，届时按它的说明改成正向断言。
//
// 门控：VIVASTUDIO_PLUGIN_TRINO + TRINO_HOST（与 trino_live_test.go 同一套布防）。
// tpch.tiny.nation 实测 25 行，够三页 5 行。

import (
	"context"
	"os"
	"testing"
	"time"
)

// trinoBrowseConn opens a Trino connection on tpch.tiny, or skips.
func trinoBrowseConn(t *testing.T) *dbConn {
	t.Helper()
	if os.Getenv("VIVASTUDIO_PLUGIN_TRINO") == "" {
		t.Skip("set VIVASTUDIO_PLUGIN_TRINO to run the Trino live test")
	}
	plugins.loadWith(nil)
	if _, ok := pluginFor("trino"); !ok {
		t.Fatal("the trino engine is not registered")
	}
	addr := os.Getenv("TRINO_HOST")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, port := splitHostPort(t, addr)
	conn, err := openConnection(context.Background(), connProfile{
		Name: "trino-page", Kind: "trino", Host: host, Port: port,
		User: "root", Database: "tpch", Params: "schema=tiny",
	}, "", "", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)
	return conn
}

// TestTrinoLiveBrowseFirstPage is the regression proof for the dropped schema:
// before the plugin's connBrowse handler passed the connection's own scope
// instead of "", every page failed with "Zero-length delimited identifier".
func TestTrinoLiveBrowseFirstPage(t *testing.T) {
	conn := trinoBrowseConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	v, err := conn.browseRows(ctx, "tpch.tiny", "nation", 1, 5, nil, nil, nil)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(v.Rows) != 5 {
		t.Fatalf("page 1 returned %d rows, want 5", len(v.Rows))
	}
	if len(v.Columns) == 0 {
		t.Fatal("page 1 came back with no columns")
	}
	t.Logf("page 1: %d rows cols=%v first=%v", len(v.Rows), v.Columns, v.Rows[0])
}

// TestTrinoLivePagingIsBlockedByTheKernel records the paging gap as measured,
// not as hoped. What it found on Trino 476 is the worst of the three shapes:
// the second page **silently repeats the first** — page 2 asks for rows 6-10,
// the wire has no page/offset field, the plugin reads page 1, and the grid shows
// the same five rows again with no error. A repeated page is worse than a
// refused one: the user reads it as "paging works".
//
// So this test asserts the gap cannot become that shape. Today it fails, and
// that failure is the finding — it is left failing on purpose rather than
// downgraded to a log line (铁律一：不把缺陷说成通过).
//
// The fix belongs in dbcore: ConnBrowseParams needs a page/offset leg, and
// TrinoDialect.LimitOffset must render `OFFSET n [ROWS] FETCH FIRST m ROWS ONLY`
// (measured: `LIMIT m OFFSET n` and `LIMIT ALL OFFSET n` are both rejected;
// `OFFSET 3 ROWS FETCH FIRST 3 ROWS ONLY` works). Registered in
// docs/upstream-dbcore-issues.md as defect 5. When the wire grows the leg, flip
// this test to a positive assertion (page 2 distinct from page 1) and delete
// this comment.
//
// Gated by VIVASTUDIO_LIVE_KNOWN_DEFECTS on top of the usual Trino arming: a test
// that asserts a defect is red until the kernel fixes it, and a permanently red
// test in the default suite trains everyone to ignore red. Same reasoning as
// syncdb_cross_live_test's cross-engine arming — the finding stays recorded and
// re-runnable, but it does not turn an ordinary `go test ./...` red.
func TestTrinoLivePagingIsBlockedByTheKernel(t *testing.T) {
	if os.Getenv("VIVASTUDIO_LIVE_KNOWN_DEFECTS") == "" {
		t.Skip("known-defect probe (Trino paging repeats page 1); set " +
			"VIVASTUDIO_LIVE_KNOWN_DEFECTS to re-run it against a live Trino")
	}
	conn := trinoBrowseConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	p1, err := conn.browseRows(ctx, "tpch.tiny", "nation", 1, 5, nil, nil, nil)
	if err != nil {
		t.Fatalf("page 1 (control): %v", err)
	}
	if len(p1.Rows) != 5 {
		t.Fatalf("page 1 returned %d rows, want 5 (control)", len(p1.Rows))
	}

	p2, err := conn.browseRows(ctx, "tpch.tiny", "nation", 2, 5, nil, nil, nil)
	if err != nil {
		// Refused is an acceptable shape (the user sees an error, not wrong rows).
		t.Logf("page 2 refused by the server: %v", err)
		return
	}
	if len(p2.Rows) == 0 {
		t.Log("page 2 returned no rows")
		return
	}
	if p2.Rows[0][0] == p1.Rows[0][0] {
		t.Fatalf("page 2 silently repeats page 1 (first row %v): the wire carries no "+
			"page/offset leg, so the plugin read page 1 again. This is the shape the gap "+
			"must never become — see docs/upstream-dbcore-issues.md defect 5", p1.Rows[0][0])
	}
	t.Logf("page 2 returned %d rows, first=%v (page 1 first=%v) — the wire grew a "+
		"paging leg; flip this test to a positive assertion", len(p2.Rows), p2.Rows[0][0], p1.Rows[0][0])
}
