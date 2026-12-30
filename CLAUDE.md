# VivaStudio（DBeaver CE 复刻，Go 桌面客户端）

宿主只内置 SQLite/Redis；其余 10 个引擎走 `cmd/viva-sqlplugin`（独立 Go module）；
UI 框架在 `viva-local/`（go.mod replace，改动须留 README）。
发布包固定两个可执行文件：`vivastudio.exe` + `vivastudio-sqlplugin.exe`。

## 铁律（违反任一条，产出作废）
1. 不许假绿：断言必须读回数据库，不得靠 skip 冒充通过。
2. 缺哪格给哪格：不把"没有"说成零，不返回空列表冒充"无"。
3. 永不拼接 SQL：用户字节走绑定参数，标识符按方言引用（`ident.go` 唯一规则）。
4. 方言差异是语义：先查 `docs/dialect-facts.md`，表里没有就先探针（测完即删）再写实现。
5. 内核缺陷不绕过：登记 `docs/upstream-dbcore-issues.md`，不用客户端 hack 掩盖。

## 工程约束
- 宿主与插件的协议不可破坏兼容。
- 文件保持小而聚焦，文件头部写状态与阶段。
- 凭证不进源码、文档、日志。
- 禁止 sleep / 忙等等待 UI 就绪，用条件变量或事件。
- **插件引擎走内核连接态 wire（dbcore v0.22.0，2026-12-31 收口）**：
  翻页 `Conn.BrowseRows`（`ConnBrowseParams` 带 page/offset + keyset 抑制，Trino 方言渲染
  `OFFSET n ROWS FETCH FIRST m ROWS ONLY`；无 `TotalEst`，页脚只显示 `page N`）；
  索引/外键 `Conn.ListIndexes`/`ListForeignKeys`（wire 名 `viva.indexes`/`viva.foreignkeys`）；
  关连接 `Conn.Close()` → `closeConn`（仅 unknown-method 回退 `close`）；
  取消 `cancelQuery`/`cancelBrowse` 取消 run ctx → 内核 `abandonNotify` 发 `cancel`+`requestId`
  （插件按 requestId 只取消那一条请求，兄弟查询不受影响）。
  不再自建 `viva.browse` 通道，不再直发 `closeConn`。插件侧 `catalogScope` 仅作默认 scope 兜底
  （`scopeFor`：调用方传真实 schema 则透传，传 "" 或数据库标签仍落到它；connBrowse wire 无 schema）。
- **批量写入必须走 multi-row INSERT**：逐行 INSERT 经插件线是分钟级到十分钟级
  （2500 行 10 分钟未跑完），multi-row（500 行一条）或绕开插件线后秒级。
  单页浏览本身不慢（1000 行约 21 ms），慢的是每条语句一次进程往返。

## 开工
读 `docs/build-log/README.md` 最新一篇 → `BUILD.md`（构建说明）→ `docs/dbeaver-ce-gap-analysis.md`。
里程碑明细见 `docs/roadmap.md`：按序推进，不跨里程碑顺手实现。
引擎配方（会话视图、kill、EXPLAIN）必须真机逐条探测后再接线。

## DoD
```bash
# 前两条无条件全绿。
go build ./... && go vet ./...
go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .   # 版本以 CI 锁的为准

# 判绿用这条（剪贴板竞态的 skip 原因与两组实测见下；名单以 ci.yml 为准）
go test -count=1 -skip "TestCopyTableName|TestCopySelectedRowOnly|TestCopyResultAsClipboard|TestCopyResultAsKinds|TestSortThenCopyMatchesDisplayOrder" ./...

(cd cmd/viva-sqlplugin && GOWORK=off go vet ./... && GOWORK=off go test -count=1 ./...)
```
裸 `go test -count=1 ./...` 也会跑，但它不是判绿依据（下面有实测）。插件 module 是独立的
go.mod，根目录的 `go test ./...` **永远进不去它**，所以最后那行不是重复，是必需。

**五个剪贴板测试可以 skip，但它们不是“可忽略的失败”**：
`TestCopyTableName` / `TestCopySelectedRowOnly` / `TestCopyResultAsClipboard` /
`TestCopyResultAsKinds` / `TestSortThenCopyMatchesDisplayOrder`
直接读写操作系统剪贴板，在无头/高负载环境下有写后读竞态（读到上一次复制的内容，
甚至 `Access is denied`），**单跑又通过**。2026-12-17 同一命令、同一份代码、紧挨着跑的
**两组独立样本都红绿交替**（所以它是环境竞态，不是真缺陷）：

- 样本 A（3 轮）：`FAIL TestCopySelectedRowOnly`（`27.4s`）→ `ok 26.4s` →
  `FAIL TestCopySelectedRowOnly`（`26.8s`）。
- 样本 B（14 轮）：8 红 6 绿；`TestCopyResultAsKinds` 与 `TestCopySelectedRowOnly`
  各出现多次，**有一轮同时红两个**。

这五个里的**任意一个**都可能单独或同时红，所以报在这五个之内就按竞态处理；
**报在这五个之外**才当真缺陷查，别往这五个里归——否则这张 skip 名单会变成新的假绿
入口（铁律一）。反过来说，不要因为“报的不是 `TestCopySelectedRowOnly`”就怀疑
名单——样本 B 里它只占一半。

判绿的名单**以 `ci.yml` 为权威源**（它同时用于 `-skip` 与 `-race` 两个步骤），本文件只是引用。
`docs/verification.md`、`BUILD.md` 与 `build-release.ps1` 已与之对齐。**不再往第三处复制这份名单**：历史上分叉过
（`build-release.ps1` 曾只跳 3 个、CI 跳 5 个），那时发布构建与 CI 不再等价。若名单变了，
改 `ci.yml` 并同步本文件与 `docs/verification.md`，而不是新增一份。

live 测试默认 skip。布防有**两类机制**，本句旧版只提了前者（“以 `os.Getenv` 为准”），
而我自己就因漏了后者而误读过一次 SKIP（2026-12-18，详 docs/build-log/）：

1. **环境变量**（`os.Getenv`）—— 变量名以代码为准，别凭记忆写。
2. **标记文件**（`os.Stat`）—— **而且有两个，彼此不同**：
   `build/.ddl-live`（`ddl_live_test.go` / `ddl_catalog_live_test.go`）与
   `build/.cross-sync-live`（`syncdb_cross_live_test.go`）。
   **只布防前者跑后者，它会 SKIP 而看上去像「跑过了、被什么东西拦住了」**。
   两类 skip 的文案现在都点名了原因（`not armed (no build/.xxx-live marker)`
   vs `plugin binary predates cmd/viva-sqlplugin/...`），**看文案就能分辨，不要猜**。
交付必须含：改动文件 / 测试数量变化 / 真机证据 / **已知限制与未做清单**。

## 沟通
结论先行：做了什么、验证了什么、还差什么。
不确定就说不确定，引用文件/行号/服务器版本作证据。
