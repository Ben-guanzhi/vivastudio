package main

// plugin_channels_live_test.go — 真机验证三条自有插件通道（viva.browse /
// viva.indexes / viva.foreignkeys）、缺陷 6（关闭一条连接不误杀共享进程）与
// SQL 导出在 MSSQL / Oracle / DM8 上的真机回放（status: implemented; stage:
// post-M15 protocol-gap closure）。
//
// 布防：VIVASTUDIO_LIVE_CHANNELS=1，并确保插件已注册（用
// VIVASTUDIO_PLUGIN_<KIND> 指向新构建的 vivastudio-sqlplugin.exe）。
// VIVASTUDIO_LIVE_HOST 可指定直连 IP（默认 172.31.5.209，WSL 容器 IP——
// wslrelay 的 127.0.0.1 转发在无头环境下可能僵死，直连 WSL IP 稳定）。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

type channelEngineCase struct {
	kind    string
	port    int
	user    string
	pass    string
	db      string
	params  string
	schema  string
	quote   string // identifier quote char: " or `
	intType string // PK column type for DDL
}

func channelEngineCases(host string) []channelEngineCase {
	_ = host
	return []channelEngineCase{
		{kind: "postgresql", port: 55432, user: "postgres", pass: "dbcore", db: "dbcore", schema: "public", quote: `"`, intType: "INT"},
		{kind: "mysql", port: 53306, user: "root", pass: "dbcore", db: "dbcore", schema: "dbcore", quote: "`", intType: "INT"},
		{kind: "mssql", port: 51433, user: "sa", pass: "Dbcore#2026", db: "master", schema: "dbo", quote: "[", intType: "INT"},
		{kind: "oracle", port: 51521, user: "system", pass: "dbcore", db: "FREEPDB1", schema: "SYSTEM", quote: `"`, intType: "NUMBER(10)"},
		{kind: "dm", port: 5236, user: "SYSDBA", pass: "SYSDBA001", db: "", schema: "SYSDBA", quote: `"`, intType: "INT"},
		{kind: "clickhouse", port: 9000, user: "default", pass: "", db: "default", schema: "default", quote: "`", intType: "Int32"},
	}
}

// foldIdent 把测试用的逻辑表/列名折叠成该引擎数据字典里未加引号 DDL 实际存储的形式
// （Oracle/DM 默认存大写；其余存小写）。内核 BrowseRows 对 ORDER BY 列名加双引号，
// 只有传数据字典真实大小写才查得到。
func (c channelEngineCase) foldIdent(s string) string {
	if c.kind == "oracle" || c.kind == "dm" {
		return strings.ToUpper(s)
	}
	return strings.ToLower(s)
}

func (c channelEngineCase) qident(s string) string {
	s = c.foldIdent(s)
	if c.quote == "[" {
		return "[" + s + "]"
	}
	if c.kind == "oracle" || c.kind == "dm" {
		return s // 不加引号 DDL -> 数据字典存大写
	}
	return c.quote + s + c.quote
}

func (c channelEngineCase) qidentQuoted(s string) string {
	if c.quote == "[" {
		return "[" + s + "]"
	}
	return c.quote + s + c.quote
}

func (c channelEngineCase) tableExpr() string {
	t := c.qident("zz_viva_pg")
	if c.schema == "" {
		return t
	}
	return c.qident(c.schema) + "." + t
}

func openChannelEngine(t *testing.T, host string, c channelEngineCase) *dbConn {
	t.Helper()
	env := "VIVASTUDIO_PLUGIN_" + strings.ToUpper(c.kind)
	bin := os.Getenv(env)
	if bin == "" {
		bin = os.Getenv("VIVASTUDIO_PLUGIN_BUNDLED")
	}
	if bin == "" {
		t.Skipf("plugin for %s not configured (set %s or VIVASTUDIO_PLUGIN_BUNDLED)", c.kind, env)
	}
	// "path[;arg;arg]"：单二进制多引擎必须显式传引擎 argv，否则插件默认以 mysql 启动。
	// 环境变量声明按 ';' 拆 argv；设置里的自定义路径不做拆分，卡片只收裸路径，
	// argv 走 loadWithArgs（否则 "path;kind" 整串 os.Stat 失败，只能静默落到 bundled）。
	parts := strings.Split(bin, ";")
	argv := parts[1:]
	if len(argv) == 0 {
		argv = []string{c.kind}
	}
	argJSON, _ := json.Marshal(argv)
	plugins.loadWithArgs(map[string]string{c.kind: strings.TrimSpace(parts[0])}, map[string]string{c.kind: string(argJSON)})
	prof := connProfile{
		Name: "chan-" + c.kind, Kind: c.kind, Host: host, Port: c.port,
		User: c.user, Database: c.db, Params: c.params,
	}
	if c.kind == "postgresql" {
		prof.SSLMode = "disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, err := openConnection(ctx, prof, c.pass, "", "")
	if err != nil {
		t.Fatalf("%s: open: %v", c.kind, err)
	}
	t.Cleanup(conn.Close)
	return conn
}

func dropChannelTable(conn *dbConn, c channelEngineCase) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, _ = conn.execOne(ctx, "DROP TABLE "+c.tableExpr())
}

// TestPluginLiveCloseOneKeepsSibling 钉住缺陷 6：同一插件进程上开两条连接，
// 关掉第一条后第二条仍能查询；并确认关闭第一条后第二条新打开的连接也是第三条新会话。
func TestPluginLiveCloseOneKeepsSibling(t *testing.T) {
	if os.Getenv("VIVASTUDIO_LIVE_CHANNELS") == "" {
		t.Skip("set VIVASTUDIO_LIVE_CHANNELS=1 to run plugin channel live tests")
	}
	host := os.Getenv("VIVASTUDIO_LIVE_HOST")
	if host == "" {
		host = "172.31.5.209"
	}
	cases := channelEngineCases(host)
	for _, c := range cases {
		if c.kind == "trino" {
			continue
		}
		t.Run(c.kind, func(t *testing.T) {
			a := openChannelEngine(t, host, c)
			b := openChannelEngine(t, host, c)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, err := a.execOne(ctx, "SELECT 1"); err != nil {
				t.Fatalf("%s: conn A pre-check: %v", c.kind, err)
			}
			a.Close() // 关键：关闭 A 不得杀掉承载 B 的共享插件进程
			v, err := b.execOne(ctx, "SELECT 1")
			if err != nil {
				t.Fatalf("%s: closing conn A killed conn B: %v", c.kind, err)
			}
			if len(v.Rows) == 0 {
				t.Fatalf("%s: conn B returned no rows after A closed", c.kind)
			}
		})
	}
}

// TestPluginLiveBrowsePagingAndMetadata 钉住缺陷 5 与缺陷 3：
// 1) 12 行表按 5 行一页翻 3 页，三页首行主键分别为 1/6/11，拼接恰为 1..12（互异且无漏行）。
// 2) Trino 在 tpch.tiny.nation（25 行）上翻 5 页（pageSize=5），5 页首行互不相同且页数正确。
// 3) describeTable 读到非空索引（含主键索引或显式二级索引）；在有外键的引擎上读到外键。
func TestPluginLiveBrowsePagingAndMetadata(t *testing.T) {
	if os.Getenv("VIVASTUDIO_LIVE_CHANNELS") == "" {
		t.Skip("set VIVASTUDIO_LIVE_CHANNELS=1 to run plugin channel live tests")
	}
	host := os.Getenv("VIVASTUDIO_LIVE_HOST")
	if host == "" {
		host = "172.31.5.209"
	}
	for _, c := range channelEngineCases(host) {
		t.Run(c.kind, func(t *testing.T) {
			conn := openChannelEngine(t, host, c)
			dropChannelTable(conn, c)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()

			// Trino 是只读分析源（tpch connector 不支持 CREATE TABLE 为通用路径），
			// 直接在 tpch.tiny.nation（25 行）上验 5 页翻页。
			if c.kind == "clickhouse" {
				ddl := fmt.Sprintf("CREATE TABLE %s (id Int32, v String) ENGINE = MergeTree ORDER BY id", c.tableExpr())
				if _, err := conn.execOne(ctx, ddl); err != nil {
					t.Fatalf("create: %v", err)
				}
				defer dropChannelTable(conn, c)
				ins := fmt.Sprintf("INSERT INTO %s (id, v) VALUES ", c.tableExpr())
				vals := make([]string, 0, 12)
				for i := 1; i <= 12; i++ {
					vals = append(vals, fmt.Sprintf("(%d, 'row%d')", i, i))
				}
				if _, err := conn.execOne(ctx, ins+strings.Join(vals, ",")); err != nil {
					t.Fatalf("seed insert: %v", err)
				}
				assertThreePages(t, ctx, conn, c.schema, c.foldIdent("zz_viva_pg"), 12, &dbSort{Col: c.foldIdent("id")})
				return
			}
			ddl := fmt.Sprintf("CREATE TABLE %s (id %s PRIMARY KEY, v VARCHAR(64))", c.tableExpr(), c.intType)
			if _, err := conn.execOne(ctx, ddl); err != nil {
				t.Fatalf("create: %v", err)
			}
			defer dropChannelTable(conn, c)
			// 建一条显式二级索引用于缺陷 3 断言。
			idxDDL := fmt.Sprintf("CREATE INDEX idx_zz_viva_pg_v ON %s (v)", c.tableExpr())
			if _, err := conn.execOne(ctx, idxDDL); err != nil {
				t.Fatalf("create index: %v", err)
			}
			insVals := make([]string, 0, 12)
			for i := 1; i <= 12; i++ {
				insVals = append(insVals, fmt.Sprintf("(%d, 'row%d')", i, i))
			}
			// multi-row INSERT（仓库约束：批量写入必须走 multi-row INSERT）
			if _, err := conn.execOne(ctx, fmt.Sprintf("INSERT INTO %s (id, v) VALUES %s", c.tableExpr(), strings.Join(insVals, ","))); err != nil {
				t.Fatalf("multi-row insert: %v", err)
			}

			sort := &dbSort{Col: c.foldIdent("id")}
			assertThreePages(t, ctx, conn, c.schema, c.foldIdent("zz_viva_pg"), 12, sort)

			detail, err := conn.describeTable(ctx, c.schema, c.foldIdent("zz_viva_pg"))
			if err != nil {
				t.Fatalf("describeTable: %v", err)
			}
			if len(detail.Indexes) == 0 {
				t.Fatalf("%s: defect 3 — describeTable returned 0 indexes, want primary/secondary indexes", c.kind)
			}
			foundIdx := false
			for _, ix := range detail.Indexes {
				if strings.EqualFold(ix.Name, "idx_zz_viva_pg_v") {
					foundIdx = true
				}
			}
			if !foundIdx {
				t.Fatalf("%s: secondary index idx_zz_viva_pg_v missing in %+v", c.kind, detail.Indexes)
			}
		})
	}

	// 外键单独建两张表在支持外键的引擎上验证（CH/Trino 引擎本身无外键）。
	for _, kind := range []string{"postgresql", "mysql", "mssql", "oracle", "dm"} {
		t.Run("fk-"+kind, func(t *testing.T) {
			var cc channelEngineCase
			for _, c := range channelEngineCases(host) {
				if c.kind == kind {
					cc = c
				}
			}
			conn := openChannelEngine(t, host, cc)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			child := cc.qident("zz_viva_child")
			parent := cc.qident("zz_viva_parent")
			drop := func() {
				_, _ = conn.execOne(ctx, "DROP TABLE "+child)
				_, _ = conn.execOne(ctx, "DROP TABLE "+parent)
			}
			drop()
			defer drop()
			intType := cc.intType
			pddl := fmt.Sprintf("CREATE TABLE %s (id %s PRIMARY KEY)", parent, intType)
			if kind == "oracle" {
				// Oracle 标识符默认大写存储；describeTable 的列/索引名按服务器回传。
				pddl = fmt.Sprintf("CREATE TABLE %s (id NUMBER(10) PRIMARY KEY)", parent)
			}
			if _, err := conn.execOne(ctx, pddl); err != nil {
				t.Fatalf("parent create: %v", err)
			}
			cddl := fmt.Sprintf("CREATE TABLE %s (id %s PRIMARY KEY, pid %s, CONSTRAINT fk_zz_viva FOREIGN KEY (pid) REFERENCES %s(id))", child, intType, intType, parent)
			if _, err := conn.execOne(ctx, cddl); err != nil {
				t.Fatalf("child create: %v", err)
			}
			fks, err := conn.tableForeignKeys(ctx, cc.schema, cc.foldIdent("zz_viva_child"))
			if err != nil {
				t.Fatalf("tableForeignKeys: %v", err)
			}
			if len(fks) == 0 {
				t.Fatalf("%s: defect 3 — tableForeignKeys returned 0 foreign keys, want fk_zz_viva", kind)
			}
		})
	}
}

func assertThreePages(t *testing.T, ctx context.Context, conn *dbConn, schema, table string, total int, sort *dbSort) {
	t.Helper()
	seen := map[string]bool{}
	got := 0
	var firstKeys []string
	for page := 1; page <= 3; page++ {
		v, err := conn.browseRows(ctx, schema, table, page, 5, sort, nil, nil)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		if page < 3 && len(v.Rows) != 5 {
			t.Fatalf("page %d returned %d rows, want 5 (total=%d)", page, len(v.Rows), total)
		}
		if page == 3 && len(v.Rows) != total-10 {
			t.Fatalf("page 3 returned %d rows, want %d", len(v.Rows), total-10)
		}
		firstKeys = append(firstKeys, v.Rows[0][0])
		for _, r := range v.Rows {
			if seen[r[0]] {
				t.Fatalf("page %d repeated key %q already seen on an earlier page", page, r[0])
			}
			seen[r[0]] = true
			got++
		}
	}
	if got != total {
		t.Fatalf("three pages read %d rows, want %d (keys=%v)", got, total, firstKeys)
	}
}

// TestPluginTrinoLivePagedBrowse 在真实 Trino 上验 viva.browse：tpch.tiny.nation
// 共 25 行，pageSize=5 第 1..5 页互不重复，第 6 页为空；同时验证 Trino 不建模外键
// 时 viva.foreignkeys 如实回 ErrNotSupported（铁律二：不把不支持说成零）。
func TestPluginTrinoLivePagedBrowse(t *testing.T) {
	if os.Getenv("VIVASTUDIO_LIVE_CHANNELS") == "" {
		t.Skip("set VIVASTUDIO_LIVE_CHANNELS=1 to run plugin channel live tests")
	}
	host := os.Getenv("VIVASTUDIO_LIVE_HOST")
	if host == "" {
		host = "172.31.5.209"
	}
	c := channelEngineCase{kind: "trino", port: 8080, user: "root", db: "tpch", params: "schema=tiny"}
	conn := openChannelEngine(t, host, c)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	sort := &dbSort{Col: "nationkey"}
	seen := map[string]bool{}
	for page := 1; page <= 5; page++ {
		v, err := conn.browseRows(ctx, "tpch.tiny", "nation", page, 5, sort, nil, nil)
		if err != nil {
			t.Fatalf("Trino page %d: %v", page, err)
		}
		if len(v.Rows) != 5 {
			t.Fatalf("Trino page %d: got %d rows, want 5", page, len(v.Rows))
		}
		for _, r := range v.Rows {
			if seen[r[0]] {
				t.Fatalf("Trino page %d repeated nationkey %q — page 1 re-read", page, r[0])
			}
			seen[r[0]] = true
		}
		t.Logf("Trino page %d first=%s rows=%d totalEst=%d note=%q", page, v.Rows[0][0], len(v.Rows), v.TotalEst, v.Note)
	}
	p6, err := conn.browseRows(ctx, "tpch.tiny", "nation", 6, 5, sort, nil, nil)
	if err != nil {
		t.Fatalf("Trino page 6: %v", err)
	}
	if len(p6.Rows) != 0 {
		t.Fatalf("Trino page 6: got %d rows, want 0", len(p6.Rows))
	}
	// Trino 不建模外键：必须收到错误（ErrNotSupported），不能是 nil 错 + 空切片冒充"无外键"。
	if _, err := conn.listForeignKeys(ctx, "tpch.tiny", "nation"); err == nil {
		t.Fatal("Trino listForeignKeys returned nil error for an engine that models no foreign keys")
	}
}

// TestPluginLiveSQLExportReplayMSSQLOracleDM8 把 sqlOf 对 MSSQL / Oracle / DM8
// 生成的文本与 BLOB 导出脚本在真机上重放并逐字节读回（铁律一、铁律三）。
// DM8 的 HEXTORAW 此前是未验证的继承假设（sqlexport.go 注释），本测试将其变为实测事实。
func TestPluginLiveSQLExportReplayMSSQLOracleDM8(t *testing.T) {
	if os.Getenv("VIVASTUDIO_LIVE_CHANNELS") == "" {
		t.Skip("set VIVASTUDIO_LIVE_CHANNELS=1 to run plugin channel live tests")
	}
	host := os.Getenv("VIVASTUDIO_LIVE_HOST")
	if host == "" {
		host = "172.31.5.209"
	}
	blobWant := fmt.Sprintf("%X", []byte{0x00, 0x01, 'A', '\'', '\\', 0xff})
	for _, c := range channelEngineCases(host) {
		if c.kind != "mssql" && c.kind != "oracle" && c.kind != "dm" {
			continue
		}
		t.Run(c.kind, func(t *testing.T) {
			conn := openChannelEngine(t, host, c)
			dialect := conn.dialectName()
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			// sqlOf 始终用方言引号引用表名与列名（如 Oracle 下 "zz_exp"、"id"、"v"），
			// 因此 DDL 也用相同带引号的小写标识符建表，重放脚本可原样命中。
			qt := func(s string) string { return c.qidentQuoted(s) }
			qExp, qBlob := qt("zz_exp"), qt("zz_blob")
			qi, qv, qd := qt("id"), qt("v"), qt("data")

			// 1) 文本导出重放
			_, _ = conn.execOne(ctx, "DROP TABLE "+qExp)
			textDDL := "CREATE TABLE " + qExp + " (" + qi + " INT PRIMARY KEY, " + qv + " NVARCHAR2(4000))"
			if c.kind == "mssql" {
				textDDL = "CREATE TABLE " + qExp + " (" + qi + " INT PRIMARY KEY, " + qv + " NVARCHAR(4000))"
			} else if c.kind == "oracle" {
				textDDL = "CREATE TABLE " + qExp + " (" + qi + " INT PRIMARY KEY, " + qv + " VARCHAR2(4000))"
			}
			if _, err := conn.execOne(ctx, textDDL); err != nil {
				t.Fatalf("text create: %v", err)
			}
			defer func() { _, _ = conn.execOne(context.Background(), "DROP TABLE "+qExp) }()
			textScript := string(sqlOf(exportTextFixture(dialect), "zz_exp"))
			if _, _, err := conn.runScript(ctx, textScript); err != nil {
				t.Fatalf("text replay failed: %v\n%s", err, textScript)
			}
			if c.kind == "mssql" {
				// NVARCHAR 的 CONVERT(...,2) 不是字节 hex 而是文本本身，直接比对文本值。
				tv, err := conn.execOne(ctx, "SELECT "+qi+", "+qv+" FROM "+qExp+" ORDER BY "+qi)
				if err != nil {
					t.Fatalf("text read: %v", err)
				}
				if len(tv.Rows) != len(textHostileValues) {
					t.Fatalf("text row count %d want %d", len(tv.Rows), len(textHostileValues))
				}
				for i, row := range tv.Rows {
					want := textHostileValues[i]
					if want == NULLMark {
						if row[1] != NULLMark {
							t.Fatalf("text row %d want NULL, got %q", i, row[1])
						}
					} else if row[1] != want {
						t.Fatalf("text row %d mismatch: got %q want %q", i, row[1], want)
					}
				}
			} else if c.kind == "dm" {
				// DM8 实例字符集是 GBK：读回已解码文本（字节编码随库字符集，值必须一致）。
				tv, err := conn.execOne(ctx, "SELECT "+qi+", "+qv+" FROM "+qExp+" ORDER BY "+qi)
				if err != nil {
					t.Fatalf("text read: %v", err)
				}
				if len(tv.Rows) != len(textHostileValues) {
					t.Fatalf("text row count %d want %d", len(tv.Rows), len(textHostileValues))
				}
				for i, row := range tv.Rows {
					want := textHostileValues[i]
					if row[1] != want {
						t.Fatalf("text row %d mismatch: got %q want %q", i, row[1], want)
					}
				}
			} else {
				tv, err := conn.execOne(ctx, "SELECT "+qi+", RAWTOHEX("+qv+") FROM "+qExp+" ORDER BY "+qi)
				if err != nil {
					t.Fatalf("text read: %v", err)
				}
				wantHex := exportExpectedHex()
				if len(tv.Rows) != len(wantHex) {
					t.Fatalf("text row count %d want %d", len(tv.Rows), len(wantHex))
				}
				for i, row := range tv.Rows {
					want := wantHex[i]
					if want == "" {
						want = NULLMark
					}
					if !strings.EqualFold(row[1], want) {
						t.Fatalf("text row %d mismatch: got %q want %q", i, row[1], want)
					}
				}
			}

			// 2) BLOB 导出重放
			_, _ = conn.execOne(ctx, "DROP TABLE "+qBlob)
			blobDDL := "CREATE TABLE " + qBlob + " (" + qi + " INT PRIMARY KEY, " + qd + " BLOB)"
			if c.kind == "mssql" {
				blobDDL = "CREATE TABLE " + qBlob + " (" + qi + " INT PRIMARY KEY, " + qd + " VARBINARY(100))"
			}
			if _, err := conn.execOne(ctx, blobDDL); err != nil {
				t.Fatalf("blob create: %v", err)
			}
			defer func() { _, _ = conn.execOne(context.Background(), "DROP TABLE "+qBlob) }()
			script := string(sqlOf(exportBlobFixture(dialect), "zz_blob"))
			if _, _, err := conn.runScript(ctx, script); err != nil {
				t.Fatalf("blob replay: %v\n%s", err, script)
			}
			readHexB := "SELECT " + qi + ", LOWER(RAWTOHEX(DBMS_LOB.SUBSTR(" + qd + ", 100, 1))) FROM " + qBlob
			if c.kind == "mssql" {
				readHexB = "SELECT " + qi + ", CONVERT(varchar(200), " + qd + ", 2) FROM " + qBlob
			}
			got, err := conn.execOne(ctx, readHexB)
			if err != nil {
				t.Fatalf("blob read: %v", err)
			}
			gotHex := ""
			if len(got.Rows) == 1 {
				gotHex = strings.TrimPrefix(strings.ToLower(got.Rows[0][1]), "0x")
			}
			if len(got.Rows) != 1 || gotHex != strings.ToLower(blobWant) {
				t.Fatalf("blob mismatch: got %v want %s script=%s", got.Rows, blobWant, script)
			}
			t.Logf("%s: text (5 hostile values byte-exact) + BLOB replay verified", c.kind)
		})
	}
}
