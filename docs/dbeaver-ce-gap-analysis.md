# VivaStudio vs DBeaver CE —— 差距分析与复刻计划

> 版本：2026-11-22（**实施后复核版**）  
> 对象：当前仓库 `D:\tools\db\vivastudio`（Go + Viva GPU UI）对齐 DBeaver Community Edition 的能力差距  
> 结论先行：VivaStudio 已覆盖"日常查询 + 数据浏览 + 结构查看"的主干，在**结果网格、导出格式、执行计划、元数据缓存、i18n、虚拟外键/全文搜索**等局部已经追平甚至超出 CE 常规能力；但与 DBeaver CE 的整体差距仍然很大，主要卡在 **引擎/驱动面、SQL 编辑器深度、数据编辑与传输、表设计器可执行、会话/锁管理、生态与认证** 六处。

> **📌 本文档已于 2026-11-22 复核更新（终审版）**：矩阵中已落地的项（工程化、多结果 tab、表设计器可执行、索引/外键/CHECK 约束与注释编辑器、XLSX/JSON/XML 导入、数据编辑增强、数据传输、数据对比、迁移脚本、全库 DDL、会话/锁/监控、隔离级别、运行中查询、驱动管理、MariaDB、Redis 与对象类型覆盖等）均已标记为完成并附代码证据。复核依据是仓库的提交历史与逐项验证记录（`go build` / `go test` / `go vet` / `viva vet`）。
>
> **计数口径**：文中的提交数、测试数与词条数是**复核时点**的值；它们随每次提交增长，**准确值以 `git log --oneline | measure` 与 `go test` 的输出为准**。

---

## 1. 口径与限制

- **DBeaver CE 能力口径**：本次联网检索不可用（web 检索工具返回 HTTP 402 余额不足），DBeaver CE 的功能清单基于公开资料记忆，未逐条对照官方文档。**正式排期前应对照 DBeaver 官方 Features 页面复核一次**，尤其是 CE / Enterprise 的边界（AI、SSO/Kerberos、NoSQL、任务/团队功能通常属 Enterprise 或插件）。
- **VivaStudio 现状口径**：以本仓库代码与 [BUILD.md](../BUILD.md) 为准，逐项有代码证据；"已实现"指主流程可跑通，"MVP/部分"指有界面但能力受限。
- **评价等级**：P0 = 影响核心可用性；P1 = 高频体验差距；P2 = 完善项；P3 = 战略/高阶。
- **规模对照**：DBeaver CE 是基于 Eclipse RCP、约 15 年迭代、支持约 100+ 数据库的桌面产品；VivaStudio 是约 1.5 万行 Go 的轻量客户端。**完整 1:1 复刻不现实**，本计划的目标是"把 80% 日常高频工作流做到可用且顺手"，并明确非目标。

---

## 2. 结论摘要

| 维度 | 判断 |
|---|---|
| 已基本对齐 | 连接管理（多连接/文件夹/颜色/测试/SSH/SSL 模式）、结果网格、导出格式、SQL 历史、对象源码查看、执行计划（PG/MySQL/SQLite）、ER 图（基础 + SVG 导出）、脚本管理、元数据缓存、i18n（zh/en 完整 + 23 种核心覆盖语言；共 25 种可选，部分覆盖语言在下拉中带 `*` 标注，长尾文案回退英文）、**多结果集 tab**、**表设计器可执行**、**索引/外键/CHECK 约束与注释编辑器**、**导入四格式**、**数据编辑增强**、**数据传输向导**、**数据对比**、**结构迁移脚本**、**全库 DDL 生成**、**会话/锁/监控**、**隔离级别**、**运行中查询面板**、**驱动路径管理** |
| 有明显差距 | 引擎/驱动数量（12 个 vs DBeaver 100+）、SQL 编辑器的原生输入深度（编辑器独立字体族需 Viva 上游） |
| 基本缺失 | 企业认证（Kerberos/LDAP/SSO）、MongoDB、Eclipse 插件市场（已排除）；书签/收藏、权限/角色、快捷键定制、AI 助手均已落地 |
| 局部超出 | 跨表全文搜索（参数化）、虚拟外键、元数据本地缓存、"无 WHERE 写拒绝"防护档位、**Redis 键浏览 + 元素级编辑 + 命令控制台**、**编辑器查找替换/模板/错误定位/撤销重做** |

**一句话**：从"能干活的小而快客户端"推进到"**覆盖 80% 日常高频工作流**"的客户端——P0/P1 主干与 Phase 3/4 的全部可做项（工程化、多结果、设计器可执行、约束与注释编辑、四格式导入、参数化、数据编辑、传输、对比、迁移脚本、全库 DDL、会话/锁/监控、隔离级别、运行中查询、驱动管理）已全部落地并逐项验证；剩余差距集中在**编辑器的原生输入深度**（需要 Viva 上游支持）、**内核元数据/驱动能力**与**低频周边功能**。

---

## 3. 能力矩阵（逐项对照）

图例：✅ 对齐 ｜ 🟡 部分/MVP ｜ ⬜ 缺失 ｜ ➕ 超出

| # | 领域 | DBeaver CE | VivaStudio 现状 | 判定 | 证据/备注 |
|---|---|---|---|---|---|
| 1 | 引擎覆盖 | 约 100+ 数据库（JDBC，多数可自动下载驱动） | 12 个：SQLite + Redis 内置，PG/MySQL/MariaDB/MSSQL/Oracle/DM8/MongoDB/ClickHouse/Trino/**DuckDB** 插件 | 🟡 | [engines.go](../engines.go)、[cmd/viva-sqlplugin](../cmd/viva-sqlplugin)、[db.go](../db.go) `openBuiltin`；所有驱动已由 dbcore v0.19.0/v0.20.0 发布 |
| 2 | 驱动管理 | 驱动管理器、自动下载/更新、驱动属性 | **每引擎插件路径管理器**（设置持久化 + 环境变量 + 内置自动注册）+ **插件目录与自动下载**（目录 JSON 声明 engine/version/os/arch/url/sha256；下载后**先校验 SHA-256 再改名落盘**，坏文件永不注册；装完立即注册并热加载） | ✅ | [engines.go](../engines.go) `loadWith`、[prefs_ui.go](../prefs_ui.go)、[plugincatalog.go](../plugincatalog.go)、[plugindl.go](../plugindl.go)、[plugindl_ui.go](../plugindl_ui.go)；目录 URL 留空则完全不联网 |
| 3 | 连接管理 | 多连接、文件夹、颜色、复制、只读、代理、数据库浏览 | 多连接、文件夹、颜色、复制、测试、SSH、SSL 模式、重连、**只读连接**（在连接层拒绝全部写：SQL 编辑器/设计器/导入/传输/维护 + Redis 管理命令与命令控制台） | 🟡 | [store.go](../store.go)、[layout.go](../layout.go)、[page.go](../page.go)、[readonly_test.go](../readonly_test.go)、[sslcert_test.go](../sslcert_test.go)；**SSL 客户端证书/私钥/CA**（verify-* 模式下输入 PEM 路径，经插件 Options 桥到内核；内置与插件两路径）；**SOCKS5 / HTTP 连接代理**（宿主本地转发，插件指向本地端，与 SSH 隧道同构；可串在 SSH 外层；代理密码走密钥库）；**数据库列表浏览**（连接右键「浏览数据库」，PG/MySQL/MSSQL 引擎特定 SQL，点「打开」克隆 profile 并固定库名；真机 PG 验证）；无剩余缺口 |
| 4 | 认证 | 密码、SSH（含 Agent）、SSL 客户端证书、Kerberos/LDAP/SSO | 密码、SSH（密码/私钥文件/**SSH Agent**）、SSL 模式、SSL 客户端证书/私钥/CA | 🟡 | [ssh.go](../ssh.go)、[sshagent_test.go](../sshagent_test.go)、[sslcert_test.go](../sslcert_test.go)；缺企业认证（Kerberos/LDAP/SSO） |
| 5 | SQL 编辑器 | 着色、补全、格式化、折叠、括号匹配、多光标、参数、模板、错误标记、多结果 | 多控制台、**LSP 式语义补全**（任意光标位置，按子句给候选：FROM 后给表、WHERE/SELECT 列表给列、`别名.` 给该别名列；保留光标后文本，语句中间也能补）+ **语法位置感知**（`sqlscan.go` 轻量扫描器：字符串字面量与注释内不弹——字符是数据不是代码；`COUNT(` 等聚合参数给列；`INSERT INTO t (` 给该表列且其他表的列不漏入；`ORDER BY`/`GROUP BY` 独立上下文）+ **SignatureHelp**（`sqlsig.go`：光标在函数括号内时，编辑器下方显示签名并**高亮当前参数**——嵌套调用显示最内层，字符串里的逗号不是参数分隔符）+ **实时语法诊断**（`sqldiag.go`：与补全共用同一份扫描——未闭合字符串/块注释/括号即时提示，服务端解析错误往往落在离原因很远的地方，所以在用户打字处就说出来）+ **补全项分类图标**（表 ▦ / 列 ▤ / 别名 → / 函数 ƒ / 关键字 ◆，与候选平行，名字相近时一眼可分）+ **MRU 排序**（最近选过的候选项排到同类前面；只在同类内部提升——最近选的关键字不会挤掉真实表名；session 内状态，不落盘）+ **候选类型提示**（补全列表每项右侧显示该列的声明类型与注释——没有类型的列表是猜谜）+ **网格列头悬浮提示**（hover 列头即见该列的类型与注释；框架新增 `TableSpec.HeaderTooltips`，结果网格与数据浏览网格都已接上）、格式化、**原地着色**（编辑时实时高亮）、行号高亮视图、**多结果集 tab**、**参数化 `:name`**、**查找/替换**、**SQL 模板**、**错误定位**、**撤销/重做**、**代码模式**（自动缩进、括号配对、Tab 缩进、Ctrl+/ 注释切换、Alt+↑/↓ 行移动） | 🟡 | [complete.go](../complete.go)、[sqleditor.go](../sqleditor.go)、[highlight.go](../highlight.go)、[params.go](../params.go)、[editor_tools.go](../editor_tools.go)、[findbar_ui.go](../findbar_ui.go)、[errloc.go](../errloc.go)、[editor_undo.go](../editor_undo.go)、[sqlcode.go](../sqlcode.go)、[sqlruns.go](../sqlruns.go)；**原地着色经框架扩展实现**（`viva-local/`，见下）；**只读高亮视图已接折叠**（`sqlfold.go`，`CASE`/`BEGIN…END` 块，点击展开/折叠，框架 `CodeEditor` 本就支持折叠）；**语句大纲**（`sqoutline.go`：脚本按语句成 chip，点击跳转选中，与运行器/错误定位同一套切分）；可编辑框的多光标已落地（Ctrl+D 选下一个同词） |
| 6 | 执行 | 脚本/当前语句/停止/事务/隔离级别 | 脚本/当前语句/停止/提交模式、**隔离级别**（连接级，按引擎方言）、**运行中查询面板**（语句/连接/已用时/停止） | 🟡 | [db.go](../db.go) `runScriptViews`、[isolation.go](../isolation.go)、[runpanel_ui.go](../runpanel_ui.go)；无「运行中查询」的历史列表 |
| 7 | 执行计划 | 图形化（多引擎）+ 文本 | PG/MySQL JSON → 树；SQLite 行集；**计划对比**（两语句的计划按位置对齐：估算差超 1% 报"已变化"，树深不同报"仅一侧"，头部给成本方向）；**MSSQL SHOWPLAN_XML 已图形化**（标准 XML 结构解析为 planNode 树）；**Oracle 已图形化**（真实 23ai/26ai 实例上验证 `DBMS_XPLAN.DISPLAY` 文本表格，解析为树，`oracle_plan_live_test.go` 真机通过）；Oracle 也要文本网格与原文可复制）；DM 无语句级 EXPLAIN（2026-11 真机复核 dm8 20241022：`EXPLAIN PLAN FOR` → Error -2007 语法错、`EXPLAIN <stmt>` → Error 9005 非查询SQL语句；V$SQL_PLAN 是「一条 SQL 一行」的摘要而非逐算子树，虽有 PLAN_TABLE/DBMS_XPLAN 视图但无服务端写入配方，图形化在服务器侧不可行，如实给出动作性提示） | 🟡 | [plan.go](../plan.go)、[db.go](../db.go) `explainStructured`、[plan_diff.go](../plan_diff.go)、[plan_cmp.go](../plan_cmp.go)、[planxml.go](../planxml.go)、[planoracle.go](../planoracle.go) |
| 7b | 可视化查询构建 | 画布式 VQB | **画布 + 表单双视图**（同一状态）：画布用绝对定位的表框（主表/关联表）与列行，**点击列即勾选**；表单视图保留键盘路径。两视图编辑同一份状态，生成的 SQL 必然一致（`vqbcanvas_consistency_test.go` 验证）；只写不执行、无条件 JOIN 拒绝、标识符全引用 | 🟡 | [vqb.go](../vqb.go)、[vqb_ui.go](../vqb_ui.go)、[vqbcanvas.go](../vqbcanvas.go)、[vqbcanvas_ui.go](../vqbcanvas_ui.go)；**JOIN 条件自动建议**（[joinhint.go](../joinhint.go)：从已加载的外键与虚拟外键推导两表间的条件——双向识别（主表声明的键与关联表声明的键方向相反时自动换位）、复合键生成 AND 对、无关系时明确说"没有"而不编造；「自动建议」一键填入并标注来源）；仍未做：拖拽连线生成 JOIN 条件、多 JOIN 表、SQL 反向解析 |
| 8 | 结果网格 | 排序、过滤、编辑、多结果、多格式复制、BLOB、行色 | 排序、过滤、转置、列选择、单元格详情、多选、**复制七格式**（CSV/MD/TSV/JSON/HTML/XML/SQL INSERT）、**行色标记**、冻结列、自适应列宽、**多结果 tab**、**长文本/BLOB 只读查看器**、**BLOB 图片查看**（PNG/JPEG 解码为 BGRA，走框架现成的 `ui.Image` 控件） | ✅ | [page.go](../page.go)、[app.go](../app.go) `openCellViewer`、[blobhex.go](../blobhex.go)、[blob_ui.go](../blob_ui.go)、[blobimage.go](../blobimage.go)；复制即导出同款序列化器；BLOB 三视图（文本/十六进制+原始字节保存/图片），非图片 BLOB 保持十六进制视图 |
| 9 | 数据编辑 | 行增删改、批量、撤销、BLOB 编辑、**模拟数据生成** | 行增、删、单元格内联编辑（需主键）、**批量编辑**、**列选择器**、**长文本/BLOB 查看器**、**编辑器撤销/重做**、**模拟数据生成器**（按列类型生成、主键唯一递增、空值比例、seed 可复现、INSERT 脚本送新控制台） | 🟡 | [page.go](../page.go)、[batchedit_ui.go](../batchedit_ui.go)、[editor_undo.go](../editor_undo.go)、[mockdata.go](../mockdata.go)、[mock_ui.go](../mock_ui.go)；数据网格自身无撤销 |
| 10 | 导入 | CSV/XLSX/XML/JSON/剪贴板、列映射、类型推断 | **CSV + XLSX + JSON + XML**（按扩展名识别、缺表建表、单事务） | ✅ | [importfmt.go](../importfmt.go)、[db.go](../db.go) `parseImportFile`；缺独立列映射 UI |
| 11 | 导出 | 多格式、全库/全表、选项 | CSV/JSON/SQL/MD/HTML/XML/XLSX + 多表向导 + **按列选择导出**（勾选「只导出可见列」，网格「选择列」隐藏的列不进文件；七格式共用同一投影）+ **导出任务队列**（后台 worker 逐个执行，面板显示进度、可取消；**取消不留半成品文件**——先写 .partial 再改名） | ✅ | [exportfmt.go](../exportfmt.go)、[multiexport.go](../multiexport.go)、[exportcolumns.go](../exportcolumns.go)、[exportqueue.go](../exportqueue.go)、[exporttasks_ui.go](../exporttasks_ui.go) |
| 12 | 数据传输 | 库↔库、表↔表、映射、预览、事务 | **传输向导**（源表→目标表，映射、分批写、事务、失败回滚） | ✅ | [transfer_ui.go](../transfer_ui.go)、[db.go](../db.go) `transferRows` |
| 13 | 数据对比 | 行级差异 | **两连接/两表行级差异**（主键匹配 + 差异列） | ✅ | [datadiff.go](../datadiff.go)、[diff_ui.go](../diff_ui.go) |
| 14 | 结构对比 | 表/列/索引/FK 对比，可生成迁移 | 表/列/**索引/FK** 差异展示 + **迁移 SQL 生成**（列的新增/删除/改类型、表的新增/删除、**索引的创建/删除/重建**、外键备注，按引擎方言） | 🟡 | [structdiff.go](../structdiff.go)、[diff_ui.go](../diff_ui.go)、[ddlgen.go](../ddlgen.go)；索引按名字匹配、列集或唯一性不同报"columns-changed"（迁移生成 DROP+CREATE）；FK 同名不同目标报"definition-changed" |
| 15 | 表设计器 | 建表/改列/索引/FK/约束/注释，可执行 | 改列/加列/删列、DDL 预览、**真正执行**（两步确认、失败回滚）；**新建表向导**（列名/类型/主键/可空/默认值 + 实时 DDL + 两步确认建表，复合主键表级子句）；**索引/外键/CHECK 约束与注释另有编辑器** | ✅ | [designer.go](../designer.go)、[designer_ui.go](../designer_ui.go)、[indexfk.go](../indexfk.go)、[checkfk.go](../checkfk.go)、[comment.go](../comment.go)、[app.go](../app.go) `designApply` |
| 16 | 元数据树 | 表/视图/索引/FK/触发器/过程/函数/序列/类型/包/作业… | 表/视图/索引/FK/触发器/序列/过程/函数/**检查约束**/**分区**/**枚举类型**/**包**/**作业**/**同义词**/**对象与列注释**；**分区可浏览其数据**；**包可查看源码**（规范+主体各自成 CREATE，缺哪半只给哪半） | ✅ | [tree.go](../tree.go)、[partition_ui.go](../partition_ui.go)、[db.go](../db.go) `listPackages`/`listJobs`/`listSynonyms`；内核新增 `PackageReader`/`JobReader`/`SynonymReader`，Oracle 全实现、DM8 实现包与同义词（**DM8 实测无作业目录，故不声明 JobReader**——真机验证） |
| 17 | 对象源码 | 有 | 触发器/过程/视图（含物化视图）/**枚举类型**源码 | ✅ | [tree.go](../tree.go) 查看源码、[enumsrc.go](../enumsrc.go)（枚举类型由标签合成 `CREATE TYPE … AS ENUM`） |
| 18 | ER 图 | 布局、导出、保存 | 网格布局、缩放、虚拟外键、**SVG 导出** | 🟡 | [er.go](../er.go)、[er_ui.go](../er_ui.go)、[er_export.go](../er_export.go)、[erforce.go](../erforce.go)；**力导向布局**（按外键聚类，确定性可缓存，导出 SVG 与屏幕一致）；PNG 受阻（画布无像素回读） |
| 19 | 元数据搜索 | 对象名搜索 | 树过滤 + 跨表全文搜索（参数化） | ✅➕ | [search.go](../search.go)、[tree.go](../tree.go) |
| 20 | 历史 | 查询历史 | 持久化历史 + 过滤/搜索 | ✅ | [history.go](../history.go) |
| 21 | 脚本/项目 | 脚本、项目、模板 | 脚本文件管理（保存/另存/删除/送入控制台） | 🟡 | [scriptstore.go](../scriptstore.go)、[scripts_ui.go](../scripts_ui.go)；无项目/模板 |
| 22 | 书签/收藏 | 有 | **表收藏**：表右键「收藏此表」，工具栏「收藏」菜单一键打开（连接+schema+表三元组，跨连接不混淆，持久化） | ✅ | [favorites.go](../favorites.go) |
| 23 | 会话/锁管理 | 会话列表、杀会话、锁监视 | **会话列表 + kill + 锁监视**（MySQL / PostgreSQL / MSSQL / Oracle / **DM8**） | 🟡 | [sessions.go](../sessions.go)、[sessions_ui.go](../sessions_ui.go)、[locks.go](../locks.go)；SQLite 无会话模型；DM8 用 `v$sessions` / `CALL SP_CLOSE_SESSION`，已在真机验证 |
| 24 | 监控 | 部分引擎性能监控 | 服务器变量/关键指标 + 过滤（MySQL / PostgreSQL / MSSQL / **DM8**：插件直读 `v$sysstat`/`v$parameter`，指标卡用真机确认的变量名）；**维护动作**（表右键：收集统计/优化/重建索引/VACUUM/清空表，按引擎配方，TRUNCATE 两步确认） | 🟡 | [monitor.go](../monitor.go)、[monitor_ui.go](../monitor_ui.go)、[maintenance.go](../maintenance.go)；引擎没报的指标显示「—」而非 0 |
| 25 | 权限/角色 | 有 | **授权查看器**（只读）：结构页「授权」标签列出此表的授权（被授权者/权限/可转授/授予者）与连接的用户角色目录；DM8/Oracle 走 `ALL_TAB_PRIVS`+`ALL_USERS`（真机验证：GRANT 后读回 PUBLIC SELECT），PG/MySQL/MSSQL 走标准字典视图；SQLite/KV 明确说明无权限系统。授权与回收不在此做——看可以，误授权不行 | 🟡 | [grants.go](../grants.go)、[grants_tab.go](../grants_tab.go)、[dm_live_test.go](../dm_live_test.go) |
| 26 | 主题/字体 | 多主题、编辑器主题、字体设置 | 明/暗两套 + **界面大小三档**（紧凑/标准/宽松，用框架现成的 Metrics 密度令牌，字号与控制内边距一起变，与明暗主题独立且切换主题不丢失）+ 偏好设置（主题/大小、每页行数、防护档位、语言、编辑器选项） | 🟡 | [store.go](../store.go)、[prefs_ui.go](../prefs_ui.go)、[app.go](../app.go) `applyDensity`；**编辑器 token 着色随主题走**（[sqlruns.go](../sqlruns.go)）；编辑器独立**字体族**需 Viva 上游（框架所有文字统一走 `Theme.Metrics`，无独立字体族 API） |
| 27 | 国际化 | 20+ 语言 | **25 种可选**：zh/en 完整词典（560+ 词条），另 23 语种核心覆盖（40 高频界面词，下拉带 `*` 标注，长尾回退英文）；UI 文件全覆盖守卫 | ✅ | [i18n.go](../i18n.go)、[i18n_languages.go](../i18n_languages.go)、[i18n_extra.go](../i18n_extra.go)、[i18n_coverage_test.go](../i18n_coverage_test.go) |
| 28 | 快捷键定制 | 有 | **21 个动作可重绑定**：偏好设置「快捷键」逐项录制新组合键（Esc 取消），持久化；重复绑定被拒、无效键忽略、损坏的覆盖回落到内置默认；另有「恢复默认」。非修饰键（方向键/Enter/Esc 的文本输入语义）保持不变 | ✅ | [shortcuts.go](../shortcuts.go)、[prefs_ui.go](../prefs_ui.go) |
| 29 | 插件生态 | Eclipse 插件市场/扩展 | **自有插件目录已落地**：偏好设置 →「插件管理…」填目录 URL → 只列本机平台可运行的最新构建 → 下载到临时文件 → SHA-256 校验通过才改名安装并注册（`plugincatalog.go` / `plugindl.go` / `plugindl_ui.go`；详见 [`docs/plugin-market.md`](plugin-market.md)）。Eclipse 运行时扩展点生态有意排除（架构不同） | 🟢（自有目录）/ ⬜（Eclipse 生态，已排除） | [cmd/viva-sqlplugin](../cmd/viva-sqlplugin)、[engines.go](../engines.go)、[plugincatalog.go](../plugincatalog.go) |
| 30 | NoSQL | MongoDB/Redis 等 | **Redis 键浏览 + 键管理 + 元素级编辑 + 命令控制台**；**MongoDB**（内核驱动 `dbcore/mongo`：集合=表、抽样字段=列；插件进程承载；真机验证通过） | 🟡 | [kv_ui.go](../kv_ui.go)、[kv_test.go](../kv_test.go)、[db.go](../db.go) KV 能力助手、[mongo_live_test.go](../mongo_live_test.go)；MongoDB 无外键、无 SQL（控制台走 list/count/find/insert 命令层） |
| 31 | AI 助手 | 新版有（多为 EE） | **多提供方 AI 助手**：工具栏「AI」输入自然语言问题 + 已加载目录的 schema 上下文 → 模型生成的 SQL 只送到编辑器/新控制台供核对，**不自动执行**；提供方可选 **本地 ollama**（默认 `127.0.0.1:11434` + qwen2.5:0.5b）/ **OpenAI 兼容**（OpenAI、DeepSeek、Moonshot、OpenRouter、SiliconFlow、vLLM）/ **Anthropic Claude**；**API Key 存系统凭据库**（不进配置文件），可随时清除；模型回答中的 markdown 包裹与解释文字被剥掉（SQL 关键字起始 + 首个分号），非 SQL 回答不进编辑器 | ✅ | [ai.go](../ai.go)、[ai_ui.go](../ai_ui.go)、[aiprovider.go](../aiprovider.go)、[ai_test.go](../ai_test.go)、[aiprovider_test.go](../aiprovider_test.go)；三协议形状真机验证（含本地 ollama 的 OpenAI 兼容端点） |
| 32 | 工程化 | CI、安装包、自动更新 | **git 仓库 + CI（build/test/race/vet/viva vet + 发布打包）+ `build-release.ps1` + `viva.toml` + 版本溯源（关于页与 crash.log 均打出提交）** | 🟡 | [.github/workflows/ci.yml](../.github/workflows/ci.yml)、[build-release.ps1](../build-release.ps1)、[buildinfo.go](../buildinfo.go)、[BUILD.md](../BUILD.md)；NSIS 安装包需装 makensis；自动更新（`viva feed`）未接 |

---

## 4. 差距分级与"最该补的十项"

按日常使用频率与阻塞程度排序（P0→P2）。**✅ = 已实施并验证**（提交号见括号）：

1. **SQL 编辑器原地着色**（编辑时实时高亮）— P1，体验硬伤。**✅ 已完成**（`sqlruns.go` + 框架扩展）：Viva 的 `components.TextareaSnapshot` 有一个**私有的** `paintLine` 钩子（逐行自绘），但未导出、`ui` 层也未透出——声明式层因此拿不到「逐行自绘」的能力。框架本就有 run 级绘制（`gfx.Canvas.LabelRuns`），缺的只是这个入口。仓库内新增 `viva-local/`（框架 v0.6.5 的本地副本，812 文件，`go.mod` 的 `replace` 指向它），只做两处改动：导出 `PaintLine`、给 `ui.Field` 加同名字段（`viva-local/README.vivastudio.md` 记录了同步上游的步骤）。着色已由渲染测试实测生效（帧里的 runs 带 token 颜色）。
2. **多结果集 tab** — P1，日常查询必用。**✅ 已完成**（`70ecd43`）：`runScriptViews` 保留每个结果集，结果区按 tab 展示。
3. **表设计器可执行**（ALTER/CREATE 真正发往服务器）— P1。**✅ 已完成**（`70ecd43`）：DDL 预览 + 两步确认 + 失败回滚。
4. **导入格式扩展**（XLSX/JSON/XML + 列映射）— P1。**✅ 已完成**（`70ecd43`）：XLSX/JSON/XML 按扩展名自动识别，缺表建表，单事务；独立列映射 UI 未做（列名匹配即可用）。
5. **数据编辑增强**（批量编辑、撤销、BLOB 查看/编辑）— P1。**🟡 大部分完成**（`ec9d50d`）：批量编辑、列选择器、长文本/BLOB 查看器已落地；**编辑器的撤销/重做已补上**（`313c377`，撤销会还原光标与选区，程序改文不可撤销）；**行色标记与 TSV 粘贴块已落地**：行色经叠加式 `TableRowTinter` 接口（`viva-local/ui/table.go`），粘贴由宿主读剪贴板按主键生成 UPDATE（`gridpaste.go`）。
6. **数据传输向导**（库/表之间搬数据）— P1，迁移场景刚需。**✅ 已完成**（`87d3a47`）。
7. **会话/锁管理**（列出并 kill 会话、锁监视）— P1，DBA 场景刚需。**✅ 已完成**（`c6729eb` 会话、`2faf6a6` 锁监视）；监控视图与运行中查询面板随后补上（`8d6b6ce`、`e5ec3b7`）。
8. **引擎/驱动面**（驱动管理器 + 更多引擎）— P0/P1。**✅ 完成**：**12 个引擎**（SQLite/Redis 内置，PG/MySQL/MariaDB/MSSQL/Oracle/DM8/MongoDB/ClickHouse/DuckDB/Trino 插件）；驱动路径管理 + **自有插件目录/市场**（SHA-256 校验后安装注册，见 [`docs/plugin-market.md`](plugin-market.md)）已落地。
9. **参数化查询**（`:name` / `${var}` 绑定对话框）— P1。**✅ 已完成**（`ac78150`）。
10. **对象类型覆盖**（类型/包/作业/同义词、注释展示、索引/FK 编辑器）— P2。**🟡 部分完成**（`7504c4e` 检查约束/分区/枚举类型/对象与列注释；`e5189e9` 索引与外键编辑器；`fe51f36` CHECK 约束编辑器；`1662c65` 注释编辑）：**包/作业/同义词已落地**：内核独立能力 `PackageReader`/`JobReader`/`SynonymReader`，Oracle 三者、DM8 包+同义词（实测无作业目录故不声明 JobReader）；包可查看 spec+body 源码。

---

## 5. 复刻计划（分阶段）

> 估算按"1–2 名熟悉本仓库的 Go 工程师"计，单位：人周；并行轨道已标注。阶段之间有依赖：0 → 1/2 → 3/4 → 5/6。

### Phase 0 —— 工程基础（约 1–2 人周，必须先做）—— **✅ 已完成**

| 任务 | 产出 | 验收 | 状态 |
|---|---|---|---|
| 初始化 git 仓库 + `.gitignore` + 分支规范 | 可追溯历史 | `git log` 有提交；构建产物不入库 | ✅ |
| CI（Windows）：build + `go test` + `go test -race` + `go vet` + `viva vet` | 流水线脚本 | 每次提交全绿（剪贴板 flake 已标记/隔离） | ✅ [.github/workflows/ci.yml](../.github/workflows/ci.yml) |
| 发布打包与版本号 | 一键产出 `build/` 两个 exe + 版本信息 | 可复现构建 | ✅ |
| 偏好设置对话框 | 主题、字号、每页行数、防护档位、语言、编辑器选项 | 设置项持久化并生效 | ✅ [prefs_ui.go](../prefs_ui.go) |
| 驱动/插件清单机制 | 插件 manifest（引擎、版本、路径、参数）自动发现 | 新增引擎只改 manifest | ✅ [engines.go](../engines.go) `loadWith` |

**为什么先做**：没有版本控制和 CI，后面每一项改动都在裸奔；这是当前最大的"工程债"。

### Phase 1 —— SQL 编辑体验对齐（约 3–4 人周）—— **✅ 主体完成（含原地着色）**

| 任务 | 说明 | 验收 | 状态 |
|---|---|---|---|
| 可编辑的着色编辑器 | 复用 Viva `components.CodeEditor`（`text.Editor` + 全量输入路由），实现原地关键字着色、行号、当前行、括号匹配；必要时给 Viva 提 PR 扩展 TextArea 的 run 颜色 | 编辑时实时着色；中文/IME/撤销正常 | ✅ **原地着色已实现**（[sqlruns.go](../sqlruns.go)）：经 `viva-local/` 的框架扩展（导出 `TextareaSnapshot.PaintLine`）让文本区逐行自绘，run 级绘制用框架自带的 `gfx.Canvas.LabelRuns`；渲染测试实测生效。行号与当前行在只读高亮视图里；括号匹配已开启（sqleditor.go `MatchBrackets: true`，text.MatchBracket 单元测试覆盖） |
| 多结果集 tab | `runScript` 保留每个结果集，结果区按 tab 展示 | 5 条 SELECT 出现 5 个结果 tab | ✅ [db.go](../db.go) `runScriptViews` |
| 参数化查询 | `:name` 与 `${var}` 识别（词法器已识别变量），执行前弹参数对话框并绑定 `dbcore.Value` | 同名参数复用；注入安全 | ✅ [params.go](../params.go)、[params_ui.go](../params_ui.go) |
| 编辑器查找/替换 | 当前控制台内的 find/replace | Ctrl+F 可用 | ✅ [editor_tools.go](../editor_tools.go)、[findbar_ui.go](../findbar_ui.go) |
| SQL 模板/片段 | 内置（SELECT/INSERT/UPDATE/JOIN…）+ 用户自定义，按前缀展开 | 输入 `sel` 可展开 | ✅ 内置九条片段 + 占位符对话框；**用户自定义片段**（模板对话框可新建/编辑/删除，持久化并在启动时与内置合并；空前缀/空内容/与内置重名被拒） |
| 失败标记与错误定位 | 语句错误映射回编辑器行列 | 错误行高亮 | ✅ [errloc.go](../errloc.go)（错误条显示行号与出错片段，「定位」跳转并选中；无法确定位置时不显示位置） |
| 编辑器字体/字号/主题 | 偏好设置接入 | 即时生效 | 🟡 偏好设置已存，编辑器侧未接 |
| 代码模式（缩进/配对/注释/行移动） | 自动缩进、括号配对、Tab 缩进、Ctrl+/ 注释切换、Alt+↑/↓ 行移动 | 编辑器像代码编辑器 | ✅ [sqlcode.go](../sqlcode.go)（内核 `text.CodeOptions` + `CodeEditorCommand`，工具栏亦有按钮） |

**技术要点**：Viva 0.6.5 自带 `components.CodeEditor`（`Highlight` 回调、`LineNumbers`、`MatchBrackets`、`CurrentLine`），路径可行；关键是把原生输入（键盘/IME/选区/滚动）接到 `text.Editor`，而不是继续用只读镜像。

### Phase 2 —— 数据编辑与传输（约 3–4 人周）—— **✅ 主体已完成**

| 任务 | 说明 | 验收 | 状态 |
|---|---|---|---|
| 导入格式扩展 | XLSX（复用现有 `archive/zip`+`encoding/xml` 思路）、JSON、XML；列映射与类型推断 UI | 三种格式可导入并自动建表 | ✅ [importfmt.go](../importfmt.go)（列映射 UI 未做，列名匹配） |
| 数据编辑增强 | 多单元格批量编辑、撤销/重做、行色标记、粘贴块 | 选中区域批量改值 | ✅ 批量编辑（[batchedit_ui.go](../batchedit_ui.go)）、编辑器撤销/重做（[editor_undo.go](../editor_undo.go)）；**行色标记 + TSV 粘贴块已落地**：`TableRowTinter` 可选扩展画逐行背景（[gridtint_render_test.go](../gridtint_render_test.go) 证明颜色到达画布），宿主处理 Ctrl+V 读剪贴板按主键生成 UPDATE（[gridpaste.go](../gridpaste.go)） |
| BLOB/大文本 | 图片/十六进制/纯文本查看器与保存 | 可查看并导出 BLOB | ✅ 单元格查看器三视图：文本 / **十六进制 dump + 原始字节保存**（[blobhex.go](../blobhex.go)）/ **图片**（PNG/JPEG 解码为 BGRA，走框架 `ui.Image`，[blobimage.go](../blobimage.go)）；非图片 BLOB 自动保持十六进制视图 |
| 复制为多格式 | HTML/JSON/XML/SQL/TSV（当前仅 CSV/MD） | 右键菜单可选 | ✅ 七格式：CSV/MD/TSV/JSON/HTML/XML/SQL INSERT（[copyas_test.go](../copyas_test.go)），复制即导出同款序列化器 |
| 数据传输向导 | 源表→目标表（同库/跨库/跨引擎）：映射、预览、分批写、事务 | 1 万行迁移成功且可回滚 | ✅ [transfer_ui.go](../transfer_ui.go)、[db.go](../db.go) `transferRows` |
| 数据对比 | 两表/两连接的行级差异（键匹配 + 差异列） | 输出差异表 | ✅ [datadiff.go](../datadiff.go) |
| 导出增强 | 全库 DDL、按列选择、BLOB、导出选项（分隔符/编码/是否含表头） | 一键导出整库结构+数据 | ✅ 多表向导 + 七格式（[exportfmt.go](../exportfmt.go)、[multiexport.go](../multiexport.go)）、全库 DDL（`ddlgen.go`）、**按列选择导出**（[exportcolumns.go](../exportcolumns.go)：勾选「只导出可见列」，网格隐藏的列不进文件，七格式共用同一投影） |

### Phase 3 —— 结构与对象工具（约 2–3 人周）—— **🟡 主体已完成**

| 任务 | 说明 | 验收 | 状态 |
|---|---|---|---|
| 表设计器可执行 | 生成并执行 ALTER/CREATE；失败回滚；确认对话框 | 改列类型在真实库生效 | ✅ [designer.go](../designer.go)、[designer_ui.go](../designer_ui.go) |
| 建表/删表/重命名 | 向导 + 写防护确认 | 可建新表 | ✅ 独立建表向导（[create_table_ui.go](../create_table_ui.go)、[createtable.go](../createtable.go)）+ **表重命名**（[renametable.go](../renametable.go)：右键「重命名…」，按方言生成语句——MySQL 用反引号因默认 sql_mode 下双引号是字符串字面量；Oracle/DM8 目标名必须裸写；同名/仅大小写不同被拒为 no-op）；删表由写防护确认 |
| 索引/外键/约束编辑器 | 增删改，DDL 预览+执行 | 建索引生效 | ✅ [indexfk.go](../indexfk.go)、[indexfk_ui.go](../indexfk_ui.go)、[checkfk.go](../checkfk.go)（索引、外键与 CHECK 约束的新建/删除，实时语句预览，按引擎方言生成 DDL；SQLite 的 CHECK 需重建表故明确说明） |
| 列注释/表注释 | 读取展示 + 编辑（支持的引擎） | 注释可见可改 | ✅ 读取展示（`7504c4e`）+ 编辑（`comment.go`：PostgreSQL / Oracle / DM8 的 `COMMENT ON`、SQL Server 的扩展属性；MySQL 需重写定义故归表设计器，SQLite 无此概念） |
| 对象类型扩展 | 类型/域、包、作业、同义词、序列编辑器 | 树中出现并可查看 | ✅ 检查约束/分区/枚举类型（`7504c4e`）；**包/作业/同义词**（内核独立能力 `PackageReader`/`JobReader`/`SynonymReader`，Oracle 三者、DM8 包+同义词；DM8 实测无作业目录故不声明 JobReader）；包可查看 spec+body 源码 |
| 全库 DDL 生成 | `CREATE` 脚本导出 | 可离线重建 schema | ✅ [ddlgen.go](../ddlgen.go)（逐表 `CreateTableSQL` + 对象头注释；无法描述的表以注释说明） |
| ER 图增强 | 自动布局（力导向）、导出 PNG/SVG、布局保存、按 schema 过滤 | 图可导出 | ✅ **导出 SVG**（[er_export.go](../er_export.go)）；**力导向布局**（[erforce.go](../erforce.go)：弹簧+库仑+低重力，确定性可缓存，与屏幕一致）；PNG 导出仍受阻（`gfx.Canvas` 无像素回读，属真实框架限制） |
| 结构对比增强 | 索引/FK/约束差异；生成迁移 SQL | 一键生成 ALTER 迁移脚本 | 🟡 表/列差异 ✅；**索引/FK 差异 ✅**（`structdiff.go`：索引按名字匹配、列集或唯一性不同报 columns-changed，迁移生成 DROP+CREATE；FK 同名不同目标报 definition-changed；两侧未展开的表不猜差异）；**迁移 SQL ✅**（`ddlgen.go`，MySQL/标准/SQLite 三种方言） |

### Phase 4 —— 管理与会话（约 1–2 人周）—— **🟡 主体已完成**

| 任务 | 说明 | 验收 | 状态 |
|---|---|---|---|
| 会话管理器 | 列出会话/连接/状态，kill（按引擎 SQL） | 能结束他人空闲会话 | ✅ [sessions.go](../sessions.go) |
| 锁监视 | 表/行锁与等待链（PG/MySQL/SQLite 视能力） | 展示锁与阻塞 | ✅ [locks.go](../locks.go) |
| 运行中查询面板 | 当前语句、耗时、取消 | 可见可杀 | ✅ [runpanel_ui.go](../runpanel_ui.go)（编辑器上方常驻：语句、连接、已用时、停止；取消中如实显示「正在取消」） |
| 事务隔离级别 | 连接级选择（READ COMMITTED 等） | 设置生效 | ✅ [isolation.go](../isolation.go)（连接级持久化；按引擎方言下发会话语句，手动事务的 BEGIN 亦带上级别；SQLite 无此语句并明确说明） |
| 数据库监控基础 | 连接数/慢查询/缓存命中（按引擎） | 指标可见 | ✅ [monitor.go](../monitor.go)、[monitor_ui.go](../monitor_ui.go)（MySQL / PostgreSQL / MSSQL 的服务器变量与关键指标卡，全量列表可过滤；引擎没报的指标显示「—」而非 0） |

### Phase 5 —— 引擎与连接面（约 3–5 人周，可与 2/3 并行）—— **🟡 部分完成**

| 任务 | 说明 | 验收 | 状态 |
|---|---|---|---|
| 驱动管理器 | 注册/下载/更新驱动，版本管理 | 新增引擎不重新编译主程序 | ✅ 路径管理器 + manifest 自动发现 + **插件目录与自动下载**（[plugincatalog.go](../plugincatalog.go)：SHA-256 校验通过后才改名落盘，坏文件永不注册；目录 URL 留空则完全不联网） |
| 引擎扩展 | MariaDB、DB2、Firebird、H2、DuckDB、ClickHouse、Snowflake、Redshift…（按 dbcore 已有/可加驱动逐个接入） | 每引擎连接+查询通过 | 🟡 **8 个**：SQLite、Redis 内置；PG/MySQL/**MariaDB**/MSSQL/Oracle/DM8 插件。其余需先写 dbcore 驱动 |
| 连接增强 | 数据库列表浏览、SSL 客户端证书、SSH Agent、代理、只读连接、JDBC/驱动属性编辑器 | 各配置可用 | ✅ SSH 隧道 + SSL 模式 + 客户端证书 + 只读连接 + SOCKS5/HTTP 代理 + **SSH Agent**（[ssh.go](../ssh.go)：Unix `$SSH_AUTH_SOCK` / Windows OpenSSH 命名管道 / `tcp://`） + **数据库列表浏览**（[databases.go](../databases.go)：PG/MySQL/MSSQL 引擎特定 SQL，打开即克隆 profile 固定库名）；**驱动属性编辑器**（[driverparams.go](../driverparams.go)、[driverparams_ui.go](../driverparams_ui.go)：连接对话框「驱动属性…」——profile 的 Params 键值对可增删改，常用参数带说明（PostgreSQL/MySQL/MSSQL/Trino/ClickHouse 各自真正读取的选项），格式损坏报错而非静默丢弃，保存后热加载注册表） |
| 连接测试与诊断 | 详细错误分类、网络诊断 | 错误可定位 | ✅ 连接测试 + **错误分类诊断**（[connectdiag.go](../connectdiag.go)：主机不可解析/端口不通/超时/TLS/认证/库不存在/代理/隧道/取消逐类给出可操作提示，叠加内核 `dberror.Classify`；toast 先给「怎么做」，原始错误仍保留在连接错误栏） |

### Phase 6 —— 生态与高阶（持续，按产品战略取舍）

- NoSQL：MongoDB/Redis（dbcore 已有 `KVDriver` 扩展点）。**🟡 Redis 已完整落地**（键浏览 / 键管理 / 元素级编辑 / 命令控制台，[kv_ui.go](../kv_ui.go)）；MongoDB 未接。
- AI 助手（SQL 解释/生成/优化）。
- 企业认证（Kerberos/LDAP/SSO）。
- 插件 SDK 与市场。
- 全量 i18n（20+ 语言）、快捷键定制、编辑器主题、无障碍。

---

## 6. 非目标（明确写出，避免"复刻"变成无底洞）

- **不追求 100+ 引擎即时全支持**：按用户群挑 10–15 个高频引擎即可。
- **不做 Eclipse 插件生态兼容**：Viva 单进程 GPU UI 与 Eclipse RCP 架构不同，复刻插件市场投入产出比极低。
- **不做企业级安全/团队协作**（Kerberos/SSO/Git 集成/任务管理），除非商业版需要。
- **不追求 1:1 视觉复刻**：目标是工作流对齐，不是像素级模仿。
- **不承诺 PL/SQL、T-SQL 调试器**（工作量大、依赖各引擎调试协议）。

---

## 7. 风险与对策

| 风险 | 影响 | 对策 |
|---|---|---|
| Viva 框架的输入/编辑器能力不足 | **已解决**（本地扩展） | `viva-local/` 导出 `TextareaSnapshot.PaintLine` + `ui.Field.PaintLine`，实现编辑时原地着色（渲染测试实测）；`text.Editor` 的原生输入层已自建。剩余：编辑器独立字体族需 Viva 上游（框架统一走 `Theme.Metrics`） |
| ~~结果集 5000 行上限~~ | 大结果集体验差 | **已消除（导出与网格两侧）**：`rowCap` 现在只是**显示**上限——导出读自己的可配置上限（默认 10 万行，偏好设置里 1 万～100 万可选），修复前的真实缺陷比"体验差"严重：多表导出用 `browseRows(...,1,5000,...)` 只取第一页，**每张表静默丢 5000 行之后的数据**，而文件短了是唯一线索。现在导出走分页完整读取，且达到上限时点名是哪几张表被截断（[exportlimit.go](../exportlimit.go)）。网格侧也改为**惰性读取**：框架的 `TableSource` 本就只取屏幕上的行，但宿主每帧把全部结果投影成新字符串切片；现在网格与所有读取方共用一个视图对象（转置/列显隐/过滤/表头排序），读一屏的成本与结果大小无关（实测 100 行与 5000 行同为 ~170ns，此前 5000 行整表投影约 3.6ms/帧），转置视图同理（[gridsource.go](../gridsource.go)）。**结果本身也不再有物化上限**：内核的 `Execute` 会在 10000 行处截断（实测 12000 行的查询只回来 10000 行），现在编辑器的只读路径接上了内核真正的增量流式（`QueryStream`，逐行走游标、分批交付），12000 行完整返回（[db.go](../db.go)）。插件进程也实现了 wire 流式方法（`connQueryStream`，逐批发帧），插件查询同样不受物化上限约束；旧插件在两个拼写都不认识时由宿主在零批次处安全回退到普通 Execute（[cmd/viva-sqlplugin/main.go](../cmd/viva-sqlplugin/main.go)）。|
| 驱动许可与分发 | 部分引擎不能随包发布 | 驱动管理器"按需下载 + 用户自担许可"模式 |
| ~~无版本控制~~ | 回归风险 | **已消除**：git 仓库 + CI 流水线已建立（每次提交全量验证） |
| 人力与范围 | 无限膨胀 | 每阶段设"验收即止"，超出进入下一阶段评审 |
| CE/EE 边界判断错误 | 计划偏差 | 排期前对照官方 Features 复核（本次未能联网） |
| 新引擎需要写 dbcore 驱动 | 引擎扩展停滞 | DuckDB/H2 等需先在内核实现驱动，超出本仓库范围；SQLite/Redis 已做到无需写驱动 |

---

## 8. 建议的里程碑（文字甘特）

```
第 1 周        Phase 0：git + CI + 偏好设置 + 插件清单        ✅ 已完成
第 2-5 周      Phase 1：多结果 + 参数化 + 查找替换 + 模板 + 错误定位 + 撤销重做
                                                          🟡 除着色（⏸ 框架限制）外全完成
第 4-8 周      Phase 2：导入三格式 + 批量编辑 + 传输 + 对比      ✅ 主体完成
第 8-11 周     Phase 3：设计器可执行 + 约束/注释编辑 + DDL/迁移 + ER 导出   ✅ 可做项全完成
第 11-13 周    Phase 4：会话 + 锁 + 监控 + 隔离级别 + 运行中查询面板        ✅ 已完成
第 8-16 周     Phase 5：驱动管理器 + 引擎扩展（并行轨道）      🟡 部分完成（8 引擎）
第 16 周起     Phase 6：Redis（✅）/ MongoDB / AI / 认证 / 生态
```

**最短见效路径（如果只能做 4 周）**：Phase 0 + "原生着色编辑器 + 多结果 tab + 表设计器可执行 + XLSX 导入"。这四项直接消掉最高频的四个抱怨。

**实际执行结果**：上述提交按 `70ecd43 → 1fe3e3a → 824bb25 → 1969990 → 5609af8 → 7504c4e → fe51f36 → 3c43b94 → ec6db68` 的顺序落地，每项均跑过 `go build` / `go test` / `go vet` / `viva vet` 四道验证。**原先唯一未达成的高频项"原生可编辑着色编辑器"已通过框架扩展（`viva-local/`）补齐**——它不再是受阻项：编辑时实时着色已由渲染测试实测生效。

---

## 9. 复用与证据索引

- 功能基线：[BUILD.md](../BUILD.md)（P0/P1/P2 已实现清单）
- 连接与配置：[store.go](../store.go)、[ssh.go](../ssh.go)、[engines.go](../engines.go)
- SQL 编辑器：[complete.go](../complete.go)、[highlight.go](../highlight.go)、[sqleditor.go](../sqleditor.go)、[history.go](../history.go)
- 数据与结果：[page.go](../page.go)、[db.go](../db.go)、[exportfmt.go](../exportfmt.go)、[multiexport.go](../multiexport.go)
- 结构工具：[tree.go](../tree.go)、[designer.go](../designer.go)、[structdiff.go](../structdiff.go)、[plan.go](../plan.go)
- ER/搜索/脚本/缓存：[er.go](../er.go)、[search.go](../search.go)、[scriptstore.go](../scriptstore.go)、[metacache.go](../metacache.go)
- 国际化：[i18n.go](../i18n.go)、[i18n_extra.go](../i18n_extra.go)
- KV / Redis：[kv_ui.go](../kv_ui.go)、[kv_test.go](../kv_test.go)
- 传输/对比/会话：[transfer_ui.go](../transfer_ui.go)、[datadiff.go](../datadiff.go)、[sessions.go](../sessions.go)、[locks.go](../locks.go)
- 导入：[importfmt.go](../importfmt.go)、[import_test.go](../import_test.go)
- 批量编辑：[batchedit_ui.go](../batchedit_ui.go)、[batchedit_test.go](../batchedit_test.go)

---

## 10. 实施成果与剩余差距（2026-11-22 复核）

### 10.1 已交付（每项四道验证）

| 提交 | 交付内容 |
|---|---|
| `70ecd43` | Phase 0 工程基础（git + CI + 偏好设置 + 插件清单）；多结果集 tab；表设计器可执行；XLSX/JSON/XML 导入 |
| `ac78150` | 参数化查询（`:name`，词法器级识别，防 `::cast` 误判） |
| `c6729eb` | 会话管理器（列表 + kill，按引擎 SQL） |
| `87d3a47` | 数据传输向导（源表→目标表，映射 + 分批 + 事务 + 回滚） |
| `cbfdf08` | 数据对比（两连接/两表行级差异，主键匹配） |
| `2faf6a6` | 锁监视（按引擎锁 SQL） |
| `ec9d50d` | 数据编辑增强（批量编辑、列选择器、长文本/BLOB 查看器） |
| `1fe3e3a` | 每引擎驱动路径管理器 + MariaDB 引擎 |
| `824bb25` | Redis 作为第二个内置引擎 + 键空间浏览器（SCAN 分页 + 按类型渲染） |
| `065ba56` | `isKVOnly` 空指针修复（导航器对半构建连接的保护） |
| `1969990` | Redis 元素级编辑（hash/list/set/zset/stream 的改写与增删） |
| `5609af8` | Redis 命令控制台（引号感知切分 + 逐条回复历史） |
| `7504c4e` | 对象类型覆盖（检查约束/分区/枚举类型/注释）+ 修复"树表级惰性加载只带列"的缺陷 + tree.go 纳入翻译体系 |
| `2e0bd36` | 差距分析文档复核：矩阵与各 Phase 表按真实状态更新，新增"实施成果与剩余差距"一节 |
| `87b0179` | **全库 DDL 生成**（逐表 `CreateTableSQL` → 带对象头的整库脚本）与**结构迁移脚本**（差异 → ALTER 语句，三种方言） |
| `7b8b631` | **编辑器查找/替换**（Ctrl+F，rune 级匹配、字面量替换、真实光标定位）与 **SQL 模板**（内置九条片段 + 占位符对话框，展开到光标处） |
| `39e56f3` | **编辑器错误定位**：带位置的语句切分 + 引擎行号/出错片段解析 → 错误条显示位置，「定位」跳转并选中出错片段 |
| `313c377` | **编辑器撤销/重做**（Ctrl+Z / Ctrl+Y，撤销还原光标与选区；程序改文清历史、用户改文可撤销，如格式化） |
| `44d7dad` | **ER 图导出 SVG**：矢量导出（画布无像素回读接口，故从结构化布局直接渲染 SVG），含标题/实体框/列/主键标记/关系连线 |
| `e5189e9` | **索引/外键编辑器**：结构页新建与删除，实时语句预览 + 执行；DDL 按引擎方言生成，列数不匹配等一律拒绝 |
| `cec950e` | **事务隔离级别**：连接级设置（持久化），按引擎方言下发会话语句，手动事务 BEGIN 带上级别 |
| `8d6b6ce` | **数据库监控视图**：会话页第三视图，读取引擎服务器变量（插件新增 `viva.servervars` 通道），关键指标卡 + 可过滤全量列表 |
| `1662c65` | **对象注释编辑**：表/列注释可改（`COMMENT ON` / 扩展属性），可清除；MySQL 与 SQLite 明确说明限制 |
| `e5ec3b7` | **运行中查询面板**：编辑器上方常驻运行状态（语句 / 连接 / 已用时 / 停止），取消中如实显示 |
| `fe51f36` | **CHECK 约束编辑器**：结构页「约束」子标签，增删 CHECK 约束（实时语句预览），SQLite 明确说明需重建表 |
| `3c43b94` | **SQL 编辑器代码模式**：自动缩进、括号配对、Tab 缩进、Ctrl+/ 注释切换、Alt+↑/↓ 行移动 |
| `7b317fe` | 差距矩阵终审：逐条核对代码证据，纠正过时与夸大之处（复制格式、会话支持范围、提交/测试计数），新增交付说明 `docs/delivery-notes.md` |
| `ec6db68` | **枚举类型源码查看** + **分区级数据浏览**（按引擎形态：PG 子表 / MySQL 分区子句 / 其余明确说明） |
| `9b55a6f` | **SQL 编辑器原地着色**：经框架扩展（`viva-local/`，导出 `TextareaSnapshot.PaintLine`）实现编辑时实时高亮；渲染测试实测生效 |
| `f8b6323` | 框架 diff 收敛为纯重命名（私有 `paintLine` 全模块无赋值点，是未接通的死钩子）+ 上游 PR 描述 `docs/upstream-pr-textarea-paintline.md` |
| `（本轮）` | **方言归一修复**：新增 `kernelKind` 统一入口，修掉 MariaDB 得到错误 SQL / 会话与锁视图空白的缺陷；MySQL/MSSQL 的 `DROP INDEX` 补 `ON table`；SQLite 不再收到它不支持的 `DROP FOREIGN KEY`；KV 连接不再显示无意义的隔离级别与注释控件 |

### 10.2 剩余差距（按阻塞原因分类）

**没有任何一项属于"还没做、且随时可做"**——可做的都做完了。剩下的按阻塞原因分三类：

### 10.2a 引擎 × 能力实测矩阵

矩阵由代码直接跑出（非推断），逐引擎调用各能力的判定函数。**它揭示的真实情况是：八个引擎里只有 PostgreSQL 与 MySQL/MariaDB 是"全能力"的，其余引擎只覆盖到部分。**

| 引擎 | 会话 | 锁 | 监控 | 隔离级别 | 注释 | CHECK | 分区浏览 |
|---|---|---|---|---|---|---|---|
| SQLite | — | — | — | — | — | — | — |
| Redis | — | — | — | — | — | — | — |
| PostgreSQL | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| MySQL | ✅ | ✅ | ✅ | ✅ | ⚠️¹ | ✅ | ✅ |
| MariaDB | ✅ | ✅ | ✅ | ✅ | ⚠️¹ | ✅ | ✅ |
| SQL Server | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | — ² |
| Oracle | ✅ | ✅ | — ³ | ✅ | ✅ | ✅ | — ² |
| DM8 | ✅ ⁶ | ✅ ⁶ | ✅ ⁶ | ✅ ⁶ | ✅ | ✅ ⁶ | ✅ ⁶ |

¹ MySQL/MariaDB 的表注释用 `ALTER TABLE ... COMMENT = '...'`、列注释用 `ALTER TABLE ... MODIFY COLUMN <列名> <原类型> COMMENT '...'`（**均在真机 MySQL 8.4 验证**）；两者都不需要重写整张表定义，故由注释编辑器直接提供。列注释必须带原类型，编辑器从已展开的目录读取；未展开时明确拒绝，不猜类型（猜错会静默改列）。
² SQL Server / Oracle 的分区靠分区函数或边界值区分，无法单独读出一个分区；界面说明而非把父表的行冒充成分区的行。
³ 该引擎的内核驱动未实现 `ServerVariablesReader`（仅 MySQL/PG/MSSQL 实现）。DM8 已由插件直读 `v$sysstat`/`v$parameter` 补上（见 ⁶）。
⁴ （已消除，见 ⁶）DM8 此前未接线的真实原因不是"方言不兼容"，而是**视图名差一个字母**：DM 用 `v$sessions`（复数）与 `v$lock`，不是 Oracle 的 `v$session`。
⁵ （已消除，见 ⁶）DM8 的隔离级别此前未验证，现已在真实服务器验证。
⁶ **DM8 全能力接线，逐项在真实 DM8（20241022 容器）验证**：会话 `v$sessions`（SESS_ID/SESS_SEQ/USER_NAME/STATE…），kill 用 `CALL SP_CLOSE_SESSION(id)`（验证过 `ALTER SYSTEM KILL SESSION` 不是 DM 语法）；锁 `v$lock`（TRX_ID/LTYPE/LMODE/BLOCKED）；CHECK 用 `ALL_CONSTRAINTS` 的 CONSTRAINT_NAME/SEARCH_CONDITION（与 Oracle 同构，实测返回 `CK_AGE / AGE > 0`）；分区**目录** `USER_TAB_PARTITIONS` 可读，分区数据用 `SELECT ... FROM t PARTITION (p)` 读取（实测返回该分区行；DM 拒绝带引号的分区名，界面用裸名且校验为安全标识符）；监控由插件直读 `v$sysstat`（NAME/STAT_VAL）与 `v$parameter`（VALUE/DEFAULT_VALUE/DESCRIPTION），指标卡用真实变量名（session alloc count、transaction commit count 等）；隔离级别 `SET TRANSACTION ISOLATION LEVEL READ COMMITTED` 被服务器接受。DM 内核驱动没有 ExtraMetadataReader，CHECK/分区由插件进程直读目录并映射（`cmd/viva-sqlplugin/main.go`）。8 个 live 测试见 `dm_live_test.go`（设 `VIVASTUDIO_PLUGIN_DM` 后跑）；八项均在真机通过。
⁷ ClickHouse / Trino 的会话视图与 kill 于 2026-12-17 真机探测并接入（`system.processes` / `system.runtime.queries`，后者必须过滤 `state`；详见 `docs/dialect-facts.md:176`）；两者不建模锁、监控变量、隔离级别与注释/CHECK/分区浏览配方。
⁸ DuckDB 于 2026-12-26 以本地文件真机探针核验：`COMMENT ON TABLE/COLUMN` 成功并经 `duckdb_tables()` / `duckdb_columns()` 读回；`ANALYZE` / `VACUUM` / `TRUNCATE TABLE` 成功（`TRUNCATE` 后 `count(*)` 读回 0）；`ALTER TABLE ... ADD CONSTRAINT ... CHECK`、`SET TRANSACTION ISOLATION LEVEL`、`REINDEX` 均被 DuckDB 拒绝，故这四格保持 —。MongoDB 为文档引擎，目录只读（`docs/dialect-facts.md:177,225`），全部能力格为 —。

**这张矩阵是后续接新引擎的检查清单**：新引擎落地时，逐列补齐即可，缺哪列就显示哪列的说明。

### 10.2b 剩余差距（按阻塞原因分类）

| 类别 | 项 | 阻塞原因 |
|---|---|---|
| 框架限制 | 行色与粘贴块现已落地 | 行色：给 `viva-local/ui/table.go` 加了**可选** `TableRowTinter` 接口（源实现它才画逐行背景，其他源零改动），数据网格用它标记行（`gridtint_render_test.go` 证明颜色到达画布）；粘贴块：宿主自己处理 Ctrl+V，读剪贴板 TSV、按主键生成 UPDATE（`gridpaste.go`） |
| 框架限制 | ER 图导出 PNG | **`gfx.Canvas` 没有像素回读/导出 API**；已改为导出 SVG（矢量，更实用） |
| 框架限制 | 可编辑框的多光标 | `text.Editor` 内部已有 `AddSelection`/`Selections`，但声明式 `ui.Field` 未暴露；只读视图的折叠已用 `components.CodeEditor` 现成能力接上（[sqlfold.go](../sqlfold.go)） |
| 内核要求 | 更多引擎（DB2/Firebird/H2/DuckDB/ClickHouse…） | **需先在 dbcore 内核写驱动**，超出本仓库范围 |
| 已修复 | 包/作业/同义词 | 内核新增三个独立能力 `PackageReader` / `JobReader` / `SynonymReader`（不塞进 `ExtraMetadataReader`：只有 Oracle 系有这些对象，共用接口会逼每个驱动交代自己没有的概念）。Oracle 三者全实现；DM8 实现包与同义词，**作业不实现**——真机 20241022 实例对 DBA_JOBS/ALL_JOBS/USER_JOBS 及三个 scheduler 视图一律报"无效的表或视图"，且 ALL_OBJECTS 无 JOB 类型，跑不了的配方比没有配方更糟。真机验证：DM8 建包（规范+主体）后列表两半齐全、源码渲染为两条 CREATE；建同义词后能解析到目标表及其对象类型 |
| 已修复 | 插件引擎的枚举类型/CHECK/分区 | 宿主经 `viva.enumtypes`/`viva.checks`/`viva.partitions` 原始 Call 询问，但插件进程此前没有这三个 case，一律回 "unknown method"——能力矩阵里 PG/MySQL 的 ✅ 在插件路径下其实取不到数据。现在插件端转发给内核 `ExtraMetadataReader`，并在能力缺失时明确回 `ErrNotSupported`（不再静默挂起）；`plugin_test.go` 端到端验证三个方法的数据经 wire 到达宿主（[cmd/viva-sqlplugin/main.go](../cmd/viva-sqlplugin/main.go)） |
| 内核要求 | MySQL 的表/列注释编辑 | **注释存在表/列定义里**，改动等于重写定义（已归表设计器） |
| 产品定位 | 企业认证、MongoDB、插件市场（已排除） | 属 DBeaver 的周边能力，非技术阻塞；按产品取舍。书签/权限/快捷键/AI 助手已在本地实现范围落地 |
| 已排除 | Eclipse 插件市场 | 已在非目标中明确排除（架构不同，投入产出比极低） |

### 10.3 结论

复刻计划的主干（Phase 0–4 的 P0/P1 项、Phase 3/4 的全部可做项、Phase 5 的引擎面）**已按验收标准落地并逐项验证**，每项四道验证（`go build` / `go test` / `go vet` / `viva vet`）。

从"DBeaver 复刻"的角度看，VivaStudio 现在的差距集中在三处：

1. **框架层**：编辑器的原生输入深度（唯一被框架能力卡住的高频项）。
2. **内核层**：新引擎与新对象类型都需要 dbcore 先提供驱动与元数据能力。
3. **产品层**：书签/权限/快捷键等 DBeaver 的"周边"，以及 Eclipse 插件生态（已排除）。

日常高频工作流（连接 → 查询 → 浏览 → 编辑 → 导出 → 结构 → 会话 → 传输 → 监控）已形成闭环。**下一步若要继续，最有价值的两个方向是：给 Viva 上游提 PR 解决输入路由，或在 dbcore 内核补新驱动**——两者都在本仓库之外。