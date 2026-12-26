# VivaStudio 构建脚本

> **当前状态（2026-11-27）**：DBeaver CE 复刻计划的 **M0–M8 主体全部完成**，每项过四道验证（`go build` / `go vet` / `viva vet` / `go test`）。**12 个引擎**：SQLite（文件/内存）与 Redis（KV）内置于宿主，其余 10 个走进程插件（PostgreSQL / MySQL / MariaDB / SQL Server / Oracle / DM8 / MongoDB / ClickHouse / DuckDB / Trino）。能力覆盖：多结果集 tab、可执行表设计器、索引/外键/CHECK 与注释编辑、四格式导入、参数化查询、编辑器原地着色（经 `viva-local/` 框架扩展）、LSP 式补全/诊断/签名/折叠、查找替换/模板/错误定位/撤销重做/代码模式、数据传输/对比/结构迁移/全库 DDL/整库同步、ER 图 SVG+PNG 导出、VQB（画布 + 拖拽连线 + 多 JOIN + SQL 反向解析）、会话/锁/监控、事务隔离级别、运行中查询、枚举源码、分区级浏览、Redis 键浏览与命令控制台、三 provider AI 助手（consent/审计/重试/token/历史/对比）、i18n/主题/字体/快捷键/产品图标/插件目录。**仍明确未做**（详见 [`docs/dbeaver-ce-gap-analysis.md`](docs/dbeaver-ce-gap-analysis.md)）：Eclipse 式第三方运行时扩展点生态（架构不同，有意排除）；DM 图形化计划（服务器无语句级 EXPLAIN，真机确认不可行）。自有插件目录（等效市场）已落地。提交数与测试数以 `git log` 与 `go test` 为准。下方日志按时间顺序记录每一批功能。

VivaStudio 是"**核心只内置 SQLite 与 Redis，其余引擎一律走进程插件**"的轻量客户端（见 [`CLAUDE.md`](CLAUDE.md) §2）。发布包必须包含两个可执行文件：

- `vivastudio.exe` —— 主程序（内置 SQLite/Redis，Viva GPU 窗口，无 WebView）
- `vivastudio-sqlplugin.exe` —— 通用 SQL 插件（PostgreSQL / MySQL / MariaDB / SQL Server / Oracle / DM8 / MongoDB / ClickHouse / DuckDB / Trino）

主程序会在**自己所在目录**自动发现 `vivastudio-sqlplugin.exe`，所以两者必须放在一起；`VIVASTUDIO_PLUGIN_<大写引擎名>` 环境变量可覆盖。

## 功能一览（DBeaver CE 对齐的 P0 集）

- **SSH 隧道**：连接对话框勾选"SSH 隧道"，支持密码/私钥认证；隧道在主程序进程内，插件只看到本地转发端口。
- **行级增删**：数据页页脚"＋ 行 / － 行"；INSERT/DELETE 走写保护 guard 路径。
- **事务控制**：工具栏"自动提交/手动提交"切换（每连接独立）；手动模式第一条语句自动开事务，提交/回滚按钮随时可用；状态栏显示未提交事务。
- **控制台会话隔离（阶段 4）**：SQL 控制台默认 Multi 独立会话（每个控制台首次执行时惰性打开独立服务端会话，事务与执行互不阻塞、互不回滚对方工作）；工具栏「会话: Multi / Single」可切为共享主会话的 Single 模式（切换会持久化为默认模式，MySQL/Oracle/DM 系提示 DDL 隐式提交风险）；提交/回滚作用于当前控制台的有效会话；无法本地确认服务端事务状态的插件会话显示「事务状态: 未知」。
- **元数据树**：表分支下懒加载索引/外键/触发器分组，schema 分支下懒加载序列/过程与函数；触发器/过程/视图右键"查看源码"。
- **CSV 导入**：数据页页脚"导入 CSV"；列名匹配、缺表自动建（全 TEXT）、分块多行 INSERT、整个导入单事务原子完成。

## P1 高频体验项

- **SQL 语法高亮**：编辑器工具栏"高亮"开关打开 GPU 着色的只读 SQL 视图（关键字/字符串/数字/注释/变量分色，带行号、当前行高亮）；编辑仍在原 TextArea 中进行。词法器在 `highlight.go`，渲染走 Viva 的 `components.CodeEditor`（`sqleditor.go`）。
- **表设计器 MVP**：结构页"设计"按钮 → 编辑列名/类型/默认值、加列/删列、实时 DDL 预览（SQLite 走重建表提示、MySQL 走 MODIFY COLUMN、其余走 ALTER COLUMN）；只预览不执行（`designer.go` / `designer_ui.go`）。
- **导出扩展**：导出菜单新增 HTML / XML / Excel(XLSX)；"多表导出向导"可勾选多张表、选格式与目录，每张表写一个文件，导出在后台 effect 中完成（`exportfmt.go` / `multiexport.go`）。
- **图形化执行计划**：工具栏"计划"对第一条语句跑结构化 EXPLAIN（PG/MySQL 为 JSON、SQLite 为四列行集），解析为统一计划树并按缩进树渲染，保留原文可复制（`plan.go` / `plan_ui.go` / `db.go:explainStructured`）。
- **对象详情多 tab 化**：结构页拆为"属性 / 索引 / 外键 / 触发器 / DDL"子标签，避免长列表互相遮挡（`page.go:structurePane`）。

## P2 完善项

- **ER 图**：新"ER 图"页把目录表渲染成实体框、外键渲染成关系连线（GPU 画布绘制，支持缩放）；表列/外键在对象树展开时加载（`er.go` / `er_ui.go`）。
- **虚拟外键**：ER 图里"虚拟外键"按钮定义本地逻辑关联（不修改数据库），保存在配置目录 `virtual_fks.json`，与真实外键一同渲染（`virtualfk.go` / `virtualfk_ui.go`）。
- **库内全文搜索**：新"搜索"页跨表搜索文本，`LOWER(...) LIKE LOWER(?)` 参数化绑定防注入；命中按 表 / 列 / 值 列表展示（`search.go` / `search_ui.go`）。
- **元数据缓存**：每次连接成功后把目录快照写入配置目录 `catalog_cache.json`（按连接签名校验，变更即失效）；下次连接先用缓存秒开导航树，再后台刷新；"清缓存"按钮强制失效（`metacache.go`）。
- **项目/脚本管理**：新"脚本"页把 SQL 脚本作为 `scripts/*.sql` 文件管理（保存/另存/删除/列表），可一键送入 SQL 控制台执行（`scriptstore.go` / `scripts_ui.go`）。
- **结构对比**：新"对比"页把当前连接与任一已缓存连接做表级/列级差异比对（仅左/仅右/类型不同），结果稳定排序（`structdiff.go` / `diff_ui.go`）。
- **自有插件市场（插件目录）**：偏好设置 →「插件管理…」填目录 URL → 读取 JSON 目录 → 只列当前 OS/Arch 可运行且版本最新的构建（`catalogForPlatform`），已安装版本从下载文件名解析，目录版本更新时显示「有更新」→「下载并注册」走临时文件 + SHA-256 校验通过才改名安装（`plugindl.go`）→ 注册后引擎立即可用。无 URL 不联网、按平台过滤、校验后落名，三道安全约束不变。新增 2 个测试（平台过滤 / 版本解析）+ 文档 [`docs/plugin-market.md`](docs/plugin-market.md) 说明目录格式、构建与哈希、安全模型、与 Eclipse 市场的差异（有意排除）。
- **国际化**：工具栏语言按钮在 中文/English 间切换并持久化；标签页、结构子页与常用按钮提供英文文案，未翻译的文案回退原文（`i18n.go`）。**25 种语言（2026-11-27）**：zh/en 为完整词典，ja/ko/fr/de/es/it/pt/ru/zh-TW/nl/sv/pl/tr/ar/hi/th/vi/id/ms/cs/el/he/ro 共 23 种为**核心覆盖**（`i18n_languages.go`：40 个高频界面词在 23 语种各有译文，其余长尾回退英文）。语言下拉里部分覆盖的语言名带 `*` 标注——如实告知"核心已翻译、长尾回退英文"，不假装完整（`tr()` 优先核心表 → 完整英文 → 中文源，绝不空标签）。工具栏按钮改为在 25 种语言间循环。测试 `TestCoreTranslations` 钉住"每个核心词在 23 语种都有译文"的契约。

## 复刻计划实施（对齐 DBeaver CE，见 `docs/dbeaver-ce-gap-analysis.md`）

已完成（Phase 0 + 高频项）：

- **工程基础**：git 仓库 + `.gitignore` + GitHub Actions CI（build / vet / test / race / viva vet / 插件构建；五个剪贴板 flake 测试在 CI 中显式跳过）。
- **多结果集 tab**：脚本执行的每个结果集都保留（`db.go:runScriptViews`），结果区按 tab 切换（`app.go:selectResult` / `page.go`）；单结果集保持原样不出 tab。
- **表设计器可执行**：DDL 预览下方新增"执行 DDL"，两段式确认（`designer_ui.go`）；语句切分 `designerStatements`（剔除注释、分号切分尊重单引号字面量），经 `designApply` effect 在后台逐条执行，成功后刷新结构与目录，失败即停并报错。
- **多格式导入**：CSV 之外新增 XLSX / JSON / XML（`importfmt.go`：共享字符串、inlineStr、超 Z 列引用、JSON 对象数组/数组的数组/`{"rows":…}`、XML row/col 与命名列），按扩展名自动分发 `parseImportFile`；导入对话框与工具栏按钮改为"导入数据"。
- **参数化查询**：语句含 `:name` 参数时执行前弹参数对话框（记住上次值），值按文本**绑定**（`rewriteSQLParams` 改写为 `?` + 按语句顺序收集参数，经 `execOneArgs` 走 Execute/ExecuteIn），绝不拼接 SQL；`@var/$var/?` 与 PG 的 `::` 保持原样（`params.go` / `params_ui.go`）。

## 构建（Windows）

发布用一条命令：

```powershell
cd D:\tools\db\vivastudio
.\build-release.ps1              # 产出 dist\vivastudio-<版本>-windows-amd64.zip
.\build-release.ps1 -Installer   # 额外产出 NSIS 安装包（需要 makensis）
```

脚本先跑四道验证，再依次构建主程序、插件，打包，并**检查 zip 里两个 exe 齐备**——缺插件的包能构建成功，却连不上 SQLite 以外的任何引擎。分步命令是：

```powershell
# 0. 验证（与 CI 同一份跳过名单：五个剪贴板测试在无头环境不稳定，见下方「已知
#    环境性 flake」一段的逐个名单——这里的注释曾写“三个”而命令跳五个，2026-12-17 更正）
go build ./... ; go vet ./... ; go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .
go test -count=1 -skip "TestCopyTableName|TestCopySelectedRowOnly|TestCopyResultAsClipboard|TestCopyResultAsKinds|TestSortThenCopyMatchesDisplayOrder" ./...
```

`viva vet` 的离线备用路径：直接 `go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .` 需要联网拉独立 CLI；代理不可达时，可从模块缓存原地构建再用 `VIVA_VET_CHILD=1` 运行。关键点是用**与项目相同**的 Go 构建（本项目 go.mod 要求 1.27.3，缓存目录默认会降到 1.27.1，产出的 go/types 读不了 export v5）：

```powershell
$env:GOWORK = 'off'
$src = (go env GOPATH) + '\pkg\mod\github.com\vivaui\viva@v0.6.5\cmd\viva'
Push-Location $src
$env:GOTOOLCHAIN = 'go1.27.3'          # 与项目 go.mod 一致，别用缓存默认的 1.27.1
$bin = Join-Path $env:TEMP 'viva-1273.exe'
go build -o $bin .
Pop-Location
Remove-Item Env:GOTOOLCHAIN
$env:VIVA_VET_CHILD = '1'              # 阻止 vet 再用 go run ...@v0.6.5 联网重派生
& $bin vet .
Remove-Item Env:VIVA_VET_CHILD
```

# 1. 主程序（用 viva 构建，strip + 可复现）
go run github.com/vivaui/viva/cmd/viva@v0.6.5 build --target windows --arch amd64

# 2. 通用 SQL 插件（独立 module；GOWORK=off 避免工作区干扰）
$env:GOWORK = 'off'
Push-Location cmd\viva-sqlplugin
go build -o ..\..\build\vivastudio-sqlplugin.exe .
Pop-Location
Remove-Item Env:GOWORK

# 3. 打包：--file 把插件塞到主程序旁边，所以不必手工拼目录
go run github.com/vivaui/viva/cmd/viva@v0.6.5 package --target windows --arch amd64 `
  --format zip --no-sign -o dist --file build\vivastudio-sqlplugin.exe=vivastudio-sqlplugin.exe
```

实测产物大小（v0.6.5 / go1.27.3 / windows-amd64，strip）：主程序 **15.4 MiB**，插件 **33.7 MiB**，zip **19.8 MiB**（两者压缩后）。

> 插件用独立 `go.mod` 是为了把 MySQL/PostgreSQL/MSSQL/Oracle/DM 五个驱动的体积留在插件进程里，主程序保持轻量。插件进程按引擎共享、引用计数回收，只在真正连接非 SQLite 引擎时才启动。

### 版本从哪来

`viva.toml` 的 `version` 是**发布版本**（进包名与 `viva feed`）；二进制里另有 Go 自动嵌入的 `vcs.revision` / `vcs.time` / `vcs.modified`，是**提交版本**。两者不同源也不冲突，关于页与 crash.log 打的是后者（`buildinfo.go`）：一份崩溃报告若说不出自己来自哪个提交，就没法修。未提交改动构建出的二进制会显式标注「工作树有未提交改动」——它并不等于它所命名的那个提交。


## 连接非 SQLite 引擎

插件自动发现后，对话框里选 MySQL/PostgreSQL 等直接填主机端口即可；不需要设置环境变量。

显式指定插件（覆盖自动发现，例如换成自建的更强插件）：

```powershell
$env:VIVASTUDIO_PLUGIN_MYSQL = 'C:\path\to\plugin.exe[;arg;arg]'
# 重启 VivaStudio 生效
```

`VIVASTUDIO_PLUGIN_<TYPE>` 中 `<TYPE>` 大写（`VIVASTUDIO_PLUGIN_POSTGRESQL`）；值支持 `路径;参数;参数`，参数原样传给插件 argv。

### 插件上架前的 conformance 门禁（2026-12-01）

发布插件二进制、填目录条目 `sha256` **之前**，先跑 L2 发布门禁（流程详见 `docs/plugin-market.md`）：

```powershell
# 一次构建：cd plugin-runtime && go build -o publish-gate.exe ./cmd/plugin-publish-gate
cd ..\plugin-runtime
go build -o publish-gate.exe ./cmd/plugin-publish-gate
cd ..\vivastudio
.\..\plugin-runtime\publish-gate.exe -binary .\build\vivastudio-sqlplugin.exe -manifest .\manifest.json
if ($LASTEXITCODE -ne 0) { throw "plugin did not pass the v1 conformance gate" }
```

门禁按顺序校验 manifest 元数据、进程内协议套件、真实二进制 v1 线协议；**全绿才输出 SHA-256**。
哈希只证明字节一致，不证明行为合 v1——发布门禁与客户端安装门禁（`plugindl.go`）是两道独立防线，
不可用其一替代其二。

## 验证与历史日志

- 验证命令、剪贴板环境竞态说明与 live 布防细节：[`docs/verification.md`](docs/verification.md)
- 2026-12-15 起的逐批修复日志（逐字保留）：[`docs/build-log/README.md`](docs/build-log/README.md)

最新一批修复日志写在 `docs/build-log/` 新文件里；文档纪律见 `CLAUDE.md`。
