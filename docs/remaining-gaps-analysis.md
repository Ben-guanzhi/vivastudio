# VivaStudio 剩余未实现项深度分析（对照架构研读与演进计划）

> 状态：分析基线 2026-12-26（只读盘点）；同日按用户指令开始按优先级实施第 1 项（文档漂移）与第 2 项（能力表收口），其余项保持未做，见各节「验收/依赖」。
> 依据：`docs/architecture-studies.md`、`docs/evolution-plan.md`、`docs/dbeaver-ce-gap-analysis.md`（§6 非目标、§10.2a 实测矩阵）与工作树代码逐行核对（非推断）。
> 分桶：**A 已对齐** / **B 部分实现（真正待办）** / **C 明确不演进（非欠账）** / **D 外部阻塞**。

## 0. 演进计划六阶段状态总览

| 阶段 | 计划要求 | 现状（证据） | 残留 |
|---|---|---|---|
| 0 上游收口 | dbcore PR #12/#13/#14 合并发版后收敛绕行 | 2026-12-26 经 GitHub API 查询：#7、#8、#9、#10、#12、#13、#14 **全部 `state: open`、`merged_at: null`** | 整段阻塞（D） |
| 1 能力声明表 | 12 引擎 × 全能力，表驱动 UI 显隐 | `capabilities.go` 12 引擎全覆盖 + `visibleTabs`/`visibleSessionView` 表驱动显隐 | 连接对话框字段显隐等次级入口未纳入（B1 残余） |
| 2.1 执行用途 | effect ctx 挂 `executedBy/purpose`，历史只记用户查询 | 11 处 `WithExecContext`（app.go）；`execcontext.go:74-81` recorder 只放行 `user/user`；`ExecContextFrom` 由 `runPanel` 用途徽标消费；PG/MySQL/SQL Server/Oracle 默认归因（`build-log/039.md`，验证到 DSN→驱动解析层） | 三引擎真机会话页显示未验（无服务端监听） |
| 2.2 catalog 版本化 | 服务端 schema 版本或本地 generation | `metacache.go:40` 内容哈希 + `metaslot.go` `setCatalogVersion` → `viva.closeSlot` 退休 | 内建 sqlite/redis 不生成版本；服务端版本明确不做（A） |
| 3 查询/元数据双通道 | 双 slot + 并发上限背压 + 取消覆盖两通道 | `db.go:415` `metaSQL` 独立 slot；e2e `TestBundledPluginMetadataSlotContract` 真进程验证；插件 `main.go:79` sem 32；`plugin_longquery_live_test.go` PG/MySQL/CH 真机长查询并发 3/3 PASS（2026-12-26） | 仅剩 wire 取消三段断链（B3 第 3 段，D 桶） |
| 4 会话/事务三档 | Multi/Dual/Single + 服务端事务探针 | Multi/Dual/Single 全落地（`sessionscope.go`、`app.go`）；`sessionProbes` 4 引擎实测；其余 4 引擎真机确认无可靠探针 | 插件线多引擎双事务并发未跑；MariaDB 无容器未验（B4 残余） |
| 6 并行清单 | 四项 | 6.1 / 6.2 实施记录 2026-12-26 全部落地 | 仅剩上游 wire requestId 取消（D） |

## 1. B 部分实现 —— 逐项（现状 / 残留 / 可证伪验收 / 依赖）

### B1 能力表：覆盖与「隐藏优于置灰」闭环（✅ 2026-12-26 已收口）

- **原状**：`capabilities.go` 只有 9 个 kind 行（缺 duckdb/mongo）；`page.go:21` `tabValues` 固定 12 tab 无条件渲染；§10.2a 矩阵只有 8 引擎。
- **落地**：`capabilities.go` 补 duckdb（`Comment`/`Maintenance`，DuckDB 本地文件真机探针读回）与 mongo（全 false，目录只读）至 12 引擎全覆盖；新增 `visibleTabs`/`visibleSessionView` 表驱动显隐并在 `resultsPane`/`sessionsPane` 接线；`comment.go`/`maintenance.go` 接线 DuckDB 且修 TRUNCATE 的 `"postgresql"` 死键；`capabilities_test.go` 增 12 引擎覆盖门禁，`indexfk_test.go` 与 §10.2a 矩阵扩 12 行。
- **验收**：`TestCapabilityTableMatchesVerifiedMatrix`、`TestEngineCapabilityMatrixPerKind`、`TestVisibleTabsFollowCapabilityTable`、`TestCommentSupported`、`TestMaintenanceActionsPerEngine` 全绿。
- **残余**：MongoDB 真机探针因宿主连不到 WSL 27017 未做（按 `dialect-facts.md:177,225` 填全 false）；连接对话框字段显隐等次级入口未纳入本轮显隐。
- **实施记录**：`docs/evolution-plan.md` §1.1。

### B2 执行用途：埋点已铺、读取方未接（✅ 2026-12-26 已收口）

- **落地**：`execPurpose` 补 `browse`/`plan`/`search`/`design`/`tx` 与 `purposeLabel()`，所有 DB effect 均挂 `WithExecContext`；`runQueryFn` 与 `m.browse` worker 内调用 `ExecContextFrom(ctx)` 读回用途 → `runPanel` 显示用途徽标（`endRun` 清空）。详 `evolution-plan.md` §2.1.1。
- **验收**：`TestRunningQueryPanelShowsExecPurpose`（真实面板显示「用户查询」「目录浏览」）、`TestPurposeLabelsCoverAllDeclaredPurposes`、`TestTranslationCoverage` 全绿。
- **残余**：PG/MySQL/SQL Server/Oracle 默认归因已接（`build-log/039.md`），但除 PG 外仅验证到 DSN→驱动解析层；用途标签未用于会话过滤。

### B3 阶段 3：真机验收 + 取消三段断链

1. **真机验收 ✅ 2026-12-26**：`plugin_longquery_live_test.go:TestPluginLiveLongQueryDoesNotBlockMetadata`（布防 `VIVASTUDIO_LIVE_CHANNELS=1`）在 PG 16 `pg_sleep(12)` / MySQL 8.4 `SLEEP(12)` / CH 24.8 `sleepEachRow(0.3) FROM numbers(30) SETTINGS max_threads=1, max_block_size=10` 占住主通道期间，同一 `dbConn` 的元数据通道 2s 内完成 `listSchemas`（含行数）、`COUNT(*)` 读回 200、会话列表与 `describeTable`；取消宿主 ctx 后 3s 内返回，兄弟连接仍可 `SELECT 1`。3/3 PASS，见 `evolution-plan.md` §3.2。
2. **browse 不在取消表（✅ 2026-12-26 已收口）**：`m.browse` 现注册 `Kind=="browse"` 取消，翻页工具栏在 `m.browsing` 时显示「停止」按钮（`cancelBrowse`）；`cancelQuery` 连接 scope 兜底已删除（详见 `evolution-plan.md` §6.2 与 B5）。
3. ~~**wire 级按请求取消三段断链**~~ ✅ 2026-12-31 已收口（dbcore v0.22.0 PR #15）：`abandonNotify` 随通知下发 `requestId`，宿主取消链为 `cancelQuery`/`cancelBrowse` → run ctx → `abandonNotify` → 插件 `cancel`/`connCancel` 按 `requestId` 取消；`TestPluginCancelQueryNotifiesPluginRequest` 绿（`build-log/038.md`）。
- **验收**：✅ 第 1、2 段已由 `TestPluginLiveLongQueryDoesNotBlockMetadata` 与 `TestCancelBrowseOnlyStopsTheGrid` 收口；第 3 段由 `TestPluginCancelQueryNotifiesPluginRequest` 验证通知带 `requestId` 且插件只取消同名在途请求；服务端 `pg_stat_activity` 端到端复验仍待真机布防（`VIVASTUDIO_LIVE_CHANNELS=1`，环境项，非代码欠账）。
- **依赖**：代码侧无上游阻塞；剩余为真机复验（环境）。

### B4 阶段 4：Dual 模式与服务端事务探针（Dual ✅ / 4 引擎探针 ✅ / 长查询并发 ✅）

- **已落地（2026-12-26）**：`sessionModeDual` 三档循环（Multi → Single → Dual），Dual 保留控制台独立会话与主连接事务并存，状态栏单独显示主连接事务并提供提交/回滚按钮，任一未提交事务存在时拒绝切换模式；`ddlImplicitCommitNote` 接入 `app.go` 消除内联副本；`probeTxState` 未验证引擎返回 `txUnknown` + 已翻译错误；`sessionscope.go` 入 i18n 覆盖清单。详 `evolution-plan.md` §4.1。
- **服务端探针（2026-12-26 回填 4 引擎）**：经 WSL `docker exec` 真机验证，`sessionProbes` 已填 PostgreSQL（`pg_current_xact_id_if_assigned()`）、MySQL（`performance_schema.events_transactions_current`）、Oracle（`v$transaction` 自关联）、SQL Server（`@@TRANCOUNT`）；`docs/dialect-facts.md` §8.4 记录可用与实测排除项；`TestSessionProbesDecodeVerifiedResponses` 钉住 SQL 与回执解析（含 `NULLMark`）。
- **残留**：DM8/CH/Trino 已真机探针确认无可靠无状态事务读回（2026-12-26，`dialect-facts.md` §8.4），MariaDB 无容器未验，四者 fail-closed `txUnknown`；PG/MySQL/CH 插件线长查询并发 live 验收已 3/3 PASS；`:memory:` SQLite 与桩驱动强制共享容器（`supportsIndependentSessions`）；跨控制台结果槽共享已按 `consoleID` 路由（`build-log/039.md`，同一时刻仍只一条共享在途运行）。
- **依赖**：WSL 内 Go 工具链或管理员权限端口转发（外部网络环境，非本仓代码问题）。

### B5 取消粒度：全表取消 vs 按控制台/运行代（✅ 2026-12-26 已收口）

- **原状**：`cancelQuery` 把 `m.queryCancels` 里所有运行代一起取消，空表兜底 `target.cancel()` 取消连接 scope。
- **落地**：`queryCancelEntry{Gen,ConsoleID,Kind,Cancel}` + `registerCancel`/`cancelMatching`；`cancelQuery` 只取消当前控制台的 `query` run，删除连接 scope 兜底；`m.browse` 注册 `browse` 取消并在工具栏加「停止」按钮（`cancelBrowse`）。详见 `evolution-plan.md` §6.2。
- **验收**：`TestCancelQueryDoesNotCancelConnectionScope`（双控制台 + browse 隔离）、`TestCancelBrowseOnlyStopsTheGrid`、`TestBrowseStopButtonCancelsOnlyBrowse`、`TestRegisterCancelPreservesExecPurposeAndScope` 全绿。
- **残余**：仅剩 B3 第 3 段（上游 wire requestId 取消，D 桶）。

### B6 i18n 覆盖清单缺两个 CJK 文件（✅ 2026-12-26 已核销）

- **核销**：`sessionscope.go` 已入 `translationCoverageFiles()`，错误串走 `tr()` 且字典补齐；`aifix.go` 经核查其 CJK 字面量属发给 LLM 的 prompt 模板（如 `--- 数据库错误 / database error ---`），不是 UI 文案，故**不纳入** UI 翻译门禁（已注释说明）。
- **验收**：`TestTranslationCoverage` 绿。

### B7 统一任务面板粒度（✅ 2026-12-26 已收口）

- **原状**：`writeExportFile` 序列化阶段无进度回报、不检查 `ctx.Err()`；运行面板只显示静态行数。
- **落地**：`exportTask.Stage`（「准备数据」/「写入文件」）经队列互斥锁更新并 `q.notify()` 唤醒面板；`writeExportFile` 在进入序列化前与序列化后均检查 `ctx.Err()`，取消不再白跑整段序列化；`exportTaskProgress` 显示阶段 + 行数。
- **验收**：`TestWriteExportFileRespectsCancellation`、`TestExportTaskProgressText`、`TestTranslationCoverage` 全绿。
- **残余**：序列化器内部仍无行级百分比（六大格式未改签名，避免过度专门化）；逐页同步、逐表多导出进度已由 `taskProgress` 覆盖。

## 2. A 已对齐（含声明过的边界）

| 项 | 证据 |
|---|---|
| 进程隔离 + 严格握手 + 显式不支持 | `plugindriver.Banner` 校验、`db.go:1549` 等 6 处 `ErrNotSupported` 非 nil 错误 |
| 内容哈希绑定 + 拒绝保留旧状态 | `plugincatalog.go` SHA-256/Ed25519、`viva-local/ui/effects.go` runID 丢弃过期结果 |
| 确定性前置闸门 | `ident.go` 单一引用、`writeGuard`、只读连接/两步确认、`syncdb.go` 无主键拒绝 |
| 追加式历史 | `history.jsonl` + cap 500（history.go） |
| catalog 快照版本化（本地内容哈希） | `metacache.go:40` + `metaslot_catalog_test.go` 四态单测 + e2e 真进程验 slot 退休 |
| 方言边界机械化 | `dialectguard_test.go` AST 门禁（仅测试层，插件 module 不覆盖——已声明） |
| 阶段 6.1 四项 + 阶段 2.3/3.1 宿主侧 | `evolution-plan.md:132,141` 实施记录 |
| 明确声明不做（非欠账） | 服务端 schema 版本号（跨 12 引擎无统一 API）；内建 sqlite/redis 无插件 slot |

## 3. C 明确不演进（非欠账）

`dbeaver-ce-gap-analysis.md` §6 + `evolution-plan.md` §0：OSGi/Eclipse 插件生态与 OSGi JAR 扩展点、100+ 引擎（目标 10–15 高频）、Kerberos/SSO、PL/SQL 与 T-SQL 调试器、像素级复刻、VCS/Git 集成、Electron/Web 双端、Wasm 运行时、OCI 绑定、MCP server 生态、IR 跨引擎迁移、分布式事务/Raft、每窗口插件 ABI。

## 4. D 外部阻塞

> **2026-12-26 更正**：下表第一行不是外部阻塞——dbcore 与 vivastudio 是同一所有者，7 个 PR 等的是
> **所有者自己的合并决定**（决策门）。合并前置核对（冲突矩阵、规则 3、`freeze-exception` 标注）见
> [`evolution-plan-2.md`](evolution-plan-2.md) §4：`main` + #10 + #7 + #8 + #9 可依次干净合入，
> #12 / #13 / #14 两两冲突且冲突只在 `plugindriver/driver_test.go`。

| 阻塞 | 证据 | 卡住什么 |
|---|---|---|
| dbcore 7 个 PR 全未合并（**所有者决策门**，见上方更正） | GitHub API 2026-12-26：#7,#8,#9,#10,#12,#13,#14 均 open | 阶段 0 整段；schema 不透传；Trino 分页绕行；`closeConn` 直发；B3 第 3 段 |
| 新引擎深度（DB2/Firebird/H2、CH 深化） | 需 dbcore 驱动 | 非目标边界内可选 |
| Viva 框架能力 | `gfx.Canvas` 无像素回读（导出走 SVG）；`ui.Field` 无多光标 | PNG 导出、编辑器多光标 |
| 真机容器布防 | live 两类布防（env + `build/.ddl-live`、`build/.cross-sync-live` 标记，当前标记不存在 → 默认 SKIP，属预期）；`VIVASTUDIO_LIVE_CHANNELS=1` 通道类 2026-12-26 真机全绿 | `build/.ddl-live` 与 `build/.cross-sync-live` 两类 live；B3/B4 通道类已跑 |

已排除的误报：DuckDB `t.TempDir()` 问题已于 2026-12-18 解决（`ddl_catalog_live_test.go:45-58` 改到 `build\`）。未核项：`modernc.org/sqlite v1.62.0` 对应 SQLite 版本是否含 3.51.3 WAL 修复未查 release notes（不确定，不当事实）。

## 5. 文档漂移清单（第 1 项处理对象，2026-12-26 已全部修正）

| 位置 | 原表述 | 事实 | 处置 |
|---|---|---|---|
| `docs/architecture-studies.md:37` | 「能力位与执行用途是储备项」 | 阶段 1/2.1 已落地 | 改为已落地 |
| `docs/architecture-studies.md:57` | 「能力表、执行溯源、Hookable 为储备项」 | 前两者已落地，Hookable 未做 | 拆分表述 |
| `docs/architecture-studies.md:67` | 「统一任务面板为储备项」 | 阶段 6.1 已落地 | 改为已落地 |
| `docs/architecture-studies.md:282` | 能力表驱动 UI 显隐「储备项」 | `capabilities.go` 已落地 | 改为部分落地（谓词已适配，tab 显隐待收口） |
| `docs/architecture-studies.md:285`（及 :81 行号引用 `app.go:486`/`db.go:147` 陈旧） | 「无窗口级会话绑定 / 最大结构性差距」 | Multi/Single 已落地，残留 Dual | 改为部分落地（Multi/Single） |
| `sessions_ui.go:6,17,21` | 「DM is not wired yet / DM's view is not wired」 | `sessions.go:46-51` DM8 已接线且真机验证 | 改为 MySQL/PG/MSSQL/Oracle/DM8/ClickHouse/Trino 支持 |

## 6. 优先级顺序（实施依据）

1. **文档漂移登记 + 修正**（纯文档/注释，零风险）
2. **B1 能力表收口**（duckdb/mongo 探针补行 + tab/子视图显隐表驱动 + §10.2a 矩阵扩行）
3. ~~**B5 + B3 第 2 段**（按控制台停止、browse 可取消、去 scope 兜底）~~ ✅ 2026-12-26 已收口
4. ~~**B4 真机批**（Dual 档 + `sessionProbes` 探针回填）~~ Dual 档 ✅；PG/MySQL/Oracle/MSSQL 探针 ✅；DM8/CH/Trino 真机确认无可用探针 ✅；MariaDB 无容器未验
5. ~~**B3 第 1 段 + B4 剩余探针**（长查询并发真机 live 验收 + DM8/MariaDB/CH/Trino 探针）~~ ✅ 2026-12-26 已收口：长查询并发 PG/MySQL/CH 3/3 PASS；DM8/CH/Trino 真机确认无可用探针、fail-closed 正确；仅 MariaDB 因无容器/镜像未验（属环境，非代码欠账）
6. ~~**B2**（purpose 消费者；B6 i18n 清单）~~ ✅ 2026-12-26 已收口
7. ~~**阶段 0 / B3 第 3 段**（等上游 PR 合并）~~ ✅ 2026-12-31 已合入（dbcore v0.22.0）
8. 本清单收口后的顺序、验收与回滚见 [`evolution-plan-2.md`](evolution-plan-2.md)（2026-12-26 起，带进度表）。
