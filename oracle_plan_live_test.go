package main

// oracle_plan_live_test.go — Oracle graphical execution plan verified against
// a REAL Oracle instance (system/FREEPDB1 on localhost:1521). Unlike the pure
// parser test, this drives the client's own EXPLAIN PLAN + DBMS_XPLAN path,
// so it proves the dialect recipe and the parser agree with the server.
//
// Prerequisites: start poly-oracle and use service FREEPDB1, user system.
//
// 2026-12-17：地址/口令改为「环境变量优先、缺省值对齐本机真机容器」。
// 原来把 1521 与口令 "oracle" 写死，而本机容器发布在 51521、口令是 dbcore，
// 于是这条测试在真机在线的日子里也永远 skip —— 一条永远 skip 的 live 测试
// 与没有这条测试等价。VIVASTUDIO_LIVE_HOST / VIVASTUDIO_ORACLE_PORT /
// VIVASTUDIO_ORACLE_PWD 可覆盖；仍未连通时照旧 skip（不冒充通过）。

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// oraclePlanTarget 返回这条测试要连的 Oracle 地址与口令。
func oraclePlanTarget() (host string, port int, pwd string) {
	host, port, pwd = "127.0.0.1", 51521, "dbcore"
	if h := strings.TrimSpace(os.Getenv("VIVASTUDIO_LIVE_HOST")); h != "" {
		host = h
	}
	if p := strings.TrimSpace(os.Getenv("VIVASTUDIO_ORACLE_PORT")); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			port = n
		}
	}
	if v := os.Getenv("VIVASTUDIO_ORACLE_PWD"); v != "" {
		pwd = v
	}
	return host, port, pwd
}

func TestOraclePlanLive(t *testing.T) {
	plugins.load()
	host, port, pwd := oraclePlanTarget()
	profile := connProfile{
		Name: "oracle-plan-live", Kind: "oracle", Host: host, Port: port,
		User: "system", Database: "FREEPDB1",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	conn, err := openConnection(ctx, profile, pwd, "", "")
	if err != nil {
		t.Skipf("no live Oracle (system/FREEPDB1@%s:%d): %v", host, port, err)
	}
	defer conn.Close()
	// Seed a table if one is not already present from an earlier run.
	if _, err := conn.execOne(ctx, "CREATE TABLE VIVA_PLAN_PROBE (id NUMBER PRIMARY KEY, name VARCHAR2(64))"); err != nil {
		if !strings.Contains(err.Error(), "ORA-00955") {
			t.Fatalf("seed: %v", err)
		}
	}
	if _, err := conn.execOne(ctx, "EXPLAIN PLAN FOR SELECT * FROM VIVA_PLAN_PROBE WHERE id = 1"); err != nil {
		t.Fatalf("explain plan: %v", err)
	}
	view, err := conn.execOne(ctx, "SELECT * FROM TABLE(DBMS_XPLAN.DISPLAY(NULL, NULL, 'ALL'))")
	if err != nil {
		t.Fatalf("display: %v", err)
	}
	var b strings.Builder
	for _, row := range view.Rows {
		b.WriteString(strings.Join(row, " | "))
		b.WriteByte('\n')
	}
	root, err := parseOraclePlan(b.String())
	if err != nil {
		t.Fatalf("parse live Oracle plan: %v", err)
	}
	if root.Kind != "SELECT STATEMENT" {
		t.Fatalf("root kind = %q, want SELECT STATEMENT", root.Kind)
	}
	if planRows(root) < 2 {
		t.Fatalf("plan rows = %d, want at least root + one operator", planRows(root))
	}
	if len(planFlatten(root)) < 2 {
		t.Fatal("plan tree has no child operators")
	}
}
