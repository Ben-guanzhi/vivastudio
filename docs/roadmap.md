# VivaStudio 里程碑（Roadmap）

**状态**：2026-12-17 建档。建档原因：本文件此前是 **0 字节**，而 `CLAUDE.md` 要求
「里程碑明细见 docs/roadmap.md：按序推进，不跨里程碑顺手实现」——没有它，"按序"无从判定。
**内容全部来自既有记录**（BUILD.md 各批「已知限制」、`docs/dbeaver-ce-gap-analysis.md` §10.2、
`docs/upstream-dbcore-issues.md`、`docs/dialect-facts.md` §9、`docs/upstream-viva-prs.md`），
不新增任何未经确认的范围。改动本文需说明来源条目。

## 读法与纪律

- **按序推进**：一次只做一个里程碑；顺手发现的缺陷记进本文末尾「新发现待归位」，不当场改。
- **验收必须可证伪**：每个里程碑给出「什么算绿」，且绿必须是**读回数据库/读回真实响应**，
  不接受"断言没失败"（铁律一）。
- **真机优先**：引擎配方（会话视图、kill、EXPLAIN、类型映射）一律先探测后接线，
  探针测完即删，结论回填 `docs/dialect-facts.md`（铁律四）。
- **内核缺陷不绕过**：定位到 dbcore 的问题只登记 `docs/upstream-dbcore-issues.md`（铁律五）。
- **每批交付四件套**：改动文件 / 测试数量变化 / 真机或端到端证据 / 已知限制与未做清单。
- **布防方式以代码为准**：live 门禁用 `os.Getenv` 与标记文件（现为 `build/.ddl-live`），
  别凭记忆写变量名。

## 已完成（M0–M8）

DBeaver CE 复刻计划的 M0–M8 主体全部完成，逐项四道验证，明细见 BUILD.md 的
「复刻计划实施」与 P0/P1/P2 各节。能力矩阵与差距分类见
`docs/dbeaver-ce-gap-analysis.md` §3 与 §10.2（结论：可做的已做完，剩余按阻塞原因分三类）。

## M9 · 市场安装链落地 —— ✅ 完成（2026-12-17），**已提交**

来源：BUILD.md 2026-12-15 已知限制②。

- [x] 落盘名路径穿越拒绝（解析期 + 落点二次复核）
- [x] market 形状 `engine` 归一，与 legacy 一致
- [x] 兼容窗口从硬编码 `true` 改为 `settings.pluginRequireSignature`
- [x] 信任根装配点落地（`plugintrust.go`），装配失败 fail-closed 且在下载之前
- [x] `directoryDigest` 更正为「客户端不可复算」并如实标注
- [x] i18n 覆盖清单 +3 文件

验收：`plugintrust_test.go` 8 个测试（真 Ed25519 端到端、真 conformance 门禁、越界零残留）。
**收尾动作（已完成）**：原计划切成 5 个 commit，实际只能切成 2 个——`app.go` 同时含
绑定批与 M13 市场批的调用点，按文件切分会产出**不可编译的中间态**（已实测：
第一版切法里的 commit `dc380b7` 编译失败，报 `undefined: catalogLanding` /
`undefined: pluginTrust`）。现为 `58a6336`（docs）+ `fd17b81`（代码），两个提交
各自 `go build` 通过。教训记下：**分批提交必须逐个验证可编译，不能只按文件分组**。

> **关于 tag `zz-backup-main-20261217`（→ `3a7661b`）**：那是上面被废弃的**第一版切法的
> 末端**（`dc380b7 → 3acea60 → 854cd92 → 3a7661b`），不是独立工作，也不在 `main` 的历史里。
> 它被留成 tag 只因为重切时 `main` 曾指向它，移动前需要一个退路。**它与 `db3fd1e`
> 之间无需合并**（两侧不是平行线，是“废弃 vs 重做”），回滚也不是目的——列在这里
> 只为了不让人对着那个 tag 困惑。确认无需后可删。

## M10 · 八引擎真机回归复跑 —— ✅ 完成（2026-12-17，25 项 live 全绿，9 台引擎）

来源：BUILD.md 2026-12-16「八引擎真机回归（同日，欠账补齐）」——该批之后宿主又改了
绑定/导出/DDL/树三层，live 套件至今**未再跑过**（`build/.ddl-live` 不存在，全部 skip）。

1. 从 **Windows 侧真实建连**逐个确认端口可用（`Test-NetConnection` 会命中过期转发条目而误报可达）。
2. 布防并复跑：`TestDDLLiveCreateTable` / `Sync` / `IndexRecipe` / `CommentRecipe` /
   `DesignerAlter`（五引擎）+ `TestDDLLiveCatalogScopeThreeEngines` / `DesignerThreeEngines`
   （DuckDB/ClickHouse/Trino）+ `TestDDLLiveSyncIntoTrino` + `dm_live_test` +
   `oracle_plan_live_test` + `mongo_live_test` + `syncdb_cross_live_test`。
3. 任一红项：先判定是引擎事实、客户端缺陷还是内核缺陷，分别回填事实表 / 修复 / 登记 issues。

验收：live 全绿或每个红项都有归属结论；BUILD.md 记录服务器版本与实测输出。

### M10 结果

布防 → 跑 → 撤防闭环已完成；标记文件已删除并复验（未布防时相关套件回到 SKIP）。

| 套件 | 结果 |
|---|---|
| `TestDDLLiveCreateTable` / `SyncToEachEngine` / `IndexRecipe` / `CommentRecipe` / `DesignerAlter` | 五引擎（MySQL 8.4 / SQL Server 2022 / Oracle Free 23 / DM8 20241022 / PostgreSQL 16）**全 PASS** |
| `TestDDLLiveCatalogScopeThreeEngines` / `DesignerThreeEngines` / `SyncIntoTrino` | DuckDB / ClickHouse / Trino **全 PASS** |
| `TestDMLive*`（Checks / Partitions / Sessions / Locks / KillSyntax / Monitor / Grants / Isolation） | DM8 **8/8 PASS** |
| `TestOraclePlanLive` | **PASS**（图形化执行计划经真 Oracle 读回） |
| `TestMongoLiveThroughThePlugin` / `TestClickHouseLive*` / `TestTrinoLive*` | **PASS** |
| `TestSyncCrossPostgresToMySQL` | **PASS**（跨引擎同步 + 重跑去重） |
| `TestBundledPlugin*` | **PASS** |

### 本轮真发现的代码缺陷：两条「永久 skip」的 live 测试

它们不报错、不失败，只是一直连不上——最容易被当成"已覆盖"：

1. `oracle_plan_live_test.go` 写死 `Port: 1521` + 口令 `"oracle"`；真机容器发布在 **51521**、
   口令是 `dbcore`。于是「Oracle 图形化执行计划」在真机在线的日子**也永远 skip**。
   已改为 `VIVASTUDIO_LIVE_HOST` / `VIVASTUDIO_ORACLE_PORT` / `VIVASTUDIO_ORACLE_PWD` 可覆盖、
   缺省对齐真机容器；仍连不上才 skip。
2. `syncdb_cross_live_test.go` 写死 PG `5432` **且没有口令**；真机是 **55432** + 口令 `dbcore`。
   跨引擎 PG→MySQL 同步因此同样从未真跑过。已改为环境变量优先、缺省对齐真机。

### 环境侧结论（推翻旧推测）

- 上一轮整片红**确认是环境**：WSL 发行版被空闲回收 → 9 个容器集体重启 →
  `mysqld` 与 Trino `LifeCycleManager` 各走一遍 shutdown → 端口转发生效前全部拒连。
- **不是内存压力**：15Gi 总 / 9.2Gi 空闲、Swap 0、`dmesg` 无 OOM。
  与 BUILD.md 2026-12-15 的旧推测不同，已改记。
- 有效对策：WSL 内挂 `sleep infinity` 常驻进程 + 等各服务自报就绪
  （`pg_isready` / `mysqladmin ping` / `sqlcmd SELECT 1` / Trino `/v1/info`=200）→
  8/8 端口从 Windows 侧全通，跑批 17–32s。
- `viva-mongo` 曾 `Exited (0)` 44 小时，需 `docker start viva-mongo`；不影响其他引擎。

### M10 中间记录（保留作反面证据）

按上面的步骤布防跑了三轮，标记文件已删除（已复验：未布防时八个 `TestDDLLive*` 全部 SKIP，
不会把红项留给下一次普通 `go test ./...`）。观测到的事实：

- **容器 Up 但 `StartedAt` 同一个时刻**（`restart=unless-stopped` 集体拉起），
  WSL 内 `free -h` 显示 15Gi 总 / 9.2Gi 空闲 / Swap 0 使用，`dmesg` 无 OOM 记录
  ——**不是内存压力**，与 BUILD.md 2026-12-15 那条「WSL 内存压力」的旧推测不同。
- **Windows→WSL 的 localhost 转发在分钟级闪断**：同一批端口一次探测 6/8 通（9000/5236/51433/53306/51521/8123），
  下一轮 go 测试全部 `connectex: 目标机器拒绝`；改用 VM 地址 `172.31.5.209` 则**全部超时**（不可路由）。
  已按 BUILD.md 的对策在 WSL 内挂 `sleep infinity` 常驻进程，仍然闪断。
- **容器内的服务自己在重启循环**：`dbcore-mysql` 日志给出 `mysqld: Shutdown complete` 之后
  entrypoint 又起一遍；`trino-probe` 日志给出 `LifeCycleManager Shutdown Hook … JVM is shutting down`
  之后重新 `exec launcher run`。所以 MySQL 的 `mysqladmin ping` 报 socket 不存在、
  Trino 的 `localhost:8080` curl 返回 000。
- 唯一稳定通过的是不需要网络的 DuckDB 子用例（`TestDDLLiveCatalogScopeThreeEngines/duckdb`、
  `TestDDLLiveDesignerThreeEngines/duckdb` 三轮均 PASS）。

**当时的结论**：没有任何一项红是客户端代码的证据，**也不许把它当作通过**。
后续处置见上面的「M10 结果」——环境弄稳后 25 项 live 全绿。

## M11 · 内核四条缺陷推进 —— ✅ 2026-12-31 全部合入（dbcore v0.22.0，PR #7/#8/#9/#12/#13/#14/#15）

来源：`docs/upstream-dbcore-issues.md` 跟踪表。**2026-12-18 更新**：五条缺陷（含
M14 期间新增的缺陷 5）已全部建成上游 issue，链接登记进跟踪表：

- 缺陷 1 DM8 列目录 `ToUpper`（`dm/catalog.go:34-35`）→ [dbcore#2](https://github.com/Ben-guanzhi/dbcore/issues/2) + [PR #7](https://github.com/Ben-guanzhi/dbcore/pull/7)（**已 push + 提 PR**，本地 `go build`/`vet`/`test` 通过）
- 缺陷 2 MSSQL nvarchar 长度折半（`mssql/mssql.go:502`）→ [dbcore#3](https://github.com/Ben-guanzhi/dbcore/issues/3) + [PR #8](https://github.com/Ben-guanzhi/dbcore/pull/8)（**已 push + 提 PR**，含测试更正：旧测试把错误前提锁死，必须同步改）
- 缺陷 3 插件连接 `ListIndexes`/`ListForeignKeys` 恒 `ErrNotSupported`（`plugindriver/conndriver.go:404-412`）→ [dbcore#4](https://github.com/Ben-guanzhi/dbcore/issues/4) + [PR #13](https://github.com/Ben-guanzhi/dbcore/pull/13)（**已合入 v0.22.0**，宿主改走内核 `Conn.ListIndexes`/`ListForeignKeys`）
- 缺陷 4 连接态线协议不带 schema（宿主已用 `catalogScope` 绕过，内核修好后删除该映射）→ [dbcore#5](https://github.com/Ben-guanzhi/dbcore/issues/5) + [PR #9](https://github.com/Ben-guanzhi/dbcore/pull/9)（**已 push + 提 PR**，`ConnRef`/`ConnTableRef` 加 `Schema`，`omitempty` 向后兼容）
- 缺陷 5 浏览线协议无翻页腿 + Trino 方言分页语法（`connproto.go:163-171`、`trino/dialect.go:36-44`）→ [dbcore#6](https://github.com/Ben-guanzhi/dbcore/issues/6) + [PR #14](https://github.com/Ben-guanzhi/dbcore/pull/14)（**已合入 v0.22.0**，宿主删 `viva.browse` 通道改走 `Conn.BrowseRows`）

中英双语的提交说明：`docs/upstream-patches/cover-email.md`（草稿），**已作为评论发在
issue #2 下**（含 PR 对照表与复现环境说明）；#2/#3/#5 下各补了一条指向对应 PR 的评论。

验收（已达成的代码部分）：上游 issue 链接已登记进表 ✅；全部 PR 已合入 v0.22.0 ✅；
宿主绕行已按各条「移除条件」清理（`build-log/038.md`）；服务端语句终止的真机端到端
复验仍待容器布防（`VIVASTUDIO_LIVE_CHANNELS=1`，环境项）。
**边界**：dbcore 是兄弟仓库——本次经用户授权 push 了三个分支并提 PR（#7/#8/#9），
真机复跑（对活服务器读回验证）待容器环境可用后补。

**2026-12-21 真机复跑（容器环境可用后补）**：
- **缺陷 1（DM8 quoted-lowercase，PR #7）**：切 `fix/db1-dm8-case-sensitive-columns`，
  `TestDMLive*` 7 项全绿（活 DM8 20241022）；另写一次性探针证明修复生效——
  quoted-lowercase 表名 `ListColumns` 返回 2 列（修复前 upper-case 参数找不到）。
- **缺陷 4（线协议 schema，PR #9）**：切 `fix/db4-conn-wire-schema`，
  `go build`/`vet`/`test` 全套绿；live 连接层 `TestLiveOpenSQL`（mysql/postgres）
  与 `TestLiveWriteExecutesOnce` 通过。
- **缺陷 2（MSSQL nvarchar 折半，PR #8）**：切 `fix/db2-mssql-nvarchar-length`，
  `go build`/`vet` 绿；回归测试 `TestSqlTypeExprDoesNotHalveUnicodeLength` 钉住修复点。
  ~~**真机 contract 套件未跑**：Windows 侧对 51433/51521 的端口转发持续失效
  （容器健康、WSL 内部通、docker 重启无效），属已知环境问题，与分支代码无关。~~
  **2026-12-21 补跑全绿**：重建 PG 容器后 Windows loopback 55432 恢复，MSSQL/Oracle
  改走 WSL IP（172.31.5.209）直连。`TestMSSQLContract` 20 子测试全绿（`ok 0.786s`，
  仅 `browse_keyset_filter` 正确 skip）；`TestLiveOpenSQL` 四引擎（mysql/postgres/
  mssql/oracle）全绿；Oracle 需 `-tags oracle`（go-ora 驱动注册是构建可选项）。
  **M11 三个 PR 的真机复跑至此全部补齐。**

## M12 · i18n 分批扩清单 —— ✅ 完成（2026-12-17，非测试文件全部纳入）

来源：BUILD.md 2026-12-15 已知限制③（覆盖清单外仍有约 48 个含 CJK 的源文件，
`monitor.go` 的指标标签直接上屏不经 `tr()`）。

**结果**：六批做完，**所有含 CJK 字面量的非测试源文件都已纳入门禁**（复核：清单外的
非测试文件里，唯一剩下的缺口是 `aifix.go` 的一条空字符串 `""` —— 正则误匹配，已在
门禁里跳过空串）。覆盖清单从 62 → **110 个文件**。

| 批次 | 文件 | 补的词条 |
|---|---|---|
| 一 | 19 个「缺 0 条」文件（highlight/sessions/aiprivacy/aicommand/… ） | 0（本就齐，只是没入清单） |
| 二 | 索引/外键/CHECK/建表/ER 导出/模板/连接存储 18 个 | 57 |
| 三 | 快捷键名、SSH 错误、表设计器预览、注释编辑器 4 个 | 31 |
| 四 | 代理隧道（SOCKS5/HTTP CONNECT）、VQB 反向解析 2 个 | 35 |
| 五 | 导入格式解析（XLSX/JSON/XML）、**监控指标标签** 2 个 | 47 |
| 六 | 连接层错误、CSV 导入、市场授权/结算面板 2 个 | 46 |

**顺带修掉门禁自身的一个缺陷**：`TestTranslationCoverage` 的注释写着「Skip comments」，
实现却在扫**整个文件**——注释里举的字符串会被当成缺词条的界面文案（`comment.go` 注释里
的 `"订单表: it's tricky"` 就误报过），逼人把夹具样例塞进词典，正是假绿的反面。
现在先剥 Go 注释再扫，并新增 `TestStripGoComments` 六条自测钉住两个方向
（注释里的引号不参与扫描；字符串里的 `//`、转义 `\"`、反引号里的注释符都要原样保留）。

验收：`TestTranslationCoverage` 每次入清单后立即跑绿；**没有为过门禁删过任何文案**。
剩余未覆盖的全是 `_test.go` 里的夹具数据（测试输入不是界面文案，不应进词典）。

**2026-12-17 后续（遗留③）**：`monitor_ui.go` 的指标标签此前直接 `ui.Text(c, metric.Label)`
没过 `tr()`——词条补了也用不上。已改为 `tr(metric.Label)` 并加
`TestMonitorMetricLabelsAreTranslated`（983→984）。曾尝试写一条通行的「有没有过 tr()」
门禁：跑出 297 条，抽查确认多是 `fmt.Errorf` 错误文案与变量实参，噪声过大，**已删除**，
结论记在 BUILD.md。其余渲染处未系统排查。

## M13 · 市场收尾：单请求合并与信任引导 —— [OK] 完成（2026-12-19 信任策略拍板收口）

来源：BUILD.md 2026-12-15 限制④ + M9 已知限制①④。

- [x] `plugCat` / `plugExt` 合并为一次 GET。**做法不是加共享缓存，而是让一次读取带回两半**
      （`catalogLanding{plugins, extensions}`）：一个 effect、一次请求，两半在同一个结果里
      落地，天然同进同退，也不会出现「插件列表已刷新、扩展还是旧的」的半新半旧状态。
      `plugExtKey`/`plugExt` 两个字段删除，`page.go` 少一处 effect 声明。
      新增断言：httptest 计数**必须恰好 1 次**；并验证过旧形态会数到 2，所以这条断言抓得住回归。
      与实现不符的旧注释一并删除。
- [x] 信任引导策略决定（**2026-12-19 拍板**）：三项均维持现状——不内置发行方公钥、
      不抓取 `sbom.uri`、兼容窗口默认开。决策与理由成文进 `docs/plugin-market.md`
      「信任引导策略」一节。信任引导链本体（`plugintrust.go`）早已落地，无剩余代码工作。

验收：一次目录读取只发一个请求（httptest 计数断言）；信任决策成文进 `docs/plugin-market.md`。

## M14 · 方言事实补全 —— ✅ 完成（2026-12-17 → 12-18，五项全部真机测完）

来源：`docs/dialect-facts.md` §9「待验证」（不许当事实用）。
**§9 现已全部勾完（无 `- [ ]` 残留）**，所以本里程碑收口。五批的标题与日期：
① 会话视图与 kill（四家）② CH/Trino 会话 ③ MSSQL nvarchar 折半触发条件
④ Trino connector 分层与分页语法 ⑤ CH/Trino 主键与 `ORDER BY` 语义。
期间附带查出并处置了三个真缺陷（会话页列出后台进程、插件浏览丢 schema、
翻页静默重复第一页）与一批事实更正。

验收（按本文自己的标准「服务器 + 版本 + 读回什么」）逐节核过：
§7.1 带 PG 16 / MySQL 8.4.13 / SQL Server 2022 / Oracle Free 23，§7.2 带
ClickHouse 24.8.14.39 / Trino 476，§6.1 带 24.8.14.39，§8.1/§8.2 带 Trino 476；
每节的结论都写着读回了什么（行数 / 列值 / 错码），不是「命令没报错」。
探针脚本全部测完即删（铁律四）。

**遗留两项，均已于 2026-12-21 收口**（详见「新发现待归位」与 BUILD.md 2026-12-21 日志）：
建表/同步路径的空值性已归一到 `wrapNullable` 显式包装（活 24.8 真机验证，+1 回归测试）；
CH 的 `allow_nullable_key` 打开后的行为已测并回填 `docs/dialect-facts.md` §6.1。

- [x] PostgreSQL / MySQL / SQL Server / Oracle 四家的**会话视图与 kill 语句**真机探测并回填
      （`docs/dialect-facts.md` §7 / §7.1）。**探针顺带查出一个真缺陷并已修**：会话页把服务器
      自己的后台进程也列了出来（PG 5 行、Oracle 83 行里绝大多数），且它们的 NULL 列显示成 `␀`。
      修法：PG 加 `backend_type = 'client backend'`、Oracle 加 `TYPE = 'USER'` 并格式化
      `logon_time`；新增 `TestSessionListExcludesServerBackgroundProcesses`（979→980）。
- [x] ClickHouse（`system.processes`）与 Trino（`system.runtime.queries`）的会话视图与 kill
      真机探测并**接入**（`docs/dialect-facts.md` §7 / §7.2）。关键事实：ClickHouse 没有连接级
      会话、只有运行中的查询；Trino 的 `system.runtime.queries` 含全部历史（实测 52 行 vs
      1 行 RUNNING），必须按 state 过滤。ClickHouse 对不存在的 query_id **返回成功**，
      所以「没报错」不等于「kill 到了」。新增 2 个测试（980→982）。
- [x] MSSQL nvarchar 折半的触发条件（与 M11 缺陷 2 同源）→ **2026-12-17 真机实测**：对所有
      长度为正整数的定长 `nchar`/`nvarchar` 生效（`nvarchar(200)`→`nvarchar(100)`、
      `nchar(20)`→`nchar(10)`）；`nvarchar(max)` 与 `varchar` 不折。回填
      `dialect-facts.md` §9 与 `upstream-dbcore-issues.md` 缺陷 2「触发条件」小节。
- [x] Trino 除 `memory` 外的 connector 行为 → **2026-12-17 真机实测**（tpch / tpcds）：
      读路径全 catalog 一致，**写路径逐 connector 而定**（tpch/tpcds 的 CREATE/INSERT/DROP
      全拒，memory 全通）；非 memory 的 `information_schema` 里**没有** `table_constraints`。
      回填 `dialect-facts.md` §8.1。**探测顺带查出两个缺陷**：① 插件的浏览 handler 把
      schema 硬编码成空串（Trino 每一页都失败）——已修，有回归证明；
      ② **浏览线协议没有翻页腿，翻页静默重复第一页**（不报错）——属内核，登记为
      缺陷 5，客户端不绕过。另测出 Trino 的分页是 `OFFSET n ROWS FETCH FIRST m ROWS ONLY`，
      内核渲染的 `LIMIT m OFFSET n` 被解析器拒（§8.2）。
- [x] Trino / ClickHouse 的「主键」与 `ORDER BY` 语义是否需在向导区分
      → **2026-12-17 真机实测（ClickHouse 24.8.14.39）**，结论回填
      `docs/dialect-facts.md` §6.1：两个概念确实不同（`sorting_key` 与 `primary_key` 是
      两个独立目录字段，可不同），但**向导的映射落在两者相等的特例上**，所以
      **不需拆成两个输入**。真正的语义差在另一处：排序键**不去重**（实测 `ORDER BY id`
      的表灌 3 行同 `id` 全部落地，`total=3, uniqExact(id)=1`），而其它引擎的「主键」
      会拒重复值；且 CH 根本没有 `UNIQUE`（列级与表级都被解析器拒）。
      所以交付的是**告知而非拆字段**：`create_table_ui.go` 在 CH 且勾了主键时显示
      一行说明，`TestCreateTableClickHouseKeyIsSortingNotUniqueness` 钉住语句形态
      （主键进 `ORDER BY`、不出 `PRIMARY KEY`）与「只在 CH 出现」两个方向。
      顺带测出 CH 的空值性走 `DEFAULT NULL`（读回 `Nullable(T)`）而 `NOT NULL` 是空操作
      （§6.1 末）。**2026-12-18 重测推翻了本项初版的两个说法**：初版写「`NOT NULL`
      静默忽略所以「可空」勾选在 CH 上无效」——错，客户端在可空列上发的是
      `DEFAULT NULL`，而 CH 把它解析成可空标记，所以勾选**是生效的**，两种草稿
      建出的是不同的表；初版又写「`INSERT … NULL` 被静默改写成 `0`」——只对数值列
      成立，`Nullable(String)` 列上 NULL 原样存下（读回 `\N`）。
      **本轮未做**：建表/同步路径靠 `DEFAULT NULL` 副作用生效，而设计器路径用
      `wrapNullable` 显式包装，两条路该不该归一需拍板（§6.1 末）。
      **2026-12-21 已拍板归一**：`createTableDDL` 对 CH 改走 `wrapNullable` 显式包装
      （活 24.8 真机验证读回 `Nullable(String)`、NULL 原样往返，+1 回归测试），
      详见 BUILD.md 2026-12-21 日志。

验收：每条事实带「服务器 + 版本 + 读回什么」，探针测完即删。

## M15 · viva 上游 PR 推进 —— [OK] 五项全部已合并；#646 于 2026-12-22 以 `c59034a9` 合入，语义收窄为「仅无修饰键 Return 路由」

来源：`docs/upstream-viva-prs.md`（PaintLine / TableRowTinter / HeaderTooltips+Hint /
EffectState.Cancel 等导出）。规则：每次升级 viva 版本重建副本后重新应用；
**没有实际 PR 链接的项不得标记完成**。

**2026-12-18 提交前审计推翻了原前提**：viva 上游 main 已从 v0.6.5 前进到 v0.7.1
（+50 提交，重构为 `base/`+`components/`），逐项对照 fork 改动后：

| fork 改动（v0.6.5） | 当前 main 状态 |
|---|---|
| 导出 `TextareaSnapshot.PaintLine` | **已上游化**（`components` 已有该字段 + 测试）；**但声明式路径设不进去**——`FieldArea` 内部建 snapshot、`Field` 无此字段，钩子仍是死的 |
| `Field` → `PaintLine` 透传 | **仍缺**（本次提交补上） |
| `KeyHandler`/`NavKeys`/`OnKeyArea` | 已被 main 的 `Box.OnKey`+`NavigationKeys` 取代（但仅 TextField，TextArea 会 panic） |
| `bindDone`/`Changed` | **已上游化**（main `Field` 有 `changed` + `Box.Changed`） |
| `RequestFocus` | **已上游化**（main 有 `Box.RequestFocus()`） |
| `SingleLine` | **已合并** [#646](https://github.com/vivaui/viva/pull/646) → 合并提交 `c59034a9`（2026-12-22）。2026-12-21 按评审重写为 `EnterRouting`，合入版再收窄为**仅无修饰键 Return** 路由（见下「2026-12-22 合并版收窄」） |
| `TableRowTinter` | **已提交** [#647](https://github.com/vivaui/viva/pull/647) |
| `HeaderTooltips` + tooltip 守卫 | **已提交** [#648](https://github.com/vivaui/viva/pull/648) |
| `EffectState.Cancel()` 导出 | **已提交** [#645](https://github.com/vivaui/viva/pull/645) |
| `Tree` content `(i, Box)` | 已被 main 的 `LabelFor(RowID(i))` + `PaintTreeRow` 取代 |

**已提交（五个独立 PR，均按 main 新架构逐个评估，非照 v0.6.5 补丁直接提）**：

| PR | 改动 | 分支 | 可证伪验证 |
|---|---|---|---|
| [#644](https://github.com/vivaui/viva/pull/644) | `Field.PaintLine` 声明式透传到 `FieldArea` | `feat/field-paintline-passthrough` | 去掉透传即红 |
| [#645](https://github.com/vivaui/viva/pull/645) | `EffectState.Cancel` 导出（用户侧按钮可停运行中的 effect） | `feat/effect-state-cancel` | 去掉 `Cancel` 即编译失败 |
| [#646](https://github.com/vivaui/viva/pull/646) | `Box.EnterRouting` 声明式 setter（补全弹层打开时把 Return 路由给应用；2026-12-21 按评审从 `SingleLine` 重写） | `feat/textarea-singleline` | 去掉 `EnterRouting` 即红 |
| [#647](https://github.com/vivaui/viva/pull/647) | `base.TableRowTinter` 可选行底色接口（数据网格标记改动/错误行） | `feat/table-row-tinter` | 撤掉消费即红 |
| [#648](https://github.com/vivaui/viva/pull/648) | `TableSpec.HeaderTooltips` + tooltip 守卫放宽（表头承载 tooltip） | `feat/header-tooltips` | 撤掉守卫即红 |

五项均：`go build`/`go vet` 干净，全量 `base`+`ui` 套件除既有的
`TestTheGuideMentionsEveryMethod`（`Box.Fit`，与 clean main 同样红、无关）外全绿；
每项新测试都先做可证伪验证（撤掉改动对应测试必红）再提交。
`docs/upstream-viva-prs.md` 的跟踪表已同步这五个 PR 号。

**已清理**：fork 上两条基于 v0.6.5 的过时分支 `feat/textarea-paintline`、
`feat/field-paintline` 已删除（本地 + 远端 API）。

**2026-12-19 合并与返工**：
- **已合并四项**：#644（`Field.PaintLine` 透传）、#645（`EffectState.Cancel`）、
  #647（`TableRowTinter`，合并提交 `796803c1`）、#648（`HeaderTooltips`，合并提交
  `d104a382`）。维护者 t8y2 在 #647/#648 确认「will be released in the next version」。
- **#646 仍 open**，当日完成三件返工：
  1. **rebase 到最新 main**：原分支基于过时的本地 main（落后 origin 13 提交），
     与已合并的 #644 在 `base/field_test.go` 同址冲突——解法是让两个测试并存
     （PaintLine 测试保留 main 侧，SingleLine 测试另起函数），rebase 后两测试均 PASS。
  2. **补 `cmd/viva/templates/textarea.go.txt` 再生成**：PR 改了 `components/textarea.go`
     但没跑 `go run ./tools/componentgen`，CI `test (3)` 的
     `TestGeneratedRecipesAreCurrent`/`TestInstalledRecipesMatchReferenceSource` 红。
     再生成后两测试绿。
  3. **修 #648 的 `lint` 红**：`ui/table_header_tooltip_test.go` 缺末尾换行，
     `gofmt -l .` 不过；补换行后 lint 绿。
- **CI 结论**：三 PR 现仅剩与 main HEAD 同红的既有项（`darwin`/`web`/`dev-attributes`，
  即 `TestTheGuideMentionsEveryMethod`（`Box.Fit`）、`TestCoveredWindowPaintsWithoutBlockingOnDrawable`、
  `TestSwitchHitWithSetsItsCursor`），已逐条与 main 的 check 日志对照确认非本 PR 引入。
- **dbcore 侧同步**：三个内核修复 PR（#7/#8/#9）当日 rebase 到 `chore/gofmt-hygiene`
  （该分支修掉 CI `gofmt -l` 报的五个文件），rebase 后三 PR 的
  `Go (fmt / vet / build / test / race)` 与 `Smoke tier` 全绿。
- **移除条件未变**：等上游发布包含全部改动的下一个 minor 版本，再删 `replace` 与
  `viva-local/` 副本；发布前不得提前删补丁（`docs/upstream-viva-prs.md` 规则）。

**2026-12-21 #646 按维护者评审重写（`SingleLine` → `EnterRouting`）**：
- **评审结论**：维护者 t8y2 对原 `Box.SingleLine`（把 `components/textarea.go:91` 的
  `Multiline` 翻成 `false`）给出 `CHANGES_REQUESTED`，三条阻塞理由：
  1. `Multiline:false` 连带开启**单行粘贴折叠**（`app/painter.go` 的 `!Multiline` 守卫、
     darwin `native.m`、Linux 中键粘贴），补全弹层打开时粘贴多行 SQL 会**静默丢换行**；
  2. 逐帧翻转 `Multiline` 会改变平台文本输入状态——Windows 上算「替换输入」并**取消进行中的
     IME 组合**（`ime_windows.go`），AT-SPI / `aria-multiline` 在单/多行间翻转，**打断 CJK 输入**；
  3. 要求**保持多行**、另加**显式 Enter 路由策略**，并覆盖四例：Return 到达应用 / 多行粘贴保留 /
     IME 组合提交 / 弹层关闭后恢复换行。
- **重写做法**：删除 `SingleLine`，新增独立 `Box.EnterRouting(on bool)`（`TextField` 上为 no-op）。
  textarea **恒多行**（`components/textarea.go:91` 的 `Multiline:true` 不动），故粘贴折叠、IME、
  无障碍全部不受影响。标志贯穿全栈：`gfx.HitOptions`/`Hit` → 组件快照与 hit →
  `window.TextInputContext`/`TextInput` → 平台契约 → painter → driver 按键分发
  （`enterRoutingKey`，置于 IME 组合判断**之后**，组合中 Return 仍归 IME）→ darwin/Linux/Windows/web 四个后端。
  darwin 新增 `viva_text_input_should_interpret_key_ex`（带 `enter_routing`），Windows `textKey` 与
  web keydown 各自把 Return 早退给应用，headless driver 以 `enterRoutingKey` 镜像。
  关键坑：`app/painter.go` 的 `samePlatformTextInput` 必须比 `EnterRouting`——漏掉它时标志变化被判「无变化」，
  `nativeText.EnterRouting` 永远是 false，整条链静默失效（首版漏了，`TestCompletionEnterAppliesAndCloses` 抓到）。
  第二个同类坑（2026-12-22 查全平台会话相等时发现）：darwin 的 `sameTextInputPresentation` 也没比
  `NavigationKeys`/`EnterRouting`。它决定 `textInputAlreadyUpdated` 是否直接返回，而这两个标志正是从
  `TextInput` 读进 `_textEnterRouting`/`_textNavigationKeys` 的，漏比时文本事件驱动的重绘会跳更新，
  native 永远收不到新值。已补；Linux（`sameLinuxTextSession`）本就比了 `EnterRouting`。
- **测试**：`TestDriverEnterRoutingSendsReturnToTheApplication`（app）一例覆盖评审要求的四例
  （Return 路由、IME 提交候选不路由不换行、关闭后恢复换行；多行粘贴因 `Multiline` 恒真而结构上不受影响）。
  本仓库只验到 Go 侧：客户端两个端到端用例 `TestCompletionOpenPasteKeepsLineBreaks` /
  `TestCompletionOpenEnterKeepsTheInputMethod` 走真实 headless driver。
  另补 base（setter 到达快照）、components（hit 携带标志）、reloadwire（codec 往返）、darwin
  （`should_interpret_key_ex`）四组。
- **验证**：`go build`/`go vet` 干净（linux+windows；darwin cgo 文件解析干净、新 darwin 测试在 macOS CI 跑）；
  **2026-12-22 本地复验**：`go build`/`go vet`/viva vet 全绿，主套件 + `-race` + 插件 module 全绿，
  `check-viva-parity.ps1` PASS（22 个文件）；darwin 仍无本地 cgo 工具链（无 clang），两处比较修复只做静态检查。
- **2026-12-22 合并版收窄**：`c59034a9` 合入后语义是「**仅无修饰键（modifiers == 0）的 Return** 路由给应用」，
  Shift+Enter 仍是换行——弹层打开时用户仍能按 Shift+Enter 换行而不误选候选。四处后端随之加入修饰键判定：
  darwin `native.m` 把 `_textEnterRouting && viva_modifier_flags(event.modifierFlags) == 0` 传给 `_ex`；
  Linux 加 `event.Modifiers == 0`；Windows `textKey` 加 `mods == 0`（Shift 继续走 `textCommandWith` 的
  `TextInsertLineBreak`）；web a11y 分支拆成「plain Return 应用 + Shift 留给编辑器」两段。driver 同样加
  `modifiers == 0`。本地副本已按此对齐，并补端到端用例 `TestCompletionOpenShiftEnterInsertsALineBreak`
  （撤掉 `modifiers == 0` 即红，实测报 `Shift+Enter ... "sessions "`）。
  上游侧（`fork/feat/textarea-singleline`，维护者在那条分支上追加了 `SelectAllOnFocus` 与 reentrant-redraw
  两批 main 改动后合入）：`app`/`base`/`components`/`gfx`/`window`/`reloadwire`/`devreload`/`interaction` 全绿，
  唯一红 `TestCheckboxCheckIsCenteredInWindowsPixels` 与 clean main 同红、无关。
- **登记的 main 既有缺陷（未顺手修）**：main 自身 CI 自 `25ba90d7`（find bar tooltips）起 `test (3)` 即红——
  `cmd/viva/templates/find_bar.go.txt` 未随 `components/find_bar.go` 的 `Hint: name` 再生成
  （`TestGeneratedRecipesAreCurrent`/`TestInstalledRecipesMatchReferenceSource` 红）。与本 PR 无关，
  按「不跨里程碑顺手实现」「无关既有失败只登记不修」规则，仅登记于此与 `docs/upstream-viva-prs.md`。

## 非目标（沿用差距分析 §6）

Eclipse 式第三方扩展点生态、100+ 引擎、企业 Kerberos/LDAP/SSO、PL/SQL 与 T-SQL 调试器、
像素级视觉复刻。

## 新发现待归位

- **2026-12-26 架构研读对照盘点发现（详表与验收见 `docs/remaining-gaps-analysis.md`）**：
  - **第 1 项（当日已收口）**：`architecture-studies.md:37,57,67,81,285` 与 `sessions_ui.go:6,17,21`
    注释/表格把已落地的能力表、执行溯源、统一任务面板、DM8 会话/锁误写为「储备项/未接线」，
    已修正为当前事实。
  - **B2 执行用途无运行期消费者（2026-12-26 已收口）**：所有 DB effect 均挂 `WithExecContext`；
    `ExecContextFrom` 在运行面板显示用途徽标（`evolution-plan.md` §2.1.1）；残余仅服务端
    自动归因未做。
  - **B3 取消链残留**：browse 翻页不注册 `queryCancels` 且无停止按钮、`cancelQuery` 空表兜底
    `target.cancel()` 取消连接 scope —— **两项 2026-12-26 已修**（`evolution-plan.md` §6.2）；
     ~~宿主从不调用 `MethodConnCancel`，插件侧 `requestId` 精确取消 handler 不可达（上游
    `abandonNotify` 只发 connId，仍待上游 PR）。~~ —— 2026-12-31 收口：dbcore v0.22.0
   PR #15 让 `abandonNotify` 带 `requestId`，宿主取消链 `cancelQuery`/`cancelBrowse` →
   run ctx → `abandonNotify` → 插件按 `requestId` 取消，`TestPluginCancelQueryNotifiesPluginRequest` 绿。
  - **B4 死代码与重复逻辑**：`probeTxState`、`ddlImplicitCommitNote` 已接线并纳入
    `sessionscope.go` i18n 门禁（2026-12-26，`evolution-plan.md` §4.1）；DDL 隐式提交
    内联副本已消除；`sessionRegistry.get` 保留供测试与注册一致性使用。
    **Dual 档已落地**；服务端探针仍待真机容器可达。
  - **B6 i18n 覆盖清单缺口（2026-12-26 已核销）**：`sessionscope.go` 入清单且串走 `tr()`；
    `aifix.go` 中文为 LLM prompt 模板非 UI 文案，不纳入门禁。
  - **B1 维护表键拼写不一致（随第 2 项一并核修）**：`maintenance.go:107` TRUNCATE 的 `Engines` 写
    `"postgresql"`，而 `maintenanceActions` 用 `kernelKind`（postgres）查表，该键永不命中。

- ~~**本地副本仍在用被上游驳回的 `SingleLine` 方案，客户端带病上线**~~ → **2026-12-21 已迁移为
  `EnterRouting`，本条关闭**：`viva-local/` 副本与客户端 `layout.go` 全部改用 `EnterRouting`
  （textarea 命中恒多行，仅把 Return 路由给应用），`SingleLine` 已从副本与客户端删除；
  新增两个端到端测试钉住旧方案的病——`TestCompletionOpenPasteKeepsLineBreaks`（弹层打开时粘贴
  多行 SQL 保留换行）与 `TestCompletionOpenEnterKeepsTheInputMethod`（组合中 Return 提交候选文本、
  不关闭弹层、不插换行）。白名单扩到 22 个文件（新增 `web/web.go` 与 `windows/keys_windows.go`）。
- **插件引擎的翻页静默重复第一页**（2026-12-17 发现，不报错）：`ConnBrowseParams` 没有
  page/offset 字段，插件端把 Page 恒当 1。影响面包括**整库同步与导出的分页循环**
  （它们走 `readTableRows`）——源表超过一页时会反复读到第一页。
  已登记为内核缺陷 5（`docs/upstream-dbcore-issues.md`）。
  - **2026-12-17 已端到端复现**（原本只按代码路径推断）：PG（55432）→ MySQL（53306），
    2500 行源表（3 页）。**导出**写出 100000 行、其中不同行只有 1000 行（跑到导出上限，
    不是短文件）；**同步**在 120s 内读了 7,463,000 行、只插入 1000 行（循环不收敛，靠主键
    去重跳过重复行，所以不写坏数据但永不结束）；目标库读回 `COUNT=1000, MIN=0, MAX=999`。
    **边界**：源表 ≤ 1000 行（一页）时两条路径均正常（30 行源表实测目标 30 行、文件 30 行）。
    证据与建议修复已写进 `docs/upstream-dbcore-issues.md` 缺陷 5 的「对整库同步与导出的
    影响面」一节；探针文件按铁律四已删。
- **插件线单页浏览不慢，慢的是逐行往返**（2026-12-17 实测，**与内核缺陷 5 无关**）：
  缺陷 5 的复现过程里顺带量到的两件事，分开记以免混淆：
  - **浏览本身很快**：PG→MySQL 方向，单页 100 / 300 / 1000 行分别 **13.3 / 10.6 / 20.9 ms**
    返回（`browseRows` 直接调用，3000 行源表）。所以「插件线上一页 1000 行要很久」这个说法
    **不成立**，别照它优化。
  - **慢的是每条语句一次进程往返**：用「一行一条 INSERT」经插件线灌 2500 行数据，
    10 分钟未跑完；而改用 multi-row INSERT（500 行一条）或绕开插件线（`psql` / `mysql`
    客户端 stdin）后，同一份数据秒级灌完。**结论：批量写入必须走 multi-row，
    逐行 INSERT 在插件线上是分钟级到十分钟级。**
  - 一处未查清的：同步循环在 2500 行源表上 120s 只推进到 7.46M 行读（其中大部分是
    缺陷 5 造成的重复读）。它本身是不是瓶颈，得等缺陷 5 修好、循环真能收敛后重测才能
    下结论——现在把「慢」归给同步循环会是错的归因。
- ~~**建表向导的「可空」勾选在 ClickHouse 上无效**~~ → **2026-12-18 重测推翻，本条作废**。
  初版写「`createTableDDL` 拼的 `NOT NULL` 被 CH 静默忽略，所以可空勾选无效」，
  错在只对照了 `String NOT NULL` 与 `String`，**漏了客户端在可空列上实际发的是
  `DEFAULT NULL`**——而 CH 把它解析成可空标记（读回 `Nullable(String)`，
  `default_kind=DEFAULT`）。实测：可空/不可空两种草稿建出**不同的表**，且
  `INSERT … NULL` 在 `Nullable(String)` 列上存的是真 NULL（读回 `\N`）。
  完整事实与对照表见 `docs/dialect-facts.md` §6.1 末。
  **留下的真问题小得多**：同一条空值性有两条表达路径——设计器用 `wrapNullable`
  显式包 `Nullable(T)`，建表/同步靠 `DEFAULT NULL` 副作用。今天两者结果一致，
  但后者是**依赖副作用而非意图**，该不该归一属体验/一致性问题，不是缺陷。
  **2026-12-21 已拍板归一**：`createTableDDL` 对 CH 改走 `wrapNullable` 显式包装
  （活 24.8 真机验证读回 `Nullable(String)`、NULL 原样往返，+1 回归测试），
  详见 BUILD.md 2026-12-21 日志。
  （另：初版还写「同步靠 `portableColumnType` 映射类型，空值性同样不落地」，
  也不成立——`syncTargetType` 虽无 CH 分支，但 `TEXT`/`BIGINT`/`DOUBLE PRECISION`
  在 CH 上实测都能建（别名，分别展开为 `String`/`Int64`/`Float64`）。
  **2026-12-18 复核更正**：这里曾写「`TEXT` 读回 `Nullable(String)`」——那个
  `Nullable` 来自同一行的 `DEFAULT NULL`，不是 `TEXT`；纯 `TEXT` 读回 `String`。）
  建议归位：前两条属**工程约束**（可进 CLAUDE.md 的「工程约束」或 BUILD.md），
  第三条是**待测项**，不应急着改代码。
  **2026-12-21 已归位**：前两条进 CLAUDE.md「工程约束」；第三条（`allow_nullable_key`）
  已测并回填 `docs/dialect-facts.md` §6.1（见下条）。
- ~~**ClickHouse 的 `allow_nullable_key` 打开后行为未测**~~ → **2026-12-21 已测并回填**
  （活 24.8.14.39 探针，测完即删）：默认关闭时 `ORDER BY` 可空列 `Code 44` 拒绝；
  `SETTINGS allow_nullable_key = 1` 时建表成功（`sorting_key=a`、`primary_key=a`），
  `INSERT … NULL` 成功读回 `\N`。当前路径仍碰不到（主键列按约定不可空），**接线前无需改**；
  将来若允许用户自选排序列，把该 setting 加进 `ENGINE = MergeTree` 语句即可。
  已回填 `docs/dialect-facts.md` §6.1「已探测」小节。
- ~~工作区根目录 09:21 生成的 `vivastudio.exe` 权限拒绝写入，`go build ./...` 的产物拷贝步骤因此
  失败（编译本身正常，写 `build\` 正常）。属环境残留，待清理后复验。~~ →
  **2026-12-19 复验已消**：根目录 `vivastudio.exe` 现可写，`go build -o build\vivastudio.exe .`
  成功（31,034,368 字节），`build\` 无 DuckDB 残渣。环境残留已清，无需再跟。
 - ~~**一次未复现的红**：11:2x 那轮全套报 FAIL 且耗时 126.6s~~ → **已归因**：就是 M10
   查明的 WSL 回收/容器重启窗口，套件里若干用例卡在超时上把时长拖到 126s。环境弄稳后
   M10 全套与普通全套各跑多轮均绿（27–32s），不再复现。教训保留：当时把输出截断成最后三行、
   没抓到测试名，是取证失误。
- ~~仓库内仍有约 18 个文件 `gofmt -l` 报差异，逐文件看是 CRLF/行内空格造成的整文件重写；
  与 M12 的扩批不同类，是否统一 normalize 需一次独立决定（会污染功能 diff）。~~
  → **2026-12-19 查清并分流**，两类问题性质不同，别再混为一谈：
  - **工作树里 `gofmt -l` 报 91 个文件，但其中 79 个是 checkout 假象，不是债**：
    `core.autocrlf=true` 把仓库里（LF）的文件检出成 CRLF，`gofmt` 要 LF，于是整文件
    报差异。逐个取 `git show HEAD:<file>` 的**已提交 blob** 复跑 `gofmt -l`，这 79 个
    **blob 全是 clean 的**。所以「normalize 会污染功能 diff」这一顾虑对这 79 个成立——
    动它们只会把 CRLF 假象写成一次无意义的大 diff。**处置：不动**。
  - **另 12 个是真格式债**（blob 级 `gofmt -l` 也红），纯对齐/空格/缺末尾换行：
    `catalog_objects_test.go er_test.go errloc_test.go exportfmt_test.go importfmt.go
    importfmt_test.go kv_test.go market30_test.go metacache.go scriptstore_test.go
    sqlruns.go tree_render_test.go`。已 `gofmt -w` 修掉（28+/29-，无语义），
    `go build`/`vet`/DoD 测试全绿后单独提交。CI 无 gofmt 步骤，所以这条债此前只能靠人工发现。
 - ~~live 跑批会在 `build\` 留 DuckDB 数据文件（`zz_cat.duckdb`），**待做**：
   让 `TestDDLLive*` 的清理覆盖这个产物~~ → **2026-12-18 查出真问题，比原待做严重**。
   残渣已不复现（代码已改成 `t.TempDir()`），但**那个改动把三条 live 测试改红了，
   而没人发现** —— live 默认 skip，于是「消除手工残渣」的改动静态地弄坏了一条
   本来能跑的测试。详见下一条。
- **DuckDB 在 `t.TempDir()` 里打不开库，而在项目目录下能开**（2026-12-18 实测，
  **当日已修并真机验证**，见本条末尾「2026-12-18 已修并真机验证」）：布防跑
  `TestDDLLiveCatalogScopeThreeEngines` / `TestDDLLiveDesignerThreeEngines`
  时，三个子测试全红，DuckDB 那条报（下例路径已略去用户名与测试号的随机段，
  其余逐字原样）：

  ```
  duckdb error: IO Error: Cannot open file "C:\Users\<user>\AppData\Local\Temp\
  TestDDLLiveCatalogScopeThreeEngines2018562793\001\zz_cat.duckdb": 拒绝访问
  ```

  两个可搜索的钩子故意留着：**`拒绝访问`**（Windows 的原词，不是「拒绍」——
  引文里的错字会让这条再也 grep 不回来）与叶子目录名 **`001`**
  （`t.TempDir()` 在子测试里的形状，实测得到）。
  另注意服务器回的是 **GBK 字节**，在 UTF-8 终端里显示为乱码（`ܡ` 一类），
  搜乱码也搜不到——要搜就搜 `Cannot open file` 或 `拒绝访问`。

  **已收窄到「目录位置」这一个变量**（对照实验，同一个插件二进制、同一段代码；
  该二进制比源码旧 20 分钟，但 `db3fd1e` 只改了 `BrowseRows` 一行、不经过
  `connOpen`，所以不影响本表——已查，详参 BUILD.md 本轮日志）：

  | 路径 | 结果 |
  |---|---|
  | `t.TempDir()` 下的文件 | ❌ 拒绝访问 |
  | Temp 下**普通已有目录**（非 `t.TempDir()` 建的） | ❌ 同样失败 |
  | 正斜杠 / 反斜杠 / 预建空文件 | ❌ 三种形态全失败（所以不是路径格式） |
  | `build\`（项目目录） | ✅ 打开成功 |

  即变量是 **C: 的 Temp vs D: 的项目目录**，不是目录本身、也不是路径写法。

  **已排除的因**：① 不是 ACL —— 当前用户对 `Temp` 有完全控制权（`icacls` 复核），
  且 `os.OpenFile(O_RDWR|O_CREATE)` / 写入 / 重开 / 建 `.wal` / `os.Rename`
  在同一目录里**全部成功**，只有 DuckDB 失败；② 不是宿主没驱动（驱动在插件里，
  报的是 DuckDB 自己的错而非 `no factory`）；③ 不是传递链丢路径
  （`engines.go:385` → `main.go:785` 两端都核过）。

  **未定的是根因**，所以没登记成内核缺陷 —— 按铁律五登记的前提是「定位到行」，
  而我还差一步（试过重定向 `TEMP`/`TMP` 到可写目录，无效，但不确定子进程是否
  真的继承到了；DuckDB 绑定是 `marcboeker/go-duckdb v1.8.5`，CGO）。
  搜到的同型现象（Java 绑定报 `AccessDeniedException: …\temp\libduckdb_java*.so`）
  指向「DuckDB 在 Windows 上要往 temp 写它的库文件」，但**那是推测不是实测**，
  不当事实用。

  **下一步该做的（不是改代码，是先把它修回可验）**：把 DuckDB 的 live 路径换回
  项目目录下的固定名（像其它引擎那样用容器），并在测试结束时删除；或给
  `t.TempDir()` 那个改动补上真机验证。

  **2026-12-18 补强**：上述对照实验已用**重建后的最新二进制**重跑，结论不变
  （仍打不开）——所以「过期二进制」这个干扰项已实测排除，不再只是代码路径推断。
  顺带修了一个真问题：三个 live 测试文件缺「二进制新鲜度」门禁（而
  `bundled_plugin_e2e_test.go` 一直有），过期二进制下它们照跑、报出的错看起来
  像引擎事实。已改为复用既有的 `pluginArtifactStale()`，并**双向验过**（过期时
  skip 并点名 `main.go`；重建后不再触发、报真错）。详参 BUILD.md 2026-12-18 日志。

  **影响面的准确边界**（实跑数出来的，不是估的）：受影响的是**一条子测试跨两个
  测试函数**——`TestDDLLiveCatalogScopeThreeEngines/duckdb` 与
  `TestDDLLiveDesignerThreeEngines/duckdb`，各红一次。它们各自同批的另两个引擎
  （ClickHouse / Trino）同时红是**因为容器没起**，与本条无关，别混在一起归因。
  其余 6 个 `TestDDLLive*`（`ddl_live_test.go`）经 `grep` 确认不用 DuckDB，不受影响。
  而因为 live 默认 skip，**红色不会自己被发现**——这正是它能默默变红的原因。

  **2026-12-18 已修并真机验证**：`ddlCatalogEngines` 的 DuckDB 文件从
  `t.TempDir()`（在 C: 的 Temp 下，DuckDB 打不开）改到 `build\` 下、文件名带测试名
  （两个调用方互不污染）、`t.Cleanup` 删除（不留残渣）。布防实跑：
  `TestDDLLiveCatalogScopeThreeEngines/duckdb` 与 `TestDDLLiveDesignerThreeEngines/duckdb`
  **均 PASS**（catalog 读回 `id:INTEGER, note:VARCHAR`；designer 空值性按草稿落地），
  跑完 `build\` 无 `zz_cat*.duckdb` 残渣，撤防后 live 正确 SKIP。DoD 全套
  （`go build`/`vet` + 带 skip 名单的 `go test ./...`）绿（34.6s）。
  附带观察到一条**与本条无关**的环境噪声：首次冷启动插件子进程偶发
  `plugindriver: no banner after 10s`（插件进程预热超时），重跑即过——不是路径问题，
  是插件冷启动抖动；记在这里以免下次误把它归到 DuckDB 路径上。
