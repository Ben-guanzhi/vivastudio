# VivaStudio 架构

> 更新：2026-11-26。本文以**当前工作区源码为准**，与 `BUILD.md`（功能清单）与 `docs/dbeaver-ce-gap-analysis.md`（能力对照）互补。

---

## 1. 概览

VivaStudio 是一个用 Go + Viva（GPU 桌面 UI 框架）编写的通用数据库客户端，目标是对齐 DBeaver Community 的日常高频工作流。

| 维度 | 值 |
|---|---|
| 实现代码 | 130 个 `.go` 文件，约 33,600 行 |
| 测试代码 | 140 个 `_test.go`，约 19,000 行 |
| 测试函数 | 790+ |
| 数据库引擎 | 12（SQLite、PostgreSQL、MySQL/MariaDB、SQL Server、Oracle、达梦、Redis、MongoDB、ClickHouse、Trino、DuckDB） |
| 直接依赖 | `dbcore v0.20.0`（已发布内核）、`vivaui/viva v0.6.5`（本地副本 replace）、`golang.org/x/crypto` |

**设计约束（贯穿全部代码）**：

1. **UI 永不阻塞**：所有 I/O（查询、连接、元数据、导出、AI）都在 effect worker 上运行，窗口线程只做绘制。
2. **结果只供审阅，从不自动执行**：SQL 生成器、AI、迁移脚本一律写进编辑器/控制台由用户核对。
3. **凭据只进系统密钥库**：数据库密码、SSH、代理、AI API Key 均不落配置文件。
4. **写操作有守卫**：连接层只读标志 + 语句级危险检测 + 写确认。

---

## 2. 分层架构

```
┌──────────────────────────────────────────────────────────┐
│  VivaStudio 客户端（本仓库）                                │
│                                                            │
│  UI 层        page.go · layout.go · *_ui.go                │
│  模型层       app.go（单一 model，集中状态 + 事件）           │
│  功能内核     纯逻辑文件（可脱离 UI 测试）                    │
│  持久化       store.go · metacache.go · scriptstore.go      │
├──────────────────────────────────────────────────────────┤
│  Viva UI 框架（viva-local/，上游 v0.6.5 的本地副本）         │
│  ui/ · gfx/ · components/ · app/ · text/ · keymap/         │
├──────────────────────────────────────────────────────────┤
│  dbcore 内核（外部模块 v0.20.0）                            │
│  驱动接口 · 元数据 · SQL 文本 · 风险检测 · 插件协议            │
├──────────────────────────────────────────────────────────┤
│  cmd/viva-sqlplugin  ← 独立进程，每种引擎一份               │
│  dbcore/plugindriver + 12 个引擎包                          │
└──────────────────────────────────────────────────────────┘
```

### 2.1 为什么有插件子进程

DBeaver 用 JDBC 驱动 jar；VivaStudio 的等价物是把各引擎的 Go 驱动装进**一个独立可执行文件**：

- 驱动崩溃只杀掉子进程，不带走 UI；
- 新增引擎 = 重新编译插件二进制，客户端不改代码；
- 协议是 **14 个 `viva.*` 自定义方法**（`viva.routines`、`viva.partitions`、`viva.triggerdef`、`viva.servervars` …），用来读取标准驱动接口没暴露的元数据。

连接建立流程：`engines.go` 按引擎查插件路径 → `dbcore/plugindriver` 绑定 → `db.go` 把插件 Conn 包成 `dbConn`。没有插件时，SQLite/PostgreSQL/MySQL/DuckDB 走 `dbcore` 内置驱动直连。

### 2.2 本地框架副本

`viva-local/` 是 Viva 的检出副本，`go.mod` 用 `replace` 指过去。逐文件哈希比对上游 v0.6.5，**只有 22 个文件不同**（`check-viva-parity.ps1` 门禁强制，白名单只能由人类批准后增删），全部记录在 [`viva-local/README.vivastudio.md`](../viva-local/README.vivastudio.md)：

| 文件 | 改动动机 |
|---|---|
| `components/textarea.go` | 导出 `PaintLine`（原地语法着色）；新增 `EnterRouting`（恒多行，仅把 Return 交给应用） |
| `ui/field.go` | 透传 `PaintLine`；`OnKeyArea` 键钩子；`bindDone` 让 `Box.Changed` 对文本框生效 |
| `ui/frame.go` | `Box.EnterRouting(bool)` —— 补全弹窗的 Enter 选中（原 `SingleLine`，按 #646 评审重写） |
| `ui/table.go` | `TableRowTinter`（行标记）；`TableSpec.HeaderTooltips`（列头悬浮提示） |
| `ui/tooltip.go` | 放行带 Hint 的 canvas hit（表头不是 frame 元素） |
| `ui/effects.go` | 导出 `EffectState.Cancel()` |
| `ui/focus_bind.go` | 导出 `RequestFocus` |
| `ui/tree.go` | 行内容回调带行 `Box`；`paintOver` 在内容后重声明行 hit（对象树 hover/点击修复） |
| `gfx/canvas.go` + `app/`（`text_input`/`text_input_js`/`painter`/`driver`）+ `internal/platform/`（`contract`/`darwin`/`linux`/`windows`/`web`） | `EnterRouting` 标志贯穿 hit→快照→平台契约→painter→按键分发→各平台后端整条链（#646 评审要求保持多行、只路由 Return，故需全栈透传） |

每一处都是**叠加式**：不实现新接口的调用方行为完全不变。`EnterRouting` 亦如此——textarea 命中恒多行，不打开它的字段布局/粘贴/IME/无障碍完全不变。

---

## 3. 模型层：单一 `model`

`app.go` 定义 `type model struct`（约 5,500 行的文件里，它本身占了大半字段空间），是**唯一的可变状态容器**：连接表、目录缓存、编辑器会话、网格状态、对话框开关……

采用集中式模型的原因：Viva 是声明式立即模式 UI。每帧 `page(c)` 读取 model 并声明控件，事件回调修改 model 后 `requestRepaint()`。这与 React 的单向数据流同构——

```
用户事件 ──▶ model 修改 ──▶ requestRepaint ──▶ 下一帧从 model 读取 ──▶ 声明 UI
                │
                └─ 长任务 ──▶ ui.EffectKeyed（worker 线程）──▶ Take() 落回 model
```

### 3.1 Effect：异步的唯一通道

所有后台工作都是 `*ui.EffectState[Result, Key]`（`NewEffectKeyed`）。约定统一：

1. 模型持有一个 `xxxKey`（含 `gen` 计数）；
2. 动作函数只**更新 key** 并 `requestRepaint()`，不直接起 goroutine；
3. `page.go` 顶部在 key 有效时 `ui.Effect(c, m.xxx, m.xxxKey)`；
4. 下一帧用 `m.xxx.Take()` 收结果并落到 model。

`gen` 让"重复同样的请求"仍是一次新运行（比较整个 key）。`guardEffect` 把 worker 里的 panic 变成错误，而不是杀掉进程。

客户端共注册 **37 个 effect**，按域分布：连接与目录（connect / load / meta / cols / dbList / connDBs / testConn）、查询与事务（exec / browse / tx / plan / planCmp / runpanel）、结构与会话（struct_ / sessions / locks / monitor / partition / grants / search）、数据搬运（imp / multi / transfer / exportQueue）、AI 与插件（aiGen / plugCat / plugDl）。每个都遵循同一套 key + Take 约定。

---

## 4. 功能内核：可脱离 UI 测试的纯逻辑

架构上刻意保持的一种分工：**每个功能 = 纯逻辑文件（无 UI 依赖）+ 薄 UI 文件**。前者可直接 `go test`，后者只做声明。

| 功能 | 纯逻辑 | UI |
|---|---|---|
| SQL 补全 | `semanticcomplete.go`、`sqlscan.go`、`sqlsig.go`、`sqldiag.go`、`completehint.go`、`completemru.go` | `page.go` 的 `completePopup` |
| 语句切分/定位 | `complete.go` 的 `splitStatementsLocated`、`errloc.go` | — |
| 导出格式 | `exportfmt.go`、`exportlimit.go`、`exportcolumns.go` | `exporttasks_ui.go` |
| 导入格式 | `importfmt.go`（CSV/JSON/XML/Parquet-ish） | `transfer_ui.go` |
| 结构对比/迁移 | `structdiff.go`、`ddlgen.go` | `diff_ui.go` |
| ER 布局与导出 | `er.go`、`erforce.go`、`er_export.go`(SVG)、`erpng.go`(PNG) | `er_ui.go` |
| 虚拟外键 | `virtualfk.go`、`joinhint.go` | `virtualfk_ui.go` |
| AI | `ai.go`、`aiprovider.go`、`airetry.go`、`aihistory.go`、`aicontext.go`、`aifix.go`、`aicompare.go` | `ai_ui.go`、`aiprivacy_ui.go` |
| KV（Redis） | `db.go` 的 KV 接口封装 | `kv_ui.go` |
| 代理/SSH | `proxy.go`、`ssh.go` | 连接对话框 |

判断"是不是内核"的标准很朴素：**能否在没有窗口的情况下写测试**。这也是 790+ 测试函数里大部分不启动 UI 的原因。

---

## 5. 数据流：一次查询的生命周期

```
编辑器文本
   │  splitStatementsLocated()            按 ; 切分，保留字面量/注释里的分号
   ▼
语句序列 ──▶ run 按钮/Ctrl+Enter ──▶ execKey{conn, sql, explain, gen}
                                        │ ui.Effect → worker 线程
                                        ▼
                              db.go: execOne / runScriptViews
                              写守卫 → 事务模式 → 驱动 → 行数上限
                                        │
                                        ▼
                              resultView（纯文本快照，Value.String 一次转换）
                                        │ Take() 落回 model
                                        ▼
                              gridView：转置/过滤/列选择/表头排序 的统一视图
                                        │
                                        ▼
                              ui.Table + 懒加载 TableSource（只投影可见行）
```

关键点：

- **`gridView` 是单一事实来源**：网格绘制、单元格取值、复制、筛选都走同一个视图，所以"你选中的单元格就是你看到的那个"（曾经分叉过，已修复）。
- **`resultView` 是阻抗失配边界**：内核用 `dbcore.Value` 保留精确小数和 64 位整数，转成字符串只发生在窗口线程一次，不经 float。
- **行上限**：显示 5,000 行（`rowCap`）；导出有独立上限（默认 10 万）且**被截断时会明确说明**，不让文件假装完整。

---

## 6. 持久化

| 数据 | 位置 | 说明 |
|---|---|---|
| 连接配置 | `%APPDATA%` 下 `connections.json` | 主机/端口/用户/引擎/只读/代理/SSH；**无密码** |
| 密码 / SSH / 代理口令 / AI Key | **OS 凭据库**，键为 `<name>`、`<name>:ssh`、`<name>:proxy`、`ai-api-key` | 保存配置时同步写入 |
| 应用设置 | `settings.json` | 主题、密度、守卫级别、导出上限、AI 提供方与 URL、`AIConsent`（仅布尔） |
| 虚拟外键 | 每连接一份 JSON | 用户声明的逻辑关系，供 ER 图与 JOIN 建议 |
| SQL 脚本库 | `scriptstore.go` | 带时间戳的运行历史（可按操作/表/状态过滤） |
| 编辑器会话 | settings 内 | 控制台文本与活动页签，启动即恢复 |
| 目录缓存 | `metacache.go` | 磁盘缓存，支持多进程共享；`schema+table` 键 |

**凭据的一致性约束**：保存配置与写入密钥库是两个动作，因此密钥库失败**不回滚**配置，而是逐条警告——否则一次弹窗失败会让用户丢失整份配置。

---

## 7. 国际化

`i18n.go` 是一张 `源文本 → {语言 → 译文}` 的表，UI 里写 `tr("中文")`。

配套的守卫测试 `TestTranslationCoverage` 扫描**登记在册**的 UI 文件，发现任何未登记的 CJK 字面量即失败。新增带中文的文件必须同时加进覆盖列表——这让"漏翻译"从偶发问题变成构建期失败。

---

## 8. 测试策略

| 层次 | 做法 |
|---|---|
| 纯逻辑 | 直接单测（占多数，不启动 UI） |
| 模型行为 | `newTestModel(t)` + 调用动作方法，断言 model 状态 |
| 渲染/交互 | `open(t, m)` 起无窗驱动，`Paint()` 后检查 `Snapshot().Labels / Hits`，再 `Click/Type/Key` 走真实事件路径 |
| 真机（内核粘合） | SQLite 进程内，**始终运行**；PG/MySQL/MSSQL/Oracle/DM 由 `VIVASTUDIO_LIVE_*` 控制，未设置则跳过 |
| 剪贴板 | 5 个依赖真实系统剪贴板的测试在批量回归中排除（环境不稳定） |

渲染层测试的原则是**断言像素而非模型**：补全候选"在 option 列表里"不等于"画在画面上"（曾因 List 无高度导致空白弹窗，单测全绿但屏幕是空的）。

---

## 9. 已知边界与外部依赖

- **框架限制（已在本地副本解决）**：文本框的 `Changed`、多行 TextArea 的 Enter 拦截、canvas hit 的 tooltip、效果取消。
- **仍属上游缺口**：`text.Buffer` 字体只有 size 没有 family（编辑器字体族已走 `gfx.MonoFace` 路线）；ER 的 PNG 导出靠 `image` 重绘而非 GPU 读回。
- **环境依赖**：真机测试需要可用的数据库实例；WSL 端口转发对原生协议不可靠时，改在 WSL 容器内跑。
- **发布边界**：`dbcore` 是独立仓库与独立 tag，客户端只依赖已发布版本（`go.mod` 无本地 replace）。

---

## 10. 目录速查

```
vivastudio/
├── app.go                 集中式 model + 动作方法（最大文件）
├── page.go / layout.go    每帧声明的 UI；effect 声明与 Take 落地
├── db.go                  连接封装、KV 接口、元数据读取
├── engines.go             引擎表与插件参数
├── *_ui.go                各对话框/面板（薄层）
├── <feature>.go           功能的纯逻辑内核
├── store.go / metacache.go 配置、密钥库引用、目录缓存
├── i18n.go / i18n_extra.go  词条表 + 覆盖守卫
├── cmd/viva-sqlplugin/    驱动插件子进程（14 个 viva.* 方法）
├── viva-local/            Viva 框架本地副本（22 个文件有改动）
└── docs/                  BUILD、差距分析、AI 对比、回归报告、本文件
```
