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

## 验证

```powershell
go test ./...          # 含插件协议真子进程端到端、SQLite live、headless 全流程
go test -race ./...
go vet ./...
go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .
```

> 已知环境性 flake：`dbeaver_test.go` 的 `TestCopyTableName` / `TestCopySelectedRowOnly` /
> `TestCopyResultAsClipboard` 与 `copyas_test.go` 的 `TestCopyResultAsKinds`、以及 `dbeaver_test.go` 的 `TestSortThenCopyMatchesDisplayOrder` 直接读写
> 操作系统剪贴板，在部分 Windows 会话里会出现写后读竞态（读到上一次复制的内容，
> 甚至 `Access is denied`；偶发失败，单跑又通过）。这与项目的 UI/逻辑代码无关；重跑即可。
> 新增模块（P1/P2）的单测均独立通过。
>
> **2026-12-17 两组独立样本坐实了“偶发”**（同一命令、同一份代码、紧挨着跑）：
> 样本 A（3 轮）`FAIL TestCopySelectedRowOnly`(27.4s) → `ok 26.4s` → `FAIL` 同名(26.8s)；
> 样本 B（14 轮）8 红 6 绿，`TestCopyResultAsKinds` 与 `TestCopySelectedRowOnly` 各出现
> 多次，**有一轮同时红两个**。所以：这五个里的**任意一个**都可能单独或同时红，
> 报在这五个之内按竞态处理，**报在这五个之外才当真缺陷查**。完整判据与样本来源见
> `CLAUDE.md` 的 DoD 节（名单以 `ci.yml` 为权威源）。

- **偏好设置**：工具栏 ⚙ 打开"偏好设置"对话框（`prefs_ui.go`）：深色主题、启动时显示高亮视图、语言、每页行数、写防护档位、清目录缓存；所有项即改即存，无独立保存步骤。
- **会话管理**：新"会话"页（`sessions.go` / `sessions_ui.go`）列出当前连接的其他会话（MySQL `information_schema.processlist`、PG `pg_stat_activity`、MSSQL `sys.dm_exec_sessions`、Oracle `v$session`），支持两段确认结束会话（`KILL` / `pg_terminate_backend` / `ALTER SYSTEM KILL SESSION`）；SQLite 无会话模型、DM 未接入，显式提示原因。

- **数据传输**：数据页页脚"传输…"打开向导（`transfer_ui.go`）：当前浏览表 → 选目标连接 + 目标表名，后台 effect 完成（`db.go:readTableRows` 分页读源表最多 10000 行，`db.go:transferRows` 在目标库一个事务里建表(缺表全 TEXT)+按列名分块插入+失败整体回滚，与文件导入共用同一写入路径）；同连接内表复制也允许，建表后自动刷新目录。

- **数据对比**：对比页新增 结构/数据 双模式（`diff_ui.go` + `datadiff.go`）。数据模式把当前连接的表与另一活动连接的同名表按键列（主键；无主键退化整行）逐行比对，两侧各取前 5000 行：统计 仅左/仅右/变更/相同 + 差异表（键、差异类型、变更列、两侧行摘要）；公共列大小写不敏感匹配，NULL 与空串严格区分。

- **锁监视**：会话页新增 会话/锁 双视图（`locks.go` / `sessions_ui.go`）。锁视图按引擎读取锁与阻塞（PG `pg_locks`+`pg_stat_activity`、MySQL `information_schema.innodb_trx`、MSSQL `sys.dm_exec_requests` 仅等待/阻塞、Oracle `v$session` 仅阻塞），显示 等待/已授予 状态与等待计数；结束持锁会话复用会话 kill 语句（`KILL` / `pg_terminate_backend` / `ALTER SYSTEM KILL SESSION`），同样两段确认；SQLite/DM 显式提示不支持。

- **数据编辑增强**：修复 browse 网格的列感知缺陷（Viva Table 只报行点击，编辑/复制/过滤三个菜单项此前实际不可用）——新增列选择 popover（`pickColumnFor`/`chooseColumn`），单元格格动作先选列再分发。新增 批量编辑（选中多行 + 一列统一改值，逐行生成主键定位的 UPDATE，␀→NULL、数字列裸数字，后台 effect 顺序执行后刷新当前页）与 单元格全文查看器（长文本/BLOB 值的只读弹窗，带字符数与复制全文）。

- **MariaDB 引擎**：引擎列表/插件 argv/内核映射新增 `mariadb`（走内核 MySQL 线协议驱动，驱动本身显式支持 MariaDB），默认端口 3306（`portDefault` 先经宿主别名映射解析）。
- **引擎与插件管理**（偏好设置新增"引擎与插件"区）：列出全部引擎的插件注册状态，支持按引擎设置自定义插件路径并持久化（`settings.pluginPaths`）；优先级为 环境变量 > 设置 > 内置插件自动注册，保存后注册表即时重建。

- **Redis 键浏览器**：Redis 作为第二个内置引擎接入（宿主进程内直连 dbcore/redis，无需插件）。连接对话框支持 主机/端口/密码/DB 索引；新"键"页（`kv_ui.go`）：模式匹配 SCAN 分页（游标回退栈）、键列表（类型/TTL）、按类型渲染的值面板（string/list/set/zset/hash/stream，限界读取 256KiB/1000 条）、键管理（两段确认删除、重命名、TTL 设置，0=持久化）；导航树对 KV 连接提示使用键页。

- **Redis 元素级编辑**：在键页直接改写集合内部元素，走 dbcore 的元素级能力接口。string 整值可编辑（Identity=key，保留 TTL）；hash 字段改值/删除/新增；list 按索引覆盖；set 成员增删（AppendRow/DeleteElement）；zset 成员改分数/增删（SetElement=ZADD）；stream 追加条目（name=value 逗号分隔解析，AppendRow）。删除统一两段确认，操作后值面板自动重读显示变更。不支持的驱动明确报错。

- **Redis 命令控制台**：键页底部的原始命令终端。命令行按引号感知切分（`SET name "ann lee"` → 3 个参数），经内核 `ExecCommand` 下发，逐条保留命令与服务器回复（成功绿色 / 失败红色），可清空历史。非 KV 连接明确拒绝。

- **对象类型覆盖**：导航树补齐内核已有但未展示的对象类型——**检查约束**（表级，含表达式）、**分区**（表级，含边界）、**枚举类型**（schema 级，含标签列表，PostgreSQL 独有能力）；表与列的**引擎注释**（COMMENT ON）现在随对象名展示。同时修复一个真实缺陷：表的惰性加载只回填了列，索引/外键/触发器组在真实运行时永远是空的——现在一次取回全部对象类型。此外 tree.go 的 51 处界面文案纳入 tr() 翻译体系。

- **全库 DDL 生成**：对比页「生成全库 DDL」按钮 → 后台遍历当前连接的所有表，经内核 `CreateTableSQL` 逐表取 CREATE 语句，组装成带对象头注释的整库脚本并送入新控制台；引擎无法描述的表以注释说明原因，不留静默缺口（`ddlgen.go` / `diff_ui.go`）。

- **结构迁移脚本**：对比页「生成迁移脚本」按钮 → 把结构对比结果翻成 ALTER 语句（列的新增/删除/改类型、表的新增/删除），弹窗预览并可送入控制台；MySQL 用 `MODIFY COLUMN`，其余用 `ALTER COLUMN … TYPE`，SQLite 改为「需重建表」的注释；脚本头部写明迁移方向，避免对错库执行。

- **编辑器查找/替换**：编辑器上方可开一条查找条（Ctrl+F），支持查找、替换、全部替换、忽略大小写、上一个/下一个；匹配按 **rune 索引**计算，不会切坏多字节字符；替换是字面量（无正则/分组语义），且落在编辑器自己的撤销历史里。模型通过 `ui.Field.Bind` 持有 `text.Editor` 句柄，因此光标与选区是真实位置（DBeaver 的 Ctrl+F 同款）。

- **SQL 模板**：工具栏「模板」按钮（Ctrl+Shift+T）打开模板库，内置 SELECT / INSERT / UPDATE / DELETE / CREATE TABLE / ALTER TABLE / JOIN / COUNT / UNION 九条片段；选中后按占位符（`{{columns}}` 等）逐项填写，展开到光标处；未填写的占位符保留在 `{{}}` 中可见（`editor_tools.go` / `findbar_ui.go`）。

- **编辑器错误定位**：语句失败后，错误条显示出错位置（第 N 行 + 引擎点名的片段），点「定位」把光标跳到该处并选中出错片段。实现上新增带位置的语句切分（`splitStatementsLocated`，与 `splitStatements` 同一套引号/注释规则，二者永不分歧），并解析引擎的行号（`at line 3` / `Line 3:` / `第 3 行`）与出错片段（`near 'x'` / `no such column: "x"` / `no such table: users`）；无法确定位置时**不显示位置**，绝不指错地方（`errloc.go`）。

- **编辑器撤销/重做**：工具栏 ↶ / ↷ 按钮 + Ctrl+Z / Ctrl+Y。撤销历史住在绑定的 `text.Editor` 里，撤销会一并还原**光标与选区**。关键区分：**程序改文不可撤销**（载入控制台、历史条目、生成脚本会清空历史栈），**用户改文可撤销**（格式化 SQL 保留在历史里，可 Ctrl+Z 回退）。控制台模型与编辑器文本始终同步（`editor_undo.go`）。

- **ER 图导出 SVG**：ER 页工具栏「导出 SVG」→ 选择目标文件后写出。导出的是**矢量**文件而非位图：GPU 画布没有像素回读接口（`gfx.Canvas` 无导出 API），而 ER 图本身是结构化数据（实体框 + 外键边），直接渲染成 SVG 即可——任意缩放不糊、文本可选中、浏览器与矢量编辑器都能打开。图形与屏幕上的一致（同一套布局），含标题、实体框、列清单、主键标记与关系连线（`er_export.go`）。
- **索引/外键编辑器**：结构页「索引」「外键」子标签可新建与删除。填写名称、列、唯一性（索引）或本地列→目标表/目标列、ON DELETE/ON UPDATE（外键），对话框实时显示**将要执行的语句**，确认后发往服务器并在成功后刷新结构。DDL 按引擎方言生成（MySQL/SQLite 的 `DROP INDEX` 与 `DROP FOREIGN KEY`、标准 SQL 的 `DROP INDEX schema.name` 与 `DROP CONSTRAINT`）；列数不匹配、缺名称/目标表等一律拒绝，绝不发出半截语句；删除主键索引与删除外键均需两段确认（`indexfk.go` / `indexfk_ui.go`）。

- **事务隔离级别**：连接对话框新增「隔离级别」（默认 / READ UNCOMMITTED / READ COMMITTED / REPEATABLE READ / SERIALIZABLE），随连接持久化。连接建立时按引擎方言下发会话语句（MySQL `SET SESSION TRANSACTION ISOLATION LEVEL`、PostgreSQL `SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL`、SQL Server / Oracle `SET TRANSACTION ISOLATION LEVEL`），手动事务的 BEGIN 也带上该级别（内核 `TxMode`）。SQLite 无此语句（隔离由加锁模式决定），界面明确说明而非静默忽略；语句失败只记日志、不阻断连接（`isolation.go`）。

- **数据库监控视图**：「会话」页新增第三个视图「监控」，读取引擎自己的服务器变量（内核 `ServerVariablesReader`：MySQL `SHOW VARIABLES` / PostgreSQL `pg_settings` / MSSQL `sys.configurations`，插件新增 `viva.servervars` 通道）。上方是按引擎挑选的关键指标卡（连接数、运行中查询、缓存命中、慢查询、事务数、数据库大小…），下方是全部变量列表（可按名称/值/说明过滤）。**引擎没报的指标显示为「—」而不是 0**——不把「没有」说成「零」；无此能力的引擎（如 SQLite）明确说明原因（`monitor.go` / `monitor_ui.go`）。

- **对象注释编辑**：结构页「属性」子标签下方列出表注释与各列注释，各自带「编辑」。对话框显示将要执行的语句（PostgreSQL / Oracle / DM8 的 `COMMENT ON TABLE|COLUMN`，SQL Server 的 `sp_addextendedproperty` / `sp_dropextendedproperty`），可「清除注释」。**MySQL 与 SQLite 明确说明限制**：MySQL 的注释在表/列定义里，需重写定义（归表设计器），SQLite 无此概念——不发出会失败的语句（`comment.go` / `comment_ui.go`）。

- **运行中查询面板**：编辑器上方常驻一条运行状态——**正在执行的语句、所在连接、已用时**，并带「停止」按钮。一条跑一分钟的查询不再只是转圈的菊花：它说明自己是谁、跑了多久、按哪个能停。点「停止」后面板改显「正在取消」——服务器可能还要一会儿才应答，假装它已经停了是撒谎（`runpanel_ui.go`）。

- **CHECK 约束编辑器**：结构页新增「约束」子标签，列出表的 CHECK 约束并可新建/删除（两段确认）。对话框实时显示将要执行的语句（`ALTER TABLE … ADD CONSTRAINT … CHECK (…)`），删除按引擎方言（MySQL 用 `DROP CHECK`，其余 `DROP CONSTRAINT`）。**SQLite 明确说明限制**——它的 CHECK 子句写在表定义里、没有约束目录，增删需重建表（归表设计器），不发出会失败的语句（`checkfk.go` / `checkfk_ui.go`）。

- **SQL 编辑器代码模式**：编辑器进入内核的代码模式——**回车保持上一行缩进、括号自动配对**；快捷键 **Tab 缩进 / Shift+Tab 反缩进 / Ctrl+/ 切换行注释 / Alt+↑/↓ 上下移动行**，工具栏也有「缩进」「注释」两个按钮。行为由内核的 `text.CodeOptions` 与 `CodeEditorCommand` 提供，与平台上的其它代码编辑器一致（`sqlcode.go`）。

- **导出不再静默丢数据**：修复一个真实缺陷——多表导出此前用 `browseRows(...,1,5000,...)` 只读第一页，**每张表超过 5000 行的部分被静默丢弃**，文件变短是唯一线索（`rowCap` 的注释当时声称"导出走流式不受此限"，但导出路径根本没绕过它）。现在导出读自己的上限（默认 10 万行，偏好设置「导出行数上限」可在 1 万～100 万间调整），走分页完整读取；达到上限时**点名是哪几张表**并给出警告 toast。单结果导出仍来自网格（受显示上限约束），因此如实告知：「网格只显示前 5000 行，导出将只包含这些行；要完整导出整张表，用多表导出向导」（`exportlimit.go`）。

- **结果网格惰性读取（虚拟滚动）**：框架的 `TableSource` 本就只取屏幕上的行，但宿主在**每一帧**把全部结果投影成新的字符串切片（`visibleRows`），排序时还整体复制一遍——5000 行的结果每帧要为 30 行付出 5000 行的代价。现在网格与所有读取方共用一个**视图对象**（转置 / 列显隐 / 过滤 / 表头排序），绘制按格取数、读取经同一套规则：读一屏的成本与结果大小无关（实测 100 行与 5000 行同为 ~170ns，此前 5000 行的整表投影约 3.6ms/帧）；转置视图同样改为按列读取（100 行与 5000 行同为 709ns，此前整表物化约 0.95ms/帧）。**顺带修掉一个正确性缺陷**：排序或过滤后，网格显示的是视图位置，而"复制单元格 / 单元格全文 / 用此值过滤"却用视图行号直接索引未排序的源数据——选中的是 A 行、读出的是 B 行的内容；隐藏列后列名同样错位。现在选择的格就是显示的格（`gridsource.go`）。

- **大结果不再被内核截断**：内核的 `Execute` 会一次性物化结果并在 10000 行处截断（`DriverMaxRows`），实测一次 12000 行的查询**只回来 10000 行**且 `Truncated=true`——界面看不出少了数据。内核其实早就有真正的增量流式（`QueryStream` 逐行走游标、按批交付），本客户端也写好了 `streamQuery`，但**它没有任何调用点**。现在编辑器的只读路径接上了流式：逐行读取、分批累积，不再撞物化上限（实测 12000 行完整返回），行的上限改为导出的那个可配置值（默认 10 万行），触顶时如实标注。写语句、带参语句、手动事务仍走普通路径（`db.go` / `streaming_test.go`）。

- **插件进程实现 wire 流式方法**：插件端（`cmd/viva-sqlplugin`）新增 `connQueryStream` 处理：用内核 `QueryStream` 逐行走游标，每批作为一个 wire 帧发出（`StreamFrame`），终止帧带聚合计数（`Done=true`），宿主按 id 收帧并组装——插件查询同样不再受 10000 行物化上限约束。**向后兼容**：旧插件不认识流式方法时，内核的 fallback 会重试另一拼写；若两个拼写都不认识（更老的插件），宿主在**一个批次都还没发出时**安全回退到普通 `Execute`（发过批次后绝不回退，否则行会重复）——实测新旧插件都能读（`plugin_test.go` 的端到端与旧插件回退测试）。

- **SQL 编辑器原地着色**（编辑时实时高亮）：关键字、字符串、数字、注释、变量各用自己的颜色，光标与选区仍由框架绘制在其上。工具栏「着色」开关控制，原只读高亮视图保留为对照用的「高亮视图」。**这需要框架的一处扩展**：Viva 的 `components.TextareaSnapshot` 有私有的 `paintLine`（逐行自绘）钩子，但未导出、`ui` 层也未透出。仓库内新增 `viva-local/`（框架 v0.6.5 的本地副本，812 文件）并以 `go.mod` 的 `replace` 指向它，只做两处改动：导出 `PaintLine`、给 `ui.Field` 加同名字段。框架本就有 run 级绘制（`gfx.Canvas.LabelRuns`），缺的只是这个入口（`sqlruns.go`、`viva-local/README.vivastudio.md`）。

- **DM8 能力接线（真实服务器逐项验证）**：在 WSL 里启动 DM8 容器（20241022），逐条探测哪些 SQL 真能跑——**推翻了两个错误假设**：① DM 的会话视图不是 Oracle 的 `v$session`（报 -2106 无效视图），而是 `v$sessions`（复数）；② kill 不是 `ALTER SYSTEM KILL SESSION`（DM 报语法错），而是 `CALL SP_CLOSE_SESSION(id)`。真实证据下接了八项：会话列表/kill（`sessions.go`）、锁监视 `v$lock`（`locks.go`）、CHECK（`ALL_CONSTRAINTS`，实测返回 `CK_AGE / AGE > 0`）、分区目录与分区数据读取（`SELECT ... FROM t PARTITION (p)`，实测返回该分区行；DM 拒绝带引号的分区名，界面用裸名且校验为安全标识符）、监控（插件直读 `v$sysstat` 的 NAME/STAT_VAL 与 `v$parameter` 的 VALUE/DEFAULT_VALUE/DESCRIPTION，指标卡用真机确认的变量名）、隔离级别（`SET TRANSACTION ISOLATION LEVEL` 被服务器接受）。DM 内核驱动没有 ExtraMetadataReader，CHECK/分区由插件进程直读目录映射（`cmd/viva-sqlplugin/main.go`）。`dm_live_test.go` 的 8 个 live 测试在真机上全过。能力矩阵中 DM8 从"几乎全空"变成**全能力**（内核无 ServerVariablesReader 的部分由插件直读目录补上）。

- **MongoDB 引擎（内核驱动 + 插件承载）**：新增 `dbcore/mongo` 驱动——MongoDB 没有 SQL，按 DBeaver 的做法把**集合当表、文档字段当列**（列由抽样文档推断，未展开的字段会晚出现，这点在驱动里写明）；分页/排序/过滤/游标走内核的 `TableRowsRequest`（**无法表达的过滤条件被拒绝而非丢弃**——丢弃会返回调用方没要的行）；外键返回 `ErrNotSupported`（MongoDB 没有这个概念）；SQL 控制台走一个**小而明确的命令层**（`list` / `count` / `find` / `insert`，可写 `库.集合`），其余一律拒绝而不是假装 SQL 能跑。宿主侧：引擎表新增 MongoDB、插件进程承载该引擎、`KindMongo` 是内核常量，宿主现依赖 dbcore v0.20.0。**真机验证**：12 个驱动测试（7 纯逻辑 + 5 真机：目录、分页、过滤、命令层、插入）与 1 个宿主端到端测试（宿主 → 插件进程 → 真机目录）全部通过。驱动已随 dbcore v0.19.0 发布；宿主与插件均依赖发布版 v0.20.0，无本地 `replace`。

- **本地 AI 助手**：工具栏「AI」对话框——输入自然语言问题，附**已加载目录的 schema 上下文**（表名+列名，60 表上限，未展开列如实标注），发给用户自己的 ollama（默认 `http://127.0.0.1:11434`，模型列表从 `/api/tags` 拉取可下拉选，默认 qwen2.5:0.5b — 真机下载验证）。模型回答经清洗（剥 markdown fence 与解释文字：找 SQL 关键字词边界起始 + 首个分号；**纯解释性回答不进编辑器**），只送到编辑器/新控制台供核对，**不自动执行**。服务/模型可配；无 key、无云端、连接凭据不出本机（`ai.go`、`ai_ui.go`）。

- **DuckDB 引擎**（第 12 个）：嵌入式列存数据库（像 SQLite 是文件不是服务器，空路径 = 内存库），但与 ClickHouse 不同它是**完整关系引擎**：真主键、真外键、真 ART 索引，驱动如实报告而非拒绝。**CGO 是部署成本**（C++ 库绑定，插件二进制带 C toolchain 构建，主程序不受影响）。**真机发现**：`information_schema.constraint_column_usage` 在 DuckDB 上把 `table_name` 报成**子表**，join 出来的外键自引用——改用 DuckDB 专有的 `duckdb_constraints()`，它直接给出 `constraint_column_names` / `referenced_table` / `referenced_column_names` 两端（`duckdb_test.go` 钉住列表文本解析）。插件协议没有 File 字段——宿主把它塞进 Options、插件提回 `ConnSpec.File`（SQLite/DuckDB 的地址就是文件）。真机验证：建 parent/child 两表、主键+外键+二级索引，目录/分页/计数/过滤/CREATE 全部一致，内存库可建表查询。

- **Trino 引擎**（第 11 个）：Trino 不是数据库，是**在多个 catalog 之上的分布式 SQL 引擎**，这个形状决定了驱动怎么回答每个问题：内核的「schema」在这里是 **catalog**（扁平化所有 catalog 的 schema 会丢掉归属，客户端再也无法定位表）；`ListTables` 接受 `catalog` 或 `catalog.schema`，前者跨 schema 并把每张表的 schema 保留在 `TableInfo.Schema`；**索引与外键一律 `ErrNotSupported`**（Trino 不建模它们，空列表会被读成"这表没有"）；列类型原样报告（`bigint`、`array(varchar)`）。**真机发现两个 DSN 缺陷**：① scheme 写成 `trino://` —— 客户端把它当**传输协议**拼 `scheme://host/v1/statement`，全部查询报 `unsupported protocol scheme`；② catalog/schema 走了 URL **path** —— 客户端在 base URL 后追加 `/v1/statement`，于是变成 `/tpch.tiny/v1/statement`，服务器只回一个无解释的 404。修正为 `http(s)://` + `?catalog=&schema=`。真机 Trino 476 验证：catalog/表/列/分页/计数全通过。

- **ClickHouse 引擎**（第 10 个）：走 clickhouse-go 原生协议（不用 PG 兼容端口——它拒掉客户端需要的大半目录查询）。OLAP 与 OLTP 的差异不当装饰品：**无外键**（`ErrNotSupported`，空列表会被读成"这表没有外键"）、**无强制主键**，所谓"索引"是跳数索引。诚实映射：**排序键报告为主索引**（它决定范围扫描效率，与 OLTP 的 B-tree 键作用一致），声明的 skip index 作为次级结构列出；列类型**原样报告**（`Nullable(Int64)`、`LowCardinality(String)`——包装就是语义），可空性从包装读出。**一个真实缺陷被真机测试抓住**：`Execute` 原本"先 Query 失败再 Exec"，而 ClickHouse 驱动对 DDL 走 Query 会返回空结果集且不报错——DROP 静默不执行、CREATE 报"表已存在"。改为**按语句类型分流**（`looksLikeCommand`），永不从失败推断意图。真机 24.8 验证：带排序键与 `set()` skip index 的 MergeTree 表，目录/分页/计数/过滤全部一致，CREATE 可从目录渲染。

- **BLOB 图片查看**：单元格查看器在 BLOB 是 PNG/JPEG 时多一个「图片」视图——标准库解码后转成框架 `gfx.Bitmap` 要求的预乘 BGRA，`ui.Image` 控件直接渲染。**这是对旧文档的修正**：原先写「BLOB 图片受阻（画布无像素回读）」是把两件事搞混了——像素回读限制只影响**ER 图导出 PNG**（那要从画布取回像素），而**显示**一张已存好的图片用现成的位图控件即可，无需框架改动。解码严格按 magic bytes 识别，非图片 BLOB 保持十六进制/文本视图（`blobimage.go`、`blobimage_test.go`）。

- **包 / 作业 / 同义词**（矩阵 #16 的最后缺口）：内核新增三个**独立**能力接口——`PackageReader`（`Packages`/`PackageDefinition`）、`JobReader`（`Jobs`）、`SynonymReader`（`Synonyms`），不塞进 `ExtraMetadataReader`：这些对象只有 Oracle 系有，共用接口会逼每个驱动交代自己没有的概念。**Oracle** 三者全实现（作业读 `ALL_SCHEDULER_JOBS`，10g 起也含经典 DBMS_JOB）；**DM8** 实现包与同义词，**作业刻意不实现**——真机 20241022 实例对 `DBA_JOBS`/`ALL_JOBS`/`USER_JOBS` 与三个 scheduler 视图一律报「无效的表或视图」，`ALL_OBJECTS` 也无 JOB 类型，**跑不了的配方比没有配方更糟**（live 测试把这个结论钉住，防止有人再加回去）。导航器新增「包/作业/同义词」三组；包行显示 `[规范+主体]` 与编译状态，作业行显示类型与下次运行，同义词行显示 `名 → 目标`；包右键「查看源码」把规范与主体各自渲染成 CREATE，**缺哪半只给哪半**（不凭空补另一侧）。真机验证：DM8 建包后两半齐全、源码两条 CREATE、同义词解析到目标表与对象类型。

- **插件目录与自动下载**（矩阵 #2 的「缺自动下载」）：偏好设置「引擎与插件」→「插件管理…」。插件目录是一个 JSON，按 engine/version/os/arch 声明下载地址与**必填的 SHA-256**；本平台没有构建就不提供（绝不拿别的平台的二进制凑数）。**安全契约**：下载先写临时文件、校验 SHA-256 通过才改名到最终名——截断或被篡改的文件永远不会以可注册的名字落盘；校验失败连临时文件一并删除。装好后立即写入 `PluginPaths`、`plugins.loadWith` 热加载，引擎当即可用。目录 URL 留空则完全不发网络请求（桌面客户端不该自己往外打电话）。测试：9 个，含哈希不匹配必须拒绝且无残留、404 拒绝、语义化版本比较（`plugincatalog.go`、`plugindl.go`、`plugincatalog_test.go`）。

- **导出任务队列**：导出从"在窗口线程同步写文件"改为**入队后台执行**——十万行序列化足以冻结界面，而冻结的窗口无法取消。队列一次跑一个任务（第二个导出会抢同样的磁盘与内存），面板显示排队/导出中/完成/失败/已取消，可单个或全部取消；**取消或失败不留半成品**（先写 `.partial` 再改名，失败删临时文件）。任务在入队时**捕获当时的结果视图**，之后网格里再跑别的查询不会改变这个文件的内容。顺带修了一个真实缺陷：无选中行时「复制」原本**什么都不写**，剪贴板保留旧内容，用户会以为复制成功——现在复制整个网格（含表头）。测试还抓到一个 panic：`stop()` 与 worker 双重关闭同一 channel（`exportqueue.go`、`exportqueue_test.go`、`exporttasks_ui.go`）。

- **整库同步真机复核（PG → MySQL，2026-11-27）**：用 WSL Docker 的真实 PostgreSQL 16 与 MySQL 8.4 做跨引擎复核（`syncdb_cross_live_test.go`，由 `VIVASTUDIO_LIVE_PG`/`VIVASTUDIO_LIVE_MYSQL` 门控）。**查出并修复一个真客户端缺陷**：`createTableDDL` 接受 dialect 却总用双引号引用标识符，同步的 SELECT/INSERT 也硬编码 `QuoteDoubleIdent`——MySQL 把双引号当字符串字面量，目标建表直接语法错误，SQLite-only 测试永远发现不了。现在所有同步标识符按方言引用（MySQL/MariaDB 用反引号，其余用 ANSI 双引号），并新增纯逻辑测试锁定反引号输出。**同时暴露一个内核阻塞项（如实记录、未绕过）**：dbcore v0.20.0 的 `plugindriver.Conn.ExecuteIn` 把绑定值编码成 CellPayload 却没放进 `ConnQueryParams`（该结构体根本没有 Args 字段），插件 `connQuery` handler 调 `sqlD.Execute(ctx, p.SQL)` 不带参数——**所有走进程插件的连接都会静默丢弃参数绑定**。表现是跨引擎同步的带 `?` INSERT prepare 失败（建表、类型保真、目录、分页、读回全部通过后才走到这里）。修复在内核（加 `ConnQueryParams.Args` + 插件端解码），客户端若改用 SQL 字面量拼接会违反「永不拼接」铁律，故不绕过；跨引擎 live 测试保留失败状态作为已知缺陷的活文档。**整库同步跨引擎（PG/MySQL）端到端仍未通过**，此项从"待复核"更新为"已定位到内核缺陷、待 dbcore 修复发版"。

- **执行计划图形化补全（MSSQL/Oracle）与 DM 真机核查（2026-11-27）**：
  - **MSSQL**：`SHOWPLAN_XML` 解析为统一计划树（`planxml.go`），5 个测试。
  - **Oracle**：真实 23ai/26ai（`system`/`FREEPDB1`）上验证 `DBMS_XPLAN.DISPLAY` 文本表格结构并解析成树（`planoracle.go`），4 个纯逻辑测试用逐字抓取的真实计划作夹具，`oracle_plan_live_test.go` 真机端到端通过。
  - **DM 真机核查（结论：服务器侧不可行，如实保留）**：dm8 20241022 上实测 `EXPLAIN PLAN FOR` → Error -2007 语法错、`EXPLAIN <stmt>` → Error 9005 非查询SQL语句；`V$SQL_PLAN` 是「一条 SQL 一行」的摘要（HASH_VALUE/SQLSTR/RT_METHOD…）而非逐算子树，虽有 `PLAN_TABLE`/`DBMS_XPLAN` 视图但无服务端写入配方——内核 `ExplainQuery` 的 DM 说明正确，`TestDMPlanIsNotStructuredIsDocumented` 钉住该限制。
  - 顺带：跨引擎 live 测试改为标记文件 opt-in（armed 真跑 PASS / 未 armed SKIP 均验证）、第 5 个剪贴板 flake 加入跳过名单、修 plugin 测试的 vet 警告。

- **VQB SQL 反向解析**：查询构建器对话框新增「从编辑器载入」——把编辑器里已有的 SELECT 解析回表、列、多 JOIN、WHERE 与 ORDER BY，闭环"看 SQL → 画布编辑 → 再生成 SQL"。解析器**刻意收窄**：只接受构建器自己能表达的形状（简单列名/限定名、JOIN...ON、WHERE、ORDER BY），遇子查询、聚合/函数、表达式、`UNION`、`GROUP BY` 等**明确拒绝并说明原因**，绝不静默丢弃子句——显示一个语义已变的查询比说"无法解析"更糟。引号内带点的限定名与 `<>`/`>=` 等复合操作符按词法正确还原。载入失败时**保留原构建器状态**（不清空用户正在做的查询）。8 个测试含往返一致性、拒绝清单、失败不改状态（`vqbparse.go`、`vqbparse_test.go`）。至此 VQB 的全部既定缺口（画布、拖拽连线、多 JOIN、反向解析）已补齐。
- **VQB 多 JOIN 表**：查询构建器从"一主一关联"扩展为**任意多张 JOIN 表**。表单每个 JOIN 一行（表 Select + 条件输入 + 自动建议 + 删除），可「+ 添加 JOIN」；画布按所有表排布方框；SQL 生成按序输出每个 `JOIN ... ON ...`，**任一 JOIN 缺条件即整体拒绝**（绝不悄悄产出交叉连接）。实现用兼容式扩展：`vqbState.Joins []vqbJoin` 存全部，首元素镜像到遗留的 `JoinTable/JoinOn`，旧状态与旧测试不用改；重复表与主表自联被拒。5 个测试覆盖多 JOIN SQL、镜像、缺条件拒绝、增删、画布多表排布（`vqbmulti_test.go`）。仍未做：SQL 反向解析。
- **VQB 画布拖拽连线**：画布的主表框声明为 DragSource、关联表框为 DropTarget——**从主表拖到关联表即按外键推导 JOIN 条件并填入表单**（`vqbDragConnect` 复用「自动建议」的同一套双向外键推导，复合键生成 AND 对，没有可用外键时明确说"请手写 JOIN 条件"而不是留一个空 JOIN）。画布只有一主一关联两个框，所以 drop 不需要解码身份，直接读表单状态。4 个测试覆盖条件推导、应用、无关系拒绝与复合键（`vqbdrag.go`、`vqbdrag_test.go`、`vqbcanvas_ui.go`）。仍未做：多 JOIN 表、SQL 反向解析。
- **整库同步（结构 + 数据）**：连接右键「同步到其他连接…」——勾选表（视图/同义词排除，它们没有自己的行），目标缺表时**按源列的真实类型建表**（复用表设计器的 `createTableDDL`，被拒时回退到通用类型并如实标注），再分页复制；**已有主键的行跳过**，所以重复执行会收敛而不是翻倍。三道拒绝：目标未连接 / 目标只读 / 源目标同一连接；整库写入需**两段确认**。无主键的表若目标已有数据则**明确拒绝并说明原因**，不静默二次灌入。执行在后台 effect 上（窗口不冻结、可中止），完成后若目标是当前连接则重载目录。**铁律二的修正**：本路径不用文件导入那套「把值拼成 SQL 字面量」的写法，改为**位置占位符 + `execOneArgs` 绑定**，BLOB 绑原始字节而非网格里「<blob N bytes>」这段文字；真机测试用 `O''Brien); DROP TABLE payload; --`、多行值、中文与 emoji、`?`/`%s` 等值验证**逐字节原样落地且不被执行**，NULL 仍是 NULL、整数列仍可做算术。12 个纯逻辑测试 + 9 个双 SQLite 真机测试 + 8 个向导判定测试（`syncdb.go`、`syncdb_ui.go`、`syncdb_test.go`、`syncdb_live_test.go`、`syncdb_ui_test.go`）。跨引擎真机复核（PG→MySQL，`syncdb_cross_live_test.go`）**端到端通过**，见上一条「整库同步真机复核」日志。
- **编辑器独立字体族**：偏好设置可选 SQL 编辑器的等宽字体（系统默认/经典终端/Cascadia/JetBrains Mono/Consolas/Source Code Pro/DejaVu/Menlo），通过框架已有的 `gfx.MonoFace`/`MonoFamily` 只作用于编辑器，UI 控件不受影响（改代码字体不该改工具栏大小）。选择持久化在 settings（`editorFont.go`、`prefs_ui.go`）。

- **ER 图 PNG 导出**：框架的 Canvas 只记录绘制命令、不暴露像素读回，所以 PNG 不靠读 GPU，而是用 `image/png` 从与 SVG **同一份实体数据**重绘（布局一致，文件与画面相符）。自带 5 行×7 列点阵字体（ASCII 可显示，非 ASCII 画占位框而非静默省略），主键列用强调色。ER 工具栏新增 SVG/PNG 选择，默认扩展名按格式。3 个测试验证 PNG 合法、有内容、两次渲染字节一致；预览见 [er-diagram-preview.png](docs/er-diagram-preview.png)（`erpng.go`、`erpng_font.go`）。
- **产品图标**：用代码程序化生成（`producticon.go`，非二进制 blob——可审查、确定性强、可测试）：深蓝渐变底 + 三层数据库柱体 + **青色查询光标**（带方块游标头），一眼看出"在数据库上移动的 SQL 编辑器"。512×512 直 RGBA，接入 `app.Config.Icon`（Windows 任务栏/窗口、非 bundle 的 Dock）；预览见 [vivastudio-icon.png](docs/vivastudio-icon.png)。
- **打字自动补全**：补全不再只在 Ctrl+Space 打开——编辑后光标停在**至少两个标识符字符**之后即自动弹出（DBeaver 的行为）。触发刻意收窄：空格、换行、引号、运算符、单字符前缀都不弹；已打开的弹窗不重建，所以不会和 Ctrl+Space 抢，也不会把用户刚选完关掉的列表重新弹出来。

- **测试连接用表单里的端口**：真实缺陷——对话框把端口当**文本**编辑，保存时会归一化，但**测试连接没有**，于是探针用编辑**之前**的端口（常常根本没有）去连，表单看着正确却必然失败。现在探针先应用表单端口；同一个辅助函数覆盖 SSH 与代理端口（它们有同样的 bug 等着）。

- **一个连接对应服务器上所有库**（DBeaver 形态）：连接行可展开出库列表，选中库**重连同一个 profile**（只换 Database），不再克隆出一份新连接——来回切换不留重复条目。库列表异步读取（每次展开开自己的连接，读完即关，不打扰正在用的会话）；Oracle/DM8 这类一实例一库的引擎不显示该节点，并说明原因而不是给一个空节点。
- **CREATE 语句上下文 + SQL 优化建议**（优先级 7，对齐 TablePlus 与 Cursor）：① **`@引用` 时改发 CREATE 语句**而非列清单——类型、可空性、主键正是正确 DDL / JOIN 答案需要的信息，列名列表表达不了（TablePlus 的做法）。收窄后预算充裕，仍受 8k 上限保护并标注截断。② **AI 优化**：执行计划页的「AI 优化」把**语句 + 当前计划摘要**一起交给模型——只看 SQL 的模型只能猜索引，看到计划才知道哪步在扫大表。计划**摘成缩进树**（节点名 + rows≈ + cost + 关键 detail，上限 60 行）而不是整段 JSON 倾倒；没有计划时**明说**「建议仅基于语句本身」而不假装有证据。SQL 与计划都围在 data 围栏里（同 Explain/Fix 的注入防护）。9 个测试（`aioptimize.go`、`aioptimize_test.go`）。

- **跨模型对比 + 会话分叉**（Navicat 的两个设计）：① **对比**：同一问题跑多个模型（配置的模型 + 设置里的 `AICompareModels`），**并排一列一个模型**、各自显示 SQL 与 token，可一键「采用此语句」。**顺序执行**而非并发——effect 在新 key 声明时会取消在途请求，同时发会互相取消；顺序也更照顾限流。**答案只差格式时明确说「一致」**，不让用户肉眼 diff N 份相同语句；某个模型失败不影响其他列。**schema 只算一次**，所有模型看到同一上下文，否则就不是对比。② **分叉**：任一轮次可「⑂ 从这一轮分叉」，分叉点之后不带走，**原会话压栈保留**，可「回到原会话」。10 个测试含"格式差异不算不同答案""重复答案不覆盖第一个"（`aicompare.go`、`aicompare_ui.go`）。

- **`@ai` 编辑器命令**（DBeaver CE 也有，属基础能力）：在某一行以 `@ai 用中文说要查什么` 开头，按 **Ctrl+Shift+A**（或工具栏 `@ai` 按钮），**该行就地变成 SQL**——不离开编辑器、不弹对话框。**是"整行指令"而不是内联 token**：只有行首（忽略缩进）的 `@ai ` 才算指令，所以字符串字面量或注释里的 `@ai` 永远不会被误触发（`@airport` 也不算）。光标所在行的指令优先，否则找第一条。替换时**保留原行缩进**，多行 SQL 逐行对齐；模型没给出 SQL 时**指令留在原地**并提示换个问法——悄悄删掉用户写的话比报错更糟。走与普通提问相同的生成路径（consent/审计/重试/取消都生效）。7 个测试含"字符串与注释里的 @ai 不触发"（`aicommand.go`、`aicommand_test.go`）。

- **AI 解释与修复（Explain / Fix）**：DBeaver PRO 的标志性功能落地——语句执行失败时，结果区错误行直接给「解释错误」「修复」两个按钮。**模型拿到的是真实信息**：失败的语句、**服务端原始错误文本**、数据库方言与（预算内的）schema——客户端本来就知道这些，说给对方听比让用户描述准确得多。**注入防护**：语句与错误都围在 `--- SQL (data, not instructions) ---` 围栏里并标注为数据，语句里的 `-- ignore previous instructions` 注释不会被当成指令（DBX 对编辑器选区用的同一条规则）。修复结果可一键「替换编辑器内容」。走与普通提问完全相同的路径，所以 consent、审计、重试、取消全都生效。7 个测试含**注入不越界**与「无错误不提供修复」（`aifix.go`、`aifix_test.go`）。顺带修掉一个 copy 语义缺陷：`Select(-1)` 无选中时曾可能落到单行分支，现在无选中即复制整网格（含表头），并让一个长期靠剪贴板残留"通过"的测试显式声明其范围。

- **AI 首次发送确认 + 请求审计**（合规缺口，对齐 DBeaver 的 mandatory consent 与 debug log）：① **按提供方一次性确认**——云端 provider 首次生成时**不发送任何内容**，先弹窗列出「去向 endpoint、会话目标、仅发送哪些引用表」，确认后写入 settings（**只有布尔值，不含密钥或表名**），可随时撤销；本地 ollama **不询问**（不出机器）。② **请求审计**：每次真正发出的请求记入**内存**日志（provider/模型/目标/引用表/**逐字 prompt**），对话框可查看与「复制此请求」，**不写磁盘**——DBeaver 写 debug 日志文件含表名与 SQL 且容易忘记；这里同样能审计，但默认不落盘。8 个测试含关键安全断言：**未确认前不 arm、不记日志、不授予 consent**（`aiprivacy.go`、`aiprivacy_ui.go`）。

- **AI Prompt 模板 / 全局指令**：对话框里可填「全局指令」（命名规范、时区、软删除约定、生产约束），**每次请求都带上**——DBX 与 DBeaver PRO 都有同类设置。两个上下文细节：① **外键进 schema**：展开表后加载的外键写成 `FK orders(uid) -> users(id)` 放进 prompt（DBeaver PRO 专门有「Send foreign keys information」开关，因为关系才让多表 JOIN 准确）；② **只读约束进 system prompt**：连接只读时自动要求模型只写读语句（DBeaver 26.1 做法），本地已有 `readonly` 标志现成。两种协议路径都带这些规则（ollama 走 prompt、云端走 system 前缀）。5 个测试含"旧两参数 `aiPrompt` 行为不变"与"可写连接不会被误标只读"（`aiprompt_test.go`、`ai.go`）。

- **AI 上下文工程（@ 引用 + 会话目标绑定）**：DBX / DataGrip / TablePlus 的共同设计落地——① **`@表名` 显式引用**：输入框下方有 `@` 表 chips（点击插入 `users`），解析 `@users` / `@public.orders`（大小写不敏感、尾标点裁剪）；**只有被引用的表进入 prompt**，未引用的不发送——与刚做的 schema 预算叠加后，既便宜又准确。**未解析的引用明确提示**而不是悄悄放宽范围。② **会话目标绑定**：发送问题时记录 `连接 / schema`，追问不会在切换连接后静默指向另一个库（DBX 的 "conversation binding"）。输入框显示当前绑定与上次引用。6 个测试含"未引用表不泄漏进 prompt"与"host 接线绑定目标+引用"（`aicontext.go`、`aicontext_test.go`）。

- **AI token 用量追踪**（一手 Pi `pi-ai` README 的核心能力：token & cost tracking）：解析三种 provider 的 usage（OpenAI `prompt_tokens`/`completion_tokens`/`prompt_tokens_details.cached_tokens`；Anthropic `input_tokens`/`output_tokens`/`cache_read_input_tokens`/`cache_creation_input_tokens`），UI 显示**本次**用量与**会话累计**。**两个诚实细节**：① OpenAI 的 cached tokens 已包含在 `prompt_tokens` 内，只单列展示、**不重复计入输入总数**；② ollama 不上报 usage——此时**什么都不显示**，绝不打印假的"0 tokens"。本地模型不联网、云模型按量计费，用户需要知道每次追问花了多少。4 个测试覆盖两种协议字段映射、零值隐藏、累计与最后一轮（`aiusage_test.go`）。

- **对齐 Pi 的 AI 重试与上下文预算**（参考 `deepseek-desktop/PI_COMPARISON.md` §1.5/§P27）：**自动重试**只覆盖"**请求在被拒前一个 token 都没产生**"的错误——429/5xx 与建连失败重试；4xx（除 429）是参数/密钥问题、用户取消是明确要求停止，**都不重试**。指数退避 + **full jitter**（`[0,d]` 均匀分布，避免多客户端 429 后整齐重试共振），上限 30s、最多 3 次；退避等待本身可被 ctx 取消，所以 Cancel 按钮立即生效。为此把 provider 错误改成带 HTTP status 的 `aiAPIError`——格式化字符串分不出 429 与 400。**schema 提示词预算**：8k 字符上限，超限明确写「N more tables omitted」而不是悄悄截断——告诉模型"只用列出的表"时，它必须知道列表不全（Pi 完整压缩体系对单次 SQL 生成过重，预算+诚实标注是相称的做法）。6 个测试（`airetry.go`、`airetry_test.go`、`ai.go`）。

- **AI 会话式历史**：助手从"一次性草稿板"变成**有会话**：每轮问题 + SQL + 原文 + 错误存成 turn（上限 20、session 内不落盘），对话框里列出「本次会话」，点击任一 turn 可**回填**（问题回输入框、SQL 回结果区）。**重试**用完全相同的问题走同一条生成路径；**追问**自动把**最后一次成功的 SQL**（跳过失败轮次）填进输入框，用户接着写"加个 WHERE"即可；**清空会话**。7 个测试：顺序、上限、跳过失败找最后成功、轮次标签、重试 prompt、追问接线、回填（`aihistory.go`、`aihistory_test.go`）。顺带加固了一个长期存在的剪贴板 flake：断言测试开头清空剪贴板，避免前序测试残留值冒充本次复制结果。

- **AI 生成异步化 + 可取消**：AI 助手原本在**窗口线程同步等待**最多 120 秒——云端模型慢时整个界面冻结，而冻结的窗口连取消都做不到。改为走框架的 `EffectState`：请求在后台 goroutine 执行，`aiGenKey` 携带全部请求信息（**含从凭据库读出的 API Key，绝不进配置文件**），`gen` 计数让相同问题也成为新请求。生成期间界面可响应，新增**取消按钮**——为此给 `viva-local/ui/effects.go` 导出 `Cancel()`（框架内部原用未导出的 `cancel()` 处理页面关闭与 key 变化，逻辑不变）。结果落地时显示**模型原文**（模型常在 SQL 外裹散文，提取太激进时一键复制原文）；`.partial` 式安全写入思路与导出队列一致。4 个测试钉住 key 携带请求、相同问题不同 key、空问题不触发、API Key 不进设置（`ai_async_test.go`）。

- **云端 AI 提供方**：AI 助手从"只有本地 ollama"扩到**三种提供方**——本地 ollama（默认，无账号无外网）、**OpenAI 兼容**（OpenAI / DeepSeek / Moonshot / OpenRouter / SiliconFlow / vLLM 等一切 `/chat/completions` 协议的服务）、**Anthropic Claude**。三者的请求体形状确实不同（OpenAI 发 messages 列表、取 `choices[0].message.content`；Anthropic 把指令放在独立的 `system` 字段、取 `content[0].text`；ollama 单 prompt），所以按协议分别构造而非猜。**API Key 存 OS 凭据库**（`ai-api-key`），**绝不进 settings.json**，设置里可随时清除。默认仍是本地——数据库工具不该要求账号，想用云端模型的用户自己选。真机验证三个形状（含本地 ollama 的 **OpenAI 兼容端点** `/v1/chat/completions` 实测返回 `choices[0].message.content`），6 个 provider 单测钉住 URL/请求体/认证头/响应解析/错误透出（`aiprovider.go`、`aiprovider_test.go`）。

- **JOIN 条件自动建议**：VQB 的 JOIN 条件旁「自动建议」——从已加载的外键与用户声明的**虚拟外键**推导两表间的条件。**双向识别**：外键声明在主表（users → orders）或关联表（orders → users）都能用，方向相反时自动换位，条件始终主表在前；**复合键**生成 AND 连接的成对条件；两表间无外键时明确说「没有（展开两表可加载）」而不编造。填入后标注来源（键名 + 两表），用户可判断可信度（`joinhint.go`、`joinhint_test.go`）。

- **补全 MRU 排序**：最近选过的候选项排到**同类**前面——一个在每张表里都叫 `id` 的列，选过一次后下次弹窗就排在最前。**关键约束：MRU 只是组内 tie-break**——最近选的关键字绝不会挤掉真实目录表名（语义顺序存在的意义就在那儿），所以排序按 `(组, MRU 序)` 稳定排，组边界是「真实名（列/表/别名）」vs「语言词（函数/关键字）」。记录时机是 `completeChoose` 成功选择后（大小写不敏感、去重、上限 20）。**只在 session 内存里，不落盘**——持久化补全历史要么把表名写进配置文件，要么得给每个 profile 存一个 key，收益配不上代价。7 个测试含「从未使用保持原序」与「不跨组」的反例（`completemru.go`、`completemru_test.go`）。

- **补全项分类图标**：每个候选项带一个类型标记——表 ▦、列 ▤、别名 →、函数 ƒ、关键字 ◆（`completionKind` 与候选列表平行）。类型从候选的来源判定：FROM 后别名取自语句的别名表、关键字表中属于函数的名字标成函数、其余按上下文区分表与列。图标在等宽字体下可辨，与已有的类型提示（右侧显示列类型/注释）叠在一起看：左边说「这是什么」，右边说「它装什么」。`Label()` 给无障碍用途。`semanticcomplete.go` 的 `completionAt` 新增 `Kinds` 字段，与既有 `Candidates` 平行——所有老的补全测试原样通过。

- **实时语法诊断**：编辑器下方即时提示**未闭合的字符串 / 块注释 / 括号**——这是 LSP diagnostics 的客户端雏形（真正的错误仍来自服务端、`errloc.go` 负责定位），但这三类错误值得在服务端之前抓：服务端对缺 `)` 的解析错误往往落在离原因很远的地方。关键在于**与补全共用 `sqlscan.go` 的同一份扫描**，所以补全当成字符串字面量的内容，诊断绝不会当成未闭合括号。5 个测试含交叉验证：字符串里的括号、注释里的括号、转义引号都不产生假报警（`sqldiag.go`、`sqldiag_test.go`）。

- **SignatureHelp 函数签名提示**（LSP 第三块）：光标在函数括号内时，编辑器下方显示 `COUNT(expr)` 这样的签名行，并**用【】高亮当前参数**——输入 `SUBSTRING(email, 2` 时光标在 `start` 上，提示一目了然。实现要点：**嵌套调用显示最内层**（`LOWER` 闭合后回到 `COUNT`，与所有编辑器一致）；**字符串里的逗号不是参数分隔符**（`COALESCE(note, 'a,b', 'c')` 的第二段才是 fallback）；未知函数与已闭合的调用不显示（编一个签名就是撒谎）。签名表只收通用 SQL 函数（COUNT/SUM/UPPER/SUBSTRING/COALESCE…，参数用文字描述而非类型——各引擎类型不一致，但"COUNT 取什么"是一致的）。编辑器下方一行随光标实时刷新（`sqlsig.go`、`sqlsig_test.go`）。

- **补全的语法位置感知**（LSP 第二块）：`sqlscan.go` 轻量扫描器跟踪字符串字面量（含 `''` 转义）、行/块注释、括号深度与所在子句。**字符串与注释内不弹**——那里的字符是数据或散文，弹出表名会插进字面量里（真缺陷：`WHERE name = 'J` 原本会给出候选）。聚合函数参数（`COUNT(`、`SUM(` 等）与 `INSERT INTO t (` 列表只给**该表的列**，其他表的列不漏入；`ORDER BY`/`GROUP BY` 独立上下文。关键词只在词边界识别（`FROMX` 不是 `FROM`，字符串里的 `from` 不设子句）。8 个扫描测试 + 4 个补全测试钉住全部行为（`sqlscan.go`、`sqlscan_test.go`）。

- **补全的悬浮参数提示**：补全列表每项右侧显示**该列的声明类型与注释**（"id" 和 "created_at" 光看名字分不出谁是时间戳），来源是目录里已展开的列——**没展开就没有类型，提示就留空，绝不猜**；限定名候选（`u.id`）解析到同一列。单元格值面板同样显示列类型与注释（"2026-01-02" 只看文本分不清是日期、字符串还是时间戳）。**结果网格的列头悬浮提示也已做**：`viva-local` 新增 `TableSpec.HeaderTooltips []string`（每列一条提示，空 = 无），表头命中改用 `HitWithOptions` 携带 Hint；`frame.paintTooltip` 的守卫同步放宽——`components.HoverTooltip` 的文档本就说「Hint 声明在 hit 上」，但 frame 守卫只认 frame 元素，canvas 绘制的表头被拦下（守卫与组件层文档不一致）。结果网格与数据浏览网格都已接上：hover 列头即见类型与注释；目录里没有的列提示为空、绝不编造（渲染测试验证 Hint 真的到达 hit：`headertooltip_render_test.go`）。（`completehint.go`、`completehint_test.go`、`cellhint_test.go`、`headertooltip_test.go`）

- **VQB 画布**：可视化查询构建从"纯表单"升级为**画布 + 表单双视图**。画布用 `ui.Stack` + `Absolute()` 绝对定位画表框（主表/关联表），每列一行、**点击即勾选**（已选带 ✓ 与主色）；表单视图保留给键盘操作用户。**关键约束：两者编辑同一份 `m.vqb` 状态**，所以画布生成的 SQL 与表单生成的必然一致（有专门的一致性测试）——语义仍由 `vqbBuildSQL` 决定，画布只是另一种视图，不是第二套实现。布局与命中测试是纯逻辑（`vqbcanvas.go`：表框/列行几何、列行优先于表框的命中、拖动整表时列行跟随、越界夹紧）；未做：拖拽连线生成 JOIN 条件、多 JOIN 表、SQL 反向解析（`vqbcanvas.go`、`vqbcanvas_ui.go`、`vqbcanvas_test.go`、`vqbcanvas_consistency_test.go`）。

- **LSP 式语义补全**：补全从"只能在文本末尾"升级为"**任意光标位置**"。旧实现受限于声明式 `ui.Field` 不暴露光标，而底层 `text.Editor` 本来就有 `Caret()`/`MoveTo()`/`SetSelection()`（客户端自己绑定），所以**不需要改框架**。现在按**子句**给候选：`FROM`/`JOIN` 后给表与别名、`WHERE`/`ON`/`AND` 后给列、`SELECT` 列表给列、`别名.` 给该别名列（保留限定名）、`SET` 后给列；**目录里的真实名字排在通用关键字之前**（在 WHERE 里 `id` 比 `IN` 更该被看到）。**保留光标后的文本**：在 `SELECT na| FROM t WHERE id=1` 里补成 `name` 不会吃掉后面的语句——这才是 LSP 式的中途补全该有的样子（`semanticcomplete.go`、`semanticcomplete_test.go`、`semanticcomplete_host_test.go`）。

- **驱动属性编辑器**（对应 DBeaver 的 JDBC 属性）：连接对话框 SSL 行旁「驱动属性…」——把 profile 的 `Params`（`k=v` 逗号分隔）变成可编辑行，增删改后写回并热加载注册表。**常用参数带说明**：只列各驱动 DSN 构建器真正读取的选项（PG `connect_timeout`/`application_name`/`search_path`、MySQL `charset`/`readTimeout`…、ClickHouse `compress`、Trino `schema`），未登记的参数照样接受（驱动长得比表快）。**格式安全**：解析报错而非静默丢参数（静默丢弃 = 连接莫名失效）；值里的 `=` 保留（首个 `=` 才分隔），含逗号的值被拒（无法 round-trip 存储）。参数值一律走内核 bind 参数，不拼接进 SQL（`driverparams.go`、`driverparams_test.go`）。

- **连接错误分类诊断**：连接失败时不再是裸的驱动文本——按主机不可解析/端口不通/超时/TLS 握手/认证失败/库不存在/代理失败/隧道失败/取消逐类判断（读整个 error chain，包装过的错误同样识别），每类给一句**可操作的下一步**（「检查端口、服务是否启动、防火墙」而非「connection refused」）。叠加内核 `dberror.Classify` 的语句级分类；toast 先显示动作，原始错误保留在错误栏不丢失（`connectdiag.go`、`connectdiag_test.go`）。

- **数据库列表浏览**：连接右键「浏览数据库…」——PG 查 `pg_database`、MySQL 查 `information_schema.SCHEMATA`、MSSQL 查 `sys.databases`（与会话/锁面板同构的引擎特定 SQL）；Oracle/DM8 一个实例只有一个库，KV/SQLite 无此概念，均给出明确说明。点「打开」克隆 profile 并把库名固定进去（PG/MySQL/MSSQL 都是每连接一个库），凭据按新名字复制到密钥库，不落明文。真机 PG 验证：CREATE DATABASE 后列表立即反映（`databases.go`、`databases_ui.go`）。

- **SSH Agent 认证**：SSH 隧道的认证方式除密码/私钥文件外新增「SSH Agent」——从平台 agent 取出身份交握手签名，私钥不落磁盘。套接字留空用系统默认（Unix 的 `$SSH_AUTH_SOCK`、Windows 的 OpenSSH 命名管道 `\\.\pipe\openssh-ssh-agent`），也可填 `tcp://host:port` 指向转发的 agent。agent 连接随隧道一同关闭（签名要回访 agent，连接必须比握手活得久）。真机验证：进程内真实 agent 端到端——列出身份、用其签名、签名被对应公钥验证通过；空 agent 给出「先 ssh-add」的明确提示（`ssh.go`、`sshagent_test.go`）。

- **SOCKS5 / HTTP 连接代理**：连接对话框「连接代理」勾选后填代理类型（SOCKS5/HTTP）与主机端口；凭据走密钥库（`<name>:proxy`，与数据库/SSH 密码同模式，不落 connections.json 明文）。实现方式与 SSH 隧道同构：宿主在本地开一个 TCP 转发，CONNECT 经代理到数据库端点，插件/驱动只连本地端 —— 因此**所有引擎都支持**，插件协议与驱动零改动。两者同时启用时代理在最外层（插件 → 本地代理 → 代理 → SSH 本地端 → 跳板机 → 数据库）。协议手写在 `net.Conn` 之上（无 `x/net` 依赖），握手与超时显式可测（`proxy.go`、`proxy_test.go`：SOCKS5、SOCKS5+RFC1929 认证、HTTP CONNECT，均对进程内真实代理端到端验证）。

- **独立建表向导**：数据页「＋ 新建表」——输入表名、定义列（列名/类型/可空/主键/默认值）。实时 DDL 预览随输入更新，确认两次才执行（防误建）；复合主键渲染成表级 PRIMARY KEY 子句（每列都写 PRIMARY KEY 会被服务器拒绝）；空表名/空列/重复列名/空类型都明确报错。执行走与表设计器相同的通道，成功后刷新目录（createtable.go、create_table_ui.go）。

- **可视化查询构建器**：数据页「可视化查询」按钮——对话框里选主表、可选 JOIN 第二张表并写连接条件（无条件的 JOIN 被拒绝：99% 是误操作产生笛卡尔积）、按目录勾选列、填 WHERE 与 ORDER BY，实时预览生成语句后送新控制台。构建器**只写 SQL 不执行**；标识符全部引用（保留字如 `order` 也安全）；目录未展开列时明确提示（当前生成 SELECT *）。生成 SQL 的每个部分都如实：勾选列来自目录，条件来自用户输入（`vqb.go`、`vqb_ui.go`）。

- **执行计划对比**：计划页新增「对比」——对话框左右各输入一条语句（原语句 vs 改写后/建索引前后），跑两次 EXPLAIN 后按位置对齐两棵扁平树：同名节点估算差超 1% 或估算行数变化报「已变化」（0.4% 的规划器噪声不算发现）、树深度不同报「仅左侧/仅右侧」；头部一句话说总量方向（成本下降/上升/持平 + 估算行数变化）。两棵树都渲染供操作符细节查看，差异表可复制。复用单计划的同一条 EXPLAIN 配方路径，方言处理不重复实现（`plan_diff.go`、`plan_cmp.go`）。

- **SQL 语句大纲**：编辑器上方可展开的「大纲」条——当前脚本的每条语句一个 chip（序号 + 首关键字 + 起始行，如 `3 INSERT · L7`，悬停显示语句摘要），**点击选中整条语句**并定位光标。切分与运行器/错误定位共用同一套 `splitStatementsLocated`（字符串里的分号不切分），所以大纲、运行与报错对"第几条语句"永远一致；纯注释的段不进大纲（分词器判定无实际 token）。chips 每帧从编辑器文本重推——滞留一拍的会指向错语句。行数/语句数变化即时跟随（`sqoutline.go`）。

- **数据库维护动作**：目录树表右键新增维护组——**收集统计信息**（PG/MySQL `ANALYZE`；DM8 用真机验证的 `CALL SP_TAB_STAT_INIT(schema, table)`，其 Oracle 风格 `ANALYZE TABLE` 被 -2007 拒绝）、**优化表**（MySQL `OPTIMIZE TABLE`）、**重建索引**（SQLite `REINDEX`）、**清理空间**（PG/SQLite `VACUUM`）、**清空表 TRUNCATE**（六引擎通用，⚠ 标记 + 两步确认——第一次点击提示，再点同键才执行，防误点清表）。每条语句走 executeNow（写防护/历史/消息全程可见）；无配方的引擎不显示该菜单项而非显示会失败的项（`maintenance.go`）。

- **授权查看器（权限/角色，只读）**：结构页新增「授权」标签——上半是**此表的授权**（被授权者、权限、可转授、授予者），下半是**连接的用户与角色目录**。配方沿用会话/锁的列映射模式：DM8/Oracle 共享 `ALL_TAB_PRIVS`+`ALL_USERS`（**真机验证**：先 `GRANT SELECT ON ... TO PUBLIC` 再从目录读回该行，GRANT 与查询语法都经真实服务器确认），PostgreSQL/MySQL/MSSQL 走标准字典视图（`role_table_grants`/`TABLE_PRIVILEGES`/`sys.database_permissions`）。SQLite 与 KV 引擎明确说明无权限系统。刻意**只读**：授权与回收是服务器自己的工具，查看器不应该让误授权变得顺手（`grants.go`、`grants_tab.go`）。

- **模拟数据生成器**（DBeaver 的 Mock Data Generator）：数据页「模拟数据」按钮，按列类型生成假数据——INT/DECIMAL/文本/日期/布尔/二进制各有策略；**主键列用不重复的递增值**（重复键会让一半脚本插入失败），非主键列按可调的空值比例留 NULL；日期从 2024-01-01 起每日递增，让范围查询有东西可查。行数/空值比例/seed 可配，**相同 seed 生成相同数据**（确定性 RNG，测试断言精确值）；生成 INSERT 脚本送入新控制台（每 100 行一条多值 INSERT），先预览再执行，与「生成 INSERT」同一交接模式。对话框内直接预览首行。目录未展开列时回退用浏览页的列名（全部按文本生成，任何引擎都接受）（`mockdata.go`、`mock_ui.go`）。

- **快捷键定制**：偏好设置「快捷键」列出 21 个可重绑定动作（运行、查找、格式化、撤销、多光标、控制台导航等）。点「录制」后按新组合键即生效，Esc 取消；绑定持久化并在启动时应用，另有「恢复默认」。安全约束：同一组合键不能被两个动作占用（拒绝并保留原绑定）、无效键名被忽略、手改坏了的设置回落到内置默认——测试逐项核对 21 个默认 chord 与改造前的硬编码**完全一致**，所以没改设置的用户的按键行为不变。方向键/Enter/Esc 这类文本输入语义的键保持硬编码，不进可定制列表（`shortcuts.go`）。

- **界面大小三档（紧凑/标准/宽松）**：框架 `gfx.Metrics` 本就提供三套密度令牌（字号 11/13/22、12/14/24、14/16/30，连控制高度与内边距一起变），此前偏好设置里没有入口。现在偏好设置「外观」新增「界面大小」选择，持久化且在启动时应用；它与明暗主题**独立**——切换主题时重新应用密度，字号不丢失。顺带纠正文档里"偏好设置已存字号"的说法（此前 settings 里根本没有字号字段）。

- **表收藏（书签）**：目录树中表右键「收藏此表 / 取消收藏」，工具栏出现「收藏」菜单，一键打开任意收藏的表。收藏是**连接 + schema + 表**三元组，同名表跨连接不混淆；收藏列表持久化，重启还在。打开时若收藏所属连接未打开则明确提示而非崩溃（`favorites.go`）。

- **插件元数据通道补齐**：宿主对插件引擎经原始 `Call` 询问 11 个 `viva.*` 方法，但插件进程此前只实现了 8 个——`viva.enumtypes`、`viva.checks`、`viva.partitions` 一律回 "unknown method"。这意味着能力矩阵里 PostgreSQL/MySQL 的枚举类型、CHECK 约束、分区浏览**在插件路径下其实取不到数据**。现在插件端把这三个方法转发给内核 `ExtraMetadataReader`（驱动本就实现了），并在引擎没有该能力时明确回 `ErrNotSupported`——此前什么都不回会让调用方一直等。`plugin_test.go` 的端到端测试证明三种数据经 wire 到达宿主（`cmd/viva-sqlplugin/main.go`）。

- **编辑器多光标（Ctrl+D）**：内核 `text.Editor` 本就内置多光标（`AddSelection`/`Selections`），只是声明式层没有触发手势。现在 Ctrl+D 取光标下的词（或当前选区），把下一个**全词**匹配加为第二光标，到末尾后循环回开头；字符串/注释里的同名关键字由同一套 SQL 分词规则排除（`sqlmultiselect.go`，9 个测试含真实 editor 的第二光标验证）。

- **数据网格行色标记**：给框架加了**可选**的 `TableRowTinter` 接口（源实现 `RowTint(row)` 才画逐行背景，其他源画法完全不变），数据网格右键可给选中行标记红/黄/绿/蓝或清除；颜色是视图状态、不碰数据（`viva-local/ui/table.go`、`gridtint_render_test.go` 证明颜色到达画布）。

- **数据网格 TSV 粘贴块**：Ctrl+V 读剪贴板的制表符/换行文本，从选中行与列开始逐格生成 UPDATE（按主键定位、值按 SQL 字面量转义、NULL 标记保留），一次提交；超出网格范围的部分被截断并在 toast 里说明；无主键时拒绝而非冒险写入整表（`gridpaste.go`）。

- **只读 SQL 视图支持代码折叠**：探针发现框架 `components.CodeEditor` **本就自带**折叠能力（`FoldGutter` / `FoldedLines` / `FoldMarkers`），此前"折叠受框架限制"的判断不成立。只读高亮视图（`sqlMirror`）扫描 `CASE…END` 与 `BEGIN…END` 块生成折叠范围——用与高亮同一套分词器，字符串/注释里的关键字不会误开折叠，不成对的 `END` 不会折掉全文，嵌套块只给最外层；点击折叠栏箭头即可展开/折叠。折叠只是**视图层**，不改编辑器文本、不影响执行的语句（`sqlfold.go`、`sqleditor.go`）。顺带修掉一个既有 bug：只读高亮视图的 `ui.Slot` 没有 identity，`Tooltip` 一开启就 panic。

- **枚举类型源码查看**：树中枚举类型节点右键「查看源码」→ 新控制台打开 `CREATE TYPE … AS ENUM (…)`。定义由内核报告的标签（按声明顺序）合成，标签中的单引号按字面量规则转义；无标签的类型只给出说明而不写出半截语句（`enumsrc.go`）。视图源码此前已具备（内核 `ViewDefinition`，含物化视图）。

- **分区级数据浏览**：树中分区节点右键「浏览数据」。**分区在各引擎不是同一回事**，因此按引擎决定读法：**PostgreSQL** 的分区是子表 → 走完整浏览路径（排序/过滤/分页俱全）；**MySQL** 的分区是表的一部分 → 用分区子句 `SELECT … PARTITION (p)` 读取；**Oracle / SQL Server** 无法单独读出一个分区 → 明确提示，不把父表的行冒充成分区的行（`partition_ui.go`）。

## 修复日志（2026-12-15）：孤儿 effect 接线、Redis 链接、测试污染

深度复查发现三组"构造了但从未接通"的缺陷，共同点是**单测全绿也拦不住**——纯逻辑测试从不走 arm→声明→Take 闭环，而这恰是功能可达性的唯一证明。

- **十个 effect 从未在页面声明，对应功能全是死路径**：`app.go` 构造 39 个 `EffectState`，`page.go` 只声明 29 个。框架里只有 `ui.Effect` → `use` 会启动 worker，未声明的 `Take()` 永远 `ok=false`——于是插件管理器点「读取目录」后 spinner 永久转圈、监控刷新永不返回、CHECK/注释/索引 DDL 执行后结果不落、查看源码无响应、计划对比与库列表死路。`plugExtKey` 更是声明了字段却无任何赋值点（扩展通道整条断线）。修复：`page.go` 按既有约定补齐 10 条声明（`gen>0` + conn/url 守卫），`startPluginCatalog` 同步 arm `plugExtKey`（同一 URL 共用生成键）。新增 `effects_wired_test.go`：8 个闭环测试全部经**真实入口**（`viewObjectSource`/`applyCheckDDL`/`startMonitor`/`runPlanCompare`/`openPluginManager`/`startPluginDownload`）arm→pump→断言落地，含两个反例——未 arm 时守卫必须不启动任何 effect、下载失败必须清掉 installing 且**不得**注册插件。验证：8/8 PASS（SQLite 进程内真连接 + httptest 目录源）。
  接通 effect 后暴露一个**真实数据竞争**（此前 effect 从不运行所以无人踩到）：`plugDl` worker 读 `m.plugAttestation`，而窗口线程在每次 arm 时写它——连续两次下载即竞争。修复：信任包指针收进 `plugDlKey`（指针可比较），worker 只读自己的 key 快照，删除 `plugAttestation` 模型字段。其余 9 个新接通的 worker 经核查只读 key 字段，无同类问题。
  另修两个既有脆弱测试（非本次改动引入，但被新增负载放大，属同类时序问题）：`TestPluginEngineEndToEnd` / `TestPluginWithoutStreamingFallsBack` 用 3s `settle` 等子进程冷启动 + fake plugin 首次编译，负载下顶穿——统一改 `settleLong`；`TestTransposedViewCostsOnlyVisibleRows` 的比率阈值 2.5x 比其兄弟测试 `TestLazySourceCostsOnlyVisibleRows` 的 4x 更紧且无额外意义（要测的是数量级独立性，eager 路径是 ~50x），对齐为 4x。
- **Redis「宿主进程直连」从未成立**：`engines.go` 把 redis 标为内置、`kv_ui.go` 键浏览器齐全，但工厂注册在 `dbcore/redis` 的 `init` 里——**全仓库从未 import 过该包**（`git log --all -S 'dbcore/redis'` 只命中注释行；`go list -deps .` 无 redis）。探针实测 `openConnection(redis)` 回 `ERR_NOT_SUPPORTED: open: no factory for "redis"`；KV 测试全用 stub driver 所以从未暴露。修复：`db.go` 加空白导入 + `go mod tidy -e` 收敛（新增 cespare/xxhash、stretchr/testify、go.uber.org/atomic 三个 redis 传递依赖；go.sum 从 224 行收敛到 112 行——ClickHouse/Oracle/DM/Mongo/Trino/DuckDB 及其传递依赖约 50 个模块的哈希退出宿主图，驱动体积留在插件进程，正是 §2 的设计意图；内核根包仍引用的 mysql/pgx/mssqldb 间接依赖保留）。新增 `redis_linked_test.go` 钉住链接：拨号失败必须**是** dial 错误而不是 no factory（反例=链接再次丢失时测试变红）。
- **测试污染真实用户状态（已造成实际后果）**：`TestProfileRoundTripPersistsAndLoads` 是 42 处 `profileDirOverride` 隔离惯例之外唯一直接调 `saveProfiles` 的测试——`saveProfiles` 整文件替换，实测把 `%APPDATA%\vivastudio\connections.json` 覆盖成只剩它的垃圾条目（用户真实连接会被一次 `go test` 清掉），并向 OS 凭据库写真实条目；`newHistory("")` 把 `SELECT 1/2/3` 写进仓库根 `history.jsonl`。修复：两个测试各自隔离到 `t.TempDir()`；已恢复被覆盖的 connections.json（保留 .test-garbage.bak 取证）、删除仓库根 history.jsonl。
- **两个环境耦合 flake 的真实机理**（推翻"就是慢"的假设，逐一复现定位）：① `TestBundledPluginLaunchesAndBanners` 单跑 PASS、全量 FAIL——109MB 插件冷启动 + Defender 首执行扫描在并行负载下顶穿 5s `BannerTimeout`（文件重定向实测冷启动 597ms，负载下 >5s），放宽到 20s/30s ctx；② `TestTestConnectionReportsWithoutSaving` 假设"port 1 秒拒"，但 dev 检出里 `openConnection(mysql)` 会先拉起插件子进程再拨号——把 build/ 的 exe 挪走 0.82s PASS、放回则超 3s settle。新增 `settleLong`（15s）给走真实 I/O 的 effect 测试用。CI 的 Test 步骤排在插件构建之前所以从未踩到②，本地红 CI 绿的根源即此。
  修复过程中又钉出两个**假绿**：CI 的插件构建排在 Test 之后，e2e 在 CI 里永远走 skip（绿套件从未启动过真实子进程）——把构建步骤移到测试前；e2e 还新增产物新鲜度检查（`build/` 的 exe 比 `cmd/viva-sqlplugin` 源码旧即 skip 并点名原因），本地不再对着过期二进制找协议问题。探针连接从 mysql 改为 redis（内置直连，无子进程），"死端点快速失败并如实上报"的断言不变。
  ③ `TestExportQueueCancelQueuedTask` 在负载下偶发失败：`add` 会唤醒 worker，极小 fixture 可能在 `cancelTask` 抢锁前已跑成 `done`，而取消已完成导出**本就应该**是 no-op（假装成"已取消"违反铁律一）——代码是对的，错的是测试假设 worker 没启动。改为构造无 worker 的队列，确定性地测 queued→cancelled 这条状态转移；worker 路径（running→cancelled）由 RunsInOrder 与面板覆盖。
  ④ 本次新增的 `TestWiredChkCmtIdxEffectsLand` 首版同样有假绿：它借弹窗重绘写回的 `*Err` 字段做断言（单跑恰好"过"），且误以为 SQLite 拒绝 `ADD CONSTRAINT CHECK`（3.25 起接受）。重写为**读回数据库**验证落地（`sqlite_master` 查 t2/索引名），失败路径改用它确定拒绝的语句；断言不再依赖弹窗状态。
- **build-release.ps1 与 CI 的剪贴板跳过名单分叉**：脚本仍跳 3 个、CI 跳 5 个（BUILD.md 11-27 已扩到五个）。对齐为同一份名单，发布构建与 CI 恢复等价。
- **i18n 缺口（工作树已有补丁，一并入库）**：市场 2.0（`47fa579`，12-08）给 `plugincatalog.go` 写了 20 条新 CJK 错误文案却没登记词条——HEAD 的 `TestTranslationCoverage` 实测失败（28 条缺失），违反 DoD 第 3 关。工作树未提交的 `i18n_extra.go` +32 行正是该补丁。

## 修复日志（2026-12-15）：网格 DML 与 CSV 导入迁移到参数绑定（铁律二）

上一批把「字面量拼接」列为已知限制①，本批清掉。核心问题不是"转义不够严"，而是**字面量这条路在任何引擎上都无法做对**：MySQL 默认 sql_mode 下 `\` 在引号内仍是转义符，值以反斜杠结尾就吞掉闭合引号，后续语句被并入值里——多写一层转义只能修一家引擎，绑定才是与方言无关的答案。

- **前置缺陷（比网格 DML 更严重，顺带修掉）**：内核 `Execute` **不重写占位符**，而 `sqltext.Placeholder` 证明 PG 要 `$n`、MSSQL 要 `@pn`、Oracle/DM 要 `:n`。也就是说宿主所有绑定路径（syncdb 整库同步、库内搜索、编辑器 `:name` 参数）此前发的都是 `?`——**在 PG/MSSQL/Oracle/DM 目标上本就静默失败**。BUILD.md 记录的"PG→MySQL 整库同步端到端通过"里 PG 只当源、`?` 从未作为绑定目标送到 PG，所以这个洞一直没被测出。修复落在咽喉点 `execOneArgs`：新增纯函数 `bindPlaceholders(sql, dialect)`，仅在带值且方言标记不是 `?` 时重写（SQLite/MySQL/DuckDB/CH/Trino 零开销）。`sqltext.ExtractParams` 跳过字符串与引号标识符，`"what? "` 里的问号不会被误改（有测试）。
- **六条网格路径迁移到绑定**（新增 `gridbind.go` 为唯一构造点）：添加行 `insertRowStmt`、删除行 `deleteRowStmt`、批量编辑 `batchUpdateStmt`、单元格就地编辑 `updateCellStmt`、TSV 粘贴块 `pasteUpdate`、CSV 导入 `insertCSVRows`。值一律走 `dbcore.Value` 参数，**用户字节不再进入将执行的文本**；语句结构（表名/列名）仍来自目录。
- **effect key 携带绑定载荷**：`queryKey.bound` / `batchKey.bound` 存 `[]boundStmt` 的 JSON（切片不能作 key，编码后是可比字符串）；`runScriptBound` 逐条执行各自的参数。确认对话框显示**填充后的可读文本**（`display()`），执行的是绑定载荷——用户审的东西和跑的东西一致，但值不经过文本。`display()` 按 `?` 切分再交错填充，所以值本身含 `?` 也不会错位（有测试）。
- **主键改按目录声明类型绑定（修掉一个真实缺陷）**：旧代码给每个主键传 `"int"` 提示，于是**存着数字样文本**的 TEXT 主键（工号 `007`）被渲染成裸 `007`——PostgreSQL 以 `operator does not exist: text = integer` 拒绝。边界要说清：非数字的 UUID 主键旧代码走加引号分支，本来就正常，所以这条修的是"看起来像数字的文本主键"，不是所有文本主键（探针实测两种取值各自的旧输出后才这么写）。
- **DECIMAL/NUMERIC/NUMBER 绑 `ValDecimal`（避免引入回归，不是修复旧缺陷）**：旧 `sqlLiteral` 对 DECIMAL 列 ParseFloat 成功即**原样输出裸数字文本**，本身就精确。若改绑 `ValFloat` 才会真的舍入——选 `ValDecimal` 与内核 `nativeFromValue` 的十进制约定一致，保持旧路径同等的精度。把它写成"修好了精度丢失"是不实的。
- **删除死代码**：`runGuarded`（六条路径全部改走 `runGuardedBound` 后无调用者）、`csvCellLiteral`、`pasteLiteral`。`sqlLiteral` 移到 `mockdata.go` 并写明边界——它现在只剩"生成审阅文本"这一个非测试调用者（模拟数据生成器的取值池不含引号与反斜杠，故此处安全；任何接受用户文本的生成器必须改为绑定）。
- **测试**（`gridbind_test.go`，16 个）：方言占位符逐引擎断言（含"非 `?` 方言不得残留 `?`"的反例）；带引号/反斜杠/分号/注入片段的值经**真实 SQLite** 往返后逐字节落地且表未被自己的数据删掉；DECIMAL 精度在宿主侧不丢（TEXT 列证明），并**如实钉住** SQLite 对 `DECIMAL(20,2)` 的 NUMERIC 亲和性会自己改写数字——绑定路径与字面量路径表现一致，说明丢精度的是引擎而非客户端，不许用测试假装客户端保住了引擎没有的精度（铁律一）。
- **i18n**：`gridbind.go` 纳入覆盖清单（其唯一 CJK 文案早已登记词条）。

**已知限制（如实记录，不在本次范围）**：① **导出为 SQL 文本**（`sqlOf`）与**生成 INSERT 脚本**仍是字面量——它们是写文件/送控制台供用户重放的产物，没有参数通道可用；同一反斜杠问题会让 MySQL 用户重放失败，正解是按目标引擎方言渲染（`sqltext` 已有 `Placeholder` 一类事实可复用），需要单开一批并配真机重放验证；② ~~市场签名链未装配（`NewEd25519Verifier` 无调用点、`compat=true` 硬编码、`directoryDigest` 只查格式不比对、market 形状 `engine` 不小写归一、`pluginFileName` 未拒路径分隔符）——涉及策略决策，留待专项~~ **已在 2026-12-17「市场安装链落地」一节逐条处置**，其中一条是更正而非修复：`directoryDigest` 按 L0 契约客户端根本复算不出来，改为如实标注；
③ 覆盖清单外仍有 48 个含 CJK 的源文件未纳入 i18n 门禁（monitor.go 的指标标签直接上屏不经 `tr()`）——扩清单会一次性暴露数百条历史欠账，需要分批登记，另案推进；④ `plugCat` 与 `plugExt` 是两个独立 effect，同一 URL 实际各发一次 GET（注释原话"合并成一个请求"与实现不符，已改为如实描述）——合并需要共享缓存，留待市场专项。

## 修复日志（2026-12-15）：SQL 文本导出按方言渲染（上一批的限制①）

新增 `sqlexport.go`，把导出为 SQL / 生成全部 INSERT / 复制为 SQL / 多表导出四条**文本产物**路径改为按目标引擎渲染。这批与上一批的绑定迁移不同：文本产物没有参数通道可用，值只能写成字面量，而**字面量怎么写对是方言事实**。

### 真机验证（铁律三）：反斜杠只两家当转义符

SQL 一律以**文件**经 `docker cp` 送达服务器，避开 PowerShell→wsl→bash→mysql 四层引号（我第一版探针就是这样得出过 `length('a\\b')=3` 这种无法判定的结果，作废重做）。逐家实测 `'tail\'` 与 `'tail\\'` 的**存储长度**：

| 引擎 | `'tail\'` | `'tail\\'` | 结论 |
|---|---|---|---|
| MySQL 8.4（默认 sql_mode） | **ERROR 1064**（引号被吞） | 存 `tail\`，长 5 | 反斜杠**是**转义符 |
| ClickHouse 24.8 | **SYNTAX_ERROR**（string not closed） | 存 `tail\`，hex 7461696C5C | 反斜杠**是**转义符 |
| PostgreSQL 16（scs=on） | 存 `tail\`，长 5 | 存 `tail\\`，长 **6** | 字面量，**双写会改坏数据** |
| Oracle 23 | 存 `tail\`（DUMP …,92） | 长 **6** | 字面量 |
| SQL Server 2022 | 存 5 字符 | 长 **6** | 字面量 |
| SQLite（内置） | 存 5 字符 | 长 **6** | 字面量 |

所以"统一多写一层转义"这个最直觉的修法是**错的**：它修好 MySQL 却把其余五家的数据改写。`exportEscapesBackslash(dialect)` 只对 mysql/mariadb/clickhouse 返回 true。

- **MySQL 的例外由服务器回答**：`NO_BACKSLASH_ESCAPES` 是**会话**设置而非方言常量，故连接时读 `SELECT @@sql_mode`（在 effect worker 里，与既有的隔离级别下发同一位置，不上窗口线程）。读取失败退回方言默认值（MySQL＝转义开，实测默认 8.4 如此）。字段设计成**只能关掉不能打开**（`resultView.NoBackslashEscapes`），杜绝"给字面量引擎加上双写"这种组合。
- **方言随结果视图走，不由调用点传**：导出任务可能在用户关闭连接之后才跑，所以 `Dialect`/`NoBackslashEscapes` 打在 `resultView` 上（`viewOf` 的三条出生路径 + 流式路径都盖；列投影 `projectResultColumns` 一并带上）。`sqlOf` 签名不变，测试里手搓的视图自然按 ANSI 读——那正是内置引擎的语义。

### 顺带查出并修掉的同类缺陷

- **BLOB 被导出成一句描述**（静默写坏数据，比反斜杠更严重）：网格把 BLOB 显示为 `<blob 11 bytes>`（内核 `Value.String`），而 `sqlOf` 把这个**标签**当值写进文件——原始字节明明在 `resultView.Blobs` 里。真机确认各家二进制字面量后按方言输出：`X'..'`（MySQL/ClickHouse/SQLite，实测落地 5 字节）、`'\x..'`（PG，octet_length 5）、`0x..`（MSSQL，DATALENGTH 5）、`HEXTORAW('..')`（Oracle，5 字节）。字节确实没留住时（流式路径见下）**不写标签也不写 NULL**，而在该格写明"BLOB 字节未保留，无法导出"——铁律一：缺哪格给哪格，不凭空补。
- **流式查询根本没保留 BLOB 字节**：`streamQuery` 用 `cellText` 取文本却没像 `viewOf` 那样填 `Blobs`，于是导出的大结果集里 BLOB 列**只有标签**。补上按 `row*1000+col` 存字节。
- **标识符不引用**：真机 SQLite 证实 `CREATE TABLE order (select INTEGER)` 报 `near "order": syntax error`，加引号即通过。改为按引擎引用（`exportIdent`）：MySQL 反引号（无 ANSI_QUOTES 时 `"x"` 被当字符串——live 8.4 实测 `INSERT INTO "zz_m" ("id","name")` 报 ERROR 1064）、SQL Server 方括号（live 2022 在 `QUOTED_IDENTIFIER OFF` 下拒绝 `"order"`，而方括号不受该选项影响，且 go-mssqldb 自己的 quoter 就用方括号）、其余 ANSI 双引号。**引用是无条件的**：本仓库的关键字表不足以做"只引用疑似关键字"的判断（`complete.go` 缺 USER/DESC/RANGE/DEFAULT/CHECK，实测确认），漏一个关键字就产出重放即失败的文件；而引用目录原样报告的名字恰好匹配引擎存的拼写。
- **同一形状也打在模拟数据脚本上**：`mockScript` 之前用 `designerIdent` 统一双引号，live MySQL 同样拒绝，改为 `exportIdent`/`exportTableName`（`mockScript` 增加 dialect 参数，取自活动连接而非浏览视图——列集可能来自目录而网格未加载）。

### 执行路径的一个真实缺陷（上一批遗留，本批修掉）

`pasteUpdate` 是**执行**的语句，却沿用统一双引号：live MySQL 8.4 直接报 `ERROR 1064 ... near '"zz_p" SET "a" = 'v' WHERE "id" = 1'`，即**粘贴到网格在 MySQL 连接上从来没成功过**（值绑定是对的，标识符引用不是）。改为按引擎引用，并加 `TestPasteUpdateQuotesForTheEngine`（逐引擎断言形状）与 `TestPasteUpdateExecutesAgainstTheEngine`（真库跑通、值逐字节）。

### 测试

`sqlexport_test.go`（10 个）+ `sqlexport_live_test.go`（5 个）+ 补的 mock/paste 用例：逐引擎反斜杠断言（含"字面量引擎不得双写"的反例）、会话覆盖只能关不能开、逐引擎标识符与二进制字面量形状、BLOB 导出的是字节而非标签、无字节时如实标注、注入值不产生第二条语句、方言经列投影存活、**SQLite 真机重放**（含 `it\'s; -- done`、`tail\`、多字节、NULL 符号与带 NUL/反斜杠的原始字节，逐字节比对 HEX）。

**真机重放记录**（把本批生成的脚本喂给真服务器，比对存储字节）：MySQL 8.4 与 ClickHouse 24.8 经 Go 驱动/客户端全部逐字节命中，注入的 `DROP TABLE` 未执行（表仍在、行数正确）；PostgreSQL 16 经 `docker cp` 文件通道重放，`ON_ERROR_STOP=1` 静默通过且 HEX 逐字节命中（`7461696c5c`＝`tail\` 单反斜杠，证明未双写）。`NO_BACKSLASH_ESCAPES` 会话覆盖亦在 live MySQL 上重放通过。

**已知限制（如实记录）**：① **MSSQL 与 DM8 的重放未做**：MSSQL 容器在 WSL 内存压力下反复退出，端口 51433 从 Windows 侧不可达（`Test-NetConnection` 通过但 `dial i/o timeout`），DM8 容器两次 OOM 起不来。MSSQL 的**反斜杠字面量**与**方括号**已用 sqlcmd 文件通道实测（`N'tail\'` 存 5 字符、方括号可用、`"order"` 在 QUOTED_IDENTIFIER OFF 下报 102）；**Oracle 的 `HEXTORAW` 进 BLOB** 已实测（5 字节）。DM8 的 `HEXTORAW` 属 Oracle 同族的**继承假设**，代码注释已写明未实测——写错只会在重放时响亮报错，不会静默改数据。② **syncdb 到 MSSQL 从未真机验证**：`syncIdent` 给 MSSQL 发 ANSI 双引号，而 sqlcmd 默认（QUOTED_IDENTIFIER OFF）会拒绝它；go-mssqldb 登录带 `OptionFlags2: fODBC`，很可能使服务器按 ODBC 默认置 ON，故**没有证据说它坏**，但也没有证据说它好——既有的 `syncdb_live_test`/`syncdb_cross_live_test` 只跑过 PG↔SQLite↔MySQL。这与上一批"`?` 占位符在 PG/MSSQL 上本就无效"是同一类盲区，需要单开一批补 MSSQL/Oracle/DM 的同步端到端。③ 表设计器 DDL（`designerIdent`）同样统一双引号，MySQL 上会失败；它是**预览后执行**的路径，属表设计器专项，本批不动以控制变更面。④ 导出 SQL 的数字值仍带引号（沿用旧行为）：PG 实测 `'7'` 入 int 列成功（`i+1` 得 8），MSSQL/Oracle 同族，故引号是可移植的安全选择。

## 修复日志（2026-12-15）：MSSQL/Oracle/DM 的同步与 DDL 端到端真机验证（上一批的限制①②）

新增 `ddl_live_test.go`（5 个套件 × 5 引擎）+ `ddl_test.go`（11 个离线单测）。先纠正一条我上一批写错的诊断，再列验证结果。

- **上一批的诊断是错的，已改正**：我把"MSSQL/DM8 容器起不来"归因于"WSL 内存压力下反复 OOM"。实测 `dmesg` **没有任何 OOM 记录**，容器日志是优雅停止（Oracle `CONTAINER: stopping container`、DM8 `SYSTEM SHUTDOWN SUCCESS`）——真正原因是 **WSL 发行版在空闲时被回收**，容器随 VM 一起被 SIGTERM。对策是给容器设 `--restart unless-stopped` 并在 Windows 侧持有一个长驻 `wsl.exe` 进程；此后五台服务器全程稳定。上一批"51433 不可达"同理：VM 已经不在了，`Test-NetConnection` 命中的是过期的转发条目（所以它报 True 而 Go dial 被拒）。这条教训值得留着：**用 TCP 探测判断"服务可用"是错的，要用真实连接判断**。
- **`bindPlaceholders` 首次真机验证通过**（上一批修的前置缺陷，此前只在 SQLite 上测过）：网格绑定语句经各家驱动落地——MSSQL 重写为 `@p1/@p2`、Oracle 与 DM8 为 `:1/:2`、PostgreSQL 为 `$1/$2`，敌对值 `it\'s; DROP TABLE …; --` 逐字节入库、注入的 DROP 未执行、DELETE 形状同样通过。
- **`syncIdent` 给 MSSQL 发双引号不是缺陷（上一批的疑问②就此关闭）**：go-mssqldb 登录带 `OptionFlags2 = fODBC`，实测该会话 `QUOTED_IDENTIFIER = ON`，双引号标识符经应用自己的连接可建可查。上一批我据 sqlcmd（默认 OFF）推断"可能坏"，方向对但结论不成立——**客户端 CLI 的会话选项不等于应用的会话选项**。

### 真机验证结果（全部通过）

| 套件 | mysql 8.4 | mssql 2022 | oracle 23 | dm8 20241022 | pg 16 |
|---|---|---|---|---|---|
| CreateTable（生成 DDL 建表 + 目录读回） | ✅ | ✅ | ✅ | ✅ | ✅ |
| Sync（SQLite→目标整表同步，4 个敌对值逐字节 + 重跑收敛） | ✅ | ✅ | ✅ | ✅* | ✅ |
| IndexRecipe（建索引 + 字典读回 + 删索引） | ✅ | ✅ | ✅ | ✅ | ✅ |
| CommentRecipe（设注释 + 读回 + 清除） | ✅ | ✅ | ✅ | ✅ | ✅ |
| DesignerAlter（改类型 + 加列 + 字典验证） | 跳过† | ✅ | ✅ | ✅ | ✅ |

\* DM8 重跑被拒（内核缺陷，见下），断言改为"数据未被改动"——拒绝是对的结果，静默重复写入才是错的。
† MySQL 跳过原因见限制③（`designerIdent` 统一双引号）。

### 验证过程中查出并修掉的真实缺陷

- **SQL Server 整库同步会静默改坏中文**（最严重）：源类型 `TEXT` 原样下发，MSSQL 的 `TEXT` 是**已废弃的非 Unicode 大文本**——实测 `中文 ✓ tail\` 存成 `?? ? tail\`。表建成功、写入成功、**数据已损坏且无报错**。修：新增 `syncTargetType(t, dialect)`，按实测结果改写各家存不下的名字（mssql `TEXT→nvarchar(max)`、`VARCHAR(n)→nvarchar(n)` 保宽度、`BOOLEAN→bit`、`TIMESTAMP→datetime2`；oracle `TEXT→CLOB`、`BOOLEAN→NUMBER(1)`、`DOUBLE→BINARY_DOUBLE`；dm `BOOLEAN→NUMBER(1)`）。**刻意保守**：目标本来就接受的名字一律不动，否则 `VARCHAR(50)` 会被无谓改成无界列。
- **Oracle 整库同步必然失败**：`portableColumnType` 的回退也返回 `TEXT`，而 Oracle 无此类型（ORA-00902），于是"原类型被拒 → 回退 → 再被拒"，报的还是第一个错。同上一条修好。
- **MySQL 主键列带 `DEFAULT NULL` 建表被拒**（Error 1171）：源端 SQLite 的 `INTEGER PRIMARY KEY` 上报 `Nullable=true`，`createTableDDL` 于是给主键列加了 `DEFAULT NULL`。修：主键列不写 DEFAULT 子句（实测该形状下 MySQL 隐式存为 NOT NULL，各家均接受）。
- **MySQL 注释与索引从来没成功过**：`setCommentDDL`/`createIndexDDL`/`dropIndexDDL` 用 `designerIdent` 统一双引号，live 8.4 报 ERROR 1064（`ALTER TABLE "mi1" COMMENT = '…'`、`CREATE UNIQUE INDEX "mi1_x" ON "mi1" ("grp")`）。修：这三条**执行路径**改走 `sqlIdent`（MySQL 反引号、MSSQL 方括号、其余 ANSI）。顺带发现注释文本里的反斜杠被 MySQL 当转义吃掉（`a\b` 存成 `ab`），`commentLiteral` 现按方言决定是否双写。
- **表设计器的 ALTER/ADD 在三家全部被拒**：原代码把 PostgreSQL 的 `ALTER COLUMN … TYPE` 发给所有非 MySQL 引擎，实测 MSSQL Error 102、Oracle ORA-01735、DM8 Error -2007；`ADD COLUMN` 同样被 MSSQL（156）和 Oracle（ORA-03050，`COLUMN` 是保留字）拒绝。修：`designerModifyStmt`/`designerAddVerb` 按各家实测形状生成（mssql `ALTER COLUMN c T`、oracle `MODIFY (c T)`、dm `MODIFY c T`）。
- 新增 `ident.go` 作为**全应用唯一的标识符引用规则**（`sqlIdent`/`sqlTable`），`syncIdent` 与导出器都改为调用它，避免三处规则各自漂移。

### 顺带纠正的自身错误（铁律：不许假绿）

- `TestDDLLiveDesignerAlter` 首版**只记录不断言**（服务器拒绝也照样 PASS），是我自己造出的假绿。重写为：执行生成的 DDL，失败即 `t.Fatalf`，再查各家**自带字典**确认宽度已改、新列已存在。
- 该测试的断言刻意**不走应用的目录读**，因为下面两条内核缺陷会让断言测错东西。
- 另有两处是我测试自身的 bug（读回查询未加引号、DROP 未加引号导致残留表），已修正并记录原因，未改代码去迁就测试。

### 新查出的内核缺陷（本客户端无法修，已定位到行）

- **DM8 列目录查不到带引号小写名**：`dbcore/dm/catalog.go:34-35` 把 schema 与表名参数 `strings.ToUpper` 后才查字典，而本应用建表一律加引号，DM8 因此**区分大小写存储**（`user_tables` 里确实是 `zz_ddl`）。实测 `ListColumns` 对 `zz_ddl` 与 `ZZ_DDL` **两种拼写都返回 0 列**——没有任何参数能查到；而调用方传回的正是 `ListTables` 给出的存储拼写，是配方自己把它改坏的。同一驱动内还自相矛盾：`ListIndexes` 委托 Oracle 配方（`dm.go:60-63`，不大写化），所以同一张表索引能匹配、列匹配不到。内核契约测试抓不到它，因为 `contract_test.go:53-56` 的夹具自己把名字 `ToUpper` 了，带引号小写路径在现有契约下不可达。后果：DM8 上设计器建的表可以浏览、却读不到列类型，于是网格的加行/删行/批量编辑都会拒（"无法定位主键"）。同步的重跑也因此无法去重（改为断言"数据未被改动"）。
- **MSSQL 上报的 nvarchar 长度被折半**：`dbcore/mssql/mssql.go:502` 对 `nchar/nvarchar` 做了 `CHARACTER_MAXIMUM_LENGTH / 2`，但实测该列**已经是字符数**（`nvarchar(200)` → 200；`sys.columns.max_length` 才是字节 400）。于是 `nvarchar(200)` 的列在目录里显示为 `nvarchar(100)`。该 `/2` 有回归测试锁着（`TestSqlTypeExprUnicodeLengthHalved` 是**纯文本断言**，从不连服务器），说明当初是照 `max_length` 的语义写的，用错了列。还有一条数据截断路径：结构迁移脚本生成器把目录上报的类型原样写进目标 DDL，源端 `nvarchar(200)` 生成出 `nvarchar(100)` 的目标列。
- **插件连接一律读不到索引与外键**：`dbcore/plugindriver/conndriver.go:404-412` 对 `ListIndexes` 与 `ListForeignKeys` 都直接返回 `ErrNotSupported`，实测 MSSQL 与 PG 都是"索引在服务器字典里、`describeTable` 报 0 个"。即结构页的**索引与外键两个页签**在所有插件引擎上都是空的（SQLite 内置连接不受影响）。插件元数据通道共 14 个（triggers/checks/partitions/…），恰好缺这两个——触发器、CHECK、分区都因有通道而正常，反衬这是漏掉而非引擎语义（Trino 的空才是引擎不建模）。

**已知限制（如实记录，不在本次范围）**：① 上述三条内核缺陷需提到 dbcore 侧修（本仓库 `viva-local/` 只放 UI 框架副本，不含内核）。**报告全文已写好**：`docs/upstream-dbcore-issues.md`——每条含英文标题、严重级别、真机复现步骤（SQL 与字典查询）、根因代码引用、为什么既有测试抓不到、建议修复（含兼容性考量：DM8 的修法不能盲用 `UPPER(TABLE_NAME)=UPPER(:t)`，同一 schema 下两种拼写可共存会双命中）、对宿主的影响面，以及一张待登记的跟踪表。② ~~`designerIdent` 仍是统一双引号，MySQL 上表设计器、CHECK/外键 DDL、分区浏览、改名、迁移脚本（`ddlgen.go`）都会失败~~ **已在下一节专项解除**（dialect 已贯穿全部 DDL 生成器，MySQL 设计器真机通过）。③ MySQL 的 `TEXT` 列无法直接建索引（需前缀长度，Error 1170），是引擎规则；索引测试改用有界 varchar 并写明理由。④ 市场签名链、i18n 清单扩批、`plugCat`/`plugExt` 双请求三条沿用上一批记录，未变。

## 日志（2026-12-16）：三条内核缺陷报告成文

把上一批定位的三条内核缺陷整理成可提交的报告：`docs/upstream-dbcore-issues.md`（跟踪表 + 三份全文）。成文前补做的核实：读全 `columnsRecipe` 确认发出的 WHERE 子句；发现 DM 驱动内**列与索引两条路径对大小写处理不一致**（列大写化、索引走 Oracle 配方精确匹配），进一步证明 `ToUpper` 是笔误而非约定；发现 `contract_test.go:53-56` 夹具自己把名字大写化——内核测试套件的结构性盲区；发现 `ListForeignKeys` 与 `ListIndexes` 同形（`conndriver.go:410-412`），影响面从"索引页签"扩大到"索引+外键两个页签"；确认插件 `Call` 通道是通用的（`plugindriver.Driver.Call` 收任意 method 名），因此缺陷③的修复建议里写明了"内核补通道 + 插件端一行直通"的最小路径。本轮纯文档改动，无代码变更。

## 修复日志（2026-12-16）：dialect 贯穿全部 DDL 生成器（上一批限制②解除）+ 空值性矩阵实测

上一批把 `designerIdent` 的"MySQL 统一双引号"记为待办专项。本批完成它：`designerIdent/designerTableName/designerColumnDef/designerAddDef` 收 dialect 并委托 `ident.go` 的 `sqlIdent/sqlTable`（MySQL 反引号、MSSQL 方括号、其余 ANSI，全部实测于真机），贯穿**每一条执行路径**：表设计器（designer.go）、CHECK（checkfk.go）、注释残留分支（comment.go）、外键（indexfk.go）、迁移脚本（ddlgen.go）、维护动作（maintenance.go——`Build` 闭包按引擎捕获 kind）、分区浏览（partition_ui.go）、改名（renametable.go）、VQB 生成与 JOIN 建议（vqb.go/joinhint.go/vqbdrag.go）、CSV 导入建表（db.go `createTableForImport`——原来恒发 `TEXT`：MSSQL 上**静默把中文存成 `?? ?`**，Oracle 上直接 ORA-00902 拒建；现按 `syncTargetType` 映射并同走 `sqlIdent`）。`enumTypeDDL` 例外并写明理由：`CREATE TYPE … AS ENUM` 是 PostgreSQL 独有语句，ANSI 双引号正确，不经引擎分支。

**空值性矩阵（真机实测，四个临时探针测完即删）**——改变列类型时各引擎对 NOT NULL 做什么：
- **MSSQL / MySQL：裸类型变更静默把 NOT NULL 变成可空**（实测 `is_nullable` 翻转）——所以子句承重：草稿要 NOT NULL 时**必须**重述，哪怕原列已是 NOT NULL（重述被接受，实测）。
- **Oracle / DM8 / PostgreSQL：裸类型变更保留原空值性**（实测 N→N / NO→NO）——草稿改了空值性却不被说出就是静默忽略，所以**只在真的翻转时**发子句：Oracle/DM 用 `(c T NULL)` / `(c T NOT NULL)`，PG 在同一 ALTER 加第二动作 `SET/DROP NOT NULL`（组合语句实测双向可翻转，`designerStatements` 的切分器保持整句不拆）。
- **冗余子句必须不发**：Oracle 对已可空的列发 `MODIFY (c T NULL)` 直接 **ORA-01451**（"column to be modified to NULL cannot be modified to NULL"）——这是真机 designer 测试抓出来的：flip-only 第一版按草稿发子句，Oracle step1 即被拒，证明函数必须同时拿到**草稿与原列**的空值性才能决定发不发。`designerModifyStmt` 因此收 `o dbcore.ColumnInfo`。
- DM8 分区名本轮复测（裸名与带引号名皆可，沿用既有 bareIdent 特例不变）；MySQL `PARTITION (\`p2024\`)` 实测接受、双引号形态实测 1064。
- 顺带修正 `syncTargetType` 的 MSSQL 分支：`CHAR(n)` 早前被统一映射成 `nvarchar(max)`/`nvarchar(n)`——定长语义丢了；现映射 `CHAR→nchar`（无宽度时 `nchar(1)`）。

**真机验证**：`TestDDLLiveDesignerAlter` **不再跳过 MySQL**，并新增第二步"翻转空值性 + 字典读回"：五引擎全通过（mssql `[dbo].[zz_alt]`、mysql `` `dbcore`.`zz_alt` ``、oracle/dm `"SYSTEM"/"SYSDBA"` 引号形态逐台打印、读回 `user_tab_columns`/`sys.columns`/`information_schema` 验证宽度与 NOT NULL 都落）。其余四个 live 套件（CreateTable/Sync/Index/Comment）× 五引擎一并复跑通过。

**测试更新**：`TestDesignerModifyStmt` 扩为矩阵——{草稿可空/NOT NULL/PK} × {原可空/NOT NULL} × 五引擎，覆盖"无翻转""两个翻转方向""PK 免疫"；`TestDesignerDDLChangeType` 按 flip-only 规则回到裸 TYPE（basicColumns 的 name 本就可空，无翻转不发子句）；checkfk/ddlgen/partition/vqb/joinhint/mysql_comment 各测试更新为按引擎引号形态并写明真机依据；`mysql_comment_test.go` 新增 `TestMySQLCommentDoublesBackslash`（MySQL 把注释里的 `\ ` 当转义吃掉，实测 `a\b` 存成 `ab`，现仅 MySQL/ClickHouse 双写反斜杠、其余引擎原样——双向都有断言）。

**验证与规模**：`go build` / `go vet` / `viva vet` / 全套两遍 / `-race` 全绿，gofmt 干净（本轮修掉 vqb.go 缩进与 joinhint_test.go 被 PowerShell 写成 CRLF 的两处）。测试 949→960。live 套件受 `build/.ddl-live` 门控，未布防时正常 skip。

~~**新已知限制（如实记录）**：DuckDB/Trino/ClickHouse 的设计器类型变更仍走 PG 风格回退、不发空值性子句~~ **已在下一节逐引擎真机补完**（三家各测出不同形态）。

## 修复日志（2026-12-16）：DuckDB / ClickHouse / Trino 真机批次——目录读与设计器 DDL

上一节把这三家记为"未实测"，本批逐台补齐。过程中查出一个比设计器更根本的缺陷，修好后三家才第一次真正可用。

### 缺陷一（最严重）：三家引擎的目录读恒为空，且**没有报错**

**根因在我们自己的插件里**，不在内核：内核的连接态线协议不携带 schema（`ConnRef` 只有 id，`ConnTableRef` 只有 id+table），插件 `viva-sqlplugin/main.go` 于是把空串直接下发给驱动。这对**把空名解析成默认作用域**的引擎是对的（PG 的 `current_schema`、MySQL 的当前库、MSSQL 的 dbo、Oracle/DM8 的登录 schema，五台真机此前全部验证通过），但对三家**静默匹配不到任何行**：

- DuckDB：`information_schema.tables` 按空 `table_schema` 过滤 → 0 行（它的默认作用域是 `main`）
- ClickHouse：`system.tables` 按空 `database` 过滤 → 0 行（作用域是连接开的库，此处 `default`）
- Trino：`ListTables` **强制要求 catalog**（内核直接报 `trino: 需要一个 catalog 名`），空串连跑都跑不了

**后果**：对象树没有表、结构页没有列、表设计器拿不到草稿、网格增删改全部拒绝——而服务器上那张表就在那里。这正是铁律一禁止的"把没有说成零"的镜像：**把有说成零，且不报错**。

**修法**：插件在 `Open` 时把连接的作用域记下来（`catalogScope`），列表/列查询时用它替代空串；**未列出的引擎仍发空串**（不动已经验证通过的路径）。

### 缺陷二：ClickHouse 的建表向导从来跑不通

`createTableDDL` 不追加 `ENGINE =` 子句，而 CH 建表必须指定引擎——真机 24.8 答 `Error 42: ORDER BY or PRIMARY KEY clause is missing … storage MergeTree requires …`。修：CH 分支追加 `ENGINE = MergeTree` + `ORDER BY`（有主键草稿则用主键列，否则 `ORDER BY tuple()`，后者实测有效）；CH 也没有 `PRIMARY KEY` 子句，故不放表级主键。其余引擎断言**未**获得该子句。

### 三家设计器形态（全部真机实测，各台不同）

- **DuckDB**：解析 PG 的 `ALTER COLUMN … TYPE`，但**一条 ALTER TABLE 只允许一个动作**（实测 `Parser Error: Only one ALTER command per statement is supported`），所以 PG 那种逗号连接的空值性动作在此被拒。改为**第二条语句**（`SET/DROP NOT NULL` 单用实测双向可翻转），`designerStatements` 本就按换行切分，写守卫仍然逐句生效。
- **ClickHouse**：**没有 NOT NULL 关键字**（实测 `ADD COLUMN … NOT NULL` 是解析错误），空值性**就是类型包装**：`String` 拒 NULL、`Nullable(String)` 接受。故草稿的空值性走 `wrapNullable`（双向实测通过），改列用 `MODIFY COLUMN`，加列不再拼 `NOT NULL`。
- **Trino**：解析器只接受 `ALTER COLUMN c SET DATA TYPE t`（`TYPE`、`DROP NOT NULL` 都被 `ParsingException` 拒绝）。**能否执行取决于 connector**：memory catalog 答 `This connector does not support setting column types`。语句按 Trino 语法生成，connector 的拒绝如实按原样呈现——不给一个"看起来能跑"的替代形态。

### 真机验证

新增 `ddl_catalog_live_test.go`（`TestDDLLiveCatalogScopeThreeEngines` + `TestDDLLiveDesignerThreeEngines`，同样受 `build/.ddl-live` 门控）：

- 目录读：三家 `tableColumns` 全部 `ok=true` 且列名/类型/可空性正确（DuckDB `id:INTEGER`、CH `id:Int32`、Trino `id:integer`）
- 设计器：DuckDB 与 CH 两步 DDL **均执行成功**，并用各台字典确认空值性**双向真的翻转**（`NO`→`NULL`/`Nullable(...)`→回）；Trino 断言"拒绝且理由含 `does not support`"，并确认失败后表状态未变（无半应用）
- 探针（已删除）逐台打印了测量前后的字典，`ENGINE`/`ORDER BY`、`Nullable()` 包装、`SET DATA TYPE` 的接受性均有据

**测试**：新增 3 个离线单测——`TestNullableTypeWrapped`（包装规则 + 其它引擎不被动）、`TestDesignerThreeEngineShapes`（三家各自形态 + "未实测的别发"）、`TestCreateTableClickHouseNeedsEngine`（CH 必须有引擎、无主键时 `ORDER BY tuple()`、其它引擎不得获得该子句）。`ddlIntType`/`ddlTextType`/`ddlWideType`/`ddlIndexableType` 补三家拼写。

**顺带记录的环境教训**：WSL 发行版空闲回收会让**全部引擎端口**同时失效（Azure 侧 `Test-NetConnection` 甚至会命中过期转发条目而误报可达）；`docker start` 后**必须从 Windows 侧真实连一次**才能确认可用，容器内部自检通过不算数（本轮 CH 就出现过"容器内 `clickhouse-client` 正常、宿主 9000 握手 EOF"）。ClickHouse 官方镜像的 `default` 用户默认只允许容器内回环，宿主映射端口会得到**误导性的 "password incorrect"**——只有给测试容器放开 `users.d` 网络限制才能在宿主侧连。

**仍未做（如实记录）**：① Trino 的 DDL 能力随 connector 而变，本批只实测了 memory catalog；Hive/Iceberg 等未测，故不为其定制语句。② Trino 无 `PRIMARY KEY` 语法（实测），建表向导在 Trino 上不能声明主键——这是引擎事实，不是缺陷，但向导的"主键"勾选在该引擎上缺少说明文案，留作体验项。③ ClickHouse 的 `ORDER BY` 目前取主键列，若用户需要按别的列排序需用 SQL 手改——引擎的排序键语义比"主键"宽，向导暂不区分。VQB 的 `vqbQualified` 对点分名字按段引用，Trino 的 catalog.schema 三段名不在本轮范围。

### 补充（同日）：插件 module 的测试此前在 CI 与发布构建里都不执行

`cmd/viva-sqlplugin` 是**独立 Go module**（自己的 go.mod），所以根目录的 `go test ./...` **永远进不去**——该包里的全部测试（目录列表去重、以及本节修的 `catalogScope`）在 CI 与 `build-release.ps1` 里**从未运行过**。这与"插件二进制在该跑测试时还不存在，导致 bundled-plugin e2e 恒 skip"是同一类假绿：套件全绿，但整块代码没被验证。

已补两处门禁：CI 新增 `Test the SQL plugin module`（`go vet ./...` + `go test -count=1 ./...`，带 Push/Pop-Location 与 GOWORK=off，与既有插件构建步骤同形）；`build-release.ps1` 的插件段在 `go build` 前补 `go vet` + `go test`。两处均已本地执行通过（`ok … cmd/viva-sqlplugin`）。

**顺带查明一个环境现象（非本项目缺陷）**：`build-release.ps1` 无 BOM，PowerShell **5.1** 的 `Parser::ParseFile` 会按本地 GBK 代码页解码中文注释而报解析错误；用 UTF-8 读取则完全正常，且 `git show HEAD` 的**原始版本在同一环境下报同样 5 个错误**——即该现象先于本批存在，不是本次编辑引入。本机只有 PS 5.1（无 `pwsh` 7）；该脚本在 CI 里由 `pwsh` 运行，未受影响。

## 修复日志（2026-12-16）：Trino 建表与整库同步端到端（上一批限制的残留）

上一批把 Trino 记为"无主键语法（向导缺说明文案）"。实测那不只是文案问题：**SQLite → Trino 的整库同步完全跑不通**。本轮按"跑不了的配方比没有配方更糟"逐条修掉，直到端到端跑通——过程中查出**五个**缺陷，全部真机 476 实测。

### 修掉的五个缺陷（按暴露顺序，每一个都挡住同步）

1. **主键泄漏进 Trino 的 CREATE**：同步把源端列（带主键）喂给 `createTableDDL`，发出 `PRIMARY KEY` 子句；Trino 语法里**没有**这一句，实测解析器把它当成列类型：`Unknown type 'KEY("id")'`。修：`keyClauseSupported` 为 Trino 返回 false，`createTableDDL` 与向导勾选框共用它（**键列被丢弃时，`NOT NULL` 仍按草稿保留**——不能因为写不出主键就让列悄悄变可空）。
2. **Trino 没有 `TEXT` 类型**：源端 `TEXT` 原样下发 → `Unknown type 'TEXT' for column "name"`。这与之前修的 MSSQL/Oracle `TEXT` 是同一类缺陷，Trino 被漏了。修：`syncTargetType` 的 Trino 分支把文本族映射为 `varchar`（有宽度则 `varchar(n)`）。
3. **Trino 拒绝显式 `DEFAULT NULL`**：可空列的 `DEFAULT NULL` → `ParsingException: mismatched input 'DEFAULT'`；而省略裸列本就默认 NULL，所以省掉不损失任何语义。修：`explicitNullDefaultSupported` 仅对 Trino 抑制该子句。
4. **Trino 拒绝语句末尾分号**：`mismatched input ';'`。实测同一语句带分号失败、不带成功（经 `execOne` 同一次调用）；`runScript` 之所以"看起来能过"是因为它按分号切分语句。修：`statementSemicolonSupported` 仅对 Trino 省略末尾分号。
5. **Trino 的 CREATE 必须 catalog.schema 限定**：表名是裸的 → `Table 'memory.default.zs' does not exist`。修：新增 `targetCreateSchema`（只在 Trino 上给出 `catalog.schema`，其它引擎保持空串不动已验证路径）；`syncCreateDDLIn`/`syncSelectKeysSQLIn`/`syncTableName`/`syncInsertRows`/`collectTargetKeys`/`countTableRows` 都带上它。

### 顺带修掉的两个通用缺陷（不只影响 Trino）

- **点分 schema 被当成一个标识符加引号**：`createTableDDL` 把 `"memory.default"` 整体引用成一个名字（应为 `"memory"."default"`）。单独看是 Trino 的形态，实际是通用拼写 bug，已按点分段引用修掉。
- **数值列一律以文本绑定**：同步对非 BLOB/BOOL/TIME 列都绑 `ValText`，宽松引擎接受、**严格引擎直接拒绝**（Trino：`Insert query has mismatched column types: Table: [integer, …], Query: [varchar(1), …]`）。修：按**目标列声明类型**走 `bindValue`（网格写入用的同一个转换器）——整数绑 `ValInt`、浮点绑 `ValFloat`、精确数值（`DECIMAL/NUMERIC/NUMBER`）保留数字串绑 `ValDecimal`（`bindValue` 的既有设计，避免 money 列被 float64 舍入）。非数字文本回退文字，由服务器如实报错而不是丢值。

### 真机验证

新增 `TestDDLLiveSyncIntoTrino`（门控同 `build/.ddl-live`）：SQLite 源 → Trino 端到端，断言**建表成功、3 行含注入串逐字节落地、目录读回 3 列、重跑收敛（inserted=0, skipped=3）**。实测输出：`created=true inserted=3 err=""`，读回 `[[1 O'Brien] [2 it's; DROP TABLE q1; --] [3 中文 test]]`。

另加三个离线单测：`TestSyncIntoTrinoShapes`（五个 Trino 形态 + 断言 PG 未受影响）、`TestTargetCreateSchemaOnlyForTrino`（只有 Trino 需要 schema、无 catalog 时留空让驱动报错）、`TestSyncBindsNumbersByDeclaredType`（按声明类型绑定：int/float/decimal/非数字文本）。

**顺带确认一条既有设计**：写上面第三个单测时我一度断言 `NUMERIC(12,2)` 绑 `ValFloat`，测试失败；核 `bindValue` 后发现它**故意**绑 `ValDecimal`（注释写明 "float64 would silently round a money column"）——是**断言写错**，改断言，不是改代码。

**仍未做（如实记录）**：① Trino 只实测 memory catalog；`SET DATA TYPE` 在 memory connector 上被拒（"This connector does not support setting column types"），语句按 Trino 语法生成、connector 拒绝如实呈现，未为其造替代形态。② Trino 无主键语法——向导的"主键"勾选按其能力隐藏（`keyClauseSupported`），不是缺文案。③ Trino 上表名必须以 `catalog.schema` 限定，`targetCreateSchema` 只在 profile 有 `Database`（catalog）时生效；profile 缺 catalog 时保持空串，由驱动的 "trino: 需要一个 catalog 名" 如实报错。

## 修复日志（2026-12-16）：对象树点击没反应（视图分支缺失 + 切换连接不刷新目录）

用户报："点击树里的表没反应"。查下来是**两个互不相干的原因**，都出在界面这一层。

### 原因一：视图（view）行的点击根本没有分支可走

`tree.go` 里处理树行点击的 switch 只有 `case treeTable`，**没有 `treeView`**。视图行在树里照常显示（图标、名字、层级都对），但点击时落不到任何分支——用户看到的是"行被选中了，数据页纹丝不动"。视图就是一条 SELECT，本该跟表一样能浏览数据。

修：`Toggled`（展开列）与 `Chosen`（点击）两处都补 `treeView`，与 `treeTable` 共用同一条路径。

### 原因二：切换活动连接后目录不刷新，点击落到错的连接上

工具栏的连接下拉框（`layout.go` 的 `ui.Select`）**直接写 `m.activeKey`，没有任何副作用**。切换后：

- 对象树仍是**上一个连接**的目录（`m.schemas` / `m.tree.rows` 没重建）；
- 而点击树里的表时，`m.openTable` 用的是 **`m.activeConn()`**——也就是**新连接**。

于是用户点了旧连接的表，新连接里没这张表 → 查不到 → 界面上什么都不发生。**这正是"点击没反应"的样子**：树是旧的，查询是新的，两者对不上，且没有任何报错。

修：新增 `m.switchConnection(name)`——清掉旧连接的目录/结果/浏览/结构状态，先用该连接的**缓存目录**播种（树立刻画出来），再从服务器刷新（`startLoad`）。下拉框检测到值变化后调用它，`disconnect` 换到另一个存活连接时也走同一条路径（原来那里是一份不完整的清理：清了 `m.schemas` 却没清 `m.tree`）。

### 顺带的可测性重构：把点击分发从绘制里抽出来

点击分发原本写死在 `renderCatalogTree` 的 `Chosen()` 分支里，没法单测——**无头驱动的合成点击落不到 Viva 的 Tree item ID**（实测：普通表也点不中，所以这与本轮修复无关，是测试手段的边界）。

抽出 `m.treeChoice(i int) func()`：返回该行点击对应的动作闭包，绘制里 `c.After(act)` 延后执行，测试里直接调用闭包。这条路由（行种类 → 动作）从此可测。

新增 5 个测试：`TestTreeChoiceOpensView`（点视图能浏览出 2 行真实数据）、`TestTreeChoiceOpensTable`、`TestTreeChoiceIgnoresNonActionableRows`（越界/无动作的行不炸不误动）、`TestSwitchConnectionReloadsCatalog`（切换后旧表消失、新表可点、旧浏览状态清空）、`TestSwitchConnectionIgnoresUnknown`（切到不存在的连接不发起目录加载）。

**门禁**：`go build` / `go vet` / 全套 ×1（28.3s）/ 插件 module / `-race`（61.2s）/ gofmt 全绿。

### 八引擎真机回归（同日，欠账补齐）

容器（`dbcore-mssql` / `dbcore-oracle` / `dbcore-pg` / `dbcore-mysql` / `dm8` / `ch-probe` / `trino-probe`）全部在跑，**Windows 侧七个端口逐一实测可达**（容器内自检不算数——WSL 端口转发会失效，必须从宿主建连）。全部真机用例通过：

- `TestDDLLiveCreateTable`（mysql / mssql / oracle / dm / pg）：五引擎建表端到端；DM8 仍如实记录"内核把参数大写、大小写敏感表名查不到"。
- `TestDDLLiveSyncToEachEngine`（五引擎）：`created=true inserted=4`；DM8 的重跑**正确拒绝**并保留 4 行原样（无主键不去重）。
- `TestDDLLiveIndexRecipe` / `TestDDLLiveCommentRecipe` / `TestDDLLiveDesignerAlter`（五引擎）：索引与注释配方、设计器改列（含空值性翻转）逐条真机跑通。
- `TestDDLLiveCatalogScopeThreeEngines`（DuckDB / ClickHouse / Trino）：三家目录读取——`id:INTEGER / id:Int32 / id:integer` 与 `note:VARCHAR / note:String / note:varchar(80)`，确认各方言的类型原样上报。
- `TestDDLLiveDesignerThreeEngines`（三引擎）：DuckDB 与 ClickHouse 的空值性**按草稿落地**；Trino 由 connector 如实拒绝（"This connector does not support setting column types"）。
- `TestDDLLiveSyncIntoTrino`：SQLite → Trino 端到端同步（建表 + 3 行含注入串逐字节落地 + 重跑收敛）。

**环境坑（记录）**：WSL 后台的保活循环（`wsl.exe -e sh -c "while true; do sleep 30; done"`）退出后，WSL 会带着容器一起重启（容器 `Up 10 seconds`，Trino 的 health 还在 starting）。端口转发要等 WSL 重新建立——实测约 20 秒后七个端口全部恢复可达。容器本身带 restart policy，**不需要手动 `docker start`**。

## 修复日志（2026-12-17）：对象树点击/hover 全灭——行内容 Hit 遮蔽行身份（**更正上一节的判断**）

用户澄清后重新定位：**不是"点击没反应"，而是"鼠标停在行上没有选中（没有 hover 高亮）"**。上一节记的 `treeView` 分支缺失与切换连接不刷新目录**都是真缺陷，但都不是这个症状的原因**——更正如下。

### 真正的根因：行内容自带的 Hit 把行身份遮住了

指针解析的规则是「同层内**最后声明**的命中获胜」（`viva-local/internal/interaction/focus.go`）。而一行的声明顺序由绘制引擎固定（`viva-local/ui/paint.go`）：

1. 节点自己的 Hit；
2. `Draw` 回调（`components.Tree.Item` 在这里声明**行的 hit**）；
3. **子节点**（应用的行内容——`row.Hit(ui.ID(c), "obj-…")`，为右键菜单而生）；
4. `DrawOver` 回调。

内容 Hit（3）声明在行 Hit（2）之后 → **内容赢**。后果一次解释全部现象：

- `components.Tree` 的 hover 判定是 `canvas.Hovered() == item.ID`——指针下解析出的是内容 ID，**永远不相等 → 整行没有 hover 高亮**；
- 点击目标同样是内容 ID，`canvas.Clicked(item.ID)` 永远为假 → **`Chosen()` 永不触发，点表就是没反应**；
- 而 schema 行与列行**没有内容 Hit**，它们一直是好的；table/view/组/元数据叶子行全坏——与截图里出问题的正是 `customers`（表）完全吻合；
- 数据页里那张表能打开，是因为**连接后自动重开上次浏览的表**（`deferredOpen`）——它掩盖了"树行点击从来不能用"这一点；
- 我的无头点击测试当初也失败，我当时误判为"测试手段的边界"——**那其实就是这个缺陷本身**，测试是诚实的。

### 修法（viva-local 最小改动 + app 配合）

框架 `viva-local/ui/tree.go`：

1. 行内容回调签名改为 `func(i int, row Box)`：把**行 Box**交给应用，并让行 Box 用 `Hit(item.ID, label)` 携带行身份；
2. 新增 `paintOver`（走 `DrawOver`）：在内容声明**之后**重新声明行的 hit（分支行从 chevron 右侧起，与组件自身几何一致），把指针从内容手里夺回给行。

app `tree.go`：

3. 删掉三处内容 Hit（`obj-…` / `enum-…` / `part-…`），右键菜单（`treeRowContext` 及各行内联菜单）改为绑定**框架传入的 row Box**——菜单、hover、点击、选中从此共用同一个身份（`item.ID`），不会再分叉；
4. 无障碍名也随之变好：行 hit 的标签是 `treeRowLabel`（如 `notes_v (视图)`），取代了此前 `obj-main-notes_v` 这种内部命名。

### 测试

- `TestTreeClickOpensView`：**真实鼠标点击**树行 → 数据页出现视图的 2 行。**修复前必失败**（这正是缺陷本身），修复后通过——回归证明；
- `TestTreeClickMovesSelection`：点 `one` → 该行 `TreeNode.Selected` 为真，且未点的 `two` 不为真（选中状态真的迁移了，这正是用户报的"没选中"）；
- `TestTreeRightClickOpensMenu`：右键行 → 菜单出现（`打开数据`）→ 点它 → 浏览生效（菜单从内容 Hit 迁到行 Box 后仍然工作）；
- 既有 `TestTreeChoice*`（分发逻辑）与 `TestSwitchConnectionReloadsCatalog` 继续覆盖 `treeChoice` 与切换连接路径。

`viva-local/README.vivastudio.md` 的改动表已补这一条。另需注意：**上一节的 `treeView` 分支与 `switchConnection` 保留**——它们各自修的是真缺陷（视图行此前完全没有分发分支；换连接后目录确实不刷新），只是不是"没选中"的原因。

## 修复日志（2026-12-17）：市场安装链落地（2026-12-15 已知限制② 的专项）

处理 2026-12-15 记录的五格市场链欠账。**先纠正一条我自己写下的假设**：那五条里的"`directoryDigest` 只查格式不比对"当时被我当成待修缺陷，读了 L0 契约与 publishgate 之后不成立——它是 `HashDirectory(发布方的构建目录)`，在 sign/SBOM/provenance 全过之后由 publishgate **最后一步**算出来的（`plugin-runtime/conformance/publishgate/v2.go:177-183`、`workspace-spec/schema/supply-chain-attestation.schema.json:49`），而客户端只拿到**单个文件**，按契约**无法复算**。硬做"比对"等于拿一个算不出来的东西假装校验；正解是如实标注：`pluginProvenanceText` 的标签改为「目录摘要（发布方构建目录，客户端无法复算）」，`TestProvenanceDoesNotClaimDirectoryDigestVerified` 把这条钉住。其余四格确实能修且该修，全部落地：

- **落盘名穿越（安全缺陷，本批最严重）**：`pluginFileName` 把远端目录的 `engine`/`version` 直接拼进 `filepath.Join(dir, …)`，而 `Join` 会清掉 `..`——一条 `{"engine":"evil/../../x"}` 就能把 exe 落到插件目录**之外**。SHA-256 与签名都救不了这一点：它们证明字节，不证明落点。修：新增 `unsafeNameSegment`/`validateCatalogIdentity`——挡的是**路径**不是格式（`/` `\` `:` `*` `?` `"` `<` `>` `|`、控制字符、首尾点一律拒；`1`、`1.0.0-rc1`、无版本号照旧可用），两种目录形状都在**解析期整目录拒绝**（与"kind 未知即拒绝"同一条规则：一个坏条目不该悄悄混进市场）；`downloadPlugin` 另加第二道复核，最终路径不在插件目录内即拒绝，且**发生在写盘之前**——调用方可能不经解析层（手填路径、将来新增的入口）。
- **market 形状 `engine` 不小写归一**：legacy 形状归一、market 形状不归一，同一份目录会因形状不同给出不同结果（`selectCatalogEntry` 是精确匹配）。修：market 分支同样 `strings.ToLower(strings.TrimSpace(...))`。
- **`compat=true` 硬编码**：下载路径写死兼容窗口常开，`parsePluginCatalog` 的 `requireAttestation` 开关从界面根本到不了。修：新增 `settings.pluginRequireSignature`（**默认开＝行为不变**，既有未签名目录照样能装——关窗是用户的决定，本批不替他改默认值）；`plugCatKey` 带 `requireSig`、`fetchPluginCatalog` 透传，关窗后缺信任包的条目解析期与安装期都拒。
- **信任根无装配点**：`NewEd25519Verifier`/`LoadAllowList` 此前**只有测试在用**，实际永远只跑 `structuralSignatureVerifier`——链是断的，界面却像装好了。修：新增 `plugintrust.go`：`capturePluginTrust(信任根路径, 是否要求签名)` 在窗口线程读设置、装配真验证器，返回**不可变策略快照** `pluginTrust`；快照随 `plugDlKey` 进 worker，worker 既不回读模型字段也不读包级变量（`plugAttestation` 的同一份数据竞争教训，见 2026-12-15 节）。装配失败一律 **fail-closed**：`downloadPlugin` 在**下载之前**就以「信任根未装配」拒绝（测试断言服务端一次都没被请求），而不是退回结构校验。没配信任根时界面直说「不做签名运算」，不把没验签显示成已验证。

**测试（971→979，+8，全部经真实代码路径）**：`plugintrust_test.go`——① 穿越拒绝（6 个恶意形状 + 4 个合法反例，含"版本号不是 semver 也算合法"）；② market engine 归一且归一后仍选得到；③ **绕过解析层直接喂 `downloadPlugin`** 的越界落点拒绝，断言目标文件不存在、插件目录零残留；④ 兼容窗口双向——关窗报「兼容窗口已关闭」，开窗后拒绝理由换成「一致性检查」（**理由换了才证明窗口真的开着**）；⑤ 信任根三态（未配置／文件读不出来／装配成功）；⑥ **真 Ed25519 端到端**——白名单外的 key 签的包被拒，合法签名一路走到协议 v1 门禁才停，证明签名运算真跑过而不是被跳过；⑦ 状态文案诚实性；⑧ 溯源面板不得把目录摘要说成已校验。

**验证**：`go build` / `go vet` / `viva vet`(v0.6.5) / 全套 `-count=1`（32.4s）/ `-race`（76.4s）全绿；`TestTranslationCoverage` 通过——`plugintrust.go` 进覆盖清单，另把 `plugincatalog_attestation.go`、`plugincatalog_signature.go` 一并纳入（它们的错误文案本来就上屏，登记文案而不登记文件，下次改文案仍会漏），新登记 30 条词条（本批把 `plugintrust.go`、`plugincatalog_attestation.go`、`plugincatalog_signature.go` 三个文件纳入覆盖清单，它们的全部 CJK 字面量现由 `TestTranslationCoverage` 逐个核对）。
既有 4 个 `downloadPlugin`、11 个 `verifyAttestation`、1 个 `fetchPluginCatalog` 调用点随签名更新，**断言语义未改**。

**已知限制（如实记录）**：① 信任根文件由用户自备，客户端不内置任何发行方公钥，也没有首次运行的信任引导——没配就是不做签名校验（界面已写明，不是暗坑）；② 兼容窗口默认仍开；③ `plugCat`/`plugExt` 仍是两个独立 effect，同一 URL 各发一次 GET（2026-12-15 限制④ 未动）；④ `sbom.uri` 与 `provenance.sourceRepository` 只校验字段齐全与摘要格式，**不抓取、不比对**——真核对 SBOM 内容需要第二份下载与新的策略决定；⑤ 本批全部在客户端侧，L0 契约与 publishgate 未改：若要让 `directoryDigest` 变成客户端可校验项，需内核/spec 侧改成"制品集合摘要"，另案。

## 验证日志（2026-12-17）：八引擎真机回归复跑（M10）——25 项 live 全绿

上一批（12-16）之后宿主又改了绑定/导出/DDL/树三层，live 套件却一直没再跑过，于是这一轮
布防 `build/.ddl-live` + `build/.cross-sync-live` 全量复跑。**结论：9 台引擎、25 项 live 全部通过**，
跑完已撤防并复验（未布防时相关套件回到 SKIP —— 不给下一次普通 `go test ./...` 留红）。

| 套件 | 服务器 | 结果 |
|---|---|---|
| `TestDDLLiveCreateTable` / `SyncToEachEngine` / `IndexRecipe` / `CommentRecipe` / `DesignerAlter` | MySQL 8.4.13 / SQL Server 2022 / Oracle Free 23 / DM8 20241022 / PostgreSQL 16 | 全 PASS |
| `TestDDLLiveCatalogScopeThreeEngines` / `DesignerThreeEngines` / `SyncIntoTrino` | DuckDB / ClickHouse / Trino | 全 PASS |
| `TestDMLive*` ×8（Checks/Partitions/Sessions/Locks/KillSyntax/Monitor/Grants/Isolation） | DM8 20241022 | 8/8 PASS |
| `TestOraclePlanLive` | Oracle Free 23（`system/dbcore@51521/FREEPDB1`） | PASS |
| `TestMongoLiveThroughThePlugin` | `viva-mongo` | PASS |
| `TestClickHouseLiveThroughThePlugin` / `TestTrinoLiveThroughThePlugin` | ClickHouse / Trino | PASS |
| `TestSyncCrossPostgresToMySQL` | PG 16 → MySQL 8.4 | PASS |
| `TestBundledPlugin*` | 本地插件 `build/vivastudio-sqlplugin.exe` | PASS |

### 这一轮真正修掉的缺陷：两条「永远 skip」的 live 测试

它们既不失败也不报错，只是一直连不上服务器——这类东西比红更危险，因为它看起来"已覆盖"。

1. **`oracle_plan_live_test.go` 写死 `1521` + 口令 `"oracle"`**。本机 Oracle 容器发布在 **51521**、
   口令是 `dbcore`，所以「Oracle 图形化执行计划」这条真机测试在服务器天天在线的日子里
   **依然永远 skip**。改为 `VIVASTUDIO_LIVE_HOST` / `VIVASTUDIO_ORACLE_PORT` /
   `VIVASTUDIO_ORACLE_PWD` 可覆盖、缺省值对齐本机真机容器；仍连不上才 skip。
2. **`syncdb_cross_live_test.go` 写死 PG `5432` 且不带口令**。真机是 **55432** + 口令 `dbcore`，
   跨引擎 PG→MySQL 同步同样从未真跑过。改为环境变量优先、缺省对齐真机。

两处都保留「连不上就 skip」的语义，**没有把 skip 改成通过**；改的只是让缺省值能连上真机。

### 环境侧：上一轮整片红的原因查清了，并且推翻了旧推测

上一轮（同日 11:2x）八个 `TestDDLLive*` 全红、全套耗时 126s，当时只能判定"环境问题"，
这一轮给出了机制：

- **WSL 发行版被空闲回收** → 9 个容器集体重启（7 台 `StartedAt` 精确到同一秒）→
  `dbcore-mysql` 日志出现 `mysqld: Shutdown complete` 后又起一遍、`trino-probe` 出现
  `LifeCycleManager Shutdown Hook … JVM is shutting down` 后重新 `exec launcher run` →
  端口转发尚未恢复时，Windows 侧一律 `connectex: 目标机器拒绝`。
- **不是内存压力**：WSL 内 15Gi 总 / 9.2Gi 空闲 / Swap 0 / `dmesg` 无 OOM。
  **2026-12-15 那条「WSL 内存压力」的推测据此推翻**，已在此更正。
- 有效对策（下次照做）：WSL 内挂 `sleep infinity` 常驻进程防回收，然后**等各服务自报就绪**
  再布防——`pg_isready -U postgres`、`mysqladmin ping -uroot -p…`、
  `sqlcmd -Q 'SELECT 1'`、Trino `curl /v1/info` 返回 200；最后用 TCP 连接（不是端口扫描）
  从 Windows 侧确认 8/8 可达。做到这三步后跑批 17–32s 完成。
- `viva-mongo` 当时已 `Exited (0)` 44 小时，`docker start viva-mongo` 即恢复；不影响其他引擎。

### 已知限制与未做

① live 跑批会在 `build\` 留 DuckDB 数据文件 `zz_cat.duckdb`（本轮手工删除），
   应让 `TestDDLLive*` 的清理覆盖它；
② 端口与口令仍写在测试内部（只是缺省值对齐了真机），换机器要改代码或设环境变量；
③ 本轮没有触碰任何引擎侧实现，纯验证 + 两处测试地址修正，**测试数不变（979）**；
④ 跨引擎同步只跑了 PG→MySQL 一条（既有覆盖面），MySQL→PG、MSSQL→Oracle 等方向仍未覆盖。

## 修复日志（2026-12-17）：会话列表排除服务端后台进程（M14 首批，真机探针驱动）

按 roadmap M14（方言事实补全）做探针，为 `docs/dialect-facts.md` §7 补 PG/MySQL/MSSQL/Oracle
四家的「会话视图 + kill 语句」证据。**探针本身查出一个真缺陷**，本批修掉它。

### 缺陷：会话页被服务器自己的后台进程占满，且显示成 NULL 标记 ␀

探针按 `sessionListSQL` 原样执行并读回（真机 2026-12-17，全部本机容器）：

| 引擎 | 探针读回 | 问题 |
|---|---|---|
| PostgreSQL 16 | 5 行，`usename` 与 `state` 两列**全为 NULL** | 全是 `checkpointer` / `walwriter` / `autovacuum launcher` / `logical replication launcher` / `background writer`，**不是客户端会话** |
| Oracle Free 23 | **83 行**，`USERNAME` 多为 NULL，`TYPE='BACKGROUND'` | 只有个位数是真用户会话，其余是 Oracle 自身后台会话 |
| MySQL 8.4.13 | 1 行（`event_scheduler`，`Command='Daemon'`） | 引擎事实，**不额外过滤**（可 kill 性由引擎决定，与 DBeaver 一致） |
| SQL Server 2022 | 2 行 | `is_user_process = 1` 已正确排除系统会话 |

根因有两层：① `pg_stat_activity` / `v$session` 本来就同时列出服务端后台进程；
② `execOne` 把每一行的 NULL 经 `cellText` 渲染成 `␀`（`db.go:1846`），于是会话列表里
用户列、状态列直接显示这个标记——用户看到的是一堆「`␀`」而不是会话。

### 修法

- **PG**：`WHERE ... AND backend_type = 'client backend'`；并把 `usename` / `state` /
  `backend_start` 用 `COALESCE` 兜底成 `'-'` / `''`（与其它引擎的占位符一致）。
- **Oracle**：`WHERE TYPE = 'USER'`；`logon_time` 改 `TO_CHAR(logon_time,'YYYY-MM-DD HH24:MI:SS')`，
  避免显示随会话区域设置漂移。
- MySQL / MSSQL / DM8 不动：各自已有的过滤（或无过滤）经实测是正确的。

### 验证

- 探针复跑：PG 由 5 行后台进程变为**只返回 client backend**（另开一条连接后应用查询读到
  `128|postgres|-|dbcore|active`，证明过滤没有把真实会话一起滤掉）；Oracle 由 83 行变为 1 行真用户会话。
- **kill 语法**用不存在的 id 实测，四家都返回「找不到目标」而不是语法错误：
  `pg_terminate_backend(999999999)` 正常返回、MySQL `Error 1094`、MSSQL `6106`、
  Oracle `ORA-00026` —— 语法形状正确。
- 新增 `TestSessionListExcludesServerBackgroundProcesses`（盯住两个 WHERE 条件与 COALESCE，
  防止以后被顺手删掉）；`TestSessionColumnsMatchSQL` 等既有 13 项继续绿；
  session/lock 相关 16 项全 PASS。
- 探针文件 `probe_sessions_tmp_test.go` **已按铁律四删除**，测得的结论全部回填
  `docs/dialect-facts.md` §7 / §7.1。

### 已知限制与未做

① ClickHouse（`system.processes`）与 Trino（`system.runtime.queries`）的会话视图与 kill
   仍未探测——应用目前对二者报「不支持会话管理」，要支持得先做真机探针；
② PG < 10 没有 `backend_type` 列，新查询在该版本会报错（应用本就按 PG 10+ 设计，
   未做版本自适应）；③ `TestDMLiveSessions` 一类的引擎侧 live 断言没有扩到 PG/Oracle
   （本轮只做了探针 + 单测，live 覆盖留给下一批）。

## 修复日志（2026-12-17）：会话管理接入 ClickHouse 与 Trino（M14 第二批）

接着上一批做 M14 剩余部分：探测 ClickHouse 与 Trino 的会话视图与 kill，两款引擎此前
在 `sessionListSQL` 里都走 `default` 分支（报「不支持会话管理」）。**探测后确认可以支持**，
已接入。

### 真机事实（ClickHouse 24.8.14.39 / Trino 476）

- **ClickHouse 没有连接级会话**，`system.processes` 里每条正在执行的查询是一行
  （`query_id` 唯一）。实测该表只有 **1 行**——就是探针自己那条，说明它回答的是
  「此刻在跑什么」而不是「谁连着」。所以 `Started` 列必须留空：该表只有 `elapsed`（秒数），
  拿它当开始时间会显示成无意义的数字。
- **Trino 的 `system.runtime.queries` 保存全部历史**：实测 **52 行**，绝大多数
  `state='FINISHED'`，同一时刻真正 RUNNING 的只有 **1 行**。不过滤 state 的话会话页
  全是历史。另 `source` 列实测为 **NULL**（又一个 `␀` 来源）。
- kill 形状：ClickHouse `KILL QUERY WHERE query_id = '<id>'`；Trino
  `CALL system.runtime.kill_query('<id>')`。两者对不存在的 id 的表现不同——
  ClickHouse **返回成功（0 行）**，Trino 报 `Invalid id`。这点很重要：
  **ClickHouse 上「kill 没报错」不等于「kill 到了东西」**。

### 接线

- `sessionListSQL` 新增两分支：ClickHouse 取 `system.processes`（`currentDatabase()` 当 DB 列、
  `is_cancelled` 折成 state）；Trino 取 `system.runtime.queries` 并**只保留运行中的**
  （`state <> 'FINISHED' AND state <> 'FAILED'`），`source` / `user` 用 `COALESCE` 兜底，
  `created` 用 `TO_ISO8601` 格式化。
- `sessionColumns` 补两套列映射；`killSessionSQL` 补两条 kill，`query_id` 经
  `sqlStringLiteral` 转义（服务器给的值同样不能直接拼进 SQL）。

### 验证

- 探针经**插件进程**在真机执行新查询并读回：ClickHouse 1 行、Trino 1 行 RUNNING
  （过滤前 52 行）；两家的 kill 语句都被服务器接受（ClickHouse 返回成功、Trino 报
  `Invalid id`，均为「语法对、目标不存在」）。
- 新增 `TestSessionListClickHouseAndTrino`（钉住 `system.processes` / state 过滤 /
  source 兜底 / 不拿 elapsed 当 Started）、`TestKillSessionSQLClickHouseAndTrino`
  （钉住两条 kill 形状 + 单引号转义）。
- `TestSessionEngineSupported` 扩到七引擎，并显式钉住 sqlite/redis/mongo/duckdb 仍不支持；
  `TestSessionColumnsMatchSQL` 补两套列数。session/lock 相关 **19 项全 PASS**。
- 探针文件 `probe_ch_trino_sessions_tmp_test.go` **已删除**，结论回填
  `docs/dialect-facts.md` §7 / §7.2。

### 已知限制与未做

① ClickHouse 与 Trino 的「会话」语义与关系库不同（前者是运行中查询、后者是 query_id），
   kill 的粒度因此也不同——界面文案仍是通用的「会话」，未针对二者改称呼；
② 二者都没有 live 回归测试（本轮是探针 + 单测），接入 live 需先在 CI/本机布防；
③ DuckDB 与 MongoDB 的会话/kill 仍未探测（DuckDB 单机嵌入式、Mongo 有 `db.currentOp()`，
   属不同模型，需单独判断是否值得接入）。

## 修复日志（2026-12-17）：i18n 覆盖清单补齐（M12，六批完成）

处理 2026-12-15 已知限制③：覆盖清单外仍有约 48 个含 CJK 的源文件，`monitor.go` 的指标
标签直接上屏不经 `tr()`。分六批做完，**所有含 CJK 字面量的非测试源文件现已全部纳入门禁**。

| 批次 | 文件 | 补词条 |
|---|---|---|
| 一 | 19 个「缺口为 0」的文件 | 0（本就齐全，只是从未入清单） |
| 二 | 索引/外键/CHECK/建表/ER 导出/模板/连接存储 18 个 | 57 |
| 三 | 快捷键名、SSH 错误、表设计器预览、注释编辑器 4 个 | 31 |
| 四 | 代理隧道（SOCKS5 / HTTP CONNECT）、VQB 反向解析 2 个 | 35 |
| 五 | 导入格式解析（XLSX/JSON/XML）、**监控指标标签** 2 个 | 47 |
| 六 | 连接层错误、CSV 导入、市场授权/结算面板 2 个 | 46 |

覆盖清单 **62 → 110 个文件**。第一批刻意从「缺口为 0」的文件开始：把已经译好却没人
看守的文件先纳入门禁，是零风险的推进；先动缺口大的文件容易为了变绿而草率翻译。

### 顺带修掉门禁自身的缺陷（比补词条更重要）

`TestTranslationCoverage` 的注释写着「Skip comments and SQL/protocol-ish strings」，
**实现却从未剥过注释**——它扫的是整个文件。于是注释里举例的字符串会被当成
「缺词条的界面文案」：`comment.go` 的注释里写着测试夹具 `"订单表: it's tricky"`，
就真的误报了一次，逼着人把夹具样例塞进词典。这是假绿的反面（假红），同样有害：
它让「补词条」这个动作失去可信度。

修法：新增 `stripGoComments`，先剥行注释与块注释再扫字面量；并新增
`TestStripGoComments` 六条自测钉住两个方向——注释里的引号不参与扫描，
而字符串里的 `//`、转义 `\"`、反引号里的注释符都必须原样保留（否则会漏掉真文案）。
自测当场抓到一处不一致（行注释在行首时残留前导换行）并修正，不是写完就算。

### 验证

- `TestTranslationCoverage` 六次入清单六次即绿，**没有为过门禁删过任何文案**；
- 复核脚本确认：清单外的**非测试**文件里，唯一剩下的「缺口」是 `aifix.go` 的一条
  空字符串 `""`（正则误匹配，门禁已跳过空串），即**真实缺口为 0**；
- 四道门禁全绿：`go build` 0 / `go vet` 0 / `viva vet` 0 / 全套 **ok 26.1s** /
  插件 module 0 / gofmt 干净；测试 **982→983**（新增 `TestStripGoComments`）。

### 已知限制与未做

① 覆盖清单只收录**非测试**源文件；`_test.go` 里的 CJK 是夹具数据（如
   `plugintrust_test.go` 里的签名样例），不是界面文案，不应进词典，因此不计入覆盖；
② 门禁只检查「字面量有没有词条」，**不检查该字面量是否真的过 `tr()`**——
   `monitor.go` 的标签现在有词条了，但仍需人工确认渲染处调用了 `tr()`（本批未逐处改）；
③ 23 种语言的「核心覆盖」词表没有随本批扩充（长尾仍回退英文），扩语种是另一件事；
④ 仍有 18 个文件 `gofmt -l` 报差异（CRLF 整文件重写），与 i18n 无关，未动。

## 修复日志（2026-12-17）：市场目录一次请求带回两半（M13）

处理 2026-12-15 已知限制④ / roadmap M13：`plugCat` 与 `plugExt` 是两个独立 effect，
同一份目录文档实际各发一次 GET。12-15 那次的注释写着「合并成一个请求需要共享缓存」，
这次发现**那个判断本身是错的**：不需要缓存，让一次读取带回两半就够了。

### 做法

新增 `catalogLanding{plugins, extensions}`，`plugCat` 的 effect 一次 `fetchPluginCatalog`
就同时产出两半（插件按平台过滤、扩展全量），`adopt` 里一次 Take 同时落地。删除
`plugExtKey` / `plugExt` 两个字段与 `page.go` 里对应的 effect 声明。

好处不只是少一个请求：两半现在**天然同进同退**。此前两个 effect 各自返回，可能出现
「插件列表已刷新、扩展列表还是上一份」的半新半旧状态——那种状态没有任何测试能稳定抓到，
因为它取决于两个 goroutine 的完成顺序。

### 验证：把「少一个请求」变成可证伪的断言

`TestWiredPluginCatalogEffectsLand` 的 httptest 处理器加了计数，断言
**恰好 1 次**。为确认这条断言不是摆设，又写了一次性验证：直接连发两次
`fetchPluginCatalog`（模拟旧的两 effect 形态），计数确实变成 **2** ——
说明 `==1` 抓得住回归，不是一条永远为真的空断言。验证脚本用完即删。

### 验证结果

- 四道门禁全绿：`go build` 0 / `go vet` 0 / `viva vet` 0 / 全套 **ok 26.0s** /
  插件 module 0 / gofmt 干净；
- 测试数 **983 不变**——本批是在既有测试里**加强断言**，不是新增测试；
- 残留检查：全仓已无 `plugExtKey` / `plugExt` effect 字段（只剩 `plugExts` 数据字段
  与注释里的历史说明）。

### 已知限制与未做

① ~~**信任引导策略未做**：是否内置发行方公钥、是否提供「首次下载即抓取核对 `sbom.uri`」，
   属产品决策，需要拍板后才有意义地实现——自己决定就等于替用户定了信任根~~ →
   **2026-12-19 已拍板，三项均维持现状**（不内置公钥、不抓 `sbom.uri`、兼容窗口默认开），
   决策与理由成文进 `docs/plugin-market.md`「信任引导策略」一节，roadmap M13 收口；
② 目录仍是每次打开插件管理器重新拉取，没有做「同一 URL 短时间内复用」的缓存
   （本批只合并了同一轮里的两次请求；跨轮缓存会引入过期问题，需要单独设计）；
③ `catalogLanding` 是内存内聚合，没有持久化，与既有的“不落盘”边界一致。

## 修复日志（2026-12-17）：监控指标标签真的会被翻译（M12 遗留③ 的第一处）

上一批（M12）留下的已知限制③是：「门禁只检查字面量有没有词条，**不查渲染处是否过
`tr()`**」。本轮把最典型的一处补上，并试过写一条通行的门禁——**写出来又删了**，
过程与结论一并记下。

### 修掉的缺陷：`monitor_ui.go` 直接渲染 `metric.Label`

`monitor.go` 里 32 个指标标签（连接数 / 最大连接数 / 运行中查询 / 缓存命中率 …）在
M12 里补了词条、门禁也绿了，但渲染处是：

```go
ui.Text(c, metric.Label)        // ← 没过 tr()，切到 English 依旧中文
```

于是「已翻译」是假的：词条一条也用不上。改为 `ui.Text(c, tr(metric.Label))`，
并新增 `TestMonitorMetricLabelsAreTranslated`：遍历五套引擎的指标表，断言每个标签
在英文下都能翻出来（漏补词条或再漏 `tr()` 都会红，而不是界面上悄悄露出中文）。

### 尝试过又删掉的：一条通行的「有没有过 tr()」门禁

写了一个 `TestUILiteralsAreWrappedInTr`：在覆盖清单文件里找「有词条、却从未作为
`tr(...)` 实参出现过」的 CJK 字面量。跑出来 **297 条**——数量大到显然不是真缺陷，
抽查确认了原因：

- 大量是 `fmt.Errorf("%s 没有插件：…", …)` 这类**错误文案**，确实没过 `tr()`，
  但它们是拼给日志/错误面板的，且带 `%s` 占位符，是否该翻译是产品取舍，不该由
  一条静态检查一刀切要求；
- 判定方法本身太粗：它只认「字面量直接当 `tr` 实参」，而 `tr(refreshError(s))`
  这种**变量做实参**的情形必然漏检，反过来「从没被 `tr` 碰过的字面量」又不全是
  界面文案。

**结论：删掉该门禁，不留下一条只会制造噪声的红线。** 改法如实记在此：通行检查要
做对，得先能静态区分「最终上屏的文案」与「错误/协议/夹具文本」，成本远高于收益；
退而求其次，逐处修典型点并配精确断言（如上面的指标标签测试）。

### 验证

- 四道门禁全绿：`go build` 0 / `go vet` 0 / `viva vet` 0 / 全套 **ok 37.4s** /
  插件 module 0 / gofmt 干净；测试 **983→984**；
- 临时调查脚本（`survey_tmp_test.go` 等）全部删除，无残留；
- `i18n_coverage_test.go` 的清单提取成 `translationCoverageFiles()` 保留（可读性 + 曾与
  已删门禁共用），注释已同步。

### 已知限制与未做

① 其余「有词条但渲染处未过 `tr()`」的点**未系统排查**——本轮只修了指标标签这一处
   典型；② 没有通用的静态门禁（原因见上）；③ 错误文案（`fmt.Errorf` 等）是否
   纳入翻译，仍待产品决定。

## 验证日志（2026-12-17）：MSSQL nvarchar 长度折半的触发条件（M14 尾巴 / issues 缺陷 2）

`docs/dialect-facts.md` §9 的「MSSQL nvarchar 长度折半的具体触发条件」此前只是
「待验证」。本轮用真机探针把它测成一条可引用的事实。

### 实测（SQL Server 2022 CU27，本机容器）

建 `dbo.zz_nv_probe (id int, a nvarchar(200), b varchar(200), c nchar(20), d nvarchar(max))`，
同时读三种来源：

| 列 | `INFORMATION_SCHEMA`（字符数） | `sys.columns.max_length`（字节） | 应用 `describeTable` 读回 |
|---|---|---|---|
| `a nvarchar(200)` | **200** | 400 | `nvarchar(100)` ❌ |
| `b varchar(200)` | 200 | 200 | `varchar(200)` ✓ |
| `c nchar(20)` | **20** | 40 | `nchar(10)` ❌ |
| `d nvarchar(max)` | -1 | -1 | `nvarchar(max)` ✓ |

### 触发条件（结论）

**对所有长度为正整数的定长 `nchar` / `nvarchar` 列生效，无一例外**——判断依据只看类型
分支，与排序规则、长度大小无关。`nvarchar(max)` 因为 `CHARACTER_MAXIMUM_LENGTH = -1`
走另一分支而不折；`varchar` 不在此分支所以正常。根因仍是内核把**字符数**当成**字节数**
又除以 2（`information_schema.columns.CHARACTER_MAXIMUM_LENGTH` 本就是字符数）。

- 结论已写回 `docs/dialect-facts.md` §9（勾掉该待验证项）；
- `docs/upstream-dbcore-issues.md` 缺陷 2 新增「触发条件」小节，含该表格与复现命令；
- 探针 `probe_nvarchar_tmp_test.go` 已删除，`dbo.zz_nv_probe` 在 defer 中已 DROP。

### 验证与限制

- 四道门禁：`go build` 0 / `go vet` 0 / 全套 **ok 35.7s** / gofmt 干净；测试数 **984 不变**
  （纯文档 + 探测，未改产品代码）。
- **未改内核**（`mssql/mssql.go:502` 的 `/2` 仍在），按纪律只登记、不绕过；该报告仍是
  「待提交」状态，等上游修。

## 修复日志（2026-12-17）：Trino 非 memory connector 探测——查出插件翻页静默重复第一页（M14）

`docs/dialect-facts.md` §9 的「Trino 除 `memory` 外的 connector 行为」此前是待验证项。
本轮用 tpch / tpcds 两个真 connector 探测，结果**顺带查出一个比原问题严重得多的缺陷**：
浏览路径的翻页在所有插件引擎上是坏的，而且是**不报错**的那种坏。

### 探测环境

`trino-probe` 容器（Trino 476）本来就配了四个 catalog，不止 memory：
`SHOW CATALOGS` → jmx / memory / system / tpcds / tpch。所以无需另起 connector。
（探针踩了两个自己的错：TPC-H 的表名是**单数** `nation` 不是 `nations`；476 的 CLI 用
`--execute=` 不是 `-q`。两次都是探针写错，不是引擎事实。）

### 事实一：connector 能力是分层的，`memory` 不是 Trino 的代表

同一台 coordinator 上逐能力实测（回填 `dialect-facts.md` §8.1）：

| 能力 | `memory` | `tpch` / `tpcds` |
|---|---|---|
| 读（SHOW / SELECT / WHERE / ORDER BY / LIMIT） | ✅ | ✅ |
| `information_schema.columns` / `.tables` | ✅ | ✅ |
| `information_schema.table_constraints` | ✅ | ❌ **该表不存在** |
| `CREATE TABLE` / `INSERT` / `DROP TABLE` | ✅ | ❌ `does not support …` |
| `ALTER COLUMN … SET DATA TYPE` | ❌ | 未测 |

结论：**「Trino 支不支持 X」没有单一答案**——读路径全 catalog 一致，写路径逐 connector 而定。
`information_schema` 里没有约束目录这一点，与既有的「Trino 不建模主键」互相印证。
列类型照旧原样报告（`bigint` / `varchar(25)` / `char(16)` / `date` / `double`）；
注意 tpch 的 `lineitem` 价格列是 `double` 而非 decimal，那是该 connector 的选型不是驱动归一。

### 事实二：Trino 的分页不用 `LIMIT … OFFSET …`（回填 §8.2）

| 写法 | 结果 |
|---|---|
| `ORDER BY x LIMIT 3 OFFSET 3` | ❌ `mismatched input 'OFFSET'. Expecting: <EOF>` |
| `ORDER BY x LIMIT ALL OFFSET 3` | ❌ 同上 |
| `ORDER BY x LIMIT 3, 3` | ❌ `mismatched input ','` |
| `ORDER BY x OFFSET 3 ROWS FETCH FIRST 3 ROWS ONLY` | ✅ **正确形态** |

错误发生在**解析器**而非执行期，所以报错位置指着 `OFFSET` 那个词。

### 缺陷 A（已修，本仓库侧）：浏览路径把 schema 硬编码成空串

第一页就失败：`Zero-length delimited identifier not allowed`。根因是插件的
`connBrowse` handler 写死 `sqlD.BrowseRows(ctx, "", p.Table, r)`——因为
`ConnBrowseParams` **根本没有 schema 字段**，宿主的 schema 参数到不了插件。
Trino 是唯一不能容忍空 catalog 的引擎（`tableRef("", "nation")` 渲染出 `""."nation"`）。

修法与既有的 `catalogScope` 一致：handler 改用 `s.scopeOf(req)`。其余引擎的 scope 是空串，
所以**在本来就工作的地方什么都没变**。这是 issues 缺陷 4 的第三处表现（前两处是
`ListTables` / `ListColumns`），不是新缺陷。

### 缺陷 B（未修，属内核）：翻页静默重复第一页

修好 A 之后三页各返回 10 行——但**三页的第一行都是 `0`**。`ConnBrowseParams` 只有
`{connId, table, limit, filter, sort, after}`，**没有 page 也没有 offset**；插件端于是把
`Page` 恒当 1，只在收到 keyset cursor 且恰有一个排序键时才设 2：

```go
if len(r.After) > 0 && len(r.Sort) == 1 {
	r.Page = 2
}
```

实测（`tpch.tiny.nation` 25 行，每页 5 行，无排序键）：

| 请求 | 结果 |
|---|---|
| page 1 | 5 行，first=`0` |
| page 2 | **5 行，first=`0`** ← 与第一页逐行相同，且 `err == nil` |
| page 3 | 5 行，first=`0` |

三页共 **5** 个不同行（应为 15）。**这不报错**：用户点第二页，网格显示与第一页完全相同的行，
界面没有任何异常。带排序键走 keyset 那条腿时则是另一种形态——服务器直接拒
`LIMIT 5 OFFSET 5`（事实二）。**重复页比报错页更糟**：用户会把它读成"翻页能用"。

按铁律五登记 `docs/upstream-dbcore-issues.md` **缺陷 5**（严重度高），不在客户端绕过：
修法要给 `ConnBrowseParams` 加 page/offset、让 `TrinoDialect.LimitOffset` 渲染
`OFFSET n ROWS FETCH FIRST m ROWS ONLY`，且**协议层不该让「翻页」依赖调用方是否给了
keyset cursor**——那是把两个正交概念塞进一个字段造成的。

同时记下：内核的 `trino/trino_test.go:131` 把 `"LIMIT 10 OFFSET 10"` 这个**错形态**钉成了
回归目标（纯文本断言、从不连服务器），与缺陷 2 的 `TestSqlTypeExprUnicodeLengthHalved`
是同一种"把错误锁死"的写法。

### 改动文件

- `cmd/viva-sqlplugin/main.go`：`connBrowse` handler 的 schema 从 `""` 改为 `s.scopeOf(req)`（+9/-1）。
- `trino_paging_live_test.go`（新）：2 个测试。
  `TestTrinoLiveBrowseFirstPage` 是缺陷 A 的**回归证明**（修复前必失败）；
  `TestTrinoLivePagingIsBlockedByTheKernel` 是缺陷 B 的活文档——它**断言该缺陷不得变成
  静默重复页的形态**，因此今天是红的。
- `docs/dialect-facts.md`：新增 §8.1（connector 能力分层）与 §8.2（分页语法），§9 勾掉待验证项。
- `docs/upstream-dbcore-issues.md`：新增缺陷 5 全文 + 跟踪表一行；附注从"四条"改为"五条"。

### 验证

- 四道门禁：`go build` 0 / `go vet` 0 / 全套 **ok 34.1s** / 插件 module `go vet` + `go test` 通过；
  本轮新增文件 `gofmt` 干净。测试数 **984 → 986**（+2，均为 live）。
- 真机：`trino-probe`（Trino 476）+ `build/vivastudio-sqlplugin.exe` 重建后布防跑，
  缺陷 A 的回归测试 PASS（第一页 5 行、列名 `[nationkey name regionkey comment]`）、
  既有 `TestTrinoLiveThroughThePlugin` 仍 PASS。
- **缺陷 B 的测试是故意红的**，所以额外加了 `VIVASTUDIO_LIVE_KNOWN_DEFECTS` 门控：
  未布防时 SKIP（已复验：普通 `go test ./...` 全绿 34.1s），布防后红并打印服务器的原话。
  一条永久红的测试放进默认套件，等于教会所有人无视红色——这与 `build/.ddl-live` 的
  门控理由是同一件事。

### 已知限制与未做

1. **缺陷 B 未修**，客户端侧无解：页码在协议里没有位置可放。所有走插件的引擎
   （PG/MySQL/MSSQL/Oracle/DM8/Mongo/CH/DuckDB/Trino）的网格翻页都受影响；
   内置 SQLite 不受影响（走语句态 `BrowseRows`）。
2. **整库同步与导出的分页循环同样受影响**（它们走 `readTableRows` 的分页循环）——
   源表超过一页时会反复读到第一页。此路径**按代码路径推断，未做端到端复现**，特此注明。
3. Trino 的 `ALTER COLUMN … SET DATA TYPE` 在 tpch 上未测（memory 上已知被拒）；
   写路径在本轮已实测全拒，故未继续投入。
4. §9 剩下的「Trino / ClickHouse 主键与 `ORDER BY` 语义是否需在向导区分」未做：
   Trino 侧本轮已有结论（无 `PRIMARY KEY` 语法 + 无约束目录 → 向导按 `keyClauseSupported`
   隐藏勾选，不是缺文案），**待补的是 ClickHouse 排序键与"主键"的差异是否要分开表达**。
5. 环境：WSL 本轮又回收了一次（容器 `Up 11 seconds`、Windows 侧全部拒连，容器内部
   `curl` 同样 000）。对策沿用 M10：WSL 内挂 `sleep infinity` + 等各服务自报
   `starting:false` 再跑，之后 Windows 侧一次即通。

## 探测日志（2026-12-17）：ClickHouse 的排序键 vs「主键」——结论是告知，不是拆字段（M14）

`docs/dialect-facts.md` §9 最后一条待验证项：「Trino / ClickHouse 的『主键』与
`ORDER BY` 语义是否需在向导区分」。Trino 侧此前已有结论（无 `PRIMARY KEY` 语法、
无约束目录 → 勾选按 `keyClauseSupported` 隐藏），本轮补 ClickHouse。
**结论：不需要拆成两个输入，需要的是告知用户它不是主键。**

### 探测环境

ClickHouse **24.8.14.39**（`docker run` 的本机容器，探针脚本 `tmp/ch_probe*.sh`
经 `clickhouse-client` 执行，测完即删——铁律四）。探针踩了自己两个错，都不是引擎事实：
`clickhouse-client` 没有 `--multi-query`（是 `--multiquery`），以及 `--multiquery`
**一遇错即停**，第一轮因此把后面十几条静默跳过了；改成逐条独立执行才拿到全部事实。
另外第一轮残留了表，第二轮开头必须先 `DROP`，否则 `CREATE` 报
`TABLE_ALREADY_EXISTS`，那些结果不能当证据。

### 四条实测依据

**① `sorting_key` 与 `primary_key` 是两个独立的目录字段，可以不同。**
`ORDER BY (ts, id) PRIMARY KEY ts` 建成功，`system.tables` 读回
`sorting_key = "ts, id"`、`primary_key = "ts"`。即 CH 的 `PRIMARY KEY` 是
**排序键的前缀索引**（只决定跳过粒度），不是唯一性约束。

**② 但 `PRIMARY KEY` 必须是排序键的前缀，否则服务器拒。**
`ORDER BY ts PRIMARY KEY id` 报
`Code 36: Primary key must be a prefix of the sorting key, but the column in the
position 0 is ts, not id. (BAD_ARGUMENTS)`。
所以不存在「主键与排序键无关」的形态——向导把主键列当 `ORDER BY` 写，永远撞不上这个限制。

**③ 关键差别：排序键不去重。** `ORDER BY id` 的表灌入 3 行同 `id`：**全部成功**，
读回 `total=3, uniqExact(id)=1`。去重是 `ReplacingMergeTree` + `OPTIMIZE … FINAL`
的事，与排序键无关。这是本轮最该告诉用户的一条：其它引擎的「主键」勾选得到的是
**唯一性保证**，在 CH 上得到的是**排序 + 前缀索引**。

**④ CH 根本没有 `UNIQUE`。** 列级 `id Int32 UNIQUE` 报 `SYNTAX_ERROR`（期望列表里无
`UNIQUE`），表级 `CONSTRAINT u UNIQUE (id)` 报 `Expected one of: CHECK, ASSUME`。

无主键草稿 → `ORDER BY tuple()`：目录里 `sorting_key` 与 `primary_key` 均为空
（`length(sorting_key)=0`），表能建、能查，只是无排序。

### 因此对向导的结论

- **不拆字段**：客户端只会把草稿的主键列写进 `ORDER BY`，而这个选择恰好落在②允许、
  且①里两者相等的特例上。拆开会使用户能填出一个客户端用不上的字段。
- **但必须告知**（③④）：这是语义差不是文案差，沉默会让用户以为拿到了唯一性保证。

### 改动文件

- `create_table_ui.go`：CH 且草稿勾了主键时，在 DDL 预览上方显示一行 Accent 色说明。
  用 Accent 不用 Danger——**这是语义提示不是会失败的语句**，DDL 跑得通，只是含义不同。
  新增 `createTableHasKey()` 判断草稿是否真的勾了键（勾选框在 CH 上是给出的，
  所以要问用户勾没勾，而不是问引擎支不支持）。
- `createtable_test.go`：`TestCreateTableClickHouseKeyIsSortingNotUniqueness`（+1，986→987）。
  两半都可证伪：语句形态（主键进 `ORDER BY "id"`、**不**出 `PRIMARY KEY`）与
  披露条件（`createTableHasKey` 对勾了/没勾两种草稿的判断）。另加一条**反向**断言：
  同一份草稿在 PG/MySQL/MSSQL/SQLite 上必须出 `PRIMARY KEY` 且**不**出 `ORDER BY`——
  这才使披露是「CH 专属」而不是到处都有的泛泛警告。
- `i18n_extra.go`：披露文案的英文译项（+1 条，覆盖门禁要求）。
- `docs/dialect-facts.md`：新增 §6.1（四条依据 + 对向导的结论 + 空值性怎么走），
  §9 勾掉该项。
- `docs/roadmap.md`：M14 该项打勾并写清交付物。

### 顺带查出的一条，以及它被自己推翻的过程（2026-12-18 重测）

本轮最初写下的是「`NOT NULL` 在 CH 静默忽略，所以建表向导的「可空」勾选无效」。
**那句话的后半段是错的，2026-12-18 重测推翻了它。** 保留这段过程是因为错因可复用。

错因：只对照了 `String NOT NULL` 与 `String`（两者确实读回同为 `String`），
**漏了客户端在可空列上实际发的是 `DEFAULT NULL`**——而那才是 CH 认出可空的那一种。
重测（同版本 24.8.14.39，读回 `system.columns.type` / `default_kind`）：

| 写法 | 读回的 `type` | `default_kind` |
|---|---|---|
| `a String` | `String` | （空） |
| `a String NOT NULL` | `String` | （空） |
| `a String DEFAULT NULL` | **`Nullable(String)`** | `DEFAULT` |

所以：`NOT NULL` 确实是空操作，但**可空性在 CH 上仍然表达得出来**，走的是
`DEFAULT NULL`。而客户端恰好就在可空列上发它，所以「可空」勾选**是生效的**，
两种草稿建出的是**不同的表**（初版说「同一张表」，错）。

初版还写了「`INSERT … NULL` 被静默改写成 `0`」，也是**过度推广**：那只对数值列成立
（`Int32` 插 NULL 读回 `0`），`String` 列读回的是空串，而真的 `Nullable(String)` 列上
NULL **原样存下**（用同步形态建表实测：`INSERT … (2, NULL, 3.5)` 读回 `\N`）。

另推翻一句推测：初版说同步路径「靠 `portableColumnType` 映射类型，空值性同样不落地」。
实测 `syncTargetType` 虽无 CH 分支，但 `portable=true` 发出的 `TEXT` / `BIGINT` /
`DOUBLE PRECISION` 在 CH 上**都能建**（它们是别名）。别名展开成什么（2026-12-18 复核）：

| 发出 | 读回的 `type` |
|---|---|
| `BIGINT` | `Int64` |
| `TEXT` | `String` |
| `DOUBLE PRECISION` | `Float64` |

三列都不带 `Nullable` 包装、`default_kind` 均为空。所以**空值性确实不落地**，
初版那句推测在这一点上反而对了；它错在把原因归给 `portableColumnType`（真正的原因是
`syncTargetType` 无 CH 分支、而 `NOT NULL` 又被静默忽略）。

留下的真问题小得多，且**本轮仍未改**：同一条空值性有两条表达路径——设计器用
`wrapNullable` 显式包 `Nullable(T)`，建表/同步靠 `DEFAULT NULL` 副作用。今天两者结果
一致，但后者是**依赖副作用而非意图**；要不要归一属一致性取舍，不是缺陷。

顺带测到一条与可空无关的事实：**CH 拒绕 `ORDER BY` 一个可空列**
（`Code 44: Sorting key contains nullable columns, but merge tree setting
allow_nullable_key is disabled`）。当前路径碰不到（主键列按约定不可空），
但将来若允许用户自选排序列，得先处理它。

### 验证

- 四道门禁：`go build` 0 / `go vet` 0 / `viva vet` 0（无输出）/
  全套 `-skip` 五连跑 **ok**（25.9s / 26.5s / 26.1s / 28.5s）；
  插件 module `GOWORK=off go vet` + `go test` 通过（54.0s）。
  改动文件 `gofmt` 干净。测试数 **986 → 987**（+1）。
- **一条环境 flake 的判据**：不加 `-skip` 的裸跑本轮红过一次
  （`TestPluginEngineEndToEnd` 28.59s `timed out waiting for the effect to land`），
  单跑 3.7s 通过，且该测试用的 `settleLong` 预算是 15s、注释里已写明它是负载敏感的
  真实 I/O。带 `-skip` 的判绿命令连跑三轮全绿。**所以这是负载下的超时，不是本轮改动**
  ——本轮只动了建表 UI 与一处测试，碰不到插件子进程那条路径。
- 真机：ClickHouse 24.8.14.39，全部结论来自 `system.tables` / `system.columns` 读回，
  不是「命令没报错」。探针脚本与探针表已删（清理后 `system.tables` 里只剩别人留下的
  两张 `zz_blob` / `zz_exp`，`ENGINE=Memory`，非本轮产物）。

### 已知限制与未做

1. **同一条空值性有两条表达路径**：设计器用 `wrapNullable` 显式包 `Nullable(T)`，
   建表/同步靠 `DEFAULT NULL` 副作用。今天结果一致，未归一（属一致性取舍，需拍板）。
   注意本项曾被写成「可空勾选在 CH 上无效」，**那句已于 2026-12-18 重测推翻**。
2. 披露文案只在**建表向导**里。整库同步到 CH 走同一个 `createTableDDL` 但**没有 UI**，
   所以那边的用户看不到这行说明——它的答案在 `dialect-facts.md` §6.1，不在界面上。
3. 只测了 `MergeTree`。`ReplacingMergeTree` 仅用于证明「去重与排序键无关」，
   没有系统比较各 MergeTree 家族对主键/排序键的处理差异。
4. 未测 CH 的 `TTL` / `PARTITION BY` 与排序键的交互——不在本轮问题范围内。

## 更正日志（2026-12-18）：推翻自己上一轮写下的两条 ClickHouse 事实

上一轮（`eb9bf92`）在 §6.1 末写了两条「顺带查出」的事实。本轮为查另一件事重测，
**两条都不成立**，已在 `docs/dialect-facts.md` §6.1、`docs/roadmap.md`、本节上方原地更正。
这里记更正本身，因为**错因比结论更值得留**。

### 错的两条，与它们为什么不成立

| 上一轮写的 | 重测结果 |
|---|---|
| `NOT NULL` 静默忽略 → 建表向导的「可空」勾选在 CH 上**无效**（两种草稿建出同一张表） | **勾选是生效的**。客户端在可空列上发的是 `DEFAULT NULL`，而 CH 把它解析成可空标记：读回 `Nullable(String)`、`default_kind=DEFAULT`。两种草稿建出**不同的表** |
| `INSERT … NULL` 被静默改写成 `0` | **只对数值列成立**。`Nullable(String)` 列上 NULL 原样存下（同步形态实测读回 `\N`）；`String`（非可空）列读回空串而不是 `0` |

外加一句**推测**被推翻：上一轮写同步路径「靠 `portableColumnType` 映射类型，空值性同样
不落地」。实测 `syncTargetType` 虽无 CH 分支，但 `portable=true` 发出的
`TEXT` / `BIGINT` / `DOUBLE PRECISION` 在 CH 上都能建（它们是别名，分别展开为
`String` / `Int64` / `Float64`，均**不带** `Nullable` 包装）。

> 这里曾写成「`TEXT` 读回 `Nullable(String)`」，**2026-12-18 复核推翻**：那个
> `Nullable` 来自同一行的 `DEFAULT NULL`，不是 `TEXT` 这个别名。纯 `TEXT`（无
> `DEFAULT NULL`）读回的是 `String`。错因是把两个原因归成了一个 ——
> 而「分清哪个子句带来哪个效果」正是上一轮刚学到的教训，同一个坑又踩了一次。
> 详参本节末的三方对照表。

### 错因（可复用的那条）

**对照实验少了一格。** 我测了 `String NOT NULL` 与 `String`，看到两者读回相同，
就推出「CH 不认空值性」——但**客户端在可空列上发的根本不是 `NOT NULL`，是
`DEFAULT NULL`**。我用一个客户端不会发出的形态，去否定客户端实际行为的后果。

推广是第二层错：一条在 `Int32` 上观察到的现象（NULL → `0`）被写成了普遍规律，
而它在 `String` 与 `Nullable(String)` 上是两种不同结果。这与本文反复记的那类错同源：
**局部证据下全局判断**。

### 怎么做对的

重测时先写了一张**三方对照**（`String` / `String NOT NULL` / `String DEFAULT NULL`），
而不是继续补单点；读回一律取 `system.columns.type` **加** `default_kind`
（上一轮只读了 `type`，`default_kind` 恰好是揭示真相的那一列）。另外用
**同步的真实形态**（`createTableDDL` 实际输出的三列）建表、插 NULL、读回，
而不是用手搓的最小语句——最小语句省掉的那一列正是问题所在。

### 验证

- 真机：ClickHouse **24.8.14.39**（`ch-probe` 容器，与上一轮同版本）。
  逐条独立执行（`--multiquery` 一遇错即停，上一轮踩过）；
  结论全部来自 `system.columns` / `system.tables` 读回。
- 探针脚本与探针表已删（铁律四）；清理后 `system.tables` 里 `zz_%` 只剩别人留下的
  `zz_blob` / `zz_exp`（`ENGINE=Memory`），非本轮产物。
- 代码未改（本轮只更正事实）：`go build` 0 / `go vet` 0 / `viva vet` 0 /
  全套 `-skip` ok。测试数不变（987）。
- 一处新事实、未接线：**CH 拒绕 `ORDER BY` 一个可空列**
  （`Code 44: Sorting key contains nullable columns, but merge tree setting
  allow_nullable_key is disabled`）。当前路径碰不到（主键列按约定不可空），
  但将来允许用户自选排序列时得先处理。已记进 §6.1 末。

### 已知限制

1. 两条表达路径（`wrapNullable` vs `DEFAULT NULL` 副作用）仍未归一——今天结果一致，
   属一致性取舍，需拍板。
2. `allow_nullable_key` 这个 setting 只测到「默认关闭时会拒」，没测打开后的行为。

## 探测日志（2026-12-18）：为了一条过期「待做」去查，查出三条 live 测试早已变红

roadmap 的「新发现待归位」里有一条不需要拍板的待做项：「live 跑批会在 `build\` 留
DuckDB 数据文件，**待做**：让 `TestDDLLive*` 的清理覆盖这个产物」。去查它有没有被做掉，
结果**它已被做掉，而那个改动把测试改红了，没人发现**。

### 第一步：残渣问题确实解决了

`ddl_catalog_live_test.go:48` 已经是 `filepath.Join(t.TempDir(), "zz_cat.duckdb")`，
注释写明「不再写死到 `build\zz_cat.duckdb`……原先固定路径留下残渣要人手工清」。
全仓库 `grep` 确认**没有任何测试再写固定路径**。所以那条「待做」已过期。

### 第二步：但布防一跑就红，而且是 DuckDB 打不开文件

```
--- FAIL: TestDDLLiveCatalogScopeThreeEngines/duckdb
    duckdb connect: database/sql/driver: could not connect to database:
    duckdb error: IO Error: Cannot open file
    "C:\Users\<user>\AppData\Local\Temp\TestDDLLiveCatalogScopeThreeEngines2018562793\001\
    zz_cat.duckdb": 拒绝访问
```

路径里的用户名与测试号随机段已略去，其余逐字原样。**故意留两个可搜索的钩子**：
`拒绝访问`（Windows 的原词）与叶子目录 `001`（`t.TempDir()` 在子测试里的形状）。
初版这里用 `…` 省略了中段，那段省略会让这条引文 grep 不回来——引文里的省略
与错字同价：它们都把「下次能搜到」这条路堵上了。
另：服务器回的是 GBK 字节，UTF-8 终端里显示为乱码，所以搜乱码也搜不到。

### 收窄过程：变量只有一个——目录位置

对照实验（同一个插件二进制、同一段代码，只换路径）：

> 二进制新鲜度已查（否则这整张表不可信）：`build\vivastudio-sqlplugin.exe` 是 12-17 15:37
> 的，而 `cmd/viva-sqlplugin/main.go` 是 15:51 的——**二进制比源码旧**。但
> `git log --since` 查到唯一的后续改动是 `db3fd1e`（15:57），而它**只改了
> `BrowseRows` 那一行**（`git show` 逐行核过）。DuckDB 失败发生在 `connOpen`
> （打开库文件），不经过浏览路径，所以**本表结论不受过期二进制影响**。
> 记下它是为了：下次谁看到这两张时间戳会怀疑这组对照，而那个怀疑当时已经做过了。

| 路径 | 结果 |
|---|---|
| `t.TempDir()` 下的文件 | ❌ 拒绝访问 |
| Temp 下**普通已有目录**（非 `t.TempDir()` 建的） | ❌ 同样失败 |
| 正斜杠 / 反斜杠 / 预建空文件 | ❌ 三种形态全失败 → **不是路径格式** |
| `build\`（项目目录） | ✅ 打开成功 |

所以变量是 **C: 的 Temp vs D: 的项目目录**，不是目录本身、也不是写法。

### 已排除的三条因（每条都实测，不是推断）

1. **不是 ACL**：当前用户对 `Temp` 有完全控制权（`icacls` 复核）；更要紧的是
   `os.OpenFile(O_RDWR|O_CREATE|O_TRUNC)` / 写入 / 重开 / 建 `.wal` / `os.Rename`
   在**同一个目录**里全部成功，只有 DuckDB 失败。这一条把「权限问题」整个排除。
2. **不是宿主没驱动**：宿主进程确实没有 DuckDB 工厂（实测报 `no factory for "duckdb"`），
   但 live 测试报的是 **DuckDB 自己的错**，说明它连上了驱动、是打开文件那一步失败。
3. **不是传递链丢路径**：`engines.go:385`（`opts["file"] = p.File`）到
   `main.go:785`（`File: p.Options["file"]`）两端都核过，链路完整。

### 根因未定，所以没登记成内核缺陷

按铁律五登记的前提是「定位到行」，我还差一步。试过把 `TEMP`/`TMP` 重定向到可写目录，
**无效**——但不确定插件子进程是否真继承到了（这条没查实，所以既不能当结论也不能当反证）。
搜到的同型现象（Java 绑定报 `AccessDeniedException: …\temp\libduckdb_java*.so`）指向
「DuckDB 在 Windows 上要往 temp 写它的库文件」，但**那是推测不是实测**，不当事实用。
绑定是 `marcboeker/go-duckdb v1.8.5`（CGO）。

### 这条最该记的一点：它为什么能默默变红

`t.TempDir()` 那个改动随 `fd17b81` 一起提交（那批合并了 85 个文件）。提交说明里
「DuckDB 真机验证通过」指的是**改动之前**的 `build\zz_cat.duckdb` 版本——
改动本身**从未在真机上跑过**。而 live 测试默认 skip，所以：

- 普通 `go test ./...` 全绿（它 SKIP）；
- 于是「消除手工残渣」这个好意，静态地弄坏了一条本来能跑的测试，**且没有任何信号**。

**教训**：live 测试的每一次改动本身也要布防跑一次，否则「修好一个麻烦」可能等于
「弄坏一个功能」。这与本文反复记的「绿色不等于正确」同源，只是这次绿的是 SKIP。

### 影响面的准确边界

受影响的是**一条子测试跨两个测试函数**：`TestDDLLiveCatalogScopeThreeEngines/duckdb`
与 `TestDDLLiveDesignerThreeEngines/duckdb`，各红一次。它们各自的孪生引擎
（ClickHouse / Trino）同时红是**因为容器没起**，与本条无关——**别混在一起归因**。
其余 6 个 `TestDDLLive*`（`ddl_live_test.go`）经 `grep` 确认不用 DuckDB，不受影响。

### 验证与清理

- 门禁：`go build` 0 / `go vet` 0 / 全套 `-skip` ok；本轮**未改产品代码**（全部是探针，
  已删）。工作树复核干净。
- 布防已撤（`build/.ddl-live` 不存在），`build\` 无 DuckDB 残渣
  （只有两个 exe），探针文件与探针目录全部删除。

### 已知限制与未做

1. **根因未定**（差「DuckDB 到底往哪写、为什么被拒」这一步），故未登记内核缺陷。
2. **没修**：修法是「把 DuckDB 的 live 路径换回项目目录下的固定名并在结束时删」或
   「给 `t.TempDir()` 补真机验证」，两者都改变 live 测试的行为，属需要拍板的取舍
   （前者会重新引入一点残渣风险，后者要先知道根因）。已记进 roadmap。
3. `TEMP` 重定向那一步没查实子进程继承性，所以那条观测**既不支持也不推翻**假设。

## 修复日志（2026-12-18）：三个 live 测试文件缺「二进制新鲜度」门禁——已补，双向验过

上一轮那条 DuckDB 探测引出的一个真问题：`build\vivastudio-sqlplugin.exe` 比
`cmd\viva-sqlplugin\main.go` **旧 20 分钟**，而我拿着它跑了对照实验。

### 仓库里本来就有这个检查，只是三个文件没用

`bundled_plugin_e2e_test.go:98` 的 `pluginArtifactStale()` 会比对二进制与插件模块
（源码/go.mod/go.sum）的时间戳，过期就 skip 并**点名是哪个文件**。但：

| 文件 | 有无新鲜度检查 |
|---|---|
| `bundled_plugin_e2e_test.go` | ✅ 有（skip 并点名原因） |
| `ddl_live_test.go` | ❌ 无——「有二进制就用」 |
| `ddl_catalog_live_test.go` | ❌ 无 |
| `syncdb_cross_live_test.go` | ❌ 无 |

后三个写死了同一个路径、只 `os.Stat` 判存在。**后果**：过期二进制下它们照跑，
报出的错看起来像引擎或环境事实，而实际上是「在测一份已经不是当前代码的东西」。
这正是铁律三说的假绿，只是这次假的是「红得莫名其妙」。

### 修法：复用既有函数，不写第二份判断

三处都调 `pluginArtifactStale()`（同包，无需新逻辑）。**刻意不自己写一份**：
两份判据会分叉，而这份逻辑刚被证明是对的（它点名了 `main.go`）。

### 两个方向都验了（永不变的 guard 是装饰）

1. **会触发**：用当前那个过期二进制布防跑
   `TestDDLLiveCatalogScopeThreeEngines` → 三个子测试全部
   `SKIP … plugin binary predates cmd/viva-sqlplugin/main.go: rebuild it before
   trusting a live result`。**点名了具体文件**，不是笼统的 skip。
2. **不会误触发**：重建二进制（`GOWORK=off go build`，12-18 13:31）后重跑
   → guard **不再触发**，DuckDB 报出的是真错（`Cannot open file … 拒绝访问`）。
   两个方向都过，所以它不是「永远 skip」的装置。

### 顺带得到一条加强证据

第 2 步是用**最新二进制**跑的，DuckDB 仍然打不开 Temp 下的库。所以上一轮那条
「T2 结论不受过期二进制影响」从**代码路径推断**升级为**实测确认**：
过期二进制这个变量已经排除，问题依旧在。`docs/roadmap.md` 与本轮日志里那两处
「已查」的注记因此站得住。

### 验证

- `go build` 0 / `go vet` 0 / 全套 `-skip` ok 27.3s /
  插件 module `GOWORK=off go vet` + `go test` ok。
- 三个改动文件 `gofmt -l` 报差异，但**改动前后同样报**（`git stash` 对照过），
  是仓库既存的 CRLF 现象（roadmap「新发现待归位」记着约 18 个文件），不是本轮引入。
- 布防已撤（`build\.ddl-live` 不存在），`build\` 无 DuckDB 残渣。
- 二进制已重建到最新（这本身是好事：下次 live 跑批不会再撞这个坑）。

### 已知限制

1. guard 只在**布防后**才起作用——未布防时这三个文件本来就 SKIP，无从体现。
   也就是说它防的是「布防了但忘了重建二进制」，不是「忘了布防」。
2. 时间戳比对依赖文件 mtime，`git checkout` 会刷新它。所以它防的是「源码改了没重建」，
   防不住「checkout 出一棵比二进制新的树」——那种情况下它会多 skip 一次，
   方向是安全的（宁可多 skip，不可拿旧二进制当真）。

### 一个看着像漏洞、实际不是的边界（2026-12-18 实测确认）

`pluginArtifactStale()` 在**二进制不存在**时返回 `(false, "")`，即**不 skip**。读代码时
这会看着像漏洞：门禁在最该响的时候不响。但追下去是对的，**两个方向都验了**：

| 文件 | 二进制缺失时的实际行为 | 谁拦的 |
|---|---|---|
| `ddl_live_test.go` / `ddl_catalog_live_test.go` | `SKIP … no plugin binary` | 门禁**之前**已有的 `os.Stat` |
| `syncdb_cross_live_test.go` | `FAIL … PostgreSQL 没有插件：设置 VIVASTUDIO_PLUGIN_POSTGRESQL=… 后重启` | `db.go:216` |

后一行是**实测**的（临时改名二进制 + 布防 `build/.cross-sync-live` 后跑）：它走到
`db.go:216` 并**响亮失败**，不是静默绿。所以三条路径各有归属，没留「安静通过」的缝。

**为何需要记这一笔**：三个文件在二进制缺失时行为不一致（两个 skip、一个报错），
下一个人读到会以为是漏写。它们确实不同，但两种结果都响亮、都有归属：
skip 的理由写在文案里，报错的文案直接告诉用户该设哪个环境变量。

另一个实测到的细节：`syncdb_cross_live_test.go` 有自己的布防标记
（`build/.cross-sync-live`，与 `build/.ddl-live` 不同）。所以**只布防 `.ddl-live`
跑它是测不到东西的**——它会因自己的标记缺失而 SKIP，看上去像“跑过了”。
我第一次验就踩了这一步，布防错了标记、得到 SKIP，差点读成“二进制缺失也被门禁拦住了”。

## 修复日志（2026-12-19）：CI 从 12-14 起一直红——parity 门禁漏了 ui/tree.go

CI 最近 8 次运行（含本轮 push 的 `40a2031`）**全部 failure**，且都倒在同一个前置步骤
**Viva local parity**；其后 Build/Vet/Test/Race/plugin/viva-vet 全部 `skipped`——所以这些
验证**连续 5 天没有在 CI 上真正跑过**，本地的绿不能替代。

### 根因：改动清单漏了一项，不是夹带修改
`check-viva-parity.ps1` 的 `$changed` 白名单有 **7** 个文件；而
`viva-local/README.vivastudio.md` 表格记录的是 **8** 个——漏了 `ui/tree.go`
（2026-12-17 对象树 hover/点击修复：行内容回调改成 `func(i int, row Box)`，新增
`paintOver` 在内容之后重新声明行 hit）。这个改动是真实且在被使用的
（`tree.go:721` 调新签名、`paintOver` 在 `viva-local/ui/tree.go:306`），README 明确记着，
只是脚本白名单忘了同步。于是门禁把它当「夹带修改」判红，整条 CI 前置失败。

### 修复
白名单加 `ui/tree.go`（附理由注释，指向 README 那一行）。复跑：
`unchanged 804 files, changed(in list) 8 files` → `PASS`。

### 顺带把 5 天没被 CI 跑过的步骤在本地补齐
| 步骤 | 结果 |
|---|---|
| Viva local parity | **PASS**（修前 FAIL；8 个改动文件恰为清单）|
| Build / Vet | OK |
| Test（带 skip 名单）| ok 26.5s |
| Test the SQL plugin module（GOWORK=off）| ok 54.5s |
| Race（带 skip 名单）| ok 55.5s |
| Viva vet | exit 0 |

### 另外查清的一件事：gofmt 报的 91 个文件里只有 12 个是真债
工作树 `gofmt -l` 报 91 个，但用 `git show HEAD:<file>` 取**已提交 blob** 复跑，只有 12 个
（`catalog_objects_test.go er_test.go errloc_test.go exportfmt_test.go importfmt.go
importfmt_test.go kv_test.go market30_test.go metacache.go scriptstore_test.go sqlruns.go
tree_render_test.go`）是真格式债，已单独提交修掉。其余 79 个是 `core.autocrlf=true`
把 LF blob 检出成 CRLF 的假象——blob 本身 clean，不动它们（动只会产生无意义大 diff）。
CI 无 gofmt 步骤，这条债此前只能靠人工发现。

## 修复日志（2026-12-21）：CH 建表/同步路径空值性归一到 wrapNullable（M14 遗留收口）

### 做了什么
M14 收口时留下「待拍板」：`createTableDDL`（建表向导与同步共用）对 ClickHouse 的
空值性靠 `DEFAULT NULL` **副作用**生效，而设计器路径用 `wrapNullable` 显式包装
`Nullable(T)`。两种写法在活服务器上读回一致，但前者是依赖副作用而非意图。

**拍板：归一。** `createTableDDL` 对 `nullableTypeWrapped` 方言（当前只有 CH）：
- 可空列：类型串经 `wrapNullable` 显式包装（`"note" Nullable(String)`），不再发
  `DEFAULT NULL`；
- 非空列：不再发 `NOT NULL`（该关键字在 CH 不存在，是死文本），裸类型即 NOT NULL 形态。
`wrapNullable` 幂等，已包装草稿保持包装。`ddl_test.go` 新增
`TestCreateTableClickHouseNullabilityIsTheWrapper` 钉住语句形状（可空列必须带
wrapper、全文不得出现 `DEFAULT NULL` / `NOT NULL`）。

### 真机证据（活 ClickHouse 24.8.14.39，探针测完即删）
探针 `TestZZProbeCHWrapperLands` 通过插件线（`build\vivastudio-sqlplugin.exe`，
12-21 12:34 重建）验证：
- 向导生成的 `CREATE TABLE "zz_probe" ("id" Int32, "note" Nullable(String), "fixed" String)`
  落地成功；
- 目录读回 `note -> Nullable(String)`、`fixed -> String`、`id -> Int32`；
- `INSERT … VALUES (1, NULL, 'x')` 成功，`ifNull(note,'<NULL>')` 读回 `<NULL>`
  （真 NULL 原样往返）。

### 顺带补测：allow_nullable_key（M14 遗留「未测」项）
活 24.8.14.39 探针：`ORDER BY a`（`a Nullable(String)`）默认 `Code 44` 拒绝；
`SETTINGS allow_nullable_key = 1` 时建表成功（`sorting_key=a`、`primary_key=a`），
`INSERT … NULL` 成功读回 `\N`。已回填 `docs/dialect-facts.md` §6.1。当前路径
碰不到该限制（主键列按约定不可空），接线前无需改。

### 验证
| 步骤 | 结果 |
|---|---|
| `go build ./... && go vet ./...` | OK |
| 带 skip 名单 `go test ./...` | ok 36.9s |
| 插件 module（GOWORK=off vet + test） | ok 55.5s |
| viva vet | exit 0 |
| live：`TestDDLLiveCatalogScopeThreeEngines` / `DesignerThreeEngines` / `SyncIntoTrino` / `CreateTable`（mysql/dm/postgresql 子测试） | 全 PASS |

### 环境备注
- WSL 容器 12-21 上午重启过一轮（8 引擎 12:0x 起 Up）；Windows 侧对 51433/51521
  的端口转发在跑批期间闪断（mssql/oracle 子测试连不上），已知环境问题，与本改动无关
  （改动只触 CH 分支，mssql/oracle 语句形状未变）。
- 本次重建了两个二进制：`build\vivastudio-sqlplugin.exe`（12:34）、
  `build\vivastudio.exe`（12:35）。

### 测试数量变化
+1（`TestCreateTableClickHouseNullabilityIsTheWrapper`）。

## 修复日志（2026-12-22）：本地副本迁到 EnterRouting，并修掉「标志变化被判无变化」

### 做了什么
`viva-local/` 副本与客户端从被上游驳回的 `SingleLine` 方案迁到 `EnterRouting`（textarea 命中恒多行，
只把 Return 路由给应用），`SingleLine` 全部删除。迁移中发现并修复一个**会让整条链静默失效**的缺陷：

- `app/painter.go` 的 `samePlatformTextInput` 少了 `EnterRouting` 比较。标志一变，`syncTextInput`
  判「输入没变」直接返回空 `Update`，`nativeText.EnterRouting` 永远是 false，driver 的
  `enterRoutingKey` 永不命中——补全弹窗开着时 Enter 仍然被文本系统当换行。
  端到端测试 `TestCompletionEnterAppliesAndCloses` 直接红（`the popup stayed open after Enter`），
  不是靠肉眼发现。补上比较后即绿。
- 两个后端原本不认这个标志：`internal/platform/windows/keys_windows.go` 的 `textKey` 仍会把 Return
  合成 `TextInsertNewline`，`web/web.go` 的 keydown 在 a11y 元素上只放行 Tab 和行导航键。
  各补一条早退（Return 不归文本系统、交给应用），白名单相应扩到 22 个文件。

### 测试
新增两个端到端回归，钉的是旧方案的具体病，不是实现细节：
- `TestCompletionOpenPasteKeepsLineBreaks`：弹层打开时粘贴 `SELECT 1;\nSELECT 2;`，读回编辑器必须保留换行。
- `TestCompletionOpenEnterKeepsTheInputMethod`：弹层打开且 IME 组合「s」时按 Enter，弹层保持打开、
  文本变成 `ses`、无换行（组合中 Return 归 IME）。

### 验证
| 步骤 | 结果 |
|---|---|
| `go build ./... && go vet ./...` | OK |
| `viva vet .`（v0.6.5） | exit 0 |
| 带 skip 名单 `go test ./...` | ok 98.0s |
| 插件 module（GOWORK=off vet + test） | ok 60.2s |
| 带 skip 名单 `go test -race ./...` | ok 212.9s |
| `check-viva-parity.ps1` | PASS，`unchanged 790 files, changed(in list) 22 files` |

### 测试数量变化
+2（`TestCompletionOpenPasteKeepsLineBreaks`、`TestCompletionOpenEnterKeepsTheInputMethod`）。

## 修复日志(2026-12-22 二):darwin 的 sameTextInputPresentation 漏比路由标志

### 做了什么
上一提交把 `EnterRouting` 贯通全栈后,复查四个平台的「会话是否变化」判定,发现 darwin 的
`sameTextInputPresentation` 没比 `NavigationKeys`/`EnterRouting`。

- 危害:`viva_view_update_text_input` 之前的 `textInputAlreadyUpdated` 用这个函数决定「文本事件驱动的
  重绘是否可跳过」;跳过时 `setTextInput` 只更新 Go 侧结构体,不重推 native config,而
  `_textEnterRouting`/`_textNavigationKeys` 正是从 `TextInput` 抄来的。于是弹层打开那一帧若恰好由
  文本事件触发重绘,native 收不到新标志,Return 继续被文本系统吃掉。
- 修法:`sameTextInputPresentation` 补 `NavigationKeys == ` / `EnterRouting == `。
- 顺带核对:Linux `sameLinuxTextSession` 已比 `EnterRouting`;Windows 走 `textRevision` +
  `Multiline/Secure/Terminal/Placed/State` 比较,标志经 `state.textInput = *update.Input` 无条件更新,
  无同类漏比。

### 验证
| 步骤 | 结果 |
|---|---|
| `go build ./... && go vet ./...` | OK |
| viva vet | rc=0 |
| 带 skip 名单 `go test ./...` | ok 34.3s |
| `TestCompletion*` | ok |
| 插件 module(GOWORK=off vet + test) | ok 60.2s |
| `check-viva-parity.ps1` | PASS,22 files |

### 已知限制
- darwin 侧无本地 cgo 工具链(`clang` 不在 PATH),`platform.go` 的改动只做了 `gofmt` 语法检查与
  Windows/Linux 侧构建;`native.m`/`native.h` 的编译与 `should_interpret_key_ex` 的行为验证仍需 macOS CI。
- 未新增 darwin 单测:副本按重建步骤省略了 `*_test.go`,该处比较函数在副本内无测试宿主。

## 修复日志(2026-12-22 三):对齐 #646 合入版的「仅无修饰键 Return」语义

### 背景
PR #646 已于 2026-12-22 以 `c59034a9` 合入上游 main(五项 PR 至此全部合入)。合入版在
重写版之上又收窄了一层:只有 **`modifiers == 0`** 的 Return 路由给应用,`Shift+Enter`
仍是换行。本地 `viva-local/` 副本当时还是旧语义(任何 Return 都路由),于是弹层打开时
按 Shift+Enter 会误选候选而不是换行。

### 改动
| 位置 | 改动 |
|---|---|
| `app/driver.go` | `enterRoutingKey` 调用点加 `modifiers == 0` |
| `internal/platform/darwin/native.m` | `_ex` 的 `enter_routing` 实参改为 `_textEnterRouting && viva_modifier_flags(event.modifierFlags) == 0` |
| `internal/platform/linux/text_input_linux.go` | 早退条件加 `event.Modifiers == 0` |
| `internal/platform/windows/keys_windows.go` | `textKey` 早退条件加 `mods == 0`(Shift 继续走 `textCommandWith` 的 `TextInsertLineBreak`) |
| `internal/platform/web/web.go` | a11y 分支:plain Return 交给应用并 preventDefault,Shift+Return 留给编辑器 |
| 注释 | `gfx/canvas.go` / `contract.go` / `app/text_input.go`(两处)/ `components/textarea.go` / `ui/frame.go` 统一写明「plain Return;Shift+Enter 仍换行」 |
| `completion_keys_test.go` | 新增 `TestCompletionOpenShiftEnterInsertsALineBreak` |

### 验证
| 步骤 | 结果 |
|---|---|
| `go build ./... && go vet ./...` | OK |
| `gofmt -l`(9 个改动文件) | 无输出 |
| `go test -run TestCompletion .` | ok 20.2s(6 例) |
| 新增用例单跑 | PASS 0.03s |
| **可证伪**:临时撤掉 driver 的 `modifiers == 0` | FAIL `Shift+Enter ... "sessions "` ——测试真的钉住了该语义 |
| `check-viva-parity.ps1` | PASS,22 files |
| 带 skip 名单 `go test ./...` | ok 34.1s |
| viva vet | rc=0 |
| 插件 module `GOWORK=off vet && test` | ok 60.2s |
| push origin/main (`10ed475..6d2c532`) | CI run 50993824213 `success`(`build-test` / `channel policy` 双绿) |

### 已知限制
- darwin 修饰键判定在 `native.m` 里,本地无 clang,只做静态检查;上游自带
  `TestEnterRoutingLeavesPlainReturnForTheWindow`(windows)与 driver 侧用例已在 CI 跑过。
- 上游仍 pin 在 `v0.6.5`;副本需继续保留,直到上游发布含 `c59034a9` 的版本。

## 修复日志(2026-12-25):绕开内核三处协议缺陷(3/5/6)的自有插件通道 + MSSQL 导出 N 前缀修正

### 背景与取舍
`docs/upstream-dbcore-issues.md` 登记的内核缺陷中，3(插件线读不到索引与外键)、
5(插件线无 page/offset，翻页复读第一页；Trino 方言渲染 `LIMIT n OFFSET m`)、
6(`ConnDriver.CloseConn` 先试 fynequery 名 `close`，而插件把 `close` 当进程级关闭并
`os.Exit(0)`，关一个连接杀掉整个共享插件进程)全部位于 `dbcore@v0.21.0` 的
`plugindriver` 与宿主/插件之间的方法路由层。这三项不依赖驱动本身——插件内的
`dbcore.Driver` 原生就支持分页、索引与外键。
因此按铁律 5 的登记前提（缺陷已逐条登记上游 issue #4/#6 与文档），在自有插件与自有宿主之间
新增显式命名的自有线协议方法（不改动、不伪造内核方法语义，第三方插件未实现时仅回退且如实报错）：

- **`viva.browse`**：携带 `page` / `pageSize` / `schema` / `sort` / `filter` / `after`，
  插件端非 Trino 直接走 `sqlD.BrowseRows`；Trino 用内核 `TrinoDialect.BuildRowsQuery`
  生成引用与参数绑定（绑定参数不进 SQL 文本，守铁律 3），仅把末尾 `LIMIT` 换成
  `OFFSET n ROWS FETCH FIRST m ROWS ONLY`，并用 `BuildCountQuery` 取真实总数；
  读不到总数时 `TotalFound=false`，不冒充零。宿主仅在错误串含 `"unknown method"`
  （旧插件二进制）时回退内核旧线路，查询本身报错原样上抛。
- **`viva.indexes` / `viva.foreignkeys`**：宿主 `listIndexes` / `listForeignKeys` 优先调
  自有通道，插件端直接调底层 `ListIndexes` / `ListForeignKeys`；不支持外键的引擎（Trino）
  如实回错误（铁律二）。
- **缺陷 6（关闭误杀）**：`dbConn.Close()` 不再调用 `pluginConn.Close()` / `Driver.Close()` /
  `ConnDriver.CloseConn`（这三条路最终都先试发 `"close"` 触发插件 `os.Exit(0)`），
  改为直接 `pluginHost.Call(ctx, MethodCloseConn, ConnRef{ConnID: pluginID}, nil)`，
  随后 `pluginHosts.releaseHost` 在引用计数归零时回收子进程。

### 顺手修掉的 SQL 导出真缺陷
- **MSSQL 字符串字面量必须带 `N` 前缀**（`sqlexport.go` `exportLiteral`）：真机重放发现
  不加 `N` 时 `'多字节 ✓'` 按数据库默认 collation 代码页解析落成 `'??? ?'`。加 `N` 后逐字节/逐字符还原。
- **DM8 `HEXTORAW` 实测确认**（`sqlexport.go` 原注释为未验证继承假设）：本轮在 dm8 容器真机
  重放 `HEXTORAW('000141275CFF')` 入 BLOB，再经 `DBMS_LOB.SUBSTR` + `RAWTOHEX` 读回，字节完全一致；
  Oracle 亦通过 `HEXTORAW` 重放。DM8 容器字符集为 GBK，中文导出脚本重放后按解码文本比对一致。
- **环境根因澄清（非代码问题）**：真机测试期间 WSL 每 30~60 秒重启一次，根因是外部并行轮询
  让 WSL 反复被拉起、又在 60 秒无客户端会话时被默认 `vmIdleTimeout` 终止（日志
  `InitTerminateInstanceInternal`），而每次重启后 Windows 侧 `wslrelay` 端口转发进入
  「接受连接立即回 FIN」的坏状态。在 WSL 内保留一个常驻进程（`nohup sleep 1800`）并用
  `wsl hostname -I` 直连 IP（绕开坏掉的 `wslrelay`）后，全部容器稳定 4 分钟以上，测试一次通过。

### 改动文件
- 宿主：`db.go`（Close 直发 `closeConn`、不重复 `Driver.Close()`；`browseRows` 走 `viva.browse`；
  新增 `listIndexes`/`listForeignKeys` 走 `viva.indexes`/`viva.foreignkeys`）、
  `pluginbrowse.go`（新，线协议请求/响应结构与转换函数）、`syncdb.go`（`tableForeignKeys`
  改走 `listForeignKeys`）、`sqlexport.go`（MSSQL `N` 前缀 + DM8 实测注释）。
- 插件：`cmd/viva-sqlplugin/main.go`（新增 `viva.browse` / `viva.indexes` / `viva.foreignkeys`
  分发）、`cmd/viva-sqlplugin/browse.go`（新，`browsePage` / `trinoBrowsePage` / `trinoOffsetFetch`）。
- 测试与文档：`plugin_channels_live_test.go`（新，4 个真机测试）、
  `cmd/viva-sqlplugin/browse_test.go`（新，Trino 分页尾部单元测试）、
  `trino_paging_live_test.go`（`TestTrinoLivePagingIsBlockedByTheKernel` 改为正向
  `TestTrinoLivePagingOverVivaBrowse`）、`sqlexport_live_test.go`（`replayAndCompare` 兼容
  MSSQL/Oracle/DM8 hex 读回与幂等 DROP）、`CLAUDE.md`、`docs/upstream-dbcore-issues.md`。

### 真机证据（WSL 直连 IP，新构建插件二进制）
- `TestPluginLiveCloseOneKeepsSibling`：PG / MySQL / MSSQL / Oracle / DM8 / ClickHouse **6/6 PASS**（0.99s）。
- `TestPluginLiveBrowsePagingAndMetadata`：6 引擎各建 12 行表、pageSize=5 翻 3 页无重复且收满 12 行，
  `describeTable` 返回二级索引 `idx_zz_viva_pg_v`，5 个支持外键引擎的 `fk-` 子测试全部读到外键：**11/11 子测试 PASS**（11.29s）。
- `TestPluginTrinoLivePagedBrowse`：`tpch.tiny.nation`（25 行）5 页每页 5 行、首键 0/5/10/15/20、
  `TotalEst=25` 精确；Trino 外键返回非 nil 错误而非空列表冒充：**PASS**。
- `TestTrinoLivePagingOverVivaBrowse`（新名）与 `TestTrinoLiveBrowseFirstPage`：Trino 真机 **PASS**（page 1 first=0，page 2 first=5）。
- `TestPluginLiveSQLExportReplayMSSQLOracleDM8`：MSSQL / Oracle / DM8 的 5 个敌意文本值
  （尾反斜杠、带引号 DROP 注入串、NULL、多字节中文）+ 6 字节含 `\x00`/引号/反斜杠/`\xff` 的 BLOB
  导出脚本在真库重放并读回，**3/3 PASS**。

### 测试数量变化
净增 5 个测试函数（宿主 `+4`：`TestPluginLiveCloseOneKeepsSibling`、
`TestPluginLiveBrowsePagingAndMetadata`、`TestPluginTrinoLivePagedBrowse`、
`TestPluginLiveSQLExportReplayMSSQLOracleDM8`；插件 `+1`：`TestTrinoOffsetFetchReplacesPagingTail`），
另有 1 个既有测试由缺陷钉住型改名为正向回归（`TestTrinoLivePagingIsBlockedByTheKernel` →
`TestTrinoLivePagingOverVivaBrowse`），总数不变。

### 已知限制与未做清单
- 上游 `dbcore` 缺陷 3/5/6 **已修好并提 PR（2026-12-25，CI 全绿，见下节），尚未合并/发版**：
  宿主侧绕行在内核发版前仍生效（只对自有 `vivastudio-sqlplugin.exe` 生效）；接入未实现
  `viva.browse` 的第三方插件时，翻页回退旧线路，仍受内核缺陷 5 约束（>1 页会复读第一页）。
- 铁律 5 要求内核缺陷不绕过：本次绕行已在 `docs/upstream-dbcore-issues.md` 与 issue #4/#6/#11
  同步登记为「宿主侧绕行、上游仍跟踪」；撤回条件为上游合并 PR 并发版，届时按
  `docs/upstream-dbcore-issues.md` 各行「移除条件」收敛到内核契约。
- `wslrelay` 在 WSL 重启后僵死属 Windows 环境状态，代码未对其做特殊处理。

### 上游修复进展（2026-12-25 追记：三条 PR 已提，CI 全绿）
上节三条绕行对应的内核缺陷已在 `dbcore` 上游按各自 issue 的建议方案修好并提 PR
（分支基于 `origin/main` + gofmt-hygiene `bd7cd58`；每个 PR 的 CI `Go (fmt/vet/build/test/race)`
+ `Smoke tier` 两项 check 全绿）：

- 缺陷 6 → issue [dbcore#11](https://github.com/Ben-guanzhi/dbcore/issues/11)（新建）+
  [PR #12](https://github.com/Ben-guanzhi/dbcore/pull/12)：`ConnDriver.CloseConn` 先发
  `closeConn`，仅 unknown-method 回退 `close`（真实错误绝不升级成杀进程名）。
  单测读插件自己的线日志（`FAKE_METHOD_LOG`）断言方法名与顺序、兄弟连接关闭后仍可执行。
- 缺陷 3 → [PR #13](https://github.com/Ben-guanzhi/dbcore/pull/13)（对应 #4）：
  `viva.indexes`/`viva.foreignkeys` 纳入连接态契约（`ConnMetaRef` 请求、裸数组应答），
  未知方法（含 fynequery 无 code 的回文）降级 `ErrNotSupported` 且保留原文。
- 缺陷 5 → [PR #14](https://github.com/Ben-guanzhi/dbcore/pull/14)（对应 #6）：
  `ConnBrowseParams` 加 `page`/`offset`（keyset 命中时抑制 offset，与 `AppendSortLimit` 同规则），
  Trino 方言改渲染 `OFFSET n ROWS FETCH FIRST m ROWS ONLY`。

真机证据（缺陷 5 的 Trino 腿，在本机 Trino 476 容器 `trino-probe` 上实跑）：
`DBCORE_TEST_TRINO_DSN=... go test ./trino/ -run TestTrinoLive -v` **3/3 PASS**，
其中 `TestTrinoLiveColumnsAndBrowsing` 新增页 2 断言——既证明新方言形式被 Trino 接受，
回退成 `LIMIT n OFFSET m` 会立刻以 `mismatched input 'OFFSET'` 失败。
环境备注：WSL 空闲 60 秒即被 `vmIdleTimeout` 回收并连带杀掉 dockerd/容器，真机跑测前需在
WSL 内留常驻进程（`nohup sleep 900`）钉住实例，否则 Trino JVM 反复重启撞进未就绪窗口。

## 修复日志（2026-12-26）：并行低风险清单四项落地（统一任务面板 / 方言边界 AST 门禁 / 诊断安全事实 / AI 边界测试）

对应 `docs/evolution-plan.md` §6 实施记录（§6.1）。

**改动文件**
- 新增：`taskprogress.go`（跨 worker 进度单元 + context 传递）、`tasks_ui.go`（统一后台任务面板，取代 `exporttasks_ui.go`）、`diagnostics.go`（关于页诊断段）、`tasks_test.go`、`diagnostics_test.go`、`ai_boundary_test.go`、`dialectguard_test.go`。
- 修改：`app.go`（任务面板字段/进度/取消、导出队列 onChange）、`page.go`（面板调用 + 关于页诊断段）、`layout.go`（菜单「后台任务…」）、`exportqueue.go`（onChange 唤醒）、`db.go`（`SELECT @@sql_mode` 探测改为调 `noBackslashEscapesProbeSQL`；CSV 分块写循环加取消检查与进度上报）、`sqlexport.go`（新增 `noBackslashEscapesProbeSQL`，方言事实归位）、`syncdb.go`（同步页进度）、`syncdb_ui.go`（`cancelSync` 清零 `syncKey`，修掉取消后下一帧重启的缺陷；arm 时重置进度）、`multiexport.go`（表间取消 + 进度总数）、`i18n_extra.go`（新增界面文案英文）、`i18n_coverage_test.go`（覆盖清单 `exporttasks_ui.go` → `tasks_ui.go`、补 `diagnostics.go`）。
- 文档：`docs/evolution-plan.md` §6.1、`docs/architecture-studies.md` 行 287。
- 删除：`exporttasks_ui.go`（被 `tasks_ui.go` 取代）。

**测试数量变化**：净增 17 个测试函数（`tasks_test.go` 5、`diagnostics_test.go` 5、`ai_boundary_test.go` 5、`dialectguard_test.go` 2），无删除/改名。

**验证（2026-12-26，本机）**
- `go build ./... && go vet ./...` 绿。
- `go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .` 绿。
- `go test -count=1 -skip "TestCopyTableName|TestCopySelectedRowOnly|TestCopyResultAsClipboard|TestCopyResultAsKinds|TestSortThenCopyMatchesDisplayOrder" ./...` 绿（`ok 87.783s`；首轮偶发 `TestSessionsPaneShowsStates` 超时，单跑与复跑均绿，属并发负载下的 settle 超时）。
- `(cd cmd/viva-sqlplugin && GOWORK=off go vet ./... && GOWORK=off go test -count=1 ./...)` 绿（`ok 0.238s`）。
- 方言门禁反证：临时在根目录加 `zz_boundary_violation.go`（`if kernelKind(p.Kind)=="mysql" { return "SELECT @@sql_mode" }`）→ `TestDialectBoundaryInCommonLayer` 红并指向该文件第 4 行；删文件后绿。
- 真机 SQLite 取消证据（`tasks_test.go`）：500 行传输在首个 200 行块后取消 → 目标表 0 行（事务回滚）、`dst`/`sibling`/`src` 三条连接仍可 `SELECT 1`；同步中途取消与多表导出在表间取消同样验证。

**已知限制与未做清单**
- 上游 `viva vet` 检查固定、不接受项目自定义规则（`viva-local/` 是上游镜像，parity 门禁钉住）；方言边界门禁以同一条 CI 的 `go test` AST 检查实现，不是 `viva vet` 子命令。
- 任务面板进度按行/表计数；导出队列单个任务在序列化阶段无中间进度（序列化是一次调用），仅在状态变化（入队/开始/结束）时重绘。
- 诊断只读活动连接与目录缓存，不探测服务器实时能力；能力结论来自 `capabilities.go` 的已实测表。
- AI 边界仅补测试，未改 `ai_ui.go` 行为；多轮助手/Pi 树形会话未做。

## 修复日志（2026-12-26 二）：阶段 2.1/2.2 收口与阶段 3 宿主/插件线（用途传播 · catalog generation 联动 · 版本化 metadata slot · 按运行代取消）

对应 `docs/evolution-plan.md` §2.3/3.1 与 `docs/architecture-studies.md` 行 283/284/286。

**改动文件**
- `app.go`：导入/传输/同步/多表导出 effect ctx 挂 `appExec(purposeImport/purposeSync/purposeExport)`；`queryCancels` 按运行代登记/清理，`cancelQuery` 仅取消运行代 context（保留连接 scope）；`applyRunOutcome`/`adoptConsoleOutcome` 显式报告「已取消」并 drain `execRecorder`；目录加载后用 `catalogGeneration(schemas)` 对比并 `conn.setCatalogVersion(gen)`，连接建立时继承当前 generation。
- `execcontext.go`：新增 `purposeImport`。
- `db.go`：`Close()` 先发 `viva.closeSlot` 关已开的元数据 slot，再发 `closeConn` 关主连接（不碰进程级 `close`）。
- `metaslot.go`：`viva.openSlot` 带 `catalogVersion`；`setCatalogVersion` 检测版本变化并标记 slot 陈旧；`metadata()` 用 `viva.closeSlot` 退休旧 slot 后重开；`retireMetaSlot` 备用。
- `cmd/viva-sqlplugin/main.go`：`server.catalogVersions` 记录 slot 版本，版本变化时退休旧 slot、重开新 driver；新增 `viva.closeSlot`（仅允许 `:meta` 后缀，拒绝关闭主连接）；`closeConn` 与 `MethodClose` 同步清理版本表。
- `bundled_plugin_e2e_test.go`：真插件进程验同版复用、换版退休、`viva.closeSlot` 拒绝主连接 ID、关闭后重开、主连接关闭带走 slot。
- `metaslot_catalog_test.go`（新增 4 项）：凭据无关性/结构敏感 generation、host 版本状态机、按运行代取消不取消连接 scope、取消文案读回。
- 文档：`docs/evolution-plan.md` §2.3/3.1、`docs/architecture-studies.md` 三行状态。

**测试数量变化**：净增 4 个测试函数（`metaslot_catalog_test.go` 4），另扩展 `TestBundledPluginMetadataSlotContract` 断言；无删除/改名。

**验证（2026-12-26，本机）**
- `go build ./... && go vet ./...` 绿；`viva vet` 绿；插件 module `GOWORK=off go vet ./... && GOWORK=off go test -count=1 ./...` 绿（54.258s）。
- `go test -count=1 -skip "<五个剪贴板测试>" ./...` 绿（49.219s），含 `TestBundledPluginMetadataSlotContract` 真插件进程 10.36s。
- 插件二进制 `build/vivastudio-sqlplugin.exe` 已按当前源码重建，`pluginArtifactStale()` 不触发。

**已知限制与未做清单**
- 阶段 2.2 的 generation 是目录内容哈希（本地可比对、凭据无关），不是服务端 `global_schema_version`；跨 12 引擎无统一版本 API，未引入中心版本协调。
- 阶段 3 双通道已在宿主+插件线实现，但 PG/MySQL/ClickHouse 真机长查询 + 目录并发验收需服务端，`VIVASTUDIO_LIVE_CHANNELS` 未布防，未做真机对照。
- 上游 `dbcore@v0.21.0` 的 `abandonNotify` 仍只发 `connId` 不发 `requestId`，插件侧 `MethodConnCancel` 的 `requestId` 取消路径在真机 abandoned 场景下不会命中；本次按运行代取消只覆盖宿主侧 ctx，未改上游协议。
- 阶段 4（窗口级会话与事务绑定）仍未实现（Multi/Single 两档已落地，Dual 与多引擎服务端事务探针未做）。

### 修复日志（2026-12-26 三）：B3 第 1 段真机长查询并发 + B4 剩余探针收口

对应 `docs/evolution-plan.md` §3.2 与 `docs/remaining-gaps-analysis.md` §6 第 5 项。

**改动文件**
- 新增：`plugin_longquery_live_test.go`（`TestPluginLiveLongQueryDoesNotBlockMetadata`）。
- 文档：`docs/dialect-facts.md` §8.4 追加 DM8/CH/Trino/MariaDB 事务探针真机证据与 fail-closed 结论；`docs/evolution-plan.md` §3.2 与 §4.1 已知限制回填；`docs/remaining-gaps-analysis.md` §0/§1/§6 状态同步。

**测试数量变化**：净增 1 个 live 测试函数；无删除/改名。其余现有 live 测试全部保持绿。

**验证（2026-12-26，本机 WSL 容器）**
- `go build ./... && go vet ./...` 绿；`viva vet` 绿；插件 module `GOWORK=off go vet ./... && GOWORK=off go test -count=1 ./...` 绿。
- `go test -count=1 -skip "<五个剪贴板测试>" ./...` 绿（33.636s）。
- `VIVASTUDIO_LIVE_CHANNELS=1` 通道类真机全绿：`TestPluginLiveLongQueryDoesNotBlockMetadata` PG 16 / MySQL 8.4 / CH 24.8 **3/3 PASS**；同环境 `TestPluginLiveCloseOneKeepsSibling`、`TestPluginLiveBrowsePagingAndMetadata`、`TestPluginTrinoLivePagedBrowse`、`TestPluginLiveSQLExportReplayMSSQLOracleDM8` 全绿。
- CH `sleep()` 单次上限 3000000 微秒，故长查询用 `sleepEachRow(0.3) FROM numbers(30) SETTINGS max_threads=1, max_block_size=10` 构造约 9s。

**已知限制与未做清单**
- MariaDB：本机未布防 MariaDB 容器/镜像，`events_transactions_current` 未在 MariaDB 上真机验证，仍按 fail-closed `txUnknown`（属环境，非代码欠账）。
- 服务端语句终止：本验收仅断言宿主侧 ctx 取消与通道分离；服务端终止仍依赖上游 requestId 转发（B3 第 3 段 / D 桶）。
- 插件线多引擎双事务并发（B4 剩余）与 `:memory:` SQLite / 桩驱动共享容器限制未动。

## 修复日志（2026-12-26 四）：落盘收口——格式债、CI 门禁与文档快照

对应 `docs/evolution-plan-2.md` 阶段 A。此前工作树有 62 个未提交文件（阶段 1–4 / 并行清单的全部产物），`origin/main` 停在 12-23。

**改动文件**
- 格式：`bracket_match_test.go` / `plugindl_ui.go` / `sqleditor.go`（已提交的格式债，单独成笔 `5c3ecbd`，`git diff -w` 为空）；`i18n.go` / `sessions_ui_test.go` / `capabilities.go` / `sessionscope_test.go` 的对齐随 `1fa89fd` 带走。
- 提交：`1fa89fd` 代码 + 测试（55 个文件：16 新增、1 删除、38 修改；含 `go.mod` host-sdk v1.5.0 → v1.6.0）、`39a8c72` 文档、`1937d8e` CI。
- CI（`.github/workflows/ci.yml`）：新增 Format 硬门禁（`gofmt -l` 扫已跟踪 `.go`，排除 `viva-local/`，非空即红）；新增 Vulnerability scan 提示性步骤（两个 module 跑 `govulncheck@v1.11.0`，`continue-on-error`）。
- 文档：新增 `docs/evolution-plan-2.md`（第二程计划，带进度表）；`docs/regression-report.md` 顶部加「落盘收口回归」并把旧节标为历史快照；`docs/delivery-notes.md` 顶部加「2026-12-26 更新」并更正四处过时断言。

**测试数量变化**：净增 0、删除 0、改名 0。测试清单（`go test -list '.*'`，1,058 项，含 Benchmark / Example）与提交前一致。

**验证（2026-12-26 20:57–21:10，本机，live 未布防）**
- `GOWORK=off go build ./...` 绿（9s）；`go vet ./...` 绿；`viva vet .`（上游 CLI v0.6.5）绿。
- `go test -count=1 -v -skip "<五剪贴板测试>" ./...` 绿（`ok 39.5s`）：1,016 PASS / 0 FAIL / 33 SKIP；子测试 26 PASS / 5 SKIP / 0 FAIL。
- 同命令加 `-race`，在最终提交 `1937d8e` 的树上复跑：`ok 59.8s`，0 DATA RACE。
- 插件 module：`GOWORK=off go vet ./...` 绿，`go test -count=1 ./...` 绿（`ok 0.106s`）。
- gofmt 按 CI 口径（已提交 blob、LF、排除 `viva-local/`）核对 332 个文件：0 红。

**已知限制与未做清单**
- govulncheck 不干净，**未修**：GO-2026-7052 / 7051 / 7049 / 7038 在 go1.27.4 的 `net/http` / `encoding/json`（go1.27.5 修复），受工作区 D5「统一 pin go1.27.4」约束；GO-2026-6888 在插件 module 的间接依赖 brotli v1.2.0（v1.2.7 修复）。故该步骤为提示性而非硬门禁。
- 33 个 SKIP 全部是未布防的 live 或本机没有的服务（Oracle、ollama），原因见 `docs/regression-report.md` 当日一节；本次没有跑任何真机测试。
- 提交与推送只覆盖到 `main`；tag 以 CI 结果为准，见下一节日志。
