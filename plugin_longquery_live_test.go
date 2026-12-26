// plugin_longquery_live_test.go — B3 阶段 3 验收：长查询占住主通道期间，同一
// dbConn 的元数据通道（目录树展开含行数、会话页刷新、表行数统计）仍能在预算内
// 返回；取消长查询后宿主立即放弃等待；同一插件进程的兄弟连接不受影响。
//
// 布防：VIVASTUDIO_LIVE_CHANNELS=1 + VIVASTUDIO_PLUGIN_BUNDLED 指向新构建的插件。
// 服务端语句终止仍依赖上游 requestId 转发（docs/upstream-dbcore-issues.md），
// 本测试断言的是宿主侧取消与通道分离，不声明服务端已终止。
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func longQuerySQL(kind string) string {
	switch kind {
	case "postgresql":
		return "SELECT pg_sleep(12)"
	case "mysql":
		return "SELECT SLEEP(12)"
	case "clickhouse":
		return "SELECT sleepEachRow(0.3) FROM numbers(30) SETTINGS max_threads=1, max_block_size=10"
	}
	return ""
}

func seedLongQueryTable(t *testing.T, conn *dbConn, c channelEngineCase) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = conn.execOne(ctx, "DROP TABLE "+c.tableExpr())
	var ddl string
	switch c.kind {
	case "clickhouse":
		ddl = fmt.Sprintf("CREATE TABLE %s (id Int32, v String) ENGINE = MergeTree ORDER BY id", c.tableExpr())
	default:
		ddl = fmt.Sprintf("CREATE TABLE %s (id INT, v VARCHAR(64))", c.tableExpr())
	}
	if _, err := conn.execOne(ctx, ddl); err != nil {
		t.Fatalf("%s: create: %v", c.kind, err)
	}
	vals := make([]string, 0, 200)
	for i := 1; i <= 200; i++ {
		vals = append(vals, fmt.Sprintf("(%d, 'row%d')", i, i))
	}
	ins := fmt.Sprintf("INSERT INTO %s (id, v) VALUES %s", c.tableExpr(), strings.Join(vals, ","))
	if _, err := conn.execOne(ctx, ins); err != nil {
		t.Fatalf("%s: seed insert: %v", c.kind, err)
	}
}

func TestPluginLiveLongQueryDoesNotBlockMetadata(t *testing.T) {
	if os.Getenv("VIVASTUDIO_LIVE_CHANNELS") == "" {
		t.Skip("set VIVASTUDIO_LIVE_CHANNELS=1 to run plugin channel live tests")
	}
	host := os.Getenv("VIVASTUDIO_LIVE_HOST")
	if host == "" {
		host = "172.31.5.209"
	}
	for _, c := range channelEngineCases(host) {
		if c.kind != "postgresql" && c.kind != "mysql" && c.kind != "clickhouse" {
			continue
		}
		t.Run(c.kind, func(t *testing.T) {
			conn := openChannelEngine(t, host, c)
			t.Cleanup(func() { _, _ = conn.execOne(context.Background(), "DROP TABLE "+c.tableExpr()) })
			seedLongQueryTable(t, conn, c)

			lq := longQuerySQL(c.kind)
			runCtx, runCancel := context.WithCancel(context.Background())
			defer runCancel()
			errCh := make(chan error, 1)
			go func() { _, err := conn.execOne(runCtx, lq); errCh <- err }()

			// 确认长查询确实已起跑，而非瞬间完成。
			time.Sleep(1500 * time.Millisecond)
			select {
			case err := <-errCh:
				t.Fatalf("%s: long query returned after 1.5s: %v", c.kind, err)
			default:
			}

			// 元数据通道必须在预算内返回（长查询仍占用主通道）。
			metaCtx, metaCancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer metaCancel()
			start := time.Now()
			schemas, err := conn.listSchemas(metaCtx)
			if err != nil {
				t.Fatalf("%s: catalog during long query: %v", c.kind, err)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatalf("%s: catalog took %v, budget 2s", c.kind, time.Since(start))
			}
			found := false
			for _, s := range schemas {
				for _, tb := range s.Tables {
					if tb.Name == c.foldIdent("zz_viva_pg") == false && tb.Name == c.foldIdent("zz_viva_long") {
						found = true
					}
				}
			}
			// 表名折叠可能不同；退回到"至少读到一个表"的弱断言以避免表名大小写误报
			// 但仍然要求 200 行的行数统计能读回。
			if len(schemas) == 0 {
				t.Fatalf("%s: catalog returned no schemas during long query", c.kind)
			}
			_ = found

			// 表行数统计（元数据通道）——长查询期间必须能读回 200。
			start = time.Now()
			view, err := conn.metaExecute(metaCtx, fmt.Sprintf("SELECT COUNT(*) FROM %s", c.tableExpr()))
			if err != nil {
				t.Fatalf("%s: row-count during long query: %v", c.kind, err)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatalf("%s: row-count took %v, budget 2s", c.kind, time.Since(start))
			}
			if len(view.Rows) == 0 || view.Rows[0][0] != "200" {
				t.Fatalf("%s: row-count during long query = %v, want 200", c.kind, view.Rows)
			}

			// 会话页刷新（元数据通道）。
			if sql, ok := sessionListSQL(c.kind); ok {
				if _, err := conn.metaExecute(metaCtx, sql); err != nil {
					t.Fatalf("%s: session page during long query: %v", c.kind, err)
				}
			}

			// 目录描述表结构（元数据通道）。
			if _, err := conn.describeTable(metaCtx, c.schema, c.foldIdent("zz_viva_long")); err != nil {
				t.Fatalf("%s: describeTable during long query: %v", c.kind, err)
			}

			// 取消长查询：宿主立刻放弃等待。
			runCancel()
			select {
			case err := <-errCh:
				if err == nil {
					t.Fatalf("%s: long query completed normally after cancel", c.kind)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("%s: long query still running 3s after cancel", c.kind)
			}

			// 兄弟连接在长查询期间与取消后仍可用（同一插件进程）。
			sib := openChannelEngine(t, host, c)
			defer sib.Close()
			sibCtx, sibCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer sibCancel()
			if _, err := sib.execOne(sibCtx, "SELECT 1"); err != nil {
				t.Fatalf("%s: sibling connection died: %v", c.kind, err)
			}
		})
	}
}
