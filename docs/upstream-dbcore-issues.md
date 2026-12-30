# dbcore 上游缺陷报告（待提交）

本文档存放要提给 `github.com/Ben-guanzhi/dbcore` 的缺陷报告全文，每条都带真机复现步骤与
定位到行的根因。提交后在下面表格登记链接与状态；上游合并发版后按"移除条件"清理本仓库侧的
对应记录（BUILD.md 已知限制、受影响的测试注释）。

- 内核版本：`github.com/Ben-guanzhi/dbcore v0.22.0`（go.mod；7 个 PR 已合入 #10/#7/#8/#9/#12/#13/#14 +#15，见下方提交记录）
- 发现途径：vivastudio 的 MSSQL/Oracle/DM8 同步与 DDL 端到端真机验证（2026-12-15，
  SQL Server 2022 CU27 / Oracle Free 23 / DM8 20241022 / PostgreSQL 16 / MySQL 8.4，
  全部为 WSL Docker 容器，记录见 BUILD.md 修复日志）；
  缺陷 5 来自 Trino 476 的非 memory connector 探测（2026-12-17，tpch/tpcds catalog）
- 共同点：**内核侧的既有测试都抓不到**——一条被测试夹具自身的假设遮住，
  一条是纯文本断言从不碰真服务器（缺陷 2 与 5 都是这一种），一条是协议层缺口
  而底层驱动明明实现了能力（缺陷 3），一条是两条线不对称（缺陷 4）。

| # | 缺陷 | 内核位置 | 严重度 | 状态 | 移除条件 |
|---|---|---|---|---|---|
| 1 | DM8 列目录强制大写化表名参数，带引号小写名的表查不到列 | `dm/catalog.go:34-35` | 高 | **已提交** → [dbcore#2](https://github.com/Ben-guanzhi/dbcore/issues/2) + [PR #7](https://github.com/Ben-guanzhi/dbcore/pull/7)（2026-12-18） | 内核发版包含修复；vivastudio 侧 DM8 网格编辑/同步重跑恢复后，撤掉 `ddl_live_test.go` 里对应的记录性注释 |
| 2 | MSSQL 上报的 nchar/nvarchar 长度被折半 | `mssql/mssql.go:502` | 高 | **已提交** → [dbcore#3](https://github.com/Ben-guanzhi/dbcore/issues/3) + [PR #8](https://github.com/Ben-guanzhi/dbcore/pull/8)（2026-12-18；含测试更正） | 同上；撤掉 `ddl_live_test.go` 中"目录长度折半"的说明 |
| 3 | 插件连接一律读不到索引与外键（协议无通道，底层驱动明明实现了） | `plugindriver/conndriver.go:404-412` | 中高 | **已合入** → PR #13，v0.22.0 已发版（2026-12-31） | 宿主已撤掉 `db.go` 自有通道分派，收敛到内核 `Conn.ListIndexes`/`ListForeignKeys` |
| 4 | 连接态线协议不携带 schema，导致把空名解析不到默认作用域的引擎目录恒为空 | `plugindriver/conndriver.go:387`、`connproto.go:104-112` | 中（宿主可绕） | **已合入** → PR #9，v0.22.0 已发版（2026-12-31） | 宿主 `scopeFor` 透传真实 schema；`catalogScope` 仅保留作 ""/数据库标签的默认 scope 兜底（connBrowse wire 仍无 schema） |
| 5 | 浏览路径的线协议没有翻页腿，且 Trino 方言的 `LIMIT n OFFSET m` 服务器根本不接受——翻页在插件引擎上静默重复第一页 | `plugindriver/connproto.go:163-171`、`trino/dialect.go:36-44` | **高** | **已合入** → PR #14，v0.22.0 已发版（2026-12-31） | 宿主已删 `viva.browse` 通道，走内核 `Conn.BrowseRows`；`trino_paging_live_test.go` 第二条为正向上翻页断言 |
| 6 | 连接关闭方法与连接断开方法同名，宿主关一个连接会把整个插件进程连同其他连接一起杀掉 | `plugindriver/conndriver.go:65`、`conndriver.go:235`（`callConn` 先试 `close`）、`cmd/viva-sqlplugin/main.go:194` | **高** | **已合入** → PR #12，v0.22.0 已发版（2026-12-31） | 宿主 `Close` 已回调 `Conn.Close()`，直发 `closeConn` 的绕过已删 |
| 7 | 取消三段链断在最后一段：`abandonNotify` 只发 `connId`（无 `requestId`）且先发旧拼写 `cancel`、重试条件写反，内核词汇插件收不到取消；宿主 ctx 取消后服务端语句继续跑完 | `plugindriver/driver.go:324`、`plugindriver/host.go` | 中高 | **已合入** → [PR #15](https://github.com/Ben-guanzhi/dbcore/pull/15)（2026-12-31，`requestId` 随通知下发 + unknown-method 回退 `connCancel`；`freeze-exception`） | 宿主取消链已接上（`cancelQuery`/`cancelBrowse` → run ctx → `abandonNotify`），插件 `cancel` 分支按 `requestId` 取消 |

### 提交记录（2026-12-31）

- 全部 7 个 PR（#10 → #7 → #8 → #9 → #12 → #13 → #14）＋ #15 已合入 `dbcore` main，
  tag `v0.22.0` 已发版（GitHub API 核对，main `7558e6f`）。#13/#14 在临时克隆 rebase 解决
  `plugindriver/driver_test.go` 假插件 switch 冲突，测试全绿。
- B1'' conformance：`plugin-runtime/conformance/` 的 statement 协议族不含 `closeConn`/`connBrowseParams`/
  schema 透传方法（dbcore 的 conn 线只在 dbcore 自己的 `plugindriver` 测试覆盖：`conndriver_close_test.go`
  / `conndriver_browse_test.go` / `conndriver_meta_test.go`）→ 在 `dev-assets/workspace-orchestrator/`
  `DECISIONS-2026-12-05.md` 登记豁免。
- 宿主收敛（v0.22.0）：`db.go` 删 `viva.browse` / `viva.indexes` / `viva.foreignkeys` 分派与直发
  `closeConn`（改 `Conn.Close()`）；删 `pluginbrowse.go` 与插件 `browse.go`/`browse_test.go`；
  `cmd/viva-sqlplugin/dispatch.go` `connBrowse` 改用 `p.Page`、`cancel` + `connCancel` 都按
  `requestId` 取消、`scopeFor` 透传真实 schema（"" 或数据库标签仍落 `catalogScope`）；
  新增 `dispatch_test.go` 与 `TestPluginCancelQueryNotifiesPluginRequest`。
- 待真机：`VIVASTUDIO_LIVE_CHANNELS=1` 三条 live 验收（见 `evolution-plan-2.md` §4 验收）当前环境未布防，未跑。

### 提交记录（2026-12-25）

内核三处协议缺陷（条目 3 / 5 / 6）已按各自 issue 的建议方案在 dbcore 直接修好并提 PR，
三分支 CI（fmt / vet / build / test / race + Smoke）全绿：

- 条目 6 → [dbcore#11](https://github.com/Ben-guanzhi/dbcore/issues/11) +
  [PR #12](https://github.com/Ben-guanzhi/dbcore/pull/12)：`CloseConn` 先发 `closeConn`，
  仅 unknown-method 才回退 `close`（真实错误绝不升级成杀进程名）。
- 条目 3 → [PR #13](https://github.com/Ben-guanzhi/dbcore/pull/13)（对应 #4）：
  `viva.indexes`/`viva.foreignkeys` 纳入连接态契约，`Conn.ListIndexes`/`ListForeignKeys`
  接线，未知方法降级 `ErrNotSupported`。
- 条目 5 → [PR #14](https://github.com/Ben-guanzhi/dbcore/pull/14)（对应 #6）：
  `ConnBrowseParams` 加 page/offset（keyset 抑制偏移），Trino 方言改
  `OFFSET n ROWS FETCH FIRST m ROWS ONLY`；真机 Trino 476 live 3/3（含页 2 翻页断言）。

宿主侧（`viva.indexes`/`viva.foreignkeys`/`viva.browse` 绕过与 `db.go` 直发 `closeConn`）
保持不动，等内核发版后再按上表"移除条件"收敛。

### 提交记录（2026-12-24）

五条缺陷已全部建成上游 issue（#2–#6），条目 6 尚未提交（先记录在案，待与上游对齐再提）。

### 提交记录（2026-12-18）

五条缺陷已全部建成上游 issue（#2–#6），正文即本文档对应章节的英文版（含根因、
真机复现步骤、建议修复、宿主侧影响）。**三个 patch 已 push 到 dbcore 并提 PR**
（#7 / #8 / #9，均 open），分支名与 patch 文件名一致；中英双语的提交说明已作为
评论发在 issue #2 下（含 PR 对照表与复现环境说明），#2/#3/#5 下各补了一条指向
对应 PR 的评论。附带的三个 patch 在本地 dbcore 克隆
（`D:/tools/db/dbcore`，v0.21.0-1-g3461718）上生成并通过 `go build` / `go vet` /
`go test`：

| patch | 分支 | 内容 |
|---|---|---|
| `0001-fix-dm-ListColumns-no-longer-upper-cases-the-table-a.patch` | `fix/db1-dm8-case-sensitive-columns` | `dm/catalog.go` 去掉 `ToUpper`（含注释说明） |
| `0001-fix-mssql-stop-halving-CHARACTER_MAXIMUM_LENGTH-for-.patch` | `fix/db2-mssql-nvarchar-length` | `mssql/mssql.go` 去掉 `/2` + `mssql_test.go` 断言更正（旧测试把错误前提锁死，必须同步改） |
| `0001-fix-plugindriver-carry-the-schema-on-the-connection-.patch` | `fix/db4-conn-wire-schema` | `ConnRef`/`ConnTableRef` 加 `Schema`（`omitempty`），`ListTables`/`ListColumns` 透传 |

DB3 / DB5 未附 patch：两条都需要内核+插件+宿主三方同步改（新增通道 / 新增字段并改
方言渲染），issue 里已写建议方案，待上游表态后再动手。

三个 patch 与中英双语的提交说明草稿已入库：[`docs/upstream-patches/`](upstream-patches/)
（`0001-fix-dm-*.patch` / `0001-fix-mssql-*.patch` / `0001-fix-plugindriver-*.patch` /
`cover-email.md`）。

### CI 状态（2026-12-18 查证）

三个 PR 的 `Go (fmt / vet / build / test / race)` job **全部红**，但**不是 PR 引入的**：

- 失败点是 gofmt 步骤，点名五个**既有文件**：`consumer_claims_test.go`、
  `embedded/dispatch.go`、`embedded/dispatch_test.go`、`formparity/formparity_test.go`、
  `pressure/pressure.go`——三个 PR 都没碰它们。
- **`main` 自己也是红的**：最近一次 main 的 CI（run 49471972231）同样因这五个文件失败；
  再往前（47986867621、47771715704、47635912244、47614755685）全红。即 gofmt 漂移
  早于本次 PR，是上游的既有债。
- 三个 PR 各自改动的文件（`dm/catalog.go`、`mssql/mssql.go`、`mssql/mssql_test.go`、
  `plugindriver/connproto.go`、`plugindriver/conndriver.go`）**gofmt 全部干净**
  （逐分支本地复核）。
- `Driver Matrix Smoke` 工作流在三个分支上**全绿**。
- 已在 issue #2 下留言说明（issuecomment-7834766358），并主动提出可以代提一个
  gofmt 清理 PR（等维护者表态）。
- **gofmt 清理 PR 已提**：[dbcore#10](https://github.com/Ben-guanzhi/dbcore/pull/10)
  （分支 `chore/gofmt-hygiene`，2026-12-18）。只对这五个文件重跑 gofmt，零语义改动；
  本地 `gofmt -l .` 清空、`go build ./...` / `go vet` / `go test`（embedded /
  formparity / pressure / 根包）全过。**上游 CI 实测全绿**：CI run 50256892357
  `success`、Driver Matrix Smoke run 50256892584 `success`，PR 状态 `clean`。
  它合入后 main 的 gofmt 步骤应转绿，#7/#8/#9 的 CI 也不再被既有漂移挡住。

### CI 状态（2026-12-22 复验）

- **四个 PR 现在全绿**：#7/#8/#9 已 rebase 到 `chore/gofmt-hygiene`（各自头上多出
  `bd7cd58`），三个分支的 `Go (fmt / vet / build / test / race)` 与 `Smoke tier`
  均 `success`（check-runs 于 2026-12-19T10:5xZ 完成）；#10 自己也是全绿。
  此前 12-18 记录的「三个 PR 全红」只对 rebase 前的旧 head 成立。
- **main 本身仍红**：上游 main 在 12-22 前进到 `6544015`（只删掉了误提交的 27 MB
  `cmd/dbcore-bridge/dbcore-bridge.exe`）；该提交的 CI run 50994654819 仍倒在
  `gofmt` 步骤（vet/build/test/race 全部 skipped）。即 **#10 未合入前，main 的 gofmt
  步骤仍会挡住任何新 PR**。
- **与移动后的 main 无文本冲突**：本地对 `origin/main` 逐个跑 `git merge-tree`，
  四个 PR 各自改的文件与 main 删掉的 exe 无交集（#7/#8/#9 因含 `bd7cd58` 也改了
  那五个 gofmt 文件，与 main 无交集）。GitHub API 的 `mergeable` 在 main 移动后
  暂返 `null/unknown`（重算中），不作判据。

---

## 缺陷 1：DM8 列目录强制大写化表名参数，带引号小写名的表查不到列

**英文标题**：DM8 ListColumns upper-cases the table argument and cannot find tables created with quoted lowercase names

**严重级别：高**。不丢数据，但本客户端在 DM8 上用设计器/同步建出的表**网格增删改全部不可用**，
整库同步对已有表的重跑也会被拒——一个核心功能在第五大引擎上事实上失效。

### 根因

`dm/catalog.go:33-35`（`columnsRecipe`）：

```go
func columnsRecipe(schema, table string) string {
	s := sqltext.QuotedLiteral("oracle", strings.ToUpper(schema))
	t := sqltext.QuotedLiteral("oracle", strings.ToUpper(table))
```

发出的查询以 `WHERE c.OWNER = <大写schema> AND c.TABLE_NAME = <大写table>` 结尾
（`catalog.go:68`）。

DM8 的标识符语义与 Oracle 一致：**不带引号折叠为大写，带引号按原样区分大小写存储**。
真机实测（DM8 20241022 容器）：

```sql
CREATE TABLE "zz_ddl" ("id" INT PRIMARY KEY, "note" VARCHAR(50));
SELECT TABLE_NAME FROM USER_TABLES WHERE TABLE_NAME LIKE 'zz%';
-- 返回 zz_ddl（小写，按引号内原样存储）
```

此后**无论调用方传什么拼写都查不到**，因为驱动无条件大写化参数：

| 调用 | `ListColumns(schema, "zz_ddl")` | `ListColumns(schema, "ZZ_DDL")` |
|---|---|---|
| 实际发出的条件 | `TABLE_NAME = 'ZZ_DDL'` | `TABLE_NAME = 'ZZ_DDL'` |
| 返回列数 | **0** | **0** |

而字典里明明有：`SELECT COUNT(*) FROM USER_TAB_COLUMNS WHERE TABLE_NAME = 'zz_ddl'` → 2。

### 为什么调用方传进来的拼写本来就查得到

调用链是 `ListTables` → 宿主拿到字典里的**存储拼写** → 原样传回 `ListColumns`。宿主侧实测
（`vivastudio` 的 `tableColumns`，db.go:1020-1039）：先 `ListTables` 拿到表清单，用
`strings.EqualFold` 按名匹配（所以无论哪种拼写都能确认表存在），再把**调用方原拼写**传给
`ListColumns`。实测 `tableColumns(ctx, "", "zz_ddl")` 返回 `ok=true, 列数=0`
——表确认存在、随后被配方大写化弄丢。由于配方**无条件**大写化参数，两种拼写实测都返回 0，
所以这不是"调用方传错了名字"，而是**参数在进配方之前是对的，配方把它改坏的**。

### 同一驱动内部自相矛盾（证明这不是有意设计）

`columnsRecipe` 的注释说它是 "Oracle's columns query minus the identity join"、列顺序与 Oracle
配方保持一致——但只在**列顺序**上一致。Oracle 驱动自己的目录查询**不做大写化**
（`oracle/` 包内无任何对 schema/table 参数的 `ToUpper`，真机实测 Oracle 对 `ora_quoted` 精确
匹配、对 `ORA_QUOTED` 返回 0，行为正确）。而 DM 驱动的 `ListIndexes` 走的是
`oracleRecipe` → `oracle.OracleDialect.CatalogQuery`（`dm/dm.go:60-63`），**同样不大写化**。

结果：同一张带引号小写表，在 DM 驱动里**索引能匹配、列匹配不到**。两条路径对大小写的处理
不一致，说明 `ToUpper` 是笔误而非约定。

### 为什么既有测试抓不到

`dm/contract_test.go:53-56` 的夹具把大小写规范化做在了测试侧：

```go
// Unquoted DM identifiers fold to upper case (Oracle-compatible), so every
// reference has to use the stored name.
TableName:  strings.ToUpper,
ColumnFold: strings.ToUpper,
```

夹具自建的表名先经过 `strings.ToUpper`，等于**只测了不带引号的世界**；带引号小写名这条路径
在现有契约下不可达，缺陷因此对内核自己的测试套件不可见。

### 建议修复

参数**原样下发**，不做 `ToUpper`——调用方传回的正是 `ListTables` 给出的存储拼写，这与 Oracle
驱动的现有行为完全一致，也是最小改动。

如需兼容"调用方手里是不带引号建表后被折叠的大写名"的旧调用方，可做**精确匹配优先、
零行时再用大写名重试一次**：

```sql
WHERE c.OWNER = :s AND c.TABLE_NAME = :t        -- 第一遍，精确
-- 0 行时：
WHERE c.OWNER = :s AND c.TABLE_NAME = UPPER(:t) -- 第二遍，兼容折叠名
```

不建议直接改成 `UPPER(c.TABLE_NAME) = UPPER(:t)`：同一 schema 下 `ZZ_DDL` 与 `zz_ddl`
是两个不同的标识符、可以共存，盲匹配会把两张表都当命中，返回双份列。

### 对宿主（vivastudio）的影响面

- `describeTable` 列为空 → 网格的加行/删行/批量编辑全部拒绝（定位不到主键）；
- 整库同步：首跑正常（用源端列建表），**重跑读不到目标列**而被拒绝——宿主侧已把该拒绝
  断言为正确行为（宁可拒绝不可静默重复写入），但同步因此对 DM8 不具备增量性；
- 结构页列类型显示为空。

---

## 缺陷 2：MSSQL 上报的 nchar/nvarchar 长度被折半

**英文标题**：MSSQL type expression halves CHARACTER_MAXIMUM_LENGTH for nchar/nvarchar, but that column is already in characters

**严重级别：高**。目录里所有 nchar/nvarchar 列的宽度都是真实值的一半，并且存在一条
**经结构迁移脚本造成数据截断**的路径（见影响面）。

### 根因

`mssql/mssql.go:493-494` 的注释给出前提，`:502` 据此除以 2：

```go
// store UTF-16, so INFORMATION_SCHEMA reports byte length and the type length
// is half of it (P1-2).
const sqlTypeExpr = `CASE
	...
	WHEN c.DATA_TYPE IN (N'nchar', N'nvarchar') THEN
		c.DATA_TYPE + N'(' + CASE WHEN c.CHARACTER_MAXIMUM_LENGTH = -1 THEN N'max'
			ELSE CAST(c.CHARACTER_MAXIMUM_LENGTH / 2 AS nvarchar(10)) END + N')'
```

前提不成立：`INFORMATION_SCHEMA.COLUMNS.CHARACTER_MAXIMUM_LENGTH` 是**字符数**，
不是字节数；按字节计的是 `sys.columns.max_length`。真机实测（SQL Server 2022 CU27）：

| 声明 | `sys.columns.max_length`（字节） | `CHARACTER_MAXIMUM_LENGTH`（内核实际读的列） |
|---|---|---|
| `nvarchar(200)` | 400 | **200** |
| `varchar(200)` | 200 | 200 |
| `nchar(10)` | 20 | **10** |
| `nvarchar(max)` | -1 | -1 |

内核查询用的正是 `INFORMATION_SCHEMA.COLUMNS c`（`mssql.go` CatalogColumns 分支），
所以 `/2` 把字符数又除了一遍。经驱动实测：声明 `nvarchar(80)` 的列上报为 `nvarchar(40)`，
`nvarchar(200)` 上报为 `nvarchar(100)`。

注意第一条分支（char/varchar/binary/varbinary）**不除**是对的：二进制类型的
`CHARACTER_MAXIMUM_LENGTH` 就是字节数，char/varchar 在单字节排序规则下字符数等于字节数。
错的只有 nchar/nvarchar 这一支。

### 触发条件（2026-12-17 真机实测补充）

把「具体在什么条件下折半」测全了——**对所有定长 `nchar` / `nvarchar` 列生效，无一例外**；
判断依据只看类型分支，与排序规则/长度大小无关：

| 声明类型 | 是否折半 | 真实类型表达式（经 `describeTable` 读回） |
|---|---|---|
| `nvarchar(200)` | 是 → `nvarchar(100)` | ❌ |
| `nchar(20)` | 是 → `nchar(10)` | ❌ |
| `varchar(200)` | 否 | ✅ `varchar(200)` |
| `nvarchar(max)` | 否（`-1` 走 `max` 分支） | ✅ `nvarchar(max)` |

即：长度值是**正整数**的定长 N 类型都会被 `÷2`；`max`（`CHARACTER_MAXIMUM_LENGTH = -1`）
不经过 `/2` 分支，所以不折。`char` 在非 Unicode 排序规则下按单字节处理，不折（上面谓的
「单字节排序规则」前提成立时）；`nchar` 一律是双字节字符，故总折。真机复现命令：在 SQL
Server 2022 CU27 建 `CREATE TABLE ... (a nvarchar(200), b varchar(200), c nchar(20), d nvarchar(max))`，
对比 `INFORMATION_SCHEMA.COLUMNS.CHARACTER_MAXIMUM_LENGTH` 与驱动 `ListColumns` 回报即可。

### 为什么既有测试不仅没抓到、还把错误锁死了

`mssql/mssql_test.go` 的 `TestSqlTypeExprUnicodeLengthHalved` 是**纯文本断言**：检查
`sqlTypeExpr` 字符串里含 `"CHARACTER_MAXIMUM_LENGTH / 2"`、且 nchar/nvarchar 落在除 2 的
分支。它从不连服务器执行，因此把错误前提固化成了回归目标——谁修掉 `/2`，这个测试反而会失败。

### 建议修复

去掉 `/2`，保留 `-1 → max`；同步把 `TestSqlTypeExprUnicodeLengthHalved` 改为断言**不**除 2，
并把 `mssql.go:493-494` 的注释更正为"`CHARACTER_MAXIMUM_LENGTH` 已是字符数；按字节计的是
`sys.columns.max_length`"。更稳妥的做法是给该表达式补一个**真机断言**（或至少录制一个
SQL Server 的固定目录结果做夹具），避免再靠对文档语义的记忆写配方。

### 对宿主（vivastudio）的影响面

- 结构页/网格列头显示的宽度是真实值的一半；
- `describeTable` 的类型进入设计器草稿——设计器对比的是同一份目录读出的两侧，所以不会
  误生成 ALTER（这点实测过），但用户看到的类型是错的；
- **数据截断路径**：vivastudio 的结构迁移脚本生成器把目录上报的类型原样写进目标 DDL
  （`ddlgen.go` 的 `generateMigrationSQL` 使用 `c.LeftType`）。源端 `nvarchar(200)` 被上报为
  `nvarchar(100)`，生成的目标列就是 `nvarchar(100)`——超过 100 字符的值在传输时被截断或报错。
  此路径系代码级分析，未单独做端到端真机复现，特此注明。

---

## 缺陷 3：插件连接一律读不到索引与外键（协议无通道，底层驱动明明实现了）

**英文标题**：Plugin connections report ErrNotSupported for ListIndexes/ListForeignKeys although the underlying drivers implement both

**严重级别：中高**。无数据风险，但结构页的**索引页签与外键页签在除内置 SQLite 外的所有引擎上
都是空的**——用户建了索引却看不到，容易误以为没建成。

### 现象（真机实测）

同一张表，索引确实存在于服务器字典，应用的结构页却报 0 个：

```sql
-- PostgreSQL 16：字典里有
SELECT indexname FROM pg_indexes WHERE tablename = 'zz_idx';
-- → zz_idx_pkey, zz_idx_x
```

```
describeTable("public", "zz_idx") → cols=2 idx=0     ← 应用目录读
describeTable("dbo",    "zz_idx") → cols=2 idx=0     ← SQL Server 同样
```

### 根因

`plugindriver/conndriver.go:404-412`，两个方法无条件返回 `ErrNotSupported`：

```go
func (c *Conn) ListIndexes(ctx context.Context, schema, table string) ([]dbcore.IndexInfo, error) {
	// Indexes are not part of the connection-oriented protocol; a host that
	// needs them uses the statement-oriented one.
	return nil, fmt.Errorf("%w: a plugin connection does not report indexes", dbcore.ErrNotSupported)
}

func (c *Conn) ListForeignKeys(ctx context.Context, schema, table string) ([]dbcore.ForeignKeyInfo, error) {
	return nil, fmt.Errorf("%w: a plugin connection does not report foreign keys", dbcore.ErrNotSupported)
}
```

注释说宿主可以走"statement-oriented"路径，但那意味着宿主自己按引擎写目录 SQL 并复刻索引分组的
装配逻辑（如 `postgres.go` 的 `ListIndexes` 把索引部件聚合成分组索引）——这些方言配方与装配
逻辑正是内核的职责，宿主复刻一份等于把方言知识搬出内核。

协议层的现状：插件元数据通道共 14 个——`viva.triggers` / `triggerdef` / `routines` /
`routinedef` / `sequences` / `viewdef` / `enumtypes` / `checks` / `partitions` / `packages` /
`packagedef` / `jobs` / `synonyms` / `servervars`——**没有 indexes，也没有 foreignkeys**。
触发器、CHECK、分区都因为有通道而工作正常，恰好反衬这两个是漏掉的。

这不是 Trino 那类"引擎不建模"的诚实 `ErrNotSupported`：底层驱动（MSSQL/Oracle/DM8/PG/MySQL）
全都实现了 `ListIndexes`/`ListForeignKeys`，是 wire 层把它拒掉的。宿主侧把错误吞掉、按"该引擎
不报"降级是正确行为（半面板不该弹错误框），但能力缺失发生在内核协议层。

### 建议修复

`Call` 机制本身是通用的（`plugindriver.Driver.Call(ctx, method, params, result)`、
`ConnDriver.Call(ctx, method, params)` 都收任意 method 名），补两个通道是纯增量：

1. 内核把 `viva.indexes` / `viva.foreignkeys` 纳入插件元数据通道契约（与 checks/partitions 同形：
   参数 `{ConnID, Schema, Name}`，引擎无该能力时回 `ErrNotSupported`，绝不挂起调用方）；
2. 插件端 handler 就是一行直通：解码后调真实驱动的 `ListIndexes` / `ListForeignKeys`，编码返回；
3. 宿主在 `describeTable` 里对插件连接优先走通道、失败再落到 `sqlD.ListIndexes`（保持内置连接
   直连路径不变）。

第 3 步即使内核不动也能在宿主侧做（通道分发是通用 Call），但通道本身应当由内核纳入契约，
否则各宿主自造通道名会 fragmentation。

### 对宿主（vivastudio）的影响面

结构页索引页签、外键页签在 MySQL/MSSQL/Oracle/DM8/PG/ClickHouse/DuckDB 上均为空
（Trino 的空是引擎语义，属正确行为）；索引/外键的**创建与删除**不受影响（那走执行路径，
真机验证通过），受影响的只是"读回来"。

---

## 缺陷 5：浏览路径没有翻页腿，且 Trino 方言的分页语法服务器不接受

**英文标题**：The browse wire carries no page/offset, so paging silently re-reads page 1 — and Trino's dialect renders a LIMIT/OFFSET form its own parser rejects

**严重级别：高**。这是本轮（2026-12-17，Trino 476 真机）查出的最严重一条：它**不报错**。
用户点第二页，网格显示的是与第一页完全相同的行，界面没有任何异常提示。

### 两个独立的缺陷叠在一起

**其一：线协议里没有翻页这条腿。** `plugindriver/connproto.go:163-171` 的 `ConnBrowseParams`
只有 `{connId, table, limit, filter, sort, after}`——**没有 page，也没有 offset**。
`conndriver.go:419-455` 的宿主侧构造因此无处安放 `req.Page`；插件端
（`vivastudio/cmd/viva-sqlplugin/main.go` 的 `MethodConnBrowse` handler）只能把 `Page` 恒当 1，
仅在收到 keyset cursor 且恰有一个排序键时才设 2：

```go
// The kernel suppresses OFFSET when a keyset cursor is applicable, so
// Page=2 with a single After+Sort is exactly the continuation request.
if len(r.After) > 0 && len(r.Sort) == 1 {
	r.Page = 2
}
res, err := sqlD.BrowseRows(ctx, s.scopeOf(req), p.Table, r)
```

于是**没有排序键、或排序键多于一个**的翻页请求，全部落到第一页。实测（Trino 476，
`tpch.tiny.nation` 25 行，每页 5 行）：

| 请求 | 结果 |
|---|---|
| page 1（无排序） | 5 行，first=`0` |
| page 2（无排序） | **5 行，first=`0`** ← 与第一页逐行相同，且 `err == nil` |
| page 3（无排序） | 5 行，first=`0` |

三页共 5 个不同行（应为 15）。

**其二：即便插件端把 Page 传对了，Trino 方言也会生成服务器拒绝的语句。**
`trino/dialect.go:36-44` 的 `LimitOffset` 渲染 `LIMIT %d OFFSET %d`，而 Trino 476 实测：

| 语句形态 | 结果 |
|---|---|
| `ORDER BY x LIMIT 3 OFFSET 3` | ❌ `mismatched input 'OFFSET'. Expecting: <EOF>` |
| `ORDER BY x LIMIT ALL OFFSET 3` | ❌ 同上 |
| `ORDER BY x LIMIT 3, 3` | ❌ `mismatched input ','` |
| `ORDER BY x OFFSET 3` | ✅ 返回 3 之后的全部 |
| `ORDER BY x OFFSET 3 ROWS FETCH FIRST 3 ROWS ONLY` | ✅ **正确的分页形态** |

带排序键走 keyset 那条腿时同样撞上它：page 1 拿到 `0..4`，page 2 服务器直接答
`line 1:71: mismatched input 'OFFSET'`——即 **keyset 只在引擎不退回 OFFSET 时才有救**，
而 Trino 的 tpch connector 走的是后者。

### 为什么既有测试抓不到

- `trino/trino_test.go:131` 断言的正是 `"LIMIT 10 OFFSET 10"` 这个**错误**形态——纯文本断言，
  从不连服务器（与缺陷 2 的 `TestSqlTypeExprUnicodeLengthHalved` 同一种把错误锁死的写法）；
- 宿主侧的既有 Trino live 测试（`trino_live_test.go`）只读目录与 `SELECT 1`，**从不翻页**；
- 插件协议的假插件回放测试用固定帧，不产生第二页请求。

### 建议修复

1. `ConnBrowseParams` 加 `Page int` / `Offset int`（`omitempty`，旧插件忽略未知字段仍可工作），
   宿主侧 `BrowseRows` 把 `req.Page` 与算出的 offset 填进去；插件端 handler 透传，
   **不再用 `len(r.After) > 0` 反推 Page**；
2. `TrinoDialect.LimitOffset` 改为渲染 `OFFSET %d [ROWS] FETCH FIRST %d ROWS ONLY`，
   并把 `trino_test.go` 的断言从 `LIMIT 10 OFFSET 10` 改为新形态；
3. 更根本的一条：**协议层不该让「翻页」依赖调用方是否给了 keyset cursor**。现在这个隐含耦合
   （有 cursor 才算第二页）是把两个正交概念塞进一个字段造成的。

### 对宿主（vivastudio）的影响面

- **所有走插件的引擎**（PG/MySQL/MSSQL/Oracle/DM8/Mongo/CH/DuckDB/Trino）的网格翻页：
  无排序键时第二页起重复第一页；Trino 额外因方言语法被服务器拒。
- 内置 SQLite 连接不受影响（它走语句态 `BrowseRows`，offset 正常）。
- 整库同步与导出走分页循环（`syncdb.go:612`、`db.go:1189-1204`），因此**同样受影响**，
  且**比网格翻页更严重**——已于 2026-12-17 端到端复现，见下节。

### 对整库同步与导出的影响面（2026-12-17 端到端实测）

此前这一栏只按代码路径推断，现已在真机上跑出结果。布防：`dbcore-pg`（55432，源）+
`dbcore-mysql`（53306，目标）+ 现构建的 `vivastudio-sqlplugin`，门控标记
`build/.paging-blast`；断言一律**读回目标库 / 读回目标文件**，不采信宿主自己的报告。

| 路径 | 实测 | 结论 |
|---|---|---|
| 浏览循环本身（30 行源表，每页 10 行，page 1/2/3） | 三页的 `first` 全是 `0`，三页合计 **10** 个不同行（应为 30），`err == nil` | 与网格翻页同一形状 |
| **多表导出**（`runMultiExport` → `readTableRowsView`，源表 **2500 行**） | 写出的 SQL 文件 **100000 行**、其中**不同行只有 1000 行**、6.9 MB；耗时 1.6s；`Dropped` 正确点名了该表 | **不是短文件，是超限文件** |
| **整库同步**（`syncDatabase` → `syncTable`，同一张 2500 行源表） | 120s 超时窗口内读了 **7,463,000 行**、插入 **1000**、跳过 **7,462,000**；目标库读回 `COUNT=1000, MIN=0, MAX=999` | **循环不收敛** |

为什么比网格翻页更严重，两个循环的退出条件都是「**返回的行数不足一页**」
（`syncdb.go:635`、`db.go:1200`），而重复的第一页永远是满页：

- **导出**因此不会提前停，一直读到导出上限（默认 10 万行）为止——用户得到的是一个
  10 万行、只有 1000 个不同值、比源表大 40 倍的文件。`Dropped` 提示只说「这张表没导全」，
  说不出来的是「文件里 99% 是重复行」。
- **同步**因此永不结束：它把第一页读了一遍又一遍，靠主键去重把重复行全部跳过，
  所以**不会写坏数据**，但会一直跑到用户取消。实测两次分别是 240s 读 15,020,000 行、
  120s 读 7,463,000 行（同一张 2500 行源表）。
- 一处**必须如实说明的边界**：源表不足一页时（≤ `syncPageSize` = 1000 行）两条路径都正常，
  实测 30 行源表同步后目标库 `COUNT=30`、导出文件 30 行。**本缺陷只在源表超过一页时发作**，
  这也是它长期没被发现的原因——小表看不出任何异常。

附带查明的一条（**与本缺陷无关，已登记进 `docs/roadmap.md` 的「新发现待归位」**）：

- **浏览本身不慢**：PG→MySQL 方向，单页 100 / 300 / 1000 行分别 13.3 / 10.6 / 20.9 ms
  返回。所以「插件线上一页 1000 行要很久」不成立。
- **慢的是逐行往返**：早期用「一行一条 INSERT」经插件线灌 2500 行造数，10 分钟未跑完；
  改 multi-row INSERT 或绕开插件线后秒级灌完。那是**造数通道**的开销，不是浏览路径的。
- 同步循环在分钟量级这件事，**现在不能归因**：它跑的正是上面那个不收敛的循环，
  读的绝大部分是重复的第一页。得等本缺陷修好、循环能收敛后重测。

> 复现用的探针文件是一次性的（`zz_paging_blast_live_test.go`，门控 `build/.paging-blast`），
> 按铁律四在取到上述结论后删除；结论以本节的表格为准。

### 宿主侧已修的部分（与本条分开）

浏览路径此前还把 schema 硬编码成 `""`（`ConnBrowseParams` 没有该字段），Trino 因此**每一页都失败**
（`tableRef("", "nation")` 渲染出 `""."nation"`，解析器报 `Zero-length delimited identifier
not allowed`）。这与缺陷 4 同根，修法也一致：handler 改用该连接自己的 `catalogScope`。
该修法已落地并有回归证明（`trino_paging_live_test.go` 的 `TestTrinoLiveBrowseFirstPage`）——
它是**缺陷 4 的第三处表现**，不是本条的一部分；本条讲的是翻页。

---

## 提交时的附注（五条共用）

- 四条都在 vivastudio 的真机验证中被发现。缺陷 1 与 3 宿主按"诚实降级"处理并在测试里记录，
  **未做绕过**（能力在内核，硬绕等于把方言知识搬出内核）；缺陷 2 宿主**无法**自愈
  （宽度在内核查询里就错了，宿主拿到的已经是折半值）；缺陷 4 宿主**已**自行绕过
  （`catalogScope`），原因是它卡住了三个引擎的全部目录功能，而在插件里补属同一进程的最小修法——
  内核修好后可整体删除，见跟踪表的移除条件。
- 如需复现环境：容器均为 WSL Docker（`mcr.microsoft.com/mssql/server:2022-latest`、
  `container-registry.oracle.com/database/free`、DM8 20241022 官方镜像、`trinodb/trino:476`、
  `clickhouse/clickhouse-server:24.8-alpine`，DuckDB 为进程内文件库），vivastudio 仓库的
  `ddl_live_test.go` 与 `ddl_catalog_live_test.go`（门控文件 `build/.ddl-live`）可一键复跑。
- **一个环境坑值得一并记录**：WSL 发行版空闲回收会让全部容器端口同时失效，而容器内部自检
  （`docker exec … client`）**仍然通过**——只有从宿主侧真实建连才能判断可用性。本轮
  ClickHouse 就出现过"容器内正常、宿主 9000 握手 EOF"；其官方镜像的 `default` 用户默认只允许
  容器内回环，宿主映射端口得到的是**误导性的 "password incorrect"**。

---

## 缺陷 4：连接态线协议不携带 schema，目录查询对部分引擎恒为空

**英文标题**：The connection-oriented wire carries no schema, so catalog reads return nothing on the engines that do not resolve an empty name

**严重级别：中**。宿主侧已自行绕过（`cmd/viva-sqlplugin/main.go` 的 `catalogScope`），但这是协议层的不对称，任何宿主/插件都会再踩一次。

### 现象

经插件连接的三家引擎，`ListTables`/`ListColumns` **返回 0 行且 `err == nil`**，而同一台服务器上表就在那里（2026-12-16 真机，DuckDB / ClickHouse 24.8 / Trino 476）：

- DuckDB：`information_schema.tables` 按空 `table_schema` 过滤 → 0 行（默认作用域是 `main`）
- ClickHouse：`system.tables` 按空 `database` 过滤 → 0 行（作用域是连接打开的库）
- Trino：`ListTables` 直接报 `trino: 需要一个 catalog 名`

对 PG / MySQL / MSSQL / Oracle / DM8 无影响——它们的驱动把空名解析成连接的默认作用域，所以这条缺陷长期不可见。

### 根因

`plugindriver/conndriver.go:387`（连接态）只发 `ConnRef{ConnID}`：

```go
raw, err := c.driver.callConn(ctx, connMethodTables, ConnRef{ConnID: c.connID})
```

`connproto.go:104-106` 的 `ConnRef` 没有 schema 字段，`ConnTableRef`（`:109-112`）只有 `ConnID`+`Table`。于是插件侧 `ListTables(ctx, "")` / `ListColumns(ctx, "", table)` 只能拿到空串。

**同一内核的语句态路径是对称的**：`driver.go:504` 的 `Driver.ListTables` 发的是 `SchemaArgs{Schema: schema}`——调用方传什么就送什么。同一个 `ListTables(schema string)` 契约，两条线一个带 schema、一个丢掉，属于协议层漏项而非设计取舍。

### 建议修复

给两处请求补上调用方已有的参数（纯增量，`ConnRef`/`ConnTableRef` 加字段即可，旧插件忽略未知 JSON 字段仍可工作）：

```go
type ConnRef struct {
    ConnID string `json:"connId"`
    Schema string `json:"schema,omitempty"`   // 新增
}
type ConnTableRef struct {
    ConnID string `json:"connId"`
    Schema string `json:"schema,omitempty"`   // 新增
    Table  string `json:"table"`
}
```

插件的 handler 改成把 `ref.Schema` 透传给驱动即可（**不再需要**空串兜底）。若担心旧插件只认 `ConnID`，可用同一份 `SchemaArgs` 结构转发，两条线就彻底一致了。

### 宿主侧现在的绕过方式（供内核评估）

`cmd/viva-sqlplugin/main.go` 在 `Open` 时记录 `catalogScope(spec)`（DuckDB → `main`、ClickHouse → 连接的库或 `default`、Trino → `catalog[.schema]`），列表/列查询用它替代空串；未列出的引擎仍发空串。内核修好后这段映射即可整体删除——本文件顶部的跟踪表已写明该移除条件。

### 为什么既有测试抓不到

内核的 `plugindriver` 测试用假插件回放固定帧，不连真实服务器；而真实服务器测试（各引擎的 `*_live_test.go`）走的是**语句态** API（`Open(dsn)` → `ListTables(schema)`），恰好是携带 schema 的那条线。连接态这条线只有宿主在用，所以缺陷在宿主侧才现形。
