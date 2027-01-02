# VivaStudio 演进计划（架构研读落地版）

**状态**：2026-12-25 建档。本文把 [`architecture-studies.md`](architecture-studies.md) 的外部架构研读转成**按序、可证伪、不越当前里程碑**的演进路线。

**与既有文档的关系（权威顺序）**：
1. [`CLAUDE.md`](../CLAUDE.md)：五条铁律、工程约束、DoD 命令、live 布防两类机制。
2. [`docs/roadmap.md`](roadmap.md)：M0–M15 已建档里程碑，按序推进、不跨里程碑顺手实现。
3. [`docs/dbeaver-ce-gap-analysis.md`](dbeaver-ce-gap-analysis.md) §6：明确非目标（不做 OSGi/Eclipse 插件生态、100+ 引擎、企业 Kerberos/SSO、PL/SQL 与 T-SQL 调试器、像素级复刻、VCS/Git 集成）。
4. 本文：**只在上述边界内**提出后续里程碑候选与前置检查，不重述已完成能力。
5. [`evolution-plan-2.md`](evolution-plan-2.md)（2026-12-26 起）：本文各阶段收口后的第二程（收口 → 减负 → 解锁），带进度表与待决策项。

**现状基线（2026-12-25 工作树）**：M0–M10、M12–M15 完成；M11 三条宿主侧绕行（内核缺陷 3/5/6）已提 dbcore PR #12/#13/#14（CI 全绿，待合并发版），宿主侧绕行仍生效。当前 `main` 最近提交 `839bdfc`（`viva.browse`/`viva.indexes`/`viva.foreignkeys` + 直发 `closeConn`）。

---

## 0. 总纲：从外部学来的四条取舍

| 原则 | 外部证据 | 本仓落地形态 |
|---|---|---|
| **进程隔离 + 严格握手 + 显式不支持** | Beekeeper Utility、DbGate child processes、tmux `PROTOCOL_VERSION`、FoundationDB `api_version`、Chat2DB §9 | `cmd/viva-sqlplugin` + `Banner{Proto,Version}` 校验 + `ErrNotSupported`（已具备） |
| **内容哈希绑定 + 拒绝时保留最后有效状态** | Git object ID、Nix store path、Prisma `contractHash`、Envoy NACK、Thompson | `plugincatalog.go` SHA-256/Ed25519、`effects.go` runID 丢弃过期结果（已具备） |
| **确定性前置闸门，不靠提示词** | Claude `PreToolUse`、Codex approvals、Veesker Safety Layer | `ident.go`、`writeGuard`、`syncdb.go:599` 无主键拒绝、只读连接（已具备，继续挂在真实执行路径） |
| **边界加 shim、上游缺陷不绕过** | SQLite VFS shim、Envoy 版本偏斜警告 | `viva.*` 自有通道 + `docs/upstream-dbcore-issues.md` + 上游 PR（已具备） |

**明确不演进的方向**：OSGi 插件扩展点、Wasm 扩展运行时、Electron/Web 双端、OCI 客户端绑定、完整 Agent 工具循环与 MCP server 生态、中间模型 IR 跨引擎迁移、VCS 集成、分布式事务/Raft。

---

## 1. 阶段 0：上游收口（前置，不新增功能）

**目标**：等 dbcore 合并发版后，按 `docs/upstream-dbcore-issues.md` 各行「移除条件」收敛宿主侧绕行，消除 `cmd/viva-sqlplugin/main.go:495` 的 schema 协议缺口。

| 步骤 | 依据 | 验收（可证伪） |
|---|---|---|
| 0.1 跟踪 PR #12/#13/#14（缺陷 6/3/5）合并与发版 | `BUILD.md` 2026-12-25 节；本仓 `CLAUDE.md` 工程约束 | 上游发版版本号确定，三条 PR 均合入 |
| 0.2 升级 dbcore 依赖，按「移除条件」逐条删除 `viva.browse` 中仅用于绕行的 Trino 分页尾部渲染与 `catalogScope` 兜底 | `docs/upstream-dbcore-issues.md`；`cmd/viva-sqlplugin/main.go:495` 注释 | 真机重跑 `TestPluginLiveBrowsePagingAndMetadata`、`TestTrinoLivePagingOverVivaBrowse`、`TestPluginLiveCloseOneKeepsSibling` 全绿；`ConnBrowseParams.Schema` 能透传到插件 |
| 0.3 保留自有 `viva.*` 方法作为「显式命名契约」还是完全回退内核，按当时第 3/5/6 号移除条件决定；无论哪种，**宿主与插件二进制必须同版本配对**（`plugindriver.Banner` 严格校验不放松） | Envoy xDS PGV 版本偏斜教训 | 旧插件二进制配新宿主应被明确拒绝，不静默错误 |

**DoD**：`CLAUDE.md` 四道验证全绿（含插件独立 module）。

---

## 2. 阶段 1：能力声明表（高收益、低风险、不动协议）

**外部依据**：Beekeeper `CLIENTS.disabledFeatures` + `supports(feature)`；RustGrid「可隐藏优于置灰」；DBeaver `FEATURE_*`/`visibleIf`。
**当前痛点**：引擎能力散落在 `kernelKind` 分支与各 `*_ui.go` 的 `if` 里；M14 期间 Trino/ClickHouse 多次踩到漏分支（见 `docs/roadmap.md` M14、`docs/dialect-facts.md`）。

**范围**：
- 新增单一能力表（如 `capabilities.go` + `capabilities_test.go`），把现有已判定能力逐项迁入：`session`/`locks`/`monitor`/`isolation`/`comments`/`check`/`partitionBrowse`/`cancelQuery`/`indexes`/`foreignkeys`/`triggers`/`export`/`import`/`sqlPreview` 等。
- 表须与 `docs/dbeaver-ce-gap-analysis.md` §10.2a 实测矩阵和 `docs/dialect-facts.md` 一致；**不支持就是显式 unsupported，不返回空集合冒充**（铁律二）。
- UI 显隐与禁用文案统一由表驱动；隐藏优先于置灰（RustGrid 取向）。

**验收**：
- 表驱动测试覆盖 12 引擎 × 全部能力，断言与 §10.2a 矩阵逐格一致；
- 由能力表回归驱动既有 UI 测试（如 `connection_switch_test.go`、`i18n_coverage_test.go`）；
- 真机对 Trino 外键断言「非 nil 错误 + 界面隐藏」，不弹空列表。

**不动**：不改 `dbConn`、不改 `model`、不改插件线；不跨到阶段 2。

### 1.1 实施记录（2026-12-26，阶段 1 收口）

| 项 | 落地 | 验证 |
|---|---|---|
| 12 引擎能力表 | `capabilities.go` 补 `duckdb`（`Comment`/`Maintenance`）与 `mongo`（全 false），`capabilities_test.go` 增「表覆盖全部注册引擎」门禁；`indexfk_test.go` §10.2a 矩阵扩到 12 引擎，`docs/dbeaver-ce-gap-analysis.md` §10.2a 同步扩行并补 ⁷/⁸ 注 | `capabilities_test.go` 4 项 + `TestEngineCapabilityMatrixPerKind` 全绿；DuckDB 本地文件真机探针读回注释与 TRUNCATE 后行数（`docs/dialect-facts.md` §8.3） |
| 「隐藏优于置灰」 | `visibleTabs`/`visibleSessionView` 由能力表驱动：`resultsPane` 按连接隐藏 `tabSessions`（无会话/锁/监控能力）与 `tabKV`（非 KV-only），当前 tab 不可见时回退；`sessionsPane` 只渲染引擎支持的子视图并在切换连接时纠正 `sessMode`。程序化入口仍保留显式 unsupported 错误（铁律二） | `sessions_ui_test.go` `TestVisibleTabsFollowCapabilityTable`、`TestSessionsPaneShowsStates` 更新后全绿 |
| 接线与缺陷修复 | `comment.go` DuckDB `COMMENT ON`；`maintenance.go` DuckDB 的 ANALYZE/VACUUM/TRUNCATE（不含 REINDEX）；修 `maintenance.go` TRUNCATE 的 `"postgresql"` 死键（`kernelKind` 归一为 `postgres`，原键永不命中 → PG 菜单缺 TRUNCATE） | `comment_test.go`、`maintenance_test.go` 新增真断言（与 §10.2a 一致） |

**已知限制与未做**：MongoDB 因 Windows 宿主无法连到 WSL 容器 27017（127.0.0.1 与 172.31.5.209 均被拒），本轮未做真机探针，按 `docs/dialect-facts.md:177,225` 填全 false（目录只读）；连接对话框字段显隐与导出/导入等次级入口未纳入本轮 tab 显隐；阶段 1 验收中「Trino 外键真机断言」原已由 `trino_live_test.go` 覆盖，不在本轮重复。

### 6.2 实施记录（2026-12-26，按控制台取消 + browse 停止）

| 项 | 落地 | 验证 |
|---|---|---|
| 按控制台取消 | `queryCancels` 从 `map[int]CancelFunc` 升级为 `map[int]queryCancelEntry{Gen,ConsoleID,Kind,Cancel}`；`registerCancel`/`cancelMatching` 共用注册与注销；`cancelQuery` 只取消当前控制台 `Kind=="query"` 的 run，删除 `target.cancel()` 连接 scope 兜底，且保留执行用途 ctx 值 | `TestCancelQueryDoesNotCancelConnectionScope`（双控制台 + browse 隔离）、`TestRegisterCancelPreservesExecPurposeAndScope` |
| browse 可停止 | `m.browse` effect 注册 `Kind=="browse"` 取消；`cancelBrowse` 只停当前翻页并写明确状态 `已停止翻页`；`page.go` 浏览工具栏在 `m.browsing` 时显示「停止」按钮（复用字典已有键） | `TestCancelBrowseOnlyStopsTheGrid`、`TestBrowseStopButtonCancelsOnlyBrowse`（真点击「停止」并断言仅 browse ctx 取消） |

**已知限制与未做**：~~插件侧 `MethodConnCancel` 仍无宿主调用，dbcore v0.21.0 `abandonNotify` 只发 connId，故取消仍能传到插件线但服务端语句终止待上游 PR~~ —— 2026-12-31 已收口（dbcore v0.22.0 PR #15，见 `evolution-plan-2.md` §B 与 `build-log/038.md`）；翻页并发读 `m.browseAfter` 沿用既有 gen 机制，本轮未改。

### 4.1 实施记录（2026-12-26，Dual 档 + 探针框架 + 死代码收口）

| 项 | 落地 | 验证 |
|---|---|---|
| Dual 档 | `sessionModeDual` + `usesDedicatedSession()`/`sessionModeLabel()`/`nextSessionMode()`，按钮三档循环 Multi → Single → Dual；Dual 保留控制台独立会话与主连接事务并存，状态栏单独显示「主连接未提交事务」并提供提交/回滚主连接按钮；任一未提交事务存在时拒绝切换模式 | `TestDualModePrimaryAndConsoleTransactionsAreIndependent`（真实 SQLite 双事务读回互不可见 + UI 三档与主连接按钮断言） |
| 探针与文案 | `probeTxState` 未验证引擎返回 `txUnknown` + 已翻译错误（原未 `tr()`）；`ddlImplicitCommitNote` 接入 `app.go:6103` 消除内联副本；`sessionscope.go` 入 `translationCoverageFiles()` | `TestProbeTxStateFailsClosedAndDDLNoteHasSingleSource`、`TestTranslationCoverage` |
| `sessionRegistry.get` | 保留（测试与内部一致性使用，零生产调用；不作为阻塞项） | `TestSessionScopesRegistryAndDedup` |

**已知限制与未做**：Windows 宿主到 WSL 容器端口（PG 55432 / MySQL 53306 / DM8 5236 / Mongo 27017）全部不通，WSL 内无 Go 工具链，故经插件线的多引擎真机双事务验收**未执行**。但通过 WSL `docker exec` 完成了服务端探针真机验证（2026-12-26），`sessionProbes` 已填 PostgreSQL、MySQL、Oracle、SQL Server 四条并回填 `docs/dialect-facts.md` §8.4；DM8/CH/Trino 随后亦完成真机探针（2026-12-26 三），确认无可靠的无状态服务端事务读回，MariaDB 无本机容器未验，四者均按铁律二 fail-closed `txUnknown`。SQLite 内建会话本地态 `txIdle/txActive` 由 `localTxState` 覆盖。

### 2.1.1 实施记录（2026-12-26，执行用途运行期消费）

| 项 | 落地 | 验证 |
|---|---|---|
| 用途覆盖 | `execPurpose` 补 `browse`/`plan`/`search`/`design`/`tx` 并集中 `purposeLabel()`；`app.go` 中 `browse`/`struct_`/`cols`/`plan`/`search`/`designApply`/`tx` 全部补 `WithExecContext`，使所有 DB effect 均有显式用途 | `TestPurposeLabelsCoverAllDeclaredPurposes`、`TestTranslationCoverage` |
| 运行期消费者 | `runQueryFn` 与 `m.browse` worker 内调用 `ExecContextFrom(ctx)` 读回用途 → `setRunPurpose`/`getRunPurpose`（互斥保护）→ `runPanel` 显示用途徽标，`endRun` 清空。历史门禁仍仅放行 `user/user` | `TestRunningQueryPanelShowsExecPurpose`（真实 UI 面板断言「用户查询」「目录浏览」） |

**已知限制与未做**：用途标签目前只用于运行面板展示；PG 连接默认 `application_name=vivastudio`（用户显式设置优先）以实现服务端侧执行归因，其余引擎仍只有用户手填参数 `driverparams.go:93`。

---

## 3. 阶段 2：执行用途溯源与元数据缓存版本化

**外部依据**：DBeaver `DBCExecutionPurpose`、Beekeeper `ExecutionContext{executedBy,location,purpose,details}`；TiDB `global_schema_version`、Cockroach 两版 schema、Nix 显式 root；LMDB 两版收敛。
**当前痛点**：
- 37 个 effect 无用途字段；M14 曾出现会话页列出服务器后台进程（本质是内部查询与用户查询未区分）。
- `metacache.go:19-37` 的 `catalogSignature` 只识别数据源身份（`kind|host|port|user|database|file`），不识别 schema 是否变化，陈旧即忽略并盲刷。

**范围（严格分两步，先 2.1 后 2.2）**：
- **2.1 执行用途标记**：给 effect 请求上下文附 `executedBy`（user/app）、`purpose`（user-query / catalog-refresh / session-monitor / sync-internal / export-internal）；与 `history.go` 查询历史关联，使历史只记用户查询；会话/监控面板只呈现对应用途的结果。
- **2.2 catalog 快照 generation**：给 `cachedCatalog` 增加由服务端可得的 schema 版本（各引擎先探针确定，回填 `docs/dialect-facts.md`）或至少一个本地互斥刷新 generation；把「陈旧忽略 + 盲刷」升级为「版本可比对快照」；保留 `catalogSignature` 的凭据无关性（改口令不失效缓存）。

**验收**：
- 2.1：真机触发一次用户查询 + 一次内部目录刷新，`history.jsonl` 只增 1 条且为用户查询；会话页不再混入内部查询触发的后台进程条目；
- 2.2：`metacache` 单测覆盖「版本未变命中缓存 / 版本变化刷新 / 版本不可得时退化为保守刷新 / 凭据变化不失效」四态；再跑既有 catalog 真机测试。

**边界**：不在此阶段引入 TiDB/Cockroach 式全局版本协调服务；版本字段仅在单连接内可比。

---

## 4. 阶段 3：查询池与元数据池分离

**外部依据**：PostgreSQL 每连接一 backend、RSQL 查询池（≤8）+ 元数据池（≤4）、SQLite WAL checkpoint 长读饿死、Redis 慢命令队头阻塞。
**当前痛点**：`db.go:147` 每连接单 `dbConn`、单条底层连接，长查询占用连接会阻塞目录刷新、后台监控与导出分页；`app.go:486` 单一 `activeKey` 连接态。

**范围**：
- 在每个 `dbConn` 内把「用户查询通道」与「元数据/后台通道」分离：宿主侧为两个逻辑 slot；插件侧为每连接两条 wire 会话（或从插件池分配第二条独立底层连接）。
- 沿用 `cmd/viva-sqlplugin/main.go:16` 的「每请求一 goroutine」模型，但增加**显式并发上限与排队背压**（FoundationDB Ratekeeper / Redis pipelining 分批），避免无上限 goroutine；写操作继续串行化保护 stdout。
- 取消语义必须同时覆盖两条通道，不得重演缺陷 6（关错连接杀全进程）。

**验收（必须真机）**：
- 在 PG/MySQL/ClickHouse 上跑一条长查询（如 `pg_sleep` / 大表全扫），期间目录树展开、会话页刷新、表行数统计均能在超时前返回；
- 长查询可取消且兄弟连接不受影响（复用 `TestPluginLiveCloseOneKeepsSibling` 模式）；
- 现有 `plugin_channels_live_test.go` / `trino_paging_live_test.go` / `sqlexport_live_test.go` 全绿。

**风险**：这是插件线契约变更，必须在阶段 0 完成后进行，且需与 `dbcore` 协议版本协商策略一致；若内核侧已有连接复用语义，优先复用而非另开通道。

### 3.2 实施记录（2026-12-26，阶段 3 真机长查询并发验收）

| 项 | 落地 | 验证 |
|---|---|---|
| 真机长查询并发 | 新增 `plugin_longquery_live_test.go` 的 `TestPluginLiveLongQueryDoesNotBlockMetadata`（`VIVASTUDIO_LIVE_CHANNELS=1`）：PG `pg_sleep(12)` / MySQL `SLEEP(12)` / ClickHouse `sleepEachRow(0.3) FROM numbers(30) SETTINGS max_threads=1, max_block_size=10`（约 9s）占住主通道期间，同一 `dbConn` 的元数据通道完成 `listSchemas`（含行数）、`SELECT COUNT(*)` 读回 200、会话列表与 `describeTable`，均在 2s 预算内；随后取消宿主 ctx，宿主 3s 内返回且同一插件进程的兄弟连接仍可 `SELECT 1` | PG/MySQL/CH 3/3 PASS；同环境既有 `TestPluginLiveCloseOneKeepsSibling`、`TestPluginLiveBrowsePagingAndMetadata`、`TestPluginTrinoLivePagedBrowse`、`TestPluginLiveSQLExportReplayMSSQLOracleDM8` 全绿 |

**已知限制与未做**：本验收断言宿主侧 ctx 取消与通道分离；服务端语句终止仍依赖上游 requestId 转发（B3 第 3 段 / D 桶），不声明服务端已终止。ClickHouse `sleep()` 单次上限 3000000 微秒，长查询用分块 `sleepEachRow` 构造。

---

## 5. 阶段 4：窗口级会话与事务绑定（最大结构性改动，需单独评审）

> **2026-12-26 实施记录（Multi / Single 两档已落地，Dual 与多引擎服务端事务探针未做）**
> - **已交付**：`sessionscope.go`（`sessionRegistry` + `sessionScope{ID, ConnName, Mode}` + `txState` 三态 `idle`/`active`/`unknown`）；`sqlConsole` 增加 `sessionID`/`sessionMode`/`sessionConn`/`exec`/`execKey`/`running`；`queryKey` 增加 `consoleID`/`openSession`，Multi 模式首个语句惰性通过 `openSessionConn` 在后台开独立会话；`page.go` 声明每控制台独立 `ui.EffectKeyed`，控制台并发执行互不取消；工具栏新增「会话: Multi / Single」切换并持久化 `settings.SessionMode`；提交/回滚/手动提交开关/事务徽标按当前会话路由（`activeTxConn()`）；关闭控制台/断开连接/关闭专用会话前取消其 effect 并关闭会话连接（回滚未提交事务）。
> - **事务状态读回（铁律二/铁律四）**：宿主已知的手工事务（`InManualTx()`）直接判 `active`，内建 SQLite 无手工事务判 `idle`，插件连接在非宿主管理事务下返回 `txUnknown` 并在状态栏显示「事务状态: 未知」。探针实测（2026-12-26 本仓内建 SQLite）：`SELECT sqlite3_get_autocommit()` 报 `no such function`，`PRAGMA transaction_list` 在池化连接上不可靠，故未写入 `sessionProbes`；PostgreSQL `pg_stat_activity.state='active'` 在自动提交 SELECT 中同样出现，不能当作事务打开证据。
> - **已知限制与未做**：Dual 模式未实现；PG/MySQL/Oracle/DM8 真机 Multi 双事务并发验证与 `docs/dialect-facts.md` 回填待有真机时补测（当前真机证据为内建 SQLite 两独立连接并发手工事务读回）；`:memory:` SQLite 与无文件桩驱动强制共享容器连接（独立连接池会指向另一个空内存库）；背景查询完成后写入非激活控制台的结果槽，切回该控制台时仍加载共享编辑器文本（结果按控制台保存于 `con` 快照逻辑之外的共享 `m.results`，跨控制台多结果保留待后续细化）。

**外部依据**：PL/SQL Developer §19（主连接 + 窗口连接 pinned/unpinned + Multi/Dual/Single 三档 session mode + 编译独立会话）、tmux winlink 间接层、Beekeeper/DBeaver 容器与实例分离。
**当前现状**：`app.go:457` 单一 `model`、`app.go:486` 单一 `activeKey`、`db.go:898` `BeginManualTx` 为**连接级单一手工事务**（`app.go:1273` `manualCommit` 镜像当前连接模式）。这不是「没有事务」，而是没有窗口/控制台级隔离。

**范围（先评审后立项，不自动进入）**：
- 引入「连接容器（profile）」与「活会话（session）」的显式分离：窗口/控制台持有 session 句柄，可 pinned 到特定连接或随主连接切换；
- 提供会话模式选择（至少 Multi / Single 两档；Dual 视工作量与真机验证决定），并把 DDL 隐式提交风险明确提示；
- 会话状态读回策略（RustGrip `tx.rs`）按引擎探针逐一评估，不能对所有引擎假设同一状态查询。

**验收**：
- 两个 SQL 控制台在同一连接下各自 `BEGIN`，互不污染；一个窗口 DDL 提交不影响另一个窗口的未提交 DML（Multi 模式）；
- 真机覆盖 PG/MySQL/Oracle/DM8，探针结论回填 `docs/dialect-facts.md`；
- 若某引擎无法可靠读回事务状态，UI 明确显示未知而非猜测（铁律二）。

**为什么排在最后**：改动 `model`、`dbConn`、effect 路由与 UI，回归面最大；**必须由阶段 3 的双通道基础支撑**，否则多会话仍会互相阻塞。

---

## 6. 并行低风险清单（穿插在任一阶段，不占里程碑）

| 项 | 外部依据 | 验收 |
|---|---|---|
| 统一后台任务面板（导出/导入/同步进度、取消） | TablePlus Notification Center；本仓 `exportQueue.go` 已有队列与取消 | 三类任务进度与取消在同一面板可见，真机长任务取消不杀兄弟连接 |
| 把「公共层禁止方言分支生成操作 SQL」写成 `viva vet` 检查 | Prisma `pnpm lint:deps`、Chat2DB §11–12 | 在核心文件新增一条 `if kernelKind == ...` 生成操作 SQL 时检查变红；不依赖人工评审 |
| `metacache` / 诊断面板暴露缓存签名与协议能力而非 SQL 明文 | Plan 9 `/proc/status`、Vitess `/debug/vschema` | 诊断输出不含凭据、不含用户 SQL 文本 |
| 保持 AI 边界：SQL 只入编辑器/预览、不外发、不自动执行；若未来做多轮助手，用 Pi 树形 JSONL + 非破坏性 compaction | `ai_ui.go:1-4`、Pi、Claude Code | 现有 `ai_ui.go` 行为不变；新增测试断言 AI 输出不直接下发执行 |

### 6.1 实施记录（2026-12-26，四项全部落地）

| 项 | 落地 | 验证 |
|---|---|---|
| 统一后台任务面板 | `tasks_ui.go`（替代 `exporttasks_ui.go`）统一列出进行中的导入/同步/传输/多表导出（带进度与取消）与导出队列；`taskprogress.go` 为跨 worker 的进度单元；`cancelSync` 补上清零 `syncKey`（原缺陷：取消后下一帧重新声明又开跑）；`cancelImport/cancelTransfer/cancelMultiExport/cancelAllTasks` 均清零各自 key，不关连接；导出队列 `onChange` 唤醒重绘 | `tasks_test.go`：面板渲染+全部取消、真机 SQLite 传输在首个 200 行块取消后目标 0 行且源/目标/兄弟连接仍可查询、同步中途取消、多表导出在表间取消 |
| 公共层禁止方言分支生成 SQL | `dialectguard_test.go` AST 门禁扫描所有非方言归属的根目录 `.go` 文件：分支条件测试引擎 kind 且分支体内出现 SQL 动词字面量或 SQL 构造/执行调用即红；`db.go` 的 `SELECT @@sql_mode` 探测移入 `sqlexport.go:noBackslashEscapesProbeSQL` | `TestDialectBoundaryInCommonLayer`（真实仓库 0 违规）+ `TestDialectGuardCatchesViolations`（合成 if/switch 违规必红，toast/解析分支不误报）。上游 `viva vet` 检查固定不可扩展，门禁落在同一 CI 的 `go test` |
| 诊断面板安全事实 | `diagnostics.go` + 关于页「诊断」段：协议（内置驱动 / 插件名+协议版本）、缓存签名 12 位 SHA-256 指纹与缓存代（命中/未命中）、已声明能力（未知引擎「未验证」、Redis「不支持」，均显式） | `diagnostics_test.go`：含主机/用户/库/路径/编辑器 SQL/AI 答案的夹具下断言不泄露；插件路径只显示 basename |
| AI 边界 | 行为不变；新增边界测试 | `ai_boundary_test.go`：插入编辑器、送到控制台、@ai 命令落地、AI 对话框三按钮（替换/插入/送到控制台）、发起生成——均断言 `stubDriver.executeN == 0`、`qKey.gen == 0`、控制台 `execKey.gen == 0`、`m.gen` 不变 |

### 2.3 / 3.1 实施记录（2026-12-26，阶段 2.1/2.2 收口 + 阶段 3 宿主与插件线）

> 原有 `execcontext.go`、`metacache.go:catalogGeneration`、`metaslot.go:viva.openSlot` 已在本次会话早先落地；本次补齐了用途标签的传播、目录 generation 与元数据 slot 的联动，以及按运行代取消。

| 项 | 落地 | 验证 |
|---|---|---|
| 2.1 执行用途传播 | `app.go` 四个后台 effect（导入/传输/同步/多表导出）ctx 均挂 `appExec(purposeImport/purposeSync/purposeExport)`；用户查询走 `queryKey.ec = userExec()`，`execRecorder` 只放行 `user/user` 入 `history.jsonl` | `execcontext_test.go` 4 项；`applyRunOutcome`/`adoptConsoleOutcome` 都 drain `execRecorder`，后台结果落地不再滞留 |
| 2.2 catalog generation 联动 | 目录加载后用 `catalogGeneration(schemas)` 对比 `m.catalogGeneration` 决定是否重建树，并把该内容哈希写到 `dbConn.setCatalogVersion`；插件 `viva.openSlot` 接收 `catalogVersion`，版本变化时退休旧 slot 并重开（`viva.closeSlot` 只接受 `:meta` ID，不能误关主连接）；`dbConn.Close` 先关 slot 再发 `closeConn` | `metaslot_catalog_test.go`：凭据无关性、结构变化产生新 generation、版本跟踪状态机；`bundled_plugin_e2e_test.go` 真插件进程验同版复用/换版退休/拒绝关闭主连接/主连接关闭带走 slot |
| 3.1 双通道与按运行代取消 | 插件连接已有独立 `viva.openSlot`（第二 `dbcore.Driver`）承载目录/监控读；`cancelQuery` 改为取消 `m.queryCancels` 中的各运行代 context，而非 `conn.cancel()` 取消整个连接 scope；取消后运行面板与控制台明确显示「已取消」 | `metaslot_catalog_test.go`：两条并发运行代均被取消且连接 `ctx` 未取消；`applyRunOutcome` 报告取消文案；`TestCancelMarksTheRunAsCancelling` 绿 |

---

## 7. 每阶段交付四件套（沿用 `CLAUDE.md` / `roadmap.md`）

1. **改动文件清单**；
2. **测试数量变化**（净增/改名/删除逐项列出）；
3. **真机或端到端证据**（引擎版本、DSN 脱敏、读回结果；live 门禁以代码 `os.Getenv` 与标记文件 `build/.ddl-live`、`build/.cross-sync-live` 为准）；
4. **已知限制与未做清单**（明确列出本阶段故意未做项，以及移交下一阶段的项）。

**每阶段收尾必跑（DoD）**：
```bash
go build ./... && go vet ./...
go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .   # 版本以 ci.yml 锁的为准
go test -count=1 -skip "TestCopyTableName|TestCopySelectedRowOnly|TestCopyResultAsClipboard|TestCopyResultAsKinds|TestSortThenCopyMatchesDisplayOrder" ./...
(cd cmd/viva-sqlplugin && GOWORK=off go vet ./... && GOWORK=off go test -count=1 ./...)
```
skip 名单以 [`ci.yml`](../.github/workflows/ci.yml) 为权威源（五条剪贴板竞态测试，见 `CLAUDE.md`）。

---

## 8. 风险与回滚

| 阶段 | 风险 | 缓解 / 回滚 |
|---|---|---|
| 0 | 上游 PR 未合并或语义变化 | 保留宿主侧 `viva.*` 绕行直至上游发版且真机复跑全绿；`docs/upstream-dbcore-issues.md` 移除条件逐条核对 |
| 1 | 能力表与实测不符，导致 hidden 误伤功能 | 表驱动测试钉住 §10.2a 矩阵；任何新引擎能力先探针回填 `docs/dialect-facts.md` 再改表 |
| 2 | 执行用途误标导致用户查询被当内部查询过滤 | 双通道真机对照（用户查询 + 内部刷新各一次）；历史写入路径保留「用户触发」白名单 |
| 3 | 插件线并发上限过低压低吞吐，或过高压满子进程 | 批大小与并发上限沿用 500 行/条 multi-row 与显式排队背压；真机长查询+目录刷新并发基准 |
| 4 | 多会话模式导致连接数暴涨、事务语义困惑 | 默认保守档（Single 或当前连接级行为不变），Multi 为显式 opt-in；模式说明进 UI 与 `docs/dialect-facts.md` |

---

## 9. 一手来源

- 研读汇编：[`docs/architecture-studies.md`](architecture-studies.md)（含全部外部一手链接与本仓行号证据）
- 本仓纪律与现状：[`CLAUDE.md`](../CLAUDE.md) · [`docs/roadmap.md`](roadmap.md) · [`docs/dbeaver-ce-gap-analysis.md`](dbeaver-ce-gap-analysis.md) · [`docs/upstream-dbcore-issues.md`](upstream-dbcore-issues.md) · [`docs/dialect-facts.md`](dialect-facts.md) · [`docs/plugin-market.md`](plugin-market.md) · [`BUILD.md`](../BUILD.md) 2026-12-26 两节
