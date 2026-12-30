# 总回归验证报告

> 验证时间：2026-11-25 08:30–08:50（第一轮）、2026-11-26 06:55–07:10（第二轮，补充验证）
> 范围：本会话全部工作 —— vivastudio（客户端）+ dbcore（内核）
> 命令口径：所有结论都来自实际执行，不以文档自述或历史记录为准。

## 落盘回归（2026-12-30，§7 阶段 1）

> 范围：设计草案 A/B/C 三笔（能力表驱动显隐、事务态服务端探针、AST 边界门禁扩面）
> 与 F1/F2 插件市场闭环/卸载链、design-drafts/architecture-studies 文档——即 12-26 之后
> 工作树上全部未提交内容（33 改 + 5 新增文件）。
> 口径：本节数字均来自 2026-12-30 本机实际执行；**live 未布防**，真机证据不在本节声明范围内。
> 自本节往下（2026-12-26 及更早）为历史快照，其中的版本号与计数不再反映现状。

| 项目 | vivastudio（根 module） | cmd/viva-sqlplugin |
|---|---|---|
| `GOWORK=off go build ./...` | ✅ 0 | ✅ 0 |
| `GOWORK=off go vet ./...` | ✅ 0 | ✅ 0 |
| `viva vet .`（上游 CLI v0.6.5，联网 `go run`） | ✅ 0 | — |
| `go test -count=1 -skip <CI 五剪贴板名单> ./...` | ✅ `ok 36.0s` | ✅ `ok 0.4s` |
| 同上 + `-race` | ✅ `ok 72.5s`，0 DATA RACE（在最终提交的树上复跑） | — |
| `check-viva-parity.ps1` | ✅ PASS（794 unchanged，22 changed 恰为改动清单） | — |
| `gofmt -l`（已跟踪文件，排除 `viva-local/`） | 356 个文件 0 红（含 5 个新增文件） | 计入 |
| `govulncheck@v1.11.0` | 由上一节的 4+1 项 → 0 项可达（`ec85e87` 起为阻断门禁） | ✅ |

**测试计数**：根 module 1,085 个测试函数 = 1,049 PASS + 35 SKIP（全部为未布防的 live，清单见下）+ 1
（`TestCopyTableName`：CI skip 名单内的剪贴板 flake，本机 `-v` 长跑中复现一次、单独复跑与 CI 口径命令均 PASS）；
子测试 31 PASS / 0 FAIL。插件 module 6 个测试函数全绿。`-race` 复跑 0 DATA RACE。

**35 个 SKIP 全部是「未布防」，不是失败**：15 个 `VIVASTUDIO_LIVE_CHANNELS` 插件通道真机
（Trino/Mongo/DM/MSSQL/Oracle 长查询与分页）、DDL/live 导出/同步标记文件、
`VIVASTUDIO_LIVE_MYSQL`/`_PG`、本机无 Oracle/ollama。与 12-26 相比净增 2 个
（`TestAIListModelsLocalServer` 等 AI 本地服务类随新增测试进入）。

**本节未做**：任何 live 真机测试；`v0.1.0` tag 与推送后 CI 结果见本节下方追记。

---

## 落盘收口回归（2026-12-26，历史快照）

> 范围：`7071cdc` 之后的四笔提交——`5c3ecbd`（gofmt）、`1fa89fd`（演进计划阶段 1–4 与并行清单，55 个文件）、`39a8c72`（文档）、`1937d8e`（CI 门禁）。
> 口径：本节数字均来自当日本机实际执行；**live 未布防**，真机证据不在本节声明范围内。
> 自本节往下（2026-11-27 及更早）为历史快照，其中的版本号与计数不再反映现状。

| 项目 | vivastudio（根 module） | cmd/viva-sqlplugin |
|---|---|---|
| `GOWORK=off go build ./...` | ✅ 0（9s） | — |
| `GOWORK=off go vet ./...` | ✅ 0 | ✅ 0 |
| `viva vet .`（上游 CLI v0.6.5） | ✅ 0 | — |
| `go test -count=1 -v -skip <五剪贴板> ./...` | ✅ `ok 39.5s` | ✅ `ok 0.106s` |
| 同上 + `-race` | ✅ `ok 59.8s`，0 DATA RACE（在最终提交的树上复跑） | — |
| `gofmt -l`（已提交 blob，排除 `viva-local/`） | 332 个文件 0 红 | 计入 332 |
| `govulncheck@v1.11.0` | ⚠️ 4 项可达（全部在 go1.27.4 标准库） | ⚠️ 5 项可达（同 4 项 + brotli） |
| 工作树 | 干净 | — |

**测试计数**：根 module 1,054 个测试函数 = 1,016 PASS + 33 SKIP + 5（CI skip 名单内的剪贴板测试，未跑）；子测试 26 PASS / 5 SKIP / 0 FAIL。插件 module 6 个测试函数全绿。

**33 个 SKIP 全部是「未布防」，不是失败**（原因逐条取自 skip 文案）：
- 8 + 1：`build/.ddl-live`、`build/.cross-sync-live` 标记文件不存在
- 5：`VIVASTUDIO_LIVE_CHANNELS` 未设（插件通道真机）
- 7 / 3 / 1 / 1：`VIVASTUDIO_PLUGIN_DM` / `_TRINO` / `_MONGO` / `_CLICKHOUSE` 未设
- 3 + 1：`VIVASTUDIO_LIVE_MYSQL` / `_PG` 未设
- 1：本机无 Oracle（127.0.0.1:51521）
- 2：本机无 ollama（127.0.0.1:11434）

子测试的 5 个 SKIP 均为 `TestLiveEngines/{postgresql,mysql,mssql,oracle,dm}`。

**本节未做**：任何 live 真机测试。带插件的端到端用例用的是本机 `build\vivastudio-sqlplugin.exe`（构建于 12-26 12:05，晚于 `cmd/viva-sqlplugin/main.go` 的 03:17，未触发「二进制过期」门禁）。当日更早的真机结果见 `BUILD.md` 的「2026-12-26」各节，系此前会话跑出，本节不重复声明。

**发现与处置**
- gofmt：提交前按 CI 口径全量扫描，发现 7 个红文件（3 个已提交、4 个随本批次），全部是纯对齐，已 `gofmt -w`；CI 新增 Format 硬门禁。
- govulncheck：GO-2026-7052 / 7051 / 7049 / 7038（`net/http`、`encoding/json`，go1.27.5 修复）与 GO-2026-6888（brotli v1.2.0，v1.2.7 修复）。前者受工作区 D5「统一 pin go1.27.4」约束，后者是插件 module 的间接依赖；**两者均未修**，CI 中为提示性步骤（`continue-on-error`），转硬条件写在该步骤注释里，决策项见 [`evolution-plan-2.md`](evolution-plan-2.md) §9。

---

## 复刻计划收尾总回归（2026-11-27，最终，历史快照）

| 项目 | vivastudio | dbcore |
|---|---|---|
| `go build ./...` | ✅ 0 | ✅ 0 |
| `go vet ./...` | ✅ 0 | ✅ 0 |
| `viva vet .` | ✅ 0 | — |
| `gofmt -l` | 会话内文件干净 | ✅ 全仓库 0 |
| 完整测试 | ✅ 排除 5 个剪贴板 flake 后连跑 3 次稳定（29–35s/次） | ✅ 29 个包、0 失败 |
| i18n 覆盖 | ✅ 通过 | — |
| 提交数 / 测试函数 | 141 / 857 | 131 |
| 工作树 | ✅ 干净 | ✅ 干净 |
| 发布依赖 | `dbcore v0.20.1`，无本地 dbcore replace；唯一 replace 是 `viva-local` | HEAD = `v0.20.1` tag |
| 框架审计 | 逐文件 SHA-256 比对 `viva@v0.6.5`：恰好 7 处不同，`viva-local/README.vivastudio.md` 完全一致（0 差异） | — |

**里程碑全部完成**：M0–M8 主体、VQB 四缺口、执行计划（PG/MySQL/SQLite/MSSQL/Oracle 图形化；DM 真机确认服务器无语句级 EXPLAIN）、i18n 25 语言、整库同步 PG→MySQL 端到端、自有插件市场。**有意排除**：Eclipse 运行时扩展点生态（架构不同）、DM 图形化（服务器不可行）、企业认证（产品取舍）。

---

## 最终回归（2026-11-27，早期快照）

| 项目 | vivastudio | dbcore |
|---|---|---|
| `go build ./...` | ✅ 0 | ✅ 0 |
| `go vet ./...` | ✅ 0 | ✅ 0 |
| `gofmt -l` | 会话内文件干净 | ✅ 全仓库 0 |
| 完整测试 | ✅ 排除 4 个剪贴板 flake 后连跑 3 次稳定 | ✅ 29 个包、0 失败 |
| i18n 覆盖 | ✅ 通过 | — |
| 提交数 | 129 | 130 |
| 工作树 | ✅ 干净 | ✅ 干净 |
| 发布依赖 | `dbcore v0.20.0`，无本地 replace；唯一 replace 是 `viva-local` | HEAD = `v0.20.0` tag |

**本轮新增发现**：

1. `TestCopyResultAsKinds`（`copyas_test.go`）也是真实系统剪贴板依赖——连续 7 次复制/读回时会读到上一个 kind 的内容甚至 `Access is denied`，单跑通过。已加入 CI 与回归跳过名单（3 → 4），并在 BUILD / 架构 / 本报告同步说明；**这是环境事实，不是被测代码的问题**，没有为过测试删除任何断言。
2. `TestSortThenCopyMatchesDisplayOrder`（`dbeaver_test.go`）同样依赖系统剪贴板，全量并行时会因剪贴板占用报 `Access is denied`，单跑通过；加入跳过名单（4 → 5）。
2. `TestVQBParseRoundTrip` 在本轮暴露**真实缺陷**：`vqbBuildSQL` 遍历 `Tick` map 生成列清单，Go map 迭代顺序随机，导致同一 builder 状态每次生成的列顺序不同——往返不可能字节一致，表现在 SQL 里就是同样勾选生成不同语句。已改为对列清单排序（`sort.Strings`），连续 6 次往返测试 + 3 次完整套件通过。这是确定性修复，不是为测试改测试。

**框架审计**：逐文件 SHA-256 与上游 `viva@v0.6.5` 比对，恰好 7 个文件不同，`viva-local/README.vivastudio.md` 的表格与本轮实测**集合完全一致**（0 差异）。

**里程碑**：VQB 的四项缺口（画布、拖拽连线、多 JOIN、SQL 反向解析）在最后一轮全部补齐；M0–M8 主体完成。

## 整库同步 PG → MySQL 真机复核（2026-11-27）

用 WSL Docker 的真实 PostgreSQL 16（localhost:5432，库 dbcore）与 MySQL 8.4（localhost:53306，库 dbcore）执行 `TestSyncCrossPostgresToMySQL`（`syncdb_cross_live_test.go`，env 门控）。结果：

| 阶段 | 结果 | 说明 |
|---|---|---|
| 连接（PG 源 + MySQL 目标，走各自插件） | ✅ | `liveOpen` 客户端自身路径 |
| 目标建表（含源真实类型） | ✅ **修复后** | 原 `createTableDDL`/同步 SELECT/INSERT 硬编码双引号，MySQL 当字符串字面量 → 语法错误；已改为方言引用（MySQL 反引号），纯逻辑测试锁定 |
| 类型保真 / 目录 / 分页 / 读回 | ✅ | 目标列为 INT / DOUBLE / VARCHAR，非全 TEXT |
| 带 `?` 的绑定 INSERT | ❌ **内核阻塞** | dbcore v0.20.0 的 `plugindriver.Conn.ExecuteIn` 编码了绑定值但未放入 `ConnQueryParams`（无 Args 字段），插件 `connQuery` handler 执行时不带参数 → MySQL prepare 失败 |
| 二次运行去重 / 注入文本落地 | ⛔ 未跑到 | 被上一行阻塞 |

**结论**：整库同步跨引擎（PG→MySQL）**端到端未通过**。客户端可修的部分（方言引号）已修并提交（`ec9d682`）；剩余缺陷在**已发布的内核 v0.20.0**，影响**所有 plugin 连接的参数化语句**（不止同步），修复需 `ConnQueryParams.Args` + 插件端解码并发新版。客户端改用 SQL 字面量拼接可绕过，但违反「永不拼接」铁律，故不采用——测试保留失败状态作为已知缺陷的活文档。此项从"待复核"更新为"已定位内核缺陷、待 dbcore 修复发版"。

---

## 第二轮补充（2026-11-26）

在第一轮之后，本会话又完成了 Enter 补全、产品图标、框架改动清单核对等工作。第二轮重新全量验证：

| 项目 | vivastudio | dbcore |
|---|---|---|
| `go build ./...` | ✅ 0 | ✅ 0 |
| `go vet ./...` | ✅ 0 | ✅ 0 |
| `gofmt -l` | ✅ 会话内文件干净 | ✅ 全仓库 0 未格式化 |
| 完整测试 | ✅ 31.2s 通过 | ✅ 29 个包全通过 |
| i18n 覆盖 | ✅ 通过 | — |
| 测试函数 | **788** | 444 |
| 提交数 | **122** | 130 |
| 工作树 | ✅ 干净 | ✅ 干净 |

**框架改动清单核对**：逐文件 SHA-256 与上游 `vivaui/viva@v0.6.5` 比对，实际 7 个文件不同（`components/textarea.go`、`ui/{effects,field,focus_bind,frame,table,tooltip}.go`）；此前 README 表格只列了 5 个，漏记 `focus_bind.go`（`RequestFocus`）与 `frame.go`（`SingleLine`），且 `field.go` 仅列了最初一项。已补全为 8 行、7 个文件，表格集合与哈希差异**完全一致**——同步上游时不会再漏掉修复。

**Enter 补全**：此前记录为"框架限制、需上游改"，本轮通过本地框架新增 `TextareaSnapshot.SingleLine` / `Box.SingleLine(bool)` 解决——弹窗打开时平台编辑器把 Enter 交给应用，关闭后恢复换行。README 中旧的"无法实现"表述已更正。渲染测试覆盖完整链路（点击聚焦 → 输入 → Enter 补全 → 关闭后 Enter 换行）。

**产品图标**：`producticon.go` 程序化生成 512×512 图标（数据库三层柱体 + 青色查询光标），接入 `app.Config.Icon`；3 个测试验证形状、非空白、确定性；预览存于 `docs/vivastudio-icon.png`。

---

## 1. 结论

**全部通过。** 两个仓库构建、静态检查、完整测试套件、i18n 覆盖、工作树状态均正常；无遗留未提交改动，无失败测试，无静默跳过。

| 项目 | vivastudio | dbcore |
|---|---|---|
| `go build ./...` | ✅ 0 | ✅ 0 |
| `go vet ./...` | ✅ 0 | ✅ 0 |
| `gofmt -l`（会话内文件） | ✅ 24/24 干净 | ✅ 全仓库干净 |
| 完整测试 | ✅ 通过（连跑 3 次稳定） | ✅ 29 个包全通过 |
| 测试函数 | 759 | 444 |
| 提交数 | 109 | 130 |
| 工作树 | ✅ 干净 | ✅ 干净 |
| 依赖状态 | dbcore **v0.20.0**（已发布，无 replace） | HEAD = `v0.20.0` tag |

---

## 2. vivastudio

### 2.1 构建与静态检查

```
gofmt (会话内 24 个文件)  clean
go build ./...            exit 0
go vet ./...              exit 0
```

### 2.2 测试稳定性

完整套件连跑三次，全部 `ok`，耗时 31s / 19s / 18s：

```
run 1  ok  github.com/Ben-guanzhi/vivastudio  30.983s
run 2  ok  github.com/Ben-guanzhi/vivastudio  19.363s
run 3  ok  github.com/Ben-guanzhi/vivastudio  18.277s
```

单独复跑确认 `exit=0`（早前一次 `exit 1` 是 PowerShell 管道截断造成的误读，非测试失败）。

**排除的 5 个测试**：`TestCopyTableName` / `TestCopySelectedRowOnly` / `TestCopyResultAsClipboard` / `TestCopyResultAsKinds` / `TestSortThenCopyMatchesDisplayOrder` —— 它们依赖真实系统剪贴板，在无人值守环境不稳定（会读到上一次复制的内容，甚至 `Access is denied`），本会话已多次说明。

### 2.3 i18n 覆盖

```
--- PASS: TestTranslationCoverage
```

本会话新增的所有 CJK 字面量均已登记，新文件已加入覆盖列表。

### 2.4 环境受限项（真机测试）

有 skip 的测试都**按设计**因环境变量缺失而跳过，不是失败：

| 测试 | 状态 | 原因 |
|---|---|---|
| `TestLiveEngines` | ✅ PASS | sqlite 子测试**真实运行**；pg/mysql/mssql/oracle/dm 因 `VIVASTUDIO_LIVE_*` 未设置而跳过 |
| `TestClickHouseLiveThroughThePlugin` | SKIP | 无 CH 实例 |
| `TestDMLive*`（部分） | SKIP | 无 DM 实例；`TestDMLiveKillSyntax`、`TestDMPartitionBrowseSQL` 为纯逻辑，**通过** |
| `TestLiveSQLiteEndToEnd` | ✅ PASS | SQLite 进程内，无需服务器 |
| `TestRenameTableLive` | ✅ PASS | 同上 |

**关键点**：`live_test.go` 与 `renametable_live_test.go` **没有 skip** 是正确设计——它们用 SQLite（进程内引擎），所以在本次回归中**真实执行并通过**。

### 2.5 框架副本（viva-local）

逐文件 SHA-256 与上游 `vivaui/viva@v0.6.5` 比对，**恰好 5 个文件不同**，与 `README.vivastudio.md` 记录一一对应：

| 文件 | 改动 | 已记录 |
|---|---|---|
| `components/textarea.go` | 私有 `paintLine` 导出为 `PaintLine` | ✅ |
| `ui/field.go` | `ui.Field` 透传 `PaintLine` | ✅ |
| `ui/table.go` | 新增 `TableRowTinter` + `TableSpec.HeaderTooltips` | ✅ |
| `ui/tooltip.go` | `paintTooltip` 守卫放行带 Hint 的 canvas hit | ✅ |
| `ui/effects.go` | 导出 `EffectState.Cancel()` | ✅ |

`TableRowTinter` 经核实**上游 v0.6.5 确实没有**（模块缓存内搜索 0 处），记录准确。

### 2.6 依赖完整性

```
go.mod: github.com/Ben-guanzhi/dbcore v0.20.0
replace: 仅 github.com/vivaui/viva => ./viva-local（框架本地副本，有意为之）
```

**dbcore 走已发布版本，无本地 replace**——这是本会话反复确认的关键约束。

---

## 3. dbcore

```
gofmt -l .     clean
go build ./... exit 0
go vet ./...   exit 0
go test ./...  29 个包全部 ok，0 SKIP
```

包清单（全部 `ok`）：根包、clickhouse、cmd/dbcore-bridge、contract、dberror、ddl、dm、drivertest、duckdb、fuzzy、keyset、masking、model、mongo、mssql、mysql、oracle、plugindriver、plugindriver/workbench、postgres、redis、schemadiff、sqlformat、sqlite、sqlrisk、sqltext、textio、trino、usability。

**发布状态**：`git describe --tags` = `v0.20.0`，HEAD 即该 tag（提交 `b0d456f Add the DuckDB driver`），工作树干净。

---

## 4. 文档一致性

- **BUILD.md**：本会话 21 项功能条目逐一存在（LSP 补全 4 块、VQB 画布、云端 AI、导出队列、校验/悬浮提示、JOIN 建议、AI 8 项能力）。
- **docs/dbeaver-ce-gap-analysis.md**：矩阵中 10 个本会话能力全部已更新。
- **docs/ai-products-comparison.md**（87 行）+ **docs/dbeaver-ai-comparison.md**（66 行）：7 款产品对比，全部一手来源。
- **viva-local/README.vivastudio.md**：5 处框架改动与实际文件逐一对应。

---

## 5. 已知的历史遗留（非本会话引入，不影响验收）

### 5.1 gofmt 对 18 个历史文件的警告

`gofmt -l` 列出 18 个文件，**全部不是本会话新增**。两类成因：

1. **行尾**：`core.autocrlf=true` 使部分文件以 CRLF 检出（如 `dbeaver_test.go` 全文 1356 个 CRLF），gofmt 期望 LF 而报全文件差异。
2. **CJK 对齐**：Go 新版本对含中文字符的 map 字面对齐规则变化（如 `i18n.go`），属格式风格漂移。

**本会话的 24 个新文件全部 gofmt 干净**，已在 §2.1 单独验证。

### 5.2 剪贴板测试

5 个测试依赖真实系统剪贴板，在本环境不稳定，回归时排除（本会话多轮已记录原因与修复尝试）。

---

## 6. 复现命令

```powershell
# vivastudio
cd D:\tools\db\vivastudio
$env:GOWORK='off'
gofmt -l .
go build ./...
go vet ./...
go test -skip 'TestCopyTableName|TestCopySelectedRowOnly|TestCopyResultAsClipboard|TestCopyResultAsKinds|TestSortThenCopyMatchesDisplayOrder' -count=1 ./...
go test -run TestTranslationCoverage -count=1 .

# dbcore
cd D:\tools\db\dbcore
$env:GOWORK='off'
gofmt -l .
go build ./...
go vet ./...
go test -count=1 ./...
```
