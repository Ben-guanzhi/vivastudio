# 开源项目架构研读汇编

**状态**：2026-12-25 建档。本文是六轮外部架构研读的**唯一汇编**，按「数据库客户端 → 数据工具/内核 → 系统经典 → Agent 工具 → 通用系统不变式」分组，逐项给出架构支点、一手来源、以及对 VivaStudio 的精确映射（带本仓代码行号）。

**纪律**：
- 只记录已读的一手资料（官方文档、仓库自带架构文件、原始源码），无法直接抓取的页面注明限制与替代来源；`[INFERENCE]` 标注推断，不当事实。
- 「可借鉴」是设计储备，不是已实施计划；按序推进与里程碑边界见 [`roadmap.md`](roadmap.md) 与 [`dbeaver-ce-gap-analysis.md`](dbeaver-ce-gap-analysis.md) §6。
- 本仓现状行号以 2026-12-25 工作树为准。2026-12-27 第五轮追加 1.12–1.16（Fyne / SQLiteStudio(Letos) / pgAdmin 4 / Antares SQL / Go database/sql）。

---

## 目录

1. [数据库客户端（GUI / IDE）](#1-数据库客户端gui--ide)（含 1.12 Fyne v2 · 1.13 SQLiteStudio/Letos · 1.14 pgAdmin 4 · 1.15 Antares SQL · 1.16 Go `database/sql`）
2. [数据库内核与存储引擎](#2-数据库内核与存储引擎)
3. [分布式 SQL 系统](#3-分布式-sql-系统)
4. [Unix / Linux 与系统软件经典](#4-unix--linux-与系统软件经典)
5. [Agent 工具与协议](#5-agent-工具与协议)
6. [通用系统不变式](#6-通用系统不变式)
7. [横向主题与 VivaStudio 现状对照](#7-横向主题与-vivastudio-现状对照)
8. [一手来源索引](#8-一手来源索引)

---

## 1. 数据库客户端（GUI / IDE）

### 1.1 DBeaver CE

**架构支点**：分层模型 + 声明式扩展点。

- 仓库自带架构 skill 的硬规则：每个插件拆 `model` 与 `ui` 两个 bundle；**model bundle 不得依赖 SWT/JFace**，UI 不得直接执行 SQL；新特性设计成扩展点/扩展。
- 命名即分层：`DBP*` 平台能力、`DBS*` 库结构元数据、`DBC*` 执行上下文、`DBD*` 值/格式化、`DBR*` 运行时进度与作业。
- `DBPDataSource` 注释要求「不在 GUI 组件里存 datasource 直接引用——实例随时可能刷新，只能从 `DBSObject`/`DBPContextProvider` 取」；配置描述符与活连接对象分离。提供 `getDataSourceFeature(String)` 与一组 `FEATURE_*` 能力位（是否影响 DML、LOB 是否需事务、字符串最大长度、分页表读是否要预先解析列元数据等）。
- `DBCExecutionContext.openSession(monitor, DBCExecutionPurpose, task)` 把执行用途带进会话，并有 `checkContextAlive` / `invalidateContext` 三阶段失效钩子。
- [PostgreSQL plugin.xml](https://github.com/dbeaver/dbeaver/blob/devel/plugins/org.jkiss.dbeaver.ext.postgresql/plugin.xml) 用 `<tree>` 声明 database→schema→table→columns/constraints/indexes/triggers/partitions 层级与 `visibleIf="connected && dataSource.serverType.supportsForeignKeys()"`；11 种兼容服务器做成 `serverType` 扩展点。

**对 VivaStudio**：「纯逻辑文件 + 薄 `*_ui.go`」与 `ident.go` 单一引用规则已对齐此分层；能力位表（`capabilities.go`）与执行用途标签（`execcontext.go`）已落地（2026-12-26，用途标签的运行期消费待补，见 `docs/remaining-gaps-analysis.md` B2）。

### 1.2 CloudBeaver

**架构支点**：复用 DBeaver model 插件的 Web 服务端。

- Equinox（OSGi）+ Eclipse VFS + Jetty + GraphQL Java；DBeaver README 明确「We separate model plugins from desktop UI plugins. This allows us to use the same set of 'back-end' plugins in both DBeaver and CloudBeaver」。
- `WebSession` 持认证令牌、导航树 `DBNModel` + `ReadWriteLock`、异步任务表、session handlers 与进度监视器；WebSocket 推送事件与后台任务进度，代理阻断时回退 HTTP Long-Polling。

**对 VivaStudio**：证明 model/UI 分层可支撑多形态；OSGi + GraphQL 复杂度已被 `docs/dbeaver-ce-gap-analysis.md` §6 排除。

### 1.3 Beekeeper Studio

**架构支点**：统一客户端抽象 + 四进程隔离。

- Main / Renderer（Vue 2 + Vuex，只经 preload `contextBridge` 访问 Node）/ Preload / Utility；Utility 用 `process.parentPort` 接收 `init`/`close`，按会话 `sId` 建立专用 `MessagePort`，`handlers = { ...ConnHandlers, ...QueryHandlers, ...ExportHandlers, ... }` 扁平注册表；错误统一带 `errorCode`/`errorDetail`/`errorHint`。
- `CLIENTS` 表声明每引擎 `defaultPort`/`defaultDatabase`/`topLevelEntity`/`disabledFeatures`（如 SQLite 禁 `server:ssl`/`server:ssh`/`cancelQuery`，Trino `topLevelEntity: 'Catalog'`），`findClient().supports(feature)` 驱动表单显隐。
- `BasicDatabaseClient` + `ChangeBuilderBase` 承担方言 DDL 生成；`AppContextProvider.getExecutionContext()` 提供 `executedBy: 'user'|'app'`、`location`、`purpose`、`details` 与 `logQuery()`；应用配置存本地 SQLite `app.db` + TypeORM。
- `PluginManager` 继承 `Hookable`，`callHook`（副作用）/ `applyHook`（waterfall 变换数据）；模块用 `static with()` 注入配置，运行于 Utility 进程。

**对 VivaStudio**：`cmd/viva-sqlplugin` 进程隔离与 Utility 同构；能力表与执行溯源已落地（2026-12-26），Hookable 扩展钩子未做。

### 1.4 TablePlus

**架构支点**：原生性能优先，核心瘦、插件外挂。

- 十年 801 次公开版本、23 个数据库、macOS/Windows/Linux/iOS 同一套功能；半秒启动、原生控件、遵循各平台 HIG，**绝不为特性堆砌牺牲启动速度与内存**；新增能力除核心外优先放 JavaScript 插件系统。
- 把高频多步流程合并成一个动作（Sync Database：选两个连接 → Sync Now，加定时任务）；长导出/导入进后台 Notification Center，可跟踪可取消。
- 内建 MCP server 供外部 AI 工具经 TablePlus 读连接/表/查询；LLM 走 BYOK 或本地 Ollama，数据不经过 TablePlus 服务器。

**对 VivaStudio**：`exportqueue.go` 已有队列与取消；统一任务面板已落地（`taskprogress.go`/`tasks_ui.go`，2026-12-26）。

### 1.5 PL/SQL Developer（含 Oracle SQL Developer / Veesker CE）

**架构支点**：单引擎深度 + 生产安全闸门。

- `registered-plsqldev/` 是**注册用户授权下载页**（Cloudflare 403，正文经搜索索引核对），架构材料在 14.0 User's Guide 与 Plug-In interface Documentation。
- **OCI 客户端绑定**：需本机 Oracle Client 7.0+（`oci.dll`），32/64 位必须匹配，Instant Client 需 `PATH`/`TNS_ADMIN`/`NLS_LANG`；插件回调 `SYS_OCIDLL`/`SYS_OracleHome`/`SYS_TNSNAMES` 暴露上下文。
- **连接 / 窗口 / 会话 / 线程四者解耦**（§19）：窗口连接分 pinned/unpinned；同一连接下 Test/SQL/Command 窗口可持独立会话；编译用独立会话因为 DDL 隐式提交；Session mode 三档 Multi（每窗口一会话+编译另开）/ Dual（同连接窗口共享 1 会话+编译另开）/ Single（全共享，调试器禁用）；Oracle 单 session 一次一语句，故多线程必须先有多会话。
- **源码落盘优先**（§1、§14–16）：假定源码存在磁盘以便版本控制与部署；经 Microsoft SCC 对接 VCS。
- **插件 ABI**：扫描插件目录 `*.dll`，唯一必需导出 `IdentifyPlugIn(ID)`；参数仅 Boolean/Integer/零终止字符串；`CreateMenuItem(Index)` 返回 `"File / Open / &My menu item"`、`>>`/`<<` 插入相对位置、`"Tools / -"` 分隔符；生命周期 `OnCreate`→`OnActivate`→`OnDeactivate`/`OnDestroy`/`CanClose`；回调表 `RegisterCallback(Index, Addr)` 注入（含 `IDE_GetConnectionInfo` 直接返明文口令、`IDE_RefreshObject` 反向刷新 IDE）；扩展点 `RegisterExport`、`RegisterFileSystem`、`CommandLine`。信任模型是同进程 DLL 全可信。
- **Oracle SQL Developer**：Java + JDeveloper/Fusion Client Platform，JDBC Thin 默认（不需 Oracle Home）+ OCI 可选；OSGi JAR 扩展 navigator/动作/编辑器/首选项。
- **Veesker CE**：Tauri 2 + Svelte 5、纯 TS Oracle Thin 驱动、Rust keyring；Safety Layer 四层 PROD hard-lock、DDL/DCL 显式确认、按环境分级 DML 确认、标识符白名单、SQL 零字符串插值、HMAC-SHA256 审计链。

**对 VivaStudio**：窗口级共享 `activeKey` + 连接级 `dbConn`（`app.go:1344` `sqlConsole` 的 `sessionConn`/`sessionMode`/`exec` 字段），Multi 模式下控制台持独立 `sessionConn` 会话/事务连接、Single 模式共享事务会话（2026-12-26 落地两档）；Dual 档与服务端事务探针未做（`docs/remaining-gaps-analysis.md` B4）。我们的进程插件与凭据/验签边界显著强于同进程 DLL。

### 1.6 DataGrip（IntelliJ Platform）

**架构支点**：平台化扩展点 + 语言引擎 + 虚拟数据源。

- 91 个扩展点 + 29 个监听器；API 显式标注 `Internal`/`Experimental`/`Non-Dynamic`。按关节分组：`dbms`/`dialect`/`sql.dialect`/`typeSystem`/`sql.formatter`；`scriptGenerator`/`dataAuditor`/`queryValidator`/`dmlHelper`/`explainPlanProvider`；`dataProducer`/`dataConsumer`/`connectionExtraParamProvider`/`debuggerFacade`；`objectEditorModelFactory`/`schemaDiffCustomization`。
- **DDL Data Source**：把 DDL SQL 文件当虚拟数据源，表/列出现在 Database Explorer、参与补全与 ER 图；`Extend Data Source` 可补真实对象；`New File Layout` 按 schema/对象/类型拆文件。
- SQL formatter：语法树 + 块树（block factory + 优先级）→ grow/analyze/refine，常驻 Worker 支持取消、超时、过期结果丢弃与选区映射（第三方逆向记录，[dbx](https://github.com/t8y2/dbx/blob/main/docs/research/datagrip/sql-formatter.md)）。

### 1.7 Navicat

**架构支点**：独立于引擎的中间模型（IR）+ 一等公民同步。信息来自可读官方帮助文档与功能矩阵（官网 TLS 本机不受信任，架构判断标 `[INFERENCE]`）。

- `Tools → Convert Model` 按目标服务器类型转换字段类型（如 Oracle schema 模型 → MySQL 数据库模型），再 `Synchronize Model to Database`；Hybrid（概念/逻辑/物理）模型、Relational/Dimensional/Data Vault 2.0、命名标准。
- `[INFERENCE]` 内部有与具体引擎解耦的中间模型：反向工程 catalog→IR，正向/转换 IR→方言类型→DDL。
- Data Transfer / Data Synchronization / Structure Synchronization 并列主模块；双向同步、先比较差异再预览写脚本；Navicat Cloud / On-Prem Server 提供服务端 Repository。

### 1.8 Rust 系：RustGrip / RustGrid / RSQL

**名称澄清**：三者是不同项目。

| 项目 | 仓库 | 技术栈 | 定位 |
|---|---|---|---|
| RustGrip | `yazouv/rustgrip` | Tauri 2 + React + Monaco | 7 引擎轻量客户端 |
| RustGrid | `yisier/rustgrid` | Rust + GPUI，单二进制 11.8 MB | 9 引擎 + ODBC，Navicat 布局 |
| RSQL | `rust-dd/rsql` | Rust + GPUI | 仅 PostgreSQL |

- **RustGrip**：`enum Live { Sql(Arc<Session>), Redis(...), Mongo(...), ClickHouse(...) }` 分族，访问器按变体明确报错，不假装所有引擎都是关系型；`AppState.files: Mutex<HashSet<(PathBuf, Access)>>` 文件访问白名单（后端弹系统对话框，仅用户选过的路径可通过）；strict CSP；`tx.rs` **事务状态从服务器读回**（PG `pg_stat_activity.state`、MariaDB `@@in_transaction`、MySQL 8 `performance_schema.events_transactions_current`、SQLite `sqlite3_get_autocommit`）；Manual 模式 PG/SQLite 发 `BEGIN`，MySQL/MariaDB 用 `SET autocommit = 0`；live 测试由 `docker/test-servers/compose.yaml` 布防，查询历史保存前脱敏密码。
- **RustGrid**：「可隐藏优于置灰」——按引擎能力隐藏主标签；连接单击只选中、双击才连接；连接着色贯穿子树；Table Designer SQL Preview，纯列重排生成 `MODIFY COLUMN ... FIRST/AFTER`；Sync 对比 Structure/Data/SQL Preview，无主键拒绝猜测并警告；首屏先画图、`COUNT(*)` 另起任务。
- **RSQL**：每连接有独立查询池（≤8）与元数据池（≤4），目录浏览不被长查询堵住；结果缓存上限 100 万行/256 MiB 并标 truncated；明文口令存 `rsql.db`（短板，不照搬）。

### 1.9 DbGate

**架构支点**：Monorepo 分层 + 前后端双份插件 + 子进程隔离。

- `dbgate-tools`（共享 SQL dump、schema 分析、diff、driver 基类）、`dbgate-sqltree`（SQL AST）、`dbgate-filterparser`、`dbgate-datalib`（网格/changeset）、`dbgate-api`（Express）、`dbgate-web`（Svelte 4）+ `app/`（Electron）。
- 每个数据库插件两份构建：frontend build（格式化、渲染）与 backend build（Node 驱动），统一实现 `DriverBase`，`requireEngineDriver` 动态加载；数据库连接跑在 child processes（`packages/api/src/proc/`）；流式 reader/writer/transform 支撑导入导出。

### 1.10 Chat2DB

**架构支点**：SPI + 单一 `IPlugin` 入口 + 强制契约（`java-plugin-contracts.md`）。

- 必选 `getDBConfig()`；默认 `DefaultMetaService`/`DefaultDBManager`；可选 `getSqlSyntaxPlugin()`/`getAccountManager()`/... 返回 `null` 表示不支持；`getDBConfigList()` 暴露兼容服务器族。
- 硬规则：每插件唯一 `IPlugin` 入口（`META-INF/services`），禁止第二条 ServiceLoader 路径；可执行 SQL 定义为 `constant` 包具名常量，执行点禁裸 SQL 字面量与 `" WHERE " + value`；`ISqlBuilder` 按 `identifier()`/`literal()`/`dql()`/`dml()`/`ddl()`/`dcl()`/`tcl()`/`metadata()`/`routine()`/`export()`/`unsafe()` 语义分区，`unsafe()` 限原始用户 SQL；SPI 边界（spi 与 tools）禁止 `if MYSQL -> ...` 类方言操作 SQL；「不支持」返回显式 unsupported 或空集合，**禁止用 `null` 同时表达不支持/失败/空**；附 15 条 review checklist。

### 1.11 SQLGlot

**架构支点**：单一 AST + 30+ 方言转译器。无依赖 SQL 解析器/转译器/优化器；AST 节点用 `arg_types` 声明子槽位、父指针双向遍历；刻意宽松解析、只保语义不保格式，是 transpiler 而非 validator。

### 1.12 Fyne v2（本仓 GUI 底座）

**架构支点**：`fyne.Widget`（行为与状态）与 `fyne.WidgetRenderer`（绘制）分离；包分层按 `fyne`（接口）→ `canvas`（绘制原语）→ `container`/`layout` → `widget`/`collection` → `data/binding`，应用逻辑不碰驱动细节。官方文档《Using Goroutines》要求 UI 更新回到 run loop；自定义 widget 必须同时实现 `Refresh()`（状态变化）与 `CreateRenderer()`/`Layout()`（几何变化）。

**对 VivaStudio / fynequery**：fynequery 的 `dataTable` / `lineGutter` / `cellView` 自定义 widget 与 `safeDo` 回 UI 线程严格对应这一分层；本仓对大结果的逐批 `AppendData` 与 generation-guarded 会话取消，正是「渲染器只重绘可见区域、状态更新与绘制分离」的应用。`docs/architecture.md` 的纯逻辑文件 + 薄 `*_ui.go` 与 Fyne 的包边界同构。

### 1.13 SQLiteStudio / Letos（C++ Qt）

**架构支点**：核心 `coreLetos` 共享库与 GUI/CLI 客户端分离（仅依赖 QtCore/QtXml/QtNetwork，不依赖 QtGui）；`Letos` 单例提供 `DbManager` / `ConfigManager` / `PluginManager`；配置用声明式对象 + `ConfigMapper` 自动绑定 UI 表单，插件可在无 GUI 依赖下声明配置 UI；插件 JSON 元数据内嵌于二进制，Qt 无需加载共享库即可扫描类型/版本/依赖/最小应用版本；枚举 `switch-case` 强制列全所有分支且不写 `default`，新增枚举值时编译器强制补齐。代码约定明确「优先复用既有抽象，不做平行实现」，且数据库安全要求「测试只用一次性 fixture，永不针对真实用户库做破坏性操作」。

**对 VivaStudio / fynequery**：fynequery 的 `db` 内核与 UI 层分离、插件 `Meta` 握手（现需启动插件二进制取 `Meta`，与 Letos 静态 JSON 元数据不同，是一个可权衡的差异）；`db/caps_test.go` 与 `zz_capability_guard_test.go` 把「能力表代替驱动名分支」机械化，`proto/dispatch_guard_test.go` 保证每个协议方法常量都有分派入口（流式方法须有 `serve()` 拦截），呼应 Letos 的枚举穷尽性门禁；测试一律用临时 SQLite 文件与 fake plugin，不接触用户真实库。

### 1.14 pgAdmin 4

**架构支点**：Python Flask 后端 + Electron 桌面运行时；`PgAdminModule`（Flask Blueprint 子类）动态加载，模块提供 `get_own_menuitems` / `get_own_javascripts` / `get_panels` 等钩子扩展菜单、脚本与面板，缺失钩子由调用方先检查并优雅跳过；`NodeView` 统一暴露 list/create/update/delete/children/statistics 等 REST 操作；前端 require.js 按节点 lazily 加载（加载 database 模块仅在 server 节点展开后）；用户配置存 SQLite `settings` 表并以斜杠命名空间。

**对 VivaStudio / fynequery**：`proto.Features` + `ErrNotSupported` 回退机制与 pgAdmin「钩子可缺失、调用方先检查」等价；fynequery 侧栏树 `loadInventory` 按连接展开、按能力显隐对应其懒加载与钩子检查；本仓 `connstore.go` 以本地文件保存连接与设置（非 SQLite `settings` 表），但配置命名空间思路相同。

### 1.15 Antares SQL

**架构支点**：Electron 主/渲染/Waiter 分层，渲染层永不按引擎名分支（`Customizations` 标志表驱动 UI）；`EngineRegistry` 懒加载各引擎（静态导入驱动/AI SDK 被单元测试禁止）；`DatabaseClient` 契约把可选能力拆成独立 capability 接口，由 `requireCapability(client, 'routines')` 显式获取或抛 `UnsupportedCapabilityError`，`BaseClient` 不留 `not implemented` 桩；`capabilities.spec.ts` 保证 customization 启用的能力都已实现；`ConnectionLease` 按 tab 租借连接（事务/长流独占）；SQL 字面量经引擎方言处理（`quoteString`/`formatValue`），IPC handler 无引擎 switch；`runOnSource` 导出/摘要前用 `changesData()` 拒绝会改动数据的语句避免重跑两次；`test:cell-editing` / `test:grid-scrolling` 专门回归虚拟网格的编辑文本/高亮与滚动区外选中/复制/编辑；可访问性要求纯键盘可达且鼠标体验不变（焦点只在键盘模态出现）。

**对 VivaStudio / fynequery**：与 fynequery 本轮收敛高度同构——`db.Capabilities` + `As*` 可选接口 + 负向 `FeatureCreateDBUnsupported` 对应 `requireCapability` + `Customizations`；`zz_capability_guard_test.go` 对应渲染层禁止引擎分支与启动期静态导入门禁；`remoteSession` 的 metadata slot 与 `AsRebuildObserver.TakeRebuilt` 对应 `ConnectionLease` 与事务独占；`quoteSQLString`/`QuoteIdent` 对应方言层字面量处理。`runOnSource` 的「导出不得重跑有副作用的 SQL」在 fynequery 中已由结构保证：`dataio.go` 的 `exportContent` 直接复用已取回的 `TableData`，不重跑用户 SQL，因此无需额外的 `changesData()` 拦截器。`test:grid-scrolling` 的滚动区外选中/复制/编辑已由 `rowswidget_virtual_test.go` 的 `TestOffscreenRowSelectionCopyAndEdit` 覆盖。

### 1.16 Go `database/sql`

**架构支点**：`*sql.DB` 是连接池而非单连接，`*sql.Tx` 绑定到单一物理连接直至 Commit/Rollback；`SetMaxOpenConns(1)` 时事务会占满整个池，任何并行的 `db.Query` 必然阻塞；`SetConnMaxLifetime` / `SetConnMaxIdleTime` 控制连接回收，驱动需实现 `driver.ErrBadConn` 让池剔除坏连接；`PingContext` 不验证事务状态，`sql.ErrTxDone` 表示事务已结束。

**对 VivaStudio / fynequery**：本仓 `plugins/internal/pluginkit/pluginkit.go` 的 `meta.slot`（元数据独立 `*sql.DB`）直接解决「主池单连接 + 用户事务占满池导致目录刷新死锁」；`db/mysql.go` 的 `clearDeadTx` 在 `sql.ErrTxDone`/`driver.ErrBadConn` 后立即清理失效事务指针；SQLite `:memory:` 第二连接是空白库，因此 `OpenMetaSlot` 显式返回 `ErrNotSupported` 让宿主回退主连接。这些约束都是 `database/sql` 语义的直接推论，而非驱动特例。

---

## 2. 数据库内核与存储引擎

### 2.1 PostgreSQL

每客户端连接 fork 一个 backend 进程 + shared memory buffer cache；WAL 先落日志再落数据页，使一次 WAL fsync 可摊薄多个并发小事务；MVCC 读不阻塞写、写不阻塞读。

### 2.2 MySQL InnoDB

Buffer Pool / Change Buffer / Log Buffer；Doublewrite Buffer 先把脏页大块顺序写 + **单次 `fsync()`** 再写数据文件正确位置，防止半页写损坏；`DETECT_ONLY` 模式只写元数据不写页内容、恢复也不修复，仅检测不完整页写——**检测与修复解耦**。

### 2.3 DuckDB

编译链分界最清晰：**Parser 完全不知道 catalog**（只产 `SQLStatement`/`QueryNode`/`TableRef`/`ParsedExpression`）→ **Binder 才查 catalog**（表/列/类型/聚合）→ Logical Planner → Optimizer → Column Binding Resolver → Physical Plan Generator → push-based 2048 元组 `DataChunk` 向量执行。`UnifiedVectorFormat` 把 Flat/Constant/Dictionary/Sequence 多种物理表示统一成一种视图，避免函数×向量类型组合爆炸；按 120K 行 Row Group / Column Segment 先 `analyze` 再选轻量编码（Constant/RLE/BitPacking/FOR/Dictionary/FSST/Chimp）。

### 2.4 RocksDB

每次更新写 memtable + WAL；**一个 WAL 覆盖所有 column family**，只有所有 CF 都 flush 过该 WAL 最大 sequence 才能归档/删除；`max_total_wal_size` 触发强制 flush；compaction 支持 Leveled/Tiered/FIFO，`CompactionFilter` 在归并时改写或丢弃 key。

### 2.5 SQLite（WAL 与架构）

架构流水线：`sqlite3_prepare_v2()` → bytecode → VM → B-Tree → VFS；VFS shim（`test_quota.c` 限体积、`test_vfs.c` 注故障）叠加在真实 VFS 上。
WAL 模式：读事务记住 WAL 中最后一个有效提交位置（**end mark**）且全程不变；checkpoint 不得超过最老读者 end mark，故长读事务会饿死 checkpoint 使 WAL 增长；§11 记录 3.7.0–3.51.2 的 WAL-Reset Bug（双连接并发写/checkpoint 可致损坏，3.51.3 修复）。

### 2.6 ClickHouse MergeTree

每次 INSERT 生成自包含不可变 data part（排序→拆列→压缩，稀疏主键索引/跳过索引/列统计/校验和/min-max 全在 part 内，无需中心 catalog）；主键索引指向 8192 行 granule；后台按层级合并 part；官方建议客户端一次插入 20,000 行或用异步插入以减少 part 数。

### 2.7 FoundationDB

Flow 异步运行时把物理接口换 shim、epoll 换时间驱动模拟，多逻辑进程作为 coroutine 在**单线程确定性模拟整个集群**；前 18 个月完全在模拟中开发，种子可复现，`BUGGIFY` 偏置危险路径；Ratekeeper 用控制理论做全局背压；从第一天强制客户端显式 `api_version`，客户端库支持所有历史版本。

---

## 3. 分布式 SQL 系统

### 3.1 TiDB

无状态 SQL 节点 + TiKV/TiFlash + PD；表→KV 有序编码 `tablePrefix{TableID}_recordPrefixSep{RowID}` 与索引编码保证编码前后比较序一致，范围扫描与索引有序性免费获得；元数据存储 `m_` 前缀，PD 维护全局键 `/tidb/ddl/global_schema_version`，每次 DDL 状态变化 +1，各 TiDB 节点后台检查；TSO = 46 位毫秒物理时间 + 18 位逻辑计数器，单调不回退；谓词与预聚合下推到存储节点减少 RPC 往返。

### 3.2 CockroachDB

SQL→KV→Range/Raft；`yacc` AST → 语义分析 → 逻辑计划 → 物理计划，DistSQL 推计算到数据节点；在线 schema 变更基于 F1 论文拆增量中间版本，**硬不变式：同时最多存在两个相邻 schema 版本**；事务层所有语句走事务，写为 **write intent**（临时值 + 指向事务记录的指针）+ 内存 lock table，`TxnCoordSender` 异步心跳保活，提交走 Parallel Commits；HLC + closed timestamp 支持 follower 陈旧读；节点时钟偏移超阈值 80% **立即崩溃**（fail-fast）。

### 3.3 Google Spanner

Paxos + TrueTime 实现外部一致性（strict serializability）。

### 3.4 Vitess

VSchema 按 keyspace 声明路由抽象，把多 keyspace/shard 伪装成单一 MySQL；`RebuildVSchemaGraph` 合成 `SrvVSchema` 下发各 cell；**keyspace ID 是内部概念、按行计算、无物理列**，reshard 时行身份不变；连接串可用 `keyspace@replica` 把角色寻址编码进地址。

---

## 4. Unix / Linux 与系统软件经典

### 4.1 Unix 与 McIlroy 口述史

McIlroy 1989 口述史纠正一个常见误解：**先有 pipe，后有「Unix 哲学」**。1964 年就有「把数据流像花园水管一样拧在一起」的构想，但前缀记法无法容纳各命令选项，卡了 8 年；直到 Thompson 一夜间实现 `|` 并把 `grep`/`cat` 改成读 stdin，工具箱范式才成立（「Pipes created it.」）。另一条判断：别把为特定使用方加的胶水塞进工具本身（「I should have put this glue outside, instead of in the program」）。

### 4.2 Plan 9

三原则：资源即文件、统一 9P 协议、每进程独立 namespace（`mount`/`bind`/`unmount`）。
- union directory：`/bin` 是 `/$cputype/bin` + `/rc/bin` 的 union，查找取首个匹配；新建只落带 create 权限的目录。
- 设备用文本文件控制：`/dev/eia1ctl` 写 `b1200` 设波特率；`/proc/<pid>/status` 是文本，`ps` 只打印并轻微格式化；`import helix /proc` 后本地 `ps` 直接看远程进程——**可观测性内建为文件接口**。
- 9P 有状态 fid + 字节流，17 条消息覆盖认证、导航、I/O、属性；跨架构数据以文本或预定义字节序为主。

### 4.3 tmux

单二进制 client/server：先尝试连 Unix socket，连不上就 fork 后台 server；**server 独占全部状态**（sessions/windows/panes/paste buffers/options），client 是无状态中继，detach/reattach 不丢状态。`PROTOCOL_VERSION 8` 每次消息校验；libevent + `cmdq` 每轮先排空全局队列再排空每 client 队列，命令可返 `CMD_RETURN_WAIT` 延后；**winlink 间接层**使同一 window 能以不同 index 出现在多个 session，window 引用计数管理生命周期。

### 4.4 Redis

自研 `ae.c` 事件循环（`aeEventLoop` 持 `events[]`/`fired[]`/`timeEventHead`/`beforesleep`；epoll + 1ms `serverCron` 时间事件）；单线程命令执行，故一条慢命令阻塞后续所有客户端；pipelining 同时降 RTT 与 syscall（loopback 10,000×PING 1.185s→0.251s），但需分批避免 server 队列吃内存。

### 4.5 Kafka

顺序追加日志 + 页缓存优先（线性写 ~600MB/s vs 随机写 ~100kB/s）；O(1) 追加代替 B-Tree；message set 分批 + producer/broker/consumer 统一二进制格式 + `sendfile` 零拷贝；consumer pull + long poll，消费位置只是分区 offset 整数可 checkpoint/rewind；ISR 而非多数派，写需全部 ISR 确认。

### 4.6 Ken Thompson《Reflections on Trusting Trust》

即便完整审计编译器源码，若二进制被植入自我复制后门，源码审查无法发现；信任必须落在二进制完整性与可复现构建上。

---

## 5. Agent 工具与协议

### 5.1 Pi（`earendil-works/pi`，原 `badlogic/pi-mono`）

[how-pi-works.md](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/how-pi-works.md)：会话是**树**，从根到当前条目的路径提供下一次模型请求的上下文；从旧条目继续创建新分支而非覆盖；JSONL 每条带 ID 与 parent 指针；**compact 是插入摘要节点，原始条目仍留树中可回溯**；base instructions + context files + 工具定义 + 技能描述装配上下文，完整技能按需加载；Interactive/Print/JSON/RPC/SDK 共用一套机制；先决定 project trust 再加载项目设置与资源。

### 5.2 oh-my-pi / omp（`can1357/oh-my-pi`）

Pi 的 Rust 核心重写分叉（约 80k 行 Rust + TS 层），加 IDE/LSP/DAP 接线。核心架构思想：**16 种内部 URI scheme 统一到 FS-shaped 工具**（`pr://`、`issue://`、`agent://`、`skill://`、`ssh://` 等，不增工具只增 scheme）；`ast_edit` 预览→`resolve` 接受两阶段写入；hashline 按内容哈希锚点定位，文件过期即拒绝补丁；冷门工具以 bash 命令按需挂载；ripgrep/glob/bash 5.3 进程内实现。

### 5.3 Claude Code

agentic loop = gather context → take action → verify results；`~/.claude/projects/` 明文 JSONL 会话支持 resume/fork/checkpoint；`CLAUDE.md`/auto memory/skills 描述常驻、正文按需加载；MCP tool search 延迟加载；自动 compaction 带 thrashing 检测；子代理独立上下文只回传摘要；权限四档（Auto/Manual/Accept edits/Plan）；**30+ 生命周期 hooks**（`PreToolUse` 可阻断、`PermissionRequest`、`PostToolUse`、`PreCompact` 等），handler 可为 shell/HTTP/MCP/LLM/子代理——**把「别做什么」从提示词变成执行路径上的确定性闸门**。

### 5.4 OpenAI Codex

核心 harness + **App Server**（JSON-RPC lite over stdio/JSONL，双向通信，一个请求产生多条事件通知，服务端可反向发起 approval 并暂停 turn）；三个原语 `Item`（started→delta→completed）/`Turn`/`Thread`（create/resume/fork/archive 持久容器）；`initialize` 握手协商协议版本与能力，向后兼容允许老客户端配新 server；协议生成 TS 定义/JSON Schema 作单一事实源；TUI 也重构为 App Server 客户端。沙箱用 OS 原生机制约束命令，子进程继承限制贯穿进程树。

### 5.5 OpenCode

一个插件包拆 Server / `./tui` / `./gui-experimental` / `./rpc` 四个 part；`./rpc` 只导出类型化契约不加载实现；实现与契约分离、按端分发。

### 5.6 MCP 与 Agent Skills

MCP：Host 创建并管理多个 Client，每个 Client 与 Server 1:1 有状态会话；**完整对话历史留在 host，server 不得读全会话、不得看见其他 server**；传输 stdio（换行分隔 JSON）或 Streamable HTTP。
Agent Skills：`SKILL.md` = YAML frontmatter（`name`/`description`/`compatibility`/`allowed-tools`）+ Markdown 正文，可选 `scripts/`/`references/`/`assets/`；描述用于发现，正文按需加载。

---

## 6. 通用系统不变式

### 6.1 Git

4 类数据：不可变 objects（commit/tree/blob/tag，ID = 类型与内容的密码学哈希）、references、index（暂存区）、reflogs。commit 存顶层 tree ID 与父提交 ID，**不存 diff**（`git show` 现算）；改 2 个文件只新建 2 个 blob；index 提供「先组装、后原子提交」的中间态；reflog 记录可变指针的历史，使 `reset --hard` 后旧对象仍可恢复。

### 6.2 Nix

不可变 store path + derivation（输入→输出配方）+ deriving path（构建前引用输出）；GC 存活判据极简：`gcroots` 目录下指向 store path 的符号链接即 root，递归搜索，指向非 store 路径的链接忽略；profile 只是符号链接，切换/回退不重建。**显式 root 树替代隐式引用计数**。

### 6.3 LMDB

单级存储 mmap（默认只读映射，stray write 直接 SEGV 暴露 bug）；**CoW + MVCC 替代 WAL**（已用数据永不覆写，读者无锁一致快照）；关键收敛：不做 Full MVCC，**名义上只维护两个版本**，旧版仅因读者事务延长而延后回收，用无锁空闲页表尽快复用。与 CockroachDB「最多两版 schema」是同一收敛点。

### 6.4 Envoy xDS

资源类型版本独立于传输版本；每 `DiscoveryResponse` 带 `nonce`，客户端后续请求必须回传 `response_nonce` 绑定具体响应；ACK = 各资源单独校验有效并打算应用（不代表已应用成功），NACK 带 `error_detail` 且保持旧版本；**更新被拒时沿用最后有效配置**；四种变体 = SotW/增量 × 独立流/聚合流（ADS）；PGV 校验注解不等于客户端实际校验（放宽注解不算破坏性变更），控制面不可替对端猜校验。

### 6.5 Prisma 8

契约优先：PSL → 确定性 JSON IR + TS 类型取代重型 codegen，契约含 `contractHash` 密码学绑定所有产物；运行时结构化 Plan 带 AST、引用列、contract hash；三维架构 Domains（Framework/SQL Family/Targets/Extensions）× Layers（依赖只向下）× Planes（Shared/Migration/Runtime），由 `architecture.config.json` + `pnpm lint:deps` **机械化强制**；中间件以活动树 + 拦截器（`beforeCompile`/`beforeEncode`/`intercept`/`onRow`）观察改写执行。

---

## 7. 横向主题与 VivaStudio 现状对照

| 主题 | 外部共识 | VivaStudio 现状（2026-12-25） | 判断 |
|---|---|---|---|
| **插件进程隔离** | Beekeeper Utility、DbGate child processes、RustGrip Tauri、Codex App Server | `cmd/viva-sqlplugin` 独立进程 + 插件线（`close`/`closeConn`/`cancel`）；`dbcore@v0.22.0/plugindriver` 启动 `Banner{Proto,Version,Kind}` 校验（`driver.go:108-113`、`cmd/viva-sqlplugin/main.go:62`）；`plugincatalog.go:319,361` 校验 `protocolVersion == 1` | 已对齐；**严格版本握手已存在** |
| **统一接口 + 显式不支持** | Plan 9 9P、Chat2DB §9、`ErrNotSupported` | 插件连接统一走内核连接态 wire（`Conn.BrowseRows`/`ListIndexes`/`ListForeignKeys`/`Close`；自有 `viva.*` 绕行已于 v0.22.0 收口删除）；Trino 外键返非 nil 错误而非空列表冒充 | 已对齐（铁律二） |
| **内容哈希与不可变校验** | Git object ID、Nix store path、Prisma `contractHash`、Thompson | `plugincatalog.go:36,556` SHA-256 + `verifyFileHash`；`:423-442` attestation `sha256:<64 hex>`；`docs/plugin-market.md` 诚实声明 `directoryDigest` 不假装可复算 | 已对齐；保持不造假的边界声明 |
| **拒绝时保留最后有效状态** | Envoy NACK 沿用旧配置 | `viva-local/ui/effects.go:217` `runID` 丢弃过期结果；`viva.*` `ErrNotSupported` 隐藏分支 | 已对齐 |
| **两阶段写入 / 确定性前置闸门** | Git index、Claude `PreToolUse`、omp `ast_edit`→`resolve` | SQL 只入编辑器不自动执行（`ai_ui.go:1-4`）；`db.go:2113,2135` `writeGuard`；只读连接/两步确认；`syncdb.go:599` 无主键拒绝 | 已对齐（铁律一/三） |
| **追加日志 + 版本戳增量刷新** | Kafka 日志、Pi JSONL | `history.go:17,33,41,45` `history.jsonl` + `version uint64`，cap 500，重绘不重算显示串 | 已对齐 |
| **统一路径命名空间** | Plan 9、omp 16 schemes | `read`/`grep` 等工具已支持 `local://`、`proc://`、`agent://`、`skill://`、`history://` 等 `://` | 已对齐（本 harness 层） |
| **单一引用规则 / 唯一 SQL 构造** | DuckDB `UnifiedVectorFormat`、Chat2DB `ISqlBuilder` | `ident.go` 唯一标识符引用规则、`docs/dialect-facts.md` 事实表 | 已对齐 |
| **能力表驱动 UI 显隐** | Beekeeper `disabledFeatures`、RustGrid「隐藏优于置灰」 | `capabilities.go` 声明式表 + 12 个谓词适配器（`engineSupports`）；2026-12-26 补 duckdb/mongo 行与 tab/子视图显隐表驱动 | **部分对齐 → 表与显隐已落地**（维护菜单/连接对话框等次级入口仍以谓词收敛） |
| **执行用途与溯源** | DBeaver `DBCExecutionPurpose`、Beekeeper `ExecutionContext` | `execcontext.go` `execContext{By,Purpose}` 挂在 `queryKey.ec` 与 effect ctx；`execRecorder` 只放行 `user/user` 进 `history.jsonl`（2026-12-26 阶段 2.1） | **已对齐**（stage 2.1）；跨引擎会话用途过滤待真机 |
| **查询/元数据连接分离** | PostgreSQL 每连接 backend、RSQL 8+4 双池、SQLite checkpoint 饿死 | `metaslot.go` 每插件连接第二条 `viva.openSlot` 元数据线（第二 `dbcore.Driver`）；`cancelQuery` 按运行代取消，不取消连接 scope；`viva.closeSlot` 按 catalog 版本退休陈旧 slot（2026-12-26 阶段 2.2/3 宿主侧） | **已对齐（宿主侧 + 插件线）**；真机 PG/MySQL/CH 长查询并发仍待服务端 |
| **per-window 会话与事务** | PL/SQL Developer §19（pinned/unpinned + 三档 session mode）、tmux winlink | Multi/Single 已落地：控制台可持独立 `sessionConn`（`sessionConn`/`sessionMode`/`exec`），切换 UI 在 `app.go:5996-6016`（2026-12-26） | **部分落地**：Dual 档、服务端事务探针（`sessionProbes` 空）与多引擎真机双事务验证未做 |
| **catalog 快照版本化** | TiDB `global_schema_version`、Cockroach 两版 schema、Nix 显式 root | `metacache.go` `catalogGeneration(schemas)` 内容哈希 + `cachedCatalog.Generation`；`m.catalogGeneration` 对比决定树重建，并把版本传给插件 metadata slot 退休陈旧快照（2026-12-26 阶段 2.2） | **已对齐（本地内容哈希）**；服务端 schema 版本号未做（跨 12 引擎无统一 API） |
| **架构边界机械化** | Prisma `pnpm lint:deps` | `ident.go`、`go vet`、`viva vet`；`dialectguard_test.go` 以 AST 门禁扫描公共层文件（上游 `viva vet` 检查固定、不可扩展项目规则，故落在同一 CI 的 `go test`） | **已对齐**（2026-12-26） |
| **多形态后端复用** | CloudBeaver、pgAdmin 4 | 纯逻辑文件 + 薄 `*_ui.go` + `dbcore` 外部内核 | 已对齐（轻量版） |
| **明确不照搬** | — | Eclipse OSGi/GraphQL、Electron Web 栈、Wasm 扩展运行时、OCI 客户端绑定、VCS/Git 集成、PL/SQL 调试器、100+ 引擎、企业 Kerberos/SSO | `docs/dbeaver-ce-gap-analysis.md` §6 已排除 |

### 由外部原理直接解释的本仓既有工程约束

1. **multi-row INSERT（500 行/条）**：PostgreSQL WAL 摊薄 fsync、InnoDB doublewrite 单次 fsync、Kafka message set 分批、ClickHouse 减少 parts、Redis pipelining 降 RTT+syscall——五条独立原理指向同一结论：**瓶颈是每语句一次进程往返与 fsync 次数，不是 SQL 执行**。
2. **宿主侧 shim 绕行内核缺陷 3/5/6**：SQLite VFS shim 哲学 + 铁律五（登记 `docs/upstream-dbcore-issues.md` 与上游 issue，不在内核打补丁）。
3. **禁止 sleep/忙等等待 UI 就绪**：Kafka long poll、GPUI `flush_effects`、Viva `EffectState` 同属条件变量/事件驱动。
4. **不把「没有」说成零**：Chat2DB §9 显式 unsupported、Envoy NACK 保留旧配置、RustGrid 无主键拒绝猜测（本仓 `syncdb.go:599`）。

### 已识别的具体契约缺口

- `cmd/viva-sqlplugin/main.go:495`：注释明确写「The scope rides the connection, not the wire: ConnBrowseParams has no schema」，宿主参数传不到插件，只能在分派处用连接 scope 兜底。对应上游 dbcore#5 / PR #14（已提，CI 全绿，待合并发版）；按 McIlroy 标准，这类胶水应在协议层收敛而非长期留在分派处。

---

## 8. 一手来源索引

**数据库客户端**：[DBeaver architecture skill](https://github.com/dbeaver/dbeaver/blob/devel/.agents/skills/dbeaver-architecture/SKILL.md) · [DBPDataSource.java](https://github.com/dbeaver/dbeaver/blob/devel/plugins/org.jkiss.dbeaver.model/src/org/jkiss/dbeaver/model/DBPDataSource.java) · [DBCExecutionContext.java](https://github.com/dbeaver/dbeaver/blob/devel/plugins/org.jkiss.dbeaver.model/src/org/jkiss/dbeaver/model/exec/DBCExecutionContext.java) · [postgresql/plugin.xml](https://github.com/dbeaver/dbeaver/devel/plugins/org.jkiss.dbeaver.ext.postgresql/plugin.xml) · [CloudBeaver Server Architecture](https://dbeaver.com/docs/cloudbeaver/Server-Architecture/) · [WebSession.java](https://github.com/dbeaver/cloudbeaver/blob/devel/server/bundles/io.cloudbeaver.model/src/io/cloudbeaver/model/session/WebSession.java) · [Beekeeper CLAUDE.md](https://github.com/beekeeper-studio/beekeeper-studio/blob/master/CLAUDE.md) · [utility.ts](https://github.com/beekeeper-studio/beekeeper-studio/blob/master/apps/studio/src-commercial/entrypoints/utility.ts) · [clients/index.ts](https://github.com/beekeeper-studio/beekeeper-studio/blob/master/apps/studio/src/lib/db/clients/index.ts) · [BasicDatabaseClient.ts](https://github.com/beekeeper-studio/beekeeper-studio/blob/master/apps/studio/src/lib/db/clients/BasicDatabaseClient.ts) · [plugin modules README](https://github.com/beekeeper-studio/beekeeper-studio/blob/master/apps/studio/src/services/plugin/modules/README.md) · [TablePlus 十年回顾](https://tableplus.com/blog/2026/11/tableplus-2026-ten-years.html) · [设计哲学](https://tableplus.com/blog/2018/10/how-to-build-a-product-people-love.html) · [PL/SQL Developer 14 Manual PDF](https://origin2.cdn.componentsource.com/sites/default/files/resources/allround-automations/718836/plsql-developer-manual-14.pdf) · [Plug-In interface PDF](https://www.developpez.net/forums/attachments/p76105d1303122616/environnements-developpement/delphi/langage/plugin-ssh-sftp-deconnection-lente/plugindoc.pdf) · [Oracle SQL Developer 架构](https://download.oracle.com/oll/tutorials/SQLDeveloper/html/productovw.htm) · [Veesker CE](https://github.com/Veesker-Cloud/veesker-community-edition) · [DataGrip EP List](https://plugins.jetbrains.com/docs/intellij/data-grip-extension-point-list.html.md) · [DDL Data Sources](https://www.jetbrains.com/help/datagrip/ddl-data-sources.html) · [Navicat Model Conversion](https://help.navicat.com/hc/en-us/articles/217804488-How-can-I-synchronize-a-model-to-different-server-types) · [RustGrip](https://github.com/yazouv/rustgrip)（`lib.rs`/`tx.rs`/`SECURITY.md`/`docs/development.md`） · [RustGrid](https://yisier.github.io/rustgrid/) · [RSQL](https://github.com/rust-dd/rsql) · [DbGate CLAUDE.md](https://github.com/dbgate/dbgate/blob/master/CLAUDE.md) · [Chat2DB IPlugin.java](https://github.com/OtterMind/Chat2DB/blob/main/chat2db-community-server/chat2db-community-spi/src/main/java/ai/chat2db/spi/IPlugin.java) · [java-plugin-contracts.md](https://github.com/OtterMind/Chat2DB/blob/main/spec/code/server/java-plugin-contracts.md) · [SQLGlot](https://github.com/tobymao/sqlglot) · [AST Primer](https://github.com/tobymao/sqlglot/blob/main/posts/ast_primer.md)

**第五轮追加**：[Fyne Custom Widget](https://docs.fyne.io/extend/custom-widget/) · [Fyne Organisation and Packages](https://docs.fyne.io/architecture/organisation/) · [Fyne Using Goroutines](https://docs.fyne.io/started/goroutines/) · [Letos/SQLiteStudio AGENTS.md](https://github.com/pawelsalawa/letos/blob/master/AGENTS.md) · [Developers manual](https://github.com/pawelsalawa/sqlitestudio/wiki/Developers_manual) · [Plugin's JSON file](https://github.com/pawelsalawa/sqlitestudio/wiki/Plugin%27s_json_file) · [pgAdmin 4 Code Overview](https://www.pgadmin.org/docs/pgadmin4/latest/code_overview.html) · [pgadmin/utils.py](https://github.com/pgadmin-org/pgadmin4/blob/master/web/pgadmin/utils/__init__.py) · [Antares AGENTS.md](https://github.com/antares-sql/antares/blob/develop/AGENTS.md) · [Go database/sql](https://pkg.go.dev/database/sql)

**内核与存储引擎**：[PostgreSQL Arch](https://www.postgresql.org/docs/current/tutorial-arch.html) · [WAL](https://www.postgresql.org/docs/current/wal-intro.html) · [MVCC](https://www.postgresql.org/docs/current/mvcc-intro.html) · [InnoDB Architecture](https://dev.mysql.com/doc/refman/9.7/en/innodb-architecture.html) · [Doublewrite](https://dev.mysql.com/doc/refman/9.7/en/innodb-doublewrite-buffer.html) · [DuckDB Overview](https://duckdb.org/docs/current/internals/overview) · [Vector](https://duckdb.org/docs/current/internals/vector) · [Lightweight Compression](https://duckdb.org/2022/10/28/lightweight-compression.html) · [RocksDB WAL](https://github.com/meta/rocksdb/wiki/Write-Ahead-Log-(WAL)) · [SQLite Arch](https://sqlite.org/arch.html) · [VFS](https://sqlite.org/vfs.html) · [WAL](https://sqlite.org/wal.html) · [ClickHouse Parts](https://clickhouse.com/docs/concepts/core-concepts/parts) · [FoundationDB Engineering](https://apple.github.io/foundationdb/engineering.html) · [Testing](https://apple.github.io/foundationdb/testing.html) · [TiDB Architecture](https://docs.pingcap.com/tidb/stable/tidb-architecture) · [Computing](https://docs.pingcap.com/tidb/stable/tidb-computing) · [TSO](https://docs.pingcap.com/tidb/stable/tso) · [CockroachDB SQL Layer](https://docs.cockroachlabs.com/docs/stable/architecture/sql-layer) · [Transaction Layer](https://docs.cockroachlabs.com/docs/stable/architecture/transaction-layer) · [Spanner External Consistency](https://cloud.google.com/blog/products/databases/strict-serializability-and-external-consistency-in-spanner) · [Vitess VSchema](https://vitess.io/docs/archive/22.0/reference/features/vschema/)

**系统与 Agent**：[McIlroy Oral History](https://dspinellis.github.io/oral-history-of-unix/mike/transcripts/mcilroy.htm) · [Plan 9 paper](https://9p.io/sys/doc/9.html) · [tmux Wiki](https://github.com/tmux/tmux/wiki/Getting-Started) · [tmux from 10,000 Feet](https://readoss.com/en/tmux/tmux/tmux-architecture-navigate-source) · [Redis Event Library](https://redis.io/docs/latest/operate/oss_and_stack/reference/internals/internals-rediseventlib/) · [Pipelining](https://redis.io/docs/latest/develop/using-commands/pipelining/) · [Latency](https://redis.io/docs/latest/operate/oss_and_stack/management/optimization/latency) · [Kafka Design](https://kafka.apache.org/44/design/design/) · [Reflections on Trusting Trust](https://dl.acm.org/doi/10.1145/358198.358210) · [Pi how-pi-works.md](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/how-pi-works.md) · [omp README](https://github.com/can1357/oh-my-pi) · [Claude Code How it works](https://code.claude.com/docs/en/how-claude-code-works) · [Hooks reference](https://code.claude.com/docs/en/hooks) · [Codex App Server](https://openai.com/index/unlocking-the-codex-harness) · [Codex Sandbox](https://openai.com/index/inside-the-codex-sandbox) · [OpenCode Plugins](https://opencode.ai/docs/build/plugins) · [MCP Architecture](https://github.com/modelcontextprotocol/specification/blob/main/docs/specification/2025-06-18/architecture/index.mdx) · [Agent Skills Spec](https://agentskills.io/specification) · [Git Data Model](https://git-scm.com/docs/gitdatamodel) · [Nix GC Roots](https://nix.dev/manual/nix/stable/package-management/garbage-collector-roots) · [LMDB](https://xgwang.me/posts/how-lmdb-works/) · [Envoy xDS](https://www.envoyproxy.io/docs/envoy/latest/api-docs/xds_protocol.html) · [Prisma 8 ARCHITECTURE.md](https://github.com/prisma/orm/blob/main/ARCHITECTURE.md) · [Zed GPUI Ownership](https://zed.dev/blog/gpui-ownership) · [Zed Extensions](https://zed.dev/blog/zed-decoded-extensions) · [Zed Capabilities](https://zed.dev/docs/extensions/capabilities) · [pgAdmin 4](https://www.pgadmin.org/docs/pgadmin4/development/getting_started.html)

**本仓**：[`CLAUDE.md`](../CLAUDE.md) · [`docs/architecture.md`](architecture.md) · [`docs/roadmap.md`](roadmap.md) · [`docs/dbeaver-ce-gap-analysis.md`](dbeaver-ce-gap-analysis.md) §6/§10 · [`docs/plugin-market.md`](plugin-market.md) · [`docs/dialect-facts.md`](dialect-facts.md) · [`docs/upstream-dbcore-issues.md`](upstream-dbcore-issues.md) · [`ident.go`](../ident.go) · [`db.go`](../db.go) · [`app.go`](../app.go) · [`history.go`](../history.go) · [`metacache.go`](../metacache.go) · [`plugincatalog.go`](../plugincatalog.go) · [`syncdb.go`](../syncdb.go) · [`ai_ui.go`](../ai_ui.go) · [`cmd/viva-sqlplugin/main.go`](../cmd/viva-sqlplugin/main.go) · [`viva-local/ui/effects.go`](../viva-local/ui/effects.go)
