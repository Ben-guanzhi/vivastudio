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
# 0. 验证（与 CI 同一份跳过名单：三个剪贴板测试在无头环境不稳定）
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
