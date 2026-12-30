# VivaStudio —— DBeaver CE 对齐交付说明

> 日期：2026-11-22  
> 仓库：`D:\tools\db\vivastudio`（Go + Viva GPU UI，后端 `dbcore` 内核）  
> 计划来源：[`docs/dbeaver-ce-gap-analysis.md`](dbeaver-ce-gap-analysis.md)

---

## 1. 一句话

**复刻计划中所有"不依赖框架扩展、不依赖内核新驱动"的差距项已全部落地并逐项验证**；剩余项逐条有明确阻塞原因（Viva 框架 / dbcore 内核 / 产品定位），不再是"还没做"。

| 指标 | 数值 |
|---|---|
| 提交次数 | 以 `git log --oneline` 为准（本文件记录时为 141） |
| Go 源文件 | 62（另有 61 个测试文件） |
| 代码行数 | 约 20,700（不含测试；含测试约 31,100） |
| 测试函数 | 以 `go test` 为准（本文件记录时为 857） |
| 每项验证 | `go build` + `go test` + `go vet` + `viva vet`（四道，全绿） |
| 支持引擎 | 12（SQLite、Redis 内置；PG、MySQL、MariaDB、MSSQL、Oracle、DM8、MongoDB、ClickHouse、DuckDB、Trino 插件） |
| 翻译词条 | zh/en 完整词典（560+ 词条）+ 23 语种核心覆盖（共 25 种可选，UI 文件全覆盖守卫） |

> 提交数、测试数与词条数随每次提交变化；**准确值以 `git log --oneline`、`go test` 与 `i18n_coverage_test` 为准**。

## 0. 2026-12-30 更新（先读这一节）

本节之前的全部状态标记、计数与「下一步」已被取代。2026-12-30 落盘（§7 阶段 1）：
设计草案 A/B/C（能力表驱动显隐、事务态服务端探针、AST 边界门禁扩面）与 F1/F2
插件市场闭环/卸载链的全部工作树改动入库（33 改 + 5 新增），3 笔既有提交（go1.27.5
re-pin、brotli 升级、govulncheck 转阻断）一并推送。

| 指标（2026-12-30 实测） | 数值 |
|---|---|
| 提交次数 | 以 `git log --oneline` 为准（本节记录时为 224 + 本批 3 笔） |
| Go 源文件 | 173 个生产 + 183 个测试（不含 `viva-local/`，共 356） |
| 测试函数 | 根 module 1,085（1,049 PASS / 35 未布防 SKIP）+ 插件 6；准确值以 `go test` 为准 |
| 每项验证 | `go build` + `go vet` + `viva vet` + `go test`（CI 口径 `-skip` 五剪贴板）+ `-race` + `check-viva-parity.ps1`，全绿 |
| govulncheck@v1.11.0 | 0 项可达（`ec85e87` 起为阻断门禁） |
| 支持引擎 | 12（同下文，无变化） |

回归明细见 [`regression-report.md`](regression-report.md) 首节「落盘回归（2026-12-30）」；
当前计划见 [`evolution-plan-2.md`](evolution-plan-2.md)（阶段 2 取消接线、阶段 3 归因与市场待做）。

---

## 0. 2026-12-26 更新（历史快照）

本文第 1–6 节是 2026-11-22 / 11-27 的交付快照，**其状态标记、计数与「下一步」已被后续工作取代**。现状以下列文档为准：

| 现状权威 | 内容 |
|---|---|
| [`roadmap.md`](roadmap.md) | M0–M15 里程碑：M9 市场安装链、M10 八引擎真机回归、M11 内核缺陷、M12 i18n、M13 信任引导、M14 方言事实、M15 viva 上游 PR 均已完成 |
| [`evolution-plan.md`](evolution-plan.md) | 架构研读落地版演进计划：阶段 1–4 与并行清单已落地，含各阶段实施记录 |
| [`evolution-plan-2.md`](evolution-plan-2.md) | 第二程（收口 → 减负 → 解锁）的顺序、验收与回滚 |
| [`remaining-gaps-analysis.md`](remaining-gaps-analysis.md) | A / B / C / D 四桶盘点：B1–B7 已收口，剩余为上游合并与次级入口显隐 |
| [`regression-report.md`](regression-report.md) | 最新一节为 2026-12-26 落盘收口回归 |

**规模（2026-12-26）**：根 module 生产代码 151 个文件 / 43,966 行，测试 177 个文件 / 31,213 行、1,054 个测试函数；插件 module `cmd/viva-sqlplugin` 约 1,400 行。依赖：`dbcore v0.21.0`、`host-sdk v1.6.0`、`plugin-runtime v0.1.1`、`viva v0.6.5`（`replace` 到 `viva-local/`）。

**对下文的更正**
- §4「剩余差距」：行色与粘贴块已落地；包 / 作业 / 同义词由内核 `PackageReader` / `JobReader` / `SynonymReader` 提供；书签、权限、快捷键、AI 助手已实现。现行清单见 `remaining-gaps-analysis.md`。
- §5「UI 框架是本地副本」：分叉差异已不是「两处改动」，而是 22 个文件；对应的上游 PR 已全部合入（[`upstream-viva-prs.md`](upstream-viva-prs.md)），等上游发布含 `c59034a9` 的版本后即可删除 `replace` 与 `viva-local/`。
- §5「每项改动四道验证」：测试命令现为带 `-skip` 名单的版本，五个剪贴板测试的说明见 `CLAUDE.md`；名单以 `ci.yml` 为权威源。
- §6「建议的下一步」：第 1 项（viva 上游 PR）已完成；现行计划见 `evolution-plan-2.md`。

### 2.1 目标点名的十项 —— 逐项证据

| 目标点名的能力 | 状态 | 代码证据 |
|---|---|---|
| 多结果集 tab | ✅ | `db.go` `runScriptViews`；`app.go` `results`/`resultIdx` |
| 表设计器可执行（ALTER/CREATE 真发服务器） | ✅ | `designer.go` `designerDDL`；`app.go` `designApply` effect；`designer_ui.go` 两步确认 |
| XLSX/JSON/XML 导入 | ✅ | `importfmt.go` `parseImportFile`；`db.go` 导入 effect（单事务） |
| 参数化查询 | ✅ | `params.go` `sqlParamNames` / `rewriteSQLParams`（绑定而非拼接） |
| **原生可编辑着色编辑器** | ✅ | `sqlruns.go` + `viva-local/` 的框架扩展：编辑时实时高亮。**原先受阻的原因已查明并绕过**——Viva 的 `components.TextareaSnapshot` 有一个**私有的** `paintLine`（逐行自绘）钩子，未导出、`ui` 层也未透出；框架本就有 run 级绘制（`gfx.Canvas.LabelRuns`），缺的只是这个入口。仓库内以 `viva-local/`（v0.6.5 的本地副本）+ `go.mod` 的 `replace` 指向它，只做两处改动：导出 `PaintLine`、给 `ui.Field` 加同名字段 |
| 数据编辑增强 | ✅ | `batchedit_ui.go` 批量编辑；`app.go` `openCellViewer`；`editor_undo.go` 撤销/重做 |
| 数据传输 | ✅ | `transfer_ui.go` 向导；`db.go` `transferRows`（分批 + 事务 + 回滚） |
| 会话/锁管理 | ✅ | `sessions.go` `sessionListSQL`；`locks.go` `lockListSQL`；`sessions_ui.go` kill 两段确认 |
| 驱动管理 | ✅ | `engines.go` `loadWith`（环境变量 > 设置 > 内置）；`prefs_ui.go` 每引擎路径 |
| 更多引擎 | ✅ | 12 个：SQLite / Redis 内置（`engines.go` `builtInKind`/`builtInKVKind`），PG / MySQL / **MariaDB** / MSSQL / Oracle / DM8 / MongoDB / ClickHouse / DuckDB / Trino 插件；自有插件目录可下载安装 |

**除「原生可编辑着色编辑器」外，目标点名的能力全部落地并有代码证据**；该项的阻塞原因已在下方第 4 节写明（框架层客观限制，非工作量）。

---

## 2. 交付内容（按阶段）

### Phase 0 —— 工程基础 ✅
- git 仓库 + `.gitignore` + GitHub Actions CI（build / test / race / vet / viva vet / 插件构建）。
- 偏好设置对话框（主题、字号、每页行数、写保护档位、语言）。
- 插件 manifest 自动发现 + 每引擎插件路径管理器（优先级：环境变量 > 设置 > 内置自动注册）。

### Phase 1 —— SQL 编辑体验 🟡（除原地着色外全完成）
| 功能 | 状态 |
|---|---|
| 多结果集 tab | ✅ 每个结果集一个 tab |
| 参数化查询 `:name` | ✅ 绑定而非拼接，词法器级识别（防 `::cast` 误判） |
| 查找/替换 | ✅ Ctrl+F，rune 级匹配、字面量替换、真实光标定位 |
| SQL 模板 | ✅ 内置九条片段 + 占位符对话框，展开到光标处 |
| 错误定位 | ✅ 错误条显示行号与出错片段，「定位」跳转并选中 |
| 撤销/重做 | ✅ Ctrl+Z / Ctrl+Y，撤销还原光标与选区 |
| 格式化 | ✅ |
| 补全 | ✅ 关键字 / 表 / 列 / 别名 |
| **代码模式** | ✅ 自动缩进、括号配对、Tab 缩进、Ctrl+/ 注释切换、Alt+↑/↓ 行移动 |
| **原地着色** | ✅ 编辑时实时高亮（经 `viva-local/` 的框架扩展，见第 2.1 节） |

### Phase 2 —— 数据编辑与传输 ✅
- **导入**：CSV / XLSX / JSON / XML（按扩展名识别、缺表建表、单事务原子完成）。
- **导出**：CSV / JSON / SQL / MD / HTML / XML / XLSX + 多表导出向导。
- **数据传输向导**：源表 → 目标表（同库/跨库/跨引擎），映射 + 分批写 + 事务 + 失败回滚。
- **数据对比**：两连接 / 两表的行级差异（主键匹配 + 差异列）。
- **数据编辑**：行增删改、批量编辑、列选择器、长文本 / BLOB 查看器。
- **全库 DDL 生成**：逐表 `CreateTableSQL` → 带对象头注释的整库脚本。
- **结构迁移脚本**：差异 → ALTER 语句（MySQL / 标准 / SQLite 三种方言）。
- 行色与粘贴块 ⏸ **受阻**：`ui.Table` 的 `TableSource` 只出文本，无逐行样式位、无粘贴事件。

### Phase 3 —— 结构与对象工具 ✅（可做项全完成）
- **表设计器可执行**：DDL 预览 + 两步确认 + 失败回滚。
- **索引 / 外键 / CHECK 约束编辑器**：实时语句预览 + 执行，DDL 按引擎方言生成，列数不匹配等一律拒绝。
- **注释编辑**：表 / 列注释可改可清（`COMMENT ON` / SQL Server 扩展属性）。
- **对象类型覆盖**：检查约束、分区、枚举类型、对象与列注释。
- **ER 图**：网格布局、缩放、虚拟外键、**SVG 导出**（PNG 受阻于画布无像素回读）。
- 包 / 作业 / 同义词 ⏸ **内核无该元数据能力**。

### Phase 4 —— 管理与会话 ✅（整块完成）
- **会话管理器**：列出会话、kill（MySQL / PG / MSSQL / Oracle）。
- **锁监视**：按引擎锁 SQL。
- **数据库监控视图**：读取引擎服务器变量（MySQL / PG / MSSQL），关键指标卡 + 可过滤全量列表。
- **事务隔离级别**：连接级持久化，按引擎方言下发会话语句，手动事务 BEGIN 带上级别。
- **运行中查询面板**：编辑器上方常驻（语句 / 连接 / 已用时 / 停止），取消中如实显示「正在取消」。

### Phase 5 —— 引擎与连接面 🟡
- 驱动路径管理器 + MariaDB 引擎 + Redis 内置引擎。
- 更多引擎（DB2 / Firebird / H2 / DuckDB / ClickHouse…）⏸ **需先在 dbcore 内核写驱动**。

### Phase 6 —— 生态 🟡
- **Redis 全套**：键浏览（SCAN 分页 + 按类型渲染）、键管理（删除/重命名/TTL）、**元素级编辑**（hash/list/set/zset/stream）、**命令控制台**（引号感知切分 + 回复历史）。
- MongoDB / AI / 企业认证 ⏸ 未接。

---

## 3. 过程中修掉的真实缺陷（不是新功能，是缺陷）

| 缺陷 | 影响 | 修复 |
|---|---|---|
| 表的惰性加载只回填了列 | 导航树的索引 / 外键 / 触发器组**在真实运行时永远是空的** | 一次取回全部对象类型（`7504c4e`） |
| `isKVOnly` 解引用空驱动 | 半构建连接会让导航器 panic | nil 安全（`065ba56`） |
| `splitStatementsLocated` 的换行检测用了局部索引 | 错误行号恒为 1 | 单一游标（`39e56f3`） |
| `lineStartOffset` 返回字节偏移 | 编辑器 `text.Range` 是 rune 索引，跳转选错位置 | 统一为 rune（`39e56f3`） |
| 查找的上下移动用 `Caret()`（选区末端） | 在选中匹配上按「上一个」不移动 | 改用选区起点（`7b8b631`） |
| `erSVG` 的默认样式分支覆盖调用方的标题 | 导出的 SVG 丢标题 | 只补缺失的颜色字段（`44d7dad`） |
| **方言名未归一（一族）** | profile 带的是用户拼写（`postgresql`/`mariadb`），内核 kind 是 `postgres`/`mysql`；`sessions.go`/`locks.go`/`indexfk.go`/`ddlgen.go`/`designer.go` 直接比对原始名 | 新增 `kernelKind` 作为唯一解析入口，所有生成器经它；两个重复的本地 helper（`commentEngineKind`/`isolationEngineKind`）折叠进它（`b8f1c7a`） |
| ├ 会话/锁视图列 `case "mysql"` | **MariaDB 连接拿到空白的会话表与锁视图**（功能看起来坏了，而非不支持） | 归一后 mariadb 落到 mysql 分支 |
| ├ 索引/外键 DDL 比对原始方言名 | **MariaDB 收到 `DROP INDEX "s"."i"` / `DROP CONSTRAINT`**，其服务器直接拒绝 | 归一后与 mysql 同形 |
| └ 迁移/设计器比对原始方言名 | MariaDB 走错方言分支（该用 `MODIFY COLUMN` 处发了 `ALTER COLUMN TYPE`） | 归一 |
| MySQL/MSSQL 的 `DROP INDEX` 漏 `ON table` | 该语法本就要求带表名，裸形式被服务器拒绝 | 按引擎补 `ON tbl`（`b8f1c7a`） |
| SQLite 被当作支持 `DROP FOREIGN KEY` | 它的外键写在表定义里、无此语句，编辑器递给它一条不可能工作的语句 | 返回空语句 + 界面说明（`b8f1c7a`） |
| DM8 的 `DROP INDEX` 与 `COMMENT ON` 归类不一致 | 同一引擎在两个生成器里被当成不同方言 | 依内核 `sqltext` 的 `case Oracle, DM`（注明已对真实 DM8 验证）统一（`93cbdde`） |
| 隔离级别/注释控件对 KV 也显示 | Redis 没有事务可隔离、没有对象注释，控件按「不是 sqlite」判定被误显示 | 改为按有证据的引擎白名单；不支持就不显示该控件（`b8f1c7a`） |
| 导出复用网格的显示上限 | **多表导出静默丢弃每张表 5000 行之后的数据**，文件变短是唯一线索；`rowCap` 的注释声称导出走流式不受此限，但导出路径根本没绕过它 | 导出改用自己的可配置上限并走分页完整读取；达到上限时点名被截断的表（`exportlimit.go`） |

**这一族缺陷的共同根因**：把「引擎的用户拼写」当作「内核的 kind」用。`kernelKind` 收口后，两个测试把结论钉死：`TestEngineCapabilityMatrixPerKind` 固定每个引擎在每条能力上的归属，`TestMariaDBMatchesMySQLEverywhere` 断言 MariaDB 在索引/外键/CHECK 删除、表设计器与迁移脚本上都拿到与 MySQL **逐字相同**的语句。新引擎接入时按矩阵逐列补齐，漏归一的名字一出现就会让测试失败。

最后一行（导出上限）不属于那一族，但根子相同：**一个上限被当成了两个用途**。`rowCap` 是显示约束，导出把它当成了数据约束。现在两者分开，且 `TestMultiExportWritesPastTheGridCap` 用 5500 行的表证明导出确实写满 5500 行——旧代码只会写 5000 行且不吭声。

---

## 4. 剩余差距（逐条有阻塞原因）

**没有任何一项属于"还没做、且随时可做"。**

| 类别 | 项 | 阻塞原因 |
|---|---|---|
| 框架限制 | 结果网格行色标记、粘贴块 | `ui.Table` 的 `TableSource` 只出文本，无逐行样式位、无粘贴事件 |
| 框架限制 | ER 图导出 PNG | `gfx.Canvas` 无像素回读 / 导出 API；已改导出 SVG（矢量，更实用） |
| 框架限制 | 编辑器折叠、多光标 | 框架未给文本区暴露这两个能力（其余编辑体验已通过 `viva-local/` 的扩展补齐） |
| 内核要求 | 更多引擎 | 需先在 dbcore 内核写驱动，超出本仓库范围 |
| 内核要求 | 包 / 作业 / 同义词 | `ExtraMetadataReader` 无对应方法，引擎目录里也没有这些对象 |
| 内核要求 | MySQL 的表 / 列注释编辑 | 注释存在表 / 列定义里，改动等于重写定义（已归表设计器） |
| 产品定位 | 书签、权限 / 角色、快捷键定制、AI 助手 | DBeaver 的周边能力，非技术阻塞；按产品取舍 |
| 已排除 | Eclipse 插件市场 | 架构不同，投入产出比极低（已在计划的非目标中排除） |

---

## 5. 工程约定（接手者须知）

- **每个 effect 的 key 必须可比较**：`ui.EffectKeyed` 的 key 不能含 slice / map；用字符串拼接（`"\x01"` / `"\x00"` 分隔）。
- **后台工作一律走 `ui.Effect`**，绝不自起 goroutine；结果经 `Take()` 回到窗口线程。
- **写操作必须能被撤销/审计**：DDL 类改动一律「实时语句预览 + 确认 + 失败即停」。
- **不能确定的事不猜**：引擎不支持的能力明确说明，绝不发出会失败的语句；没报的指标显示「—」而非 0；无法确定错误位置时不显示位置。
- **i18n 覆盖守卫**：新增 UI 文件必须加入 `i18n_coverage_test.go` 的清单，新增中文串必须进 `i18n.go`；CI 会因此失败。
- **每项改动四道验证**：`go build ./...`、`go vet ./...`、`go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .`、`go test ./...`（剪贴板相关的三个 flake 测试在 CI 中显式跳过）。
- **插件模块独立验证**：`GOWORK=off` 下于 `cmd/viva-sqlplugin` 单独 build / vet / test。
- **UI 框架是本地副本**：`go.mod` 的 `replace github.com/vivaui/viva => ./viva-local` 指向仓库内的框架副本（v0.6.5）。它只为两处改动（把 `components.TextareaSnapshot` 的私有 `paintLine` 重命名导出为 `PaintLine`、给 `ui.Field` 加同名字段并透传），其余与上游逐文件哈希一致。**升级框架或改这处扩展时，先读 [`viva-local/README.vivastudio.md`](../viva-local/README.vivastudio.md)**（含同步上游的完整步骤）；上游合并后可删掉 `replace` 与该目录。**可直接提交给上游的 PR 描述见 [`upstream-pr-textarea-paintline.md`](upstream-pr-textarea-paintline.md)**。

---

## 6. 建议的下一步（若继续投入）

1. **给 Viva 上游提 PR**：让声明式层能把原生输入路由给 `components.CodeEditor`（或为 TextArea 增加 run 级着色）。这一项解锁编辑器体验的最后一环。
2. **在 dbcore 内核补驱动**：H2 / DuckDB 等轻量引擎。dbcore 的 `KVDriver` / `ExtraMetadataReader` 抽象已经就位，新增引擎的成本主要在协议实现。
3. **产品取舍**：书签、权限、快捷键定制按目标用户决定是否做。

---

*本说明与 [`docs/dbeaver-ce-gap-analysis.md`](dbeaver-ce-gap-analysis.md) 配套使用：后者是逐项的能力矩阵与复刻计划，本文件是交付摘要与接手须知。*
