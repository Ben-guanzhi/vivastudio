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
//  2. 翻页在旧协议层没有腿（原内核缺陷 5，现已由自有通道 viva.browse 解决）。
//     旧 ConnBrowseParams 只有 {connId, table, limit, filter, sort, after}，没有
//     page/offset；内核 TrinoDialect 还渲染 Trino 拒绝的 `LIMIT n OFFSET m`。
//     自有通道 viva.browse 携带 page/pageSize/schema，并在插件端用
//     `OFFSET n ROWS FETCH FIRST m ROWS ONLY` 渲染分页尾部。
//     → TestTrinoLivePagingOverVivaBrowse 按约定改为正向断言：第 1、2 页
//       必须返回互不重复的行，且第 1 页 5 行、第 2 页 5 行。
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

// TestTrinoLivePagingOverVivaBrowse 是原缺陷 5 转正后的正向回归测试：第 1、2 页
// 各 5 行且键值互不重叠（经 viva.browse + OFFSET ... FETCH FIRST ... 渲染）。
// 若将来有人退回旧 page-1 线路或 LIMIT/OFFSET 写法，本测试立即变红。
// 布防与 TestTrinoLiveBrowseFirstPage 一致（VIVASTUDIO_PLUGIN_TRINO）。
func TestTrinoLivePagingOverVivaBrowse(t *testing.T) {
	conn := trinoBrowseConn(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	p1, err := conn.browseRows(ctx, "tpch.tiny", "nation", 1, 5, &dbSort{Col: "nationkey"}, nil, nil)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(p1.Rows) != 5 {
		t.Fatalf("page 1 returned %d rows, want 5", len(p1.Rows))
	}

	p2, err := conn.browseRows(ctx, "tpch.tiny", "nation", 2, 5, &dbSort{Col: "nationkey"}, nil, nil)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if len(p2.Rows) != 5 {
		t.Fatalf("page 2 returned %d rows, want 5", len(p2.Rows))
	}
	for _, r2 := range p2.Rows {
		for _, r1 := range p1.Rows {
			if r1[0] == r2[0] {
				t.Fatalf("page 2 row %v overlaps page 1", r2)
			}
		}
	}
	t.Logf("page 1 first=%v, page 2 first=%v — paging works over viva.browse", p1.Rows[0][0], p2.Rows[0][0])
}
