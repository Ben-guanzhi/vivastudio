# 方言事实库（Dialect Facts）

**读法**：改以下任一处之前必须先查本表 —— `ident.go`、`bindPlaceholders`、
建表/改表向导、EXPLAIN、会话视图、文本产物（CSV/SQL 导出）渲染、类型映射。

**规则**：
- 表里没有的事实 → **先写一次性探针测出来**（测完即删），测出结果再回填本表。
- 每条事实必须带「证据」列（服务器 + 版本 + 读回什么）。**没有证据的行不许进事实表**，
  只能进文末「待验证」。
- 定位到 dbcore/plugindriver 的缺陷 → 写 `docs/upstream-dbcore-issues.md`，不要写在这里。

## 1. 标识符引用（`ident.go` 是全应用唯一规则，无条件引用）
| 引擎 | 引用符 | 备注 |
|---|---|---|
| MySQL / MariaDB | `` ` `` | 反引号 |
| SQL Server | `[ ]` | 方括号 |
| PostgreSQL | `"` | ANSI |
| Oracle / DM8 | `"` | 注意大小写折叠 |
| SQLite / DuckDB / ClickHouse / Trino | `"` | |

## 2. 参数占位符（`bindPlaceholders`）
| 引擎 | 形式 |
|---|---|
| PostgreSQL | `$1 $2 …` |
| SQL Server | `@p1 @p2 …` |
| Oracle / DM8 | `:1 :2 …` |
| 其余 | `?` |

## 3. 反斜杠与文本产物渲染 ⚠️ 双写会改坏数据
| 引擎 | 字符串内反斜杠 | 处理 |
|---|---|---|
| MySQL / MariaDB / ClickHouse | **转义符** | 导出时转义 `\` |
| PostgreSQL / Oracle / SQL Server / SQLite | **字面量** | 导出时**不要**转义，双写会改坏数据 |

- MySQL 的 `NO_BACKSLASH_ESCAPES` 是**会话设置**，不是全局属性：连接时读 `@@sql_mode`
  判定；该字段**只能关、不能开**。

## 4. 空值性与 ALTER
| 引擎 | 行为 |
|---|---|
| SQL Server / MySQL | 裸类型变更**静默翻成可空**；草稿要 NOT NULL 必须重述 |
| Oracle / DM8 / PostgreSQL | **保留**原空值性，只在真翻转时发子句 |
| Oracle | 对冗余 `NULL` 直接报 **ORA-01451**，不可多发 |
| DuckDB | 一条 `ALTER` 只允许**一个动作** |
| ClickHouse | **没有** NOT NULL 关键字，空值性就是 `Nullable(T)` 包装 |
| Trino | 只接受 `SET DATA TYPE` |

## 5. 类型映射（TEXT 系）
| 引擎 | 映射 | 不做的后果 |
|---|---|---|
| SQL Server | TEXT → `nvarchar(max)` | 中文存成 `??` |
| Oracle | TEXT → `CLOB` | 超长/编码截断 |
| Trino | **无 TEXT 类型**，映射 `varchar` | DDL 被拒 |

## 6. 建表语法
| 引擎 | 硬要求 |
|---|---|
| ClickHouse | 必须带 `ENGINE=MergeTree` + `ORDER BY` |
| Trino | 无 `PRIMARY KEY` 语法；拒显式 `DEFAULT NULL`；**拒语句末尾分号**；`CREATE` 必须 `catalog.schema` 限定 |

### 6.1 ClickHouse 的排序键 vs「主键」（2026-12-17 真机实测 24.8.14.39）

❗ 这一节回答一个具体问题：建表向导的「主键」勾选在 CH 上被映射成 `ORDER BY`
（`createtable.go` 的 ClickHouse 分支），**这两个概念差多少？向导要不要分开表达？**

**结论：两个概念确实不同，但向导的映射恰好落在它们相等的特例上，所以不需要分开
表达；需要的是告知用户它不是主键。** 四条实测依据：

**① 它们是两个独立的目录字段，可以不同。**
`ORDER BY (ts, id) PRIMARY KEY ts` 建成功，目录里 `sorting_key = "ts, id"`、
`primary_key = "ts"`。即 `PRIMARY KEY` 在 CH 里是**排序键的前缀索引**（只决定跳过粒度），
不是唯一性约束。

**② 但 `PRIMARY KEY` 必须是排序键的前缀，否则服务器拒。**
实测 `ORDER BY ts PRIMARY KEY id` 报
`Code 36: Primary key must be a prefix of the sorting key, but the column in the
position 0 is ts, not id. (BAD_ARGUMENTS)`。
所以**不存在「主键与排序键无关」的形态**——向导把主键列当 `ORDER BY` 写，永远不会撞上这个限制。

**③ 关键差别：排序键不去重。其它引擎的「主键」会拒重复值，CH 的一个都不拒。**
实测 `ORDER BY id` 的表灌入 3 行同 `id`：**全部成功**，读回
`total=3, uniqExact(id)=1`。去重是 `ReplacingMergeTree` + `OPTIMIZE … FINAL` 做的，
与排序键无关（实测未 OPTIMIZE 前就只剩 1 行，OPTIMIZE 后仍 1 行——该引擎自己在
同批插入内就合了）。

**④ CH 根本没有 `UNIQUE`。** 列级 `id Int32 UNIQUE` 与表级 `CONSTRAINT u UNIQUE (id)`
都被解析器拒（列级报 `SYNTAX_ERROR`，期望列表里无 `UNIQUE`；表级报
`Expected one of: CHECK, ASSUME`）。

### 因此对向导的结论（不改代码，改文案）

- **不需要把「主键」与「排序键」拆成两个输入**：客户端只会把草稿的主键列写进
  `ORDER BY`，而这个选择落在②允许、且①里两者相等的特例上（实测目录读回
  `sorting_key = primary_key = id`）。拆开会使用户能填出一个客户端用不上的字段。
- **但必须告知它不是主键**：用户勾了「主键」在其它引擎上得到的是**唯一性保证**，
  在 CH 上得到的是**排序 + 前缀索引**，重复值照写不误（③）。这是语义差，不是文案差。
- 无主键草稿 → `ORDER BY tuple()`（实测目录里 `sorting_key` 与 `primary_key` 均为空，
  `length(sorting_key)=0`），表能建、能查，只是无排序。

### 顺带查出：CH 的空值性走 `DEFAULT NULL`，`NOT NULL` 确实是空操作

> **更正（2026-12-18）**：本节初版写的是「`NOT NULL` 静默忽略，所以建表向导的
> 「可空」勾选在 CH 上无效」。**后半句是错的**，已重测推翻。错因：初版只对照了
> `String NOT NULL` 与 `String`（两者确实读回同为 `String`），**漏了客户端在可空列上
> 实际发的是 `DEFAULT NULL`**——而那才是 CH 认出可空的那一种。下表是重测结果。

`dialect-facts.md` §4 已记「ClickHouse 没有 NOT NULL 关键字」。实测它确实不产生约束，
但**可空性在 CH 上仍然能表达出来**，走的是另一条路（ClickHouse 24.8.14.39，
读回 `system.columns.type` / `default_kind`）：

| 写法 | 读回的 `type` | `default_kind` |
|---|---|---|
| `a String` | `String` | （空） |
| `a String NOT NULL` | `String` | （空） |
| `a String DEFAULT NULL` | **`Nullable(String)`** | `DEFAULT` |

所以：**`NOT NULL` 是空操作（写了等于没写），但 `DEFAULT NULL` 不是「默认值」，
CH 把它解析成了可空标记。** 两者都不是报错，建表均成功。

**而客户端恰好在可空列上发 `DEFAULT NULL`**（`createTableDDL`：`!Nullable` 发 `NOT NULL`，
`Nullable` 发 `DEFAULT NULL`），所以建表向导的「可空」勾选在 CH 上**是生效的**，
只是经由默认值而不是类型包装：

| 草稿 | 发出的子句 | CH 读回 |
|---|---|---|
| `Nullable = false` | `"id" Int32 NOT NULL` | `Int32` |
| `Nullable = true` | `"note" String DEFAULT NULL` | `Nullable(String)` |

两种草稿建出的是**不同的表**（初版说「同一张表」，错）。

NULL 也真的存得下去：用同步形态建表后 `INSERT … VALUES (2, NULL, 3.5)` 成功，
读回 `note` 为 `\N`（真 NULL）。初版引的「NULL 被静默改写成 `0`」**只对数值列成立**
（`Int32` 列插 NULL 读回 `0`），对 `String` 列读回的是空串而不是 `0`；对真的可空列
（`Nullable(String)`）则是 NULL 原样存下。把它写成普遍规律是过度推广。

### 建表路径已归一（2026-12-21 拍板并已修）

原遗留：`createTableDDL` 没有 CH 分支，空值性靠 `DEFAULT NULL` **碰巧**生效——
设计器路径用 `wrapNullable` 显式表达 `Nullable(T)`，而建表/同步共用的这条路靠的是
默认值副作用。两种写法在活服务器上读回一致（`Nullable(String)`），但后者是
**依赖副作用而非意图**。

**已拍板归一**：`createTableDDL` 对 `nullableTypeWrapped` 方言（当前只有 CH）改为
`wrapNullable` 显式包装，与 `designerAddDef`/`designerModifyStmt` 同一条路；同时
不再对 CH 发 `NOT NULL`（该关键字在 CH 不存在，是死文本）。`wrapNullable` 幂等，
已包装的草稿保持包装。回归测试 `TestCreateTableClickHouseNullabilityIsTheWrapper`
（ddl_test.go）钉住语句形状；真机证据见 BUILD.md 2026-12-21 日志：活 24.8.14.39
上向导生成的 `"note" Nullable(String)` 落地，目录读回 `Nullable(String)`，
`INSERT … NULL` 原样往返（`ifNull(note,'<NULL>')` = `<NULL>`），`fixed String` /
`id Int32` 读回不变。

### 已探测：`allow_nullable_key` 打开后的行为（2026-12-21 真机实测）

此前遗留「打开后行为未测」。现在补上（活 24.8.14.39，探针测完即删）：

| 情形 | 结果 |
|---|---|
| `ORDER BY a`，`a Nullable(String)`，默认 setting | **拒**：`Code 44: Sorting key contains nullable columns, but merge tree setting allow_nullable_key is disabled` |
| 同上 + `SETTINGS allow_nullable_key = 1` | **建表成功**，`sorting_key=a`、`primary_key=a` |
| 该表 `INSERT … VALUES (NULL, 1)` | 成功，读回 `\N`（真 NULL 原样存下） |

结论：可空列进排序键本身可行（开 setting 即可），插入不受影响。当前路径仍碰不到
这个限制（建表向导把主键列写进 `ORDER BY`，主键列按约定不可空），**接线前无需改**；
但若将来允许用户自选排序列，把 `SETTINGS allow_nullable_key = 1` 加进生成的
`ENGINE = MergeTree` 语句即可，语义如上表。

## 7. 会话视图与 kill
| 引擎 | 会话视图 | kill 语句 |
|---|---|---|
| DM8 | `v$sessions`（**复数**） | `CALL SP_CLOSE_SESSION(id)` |
| PostgreSQL | `pg_stat_activity`，**必须** `backend_type = 'client backend'` | `SELECT pg_terminate_backend(pid)` |
| MySQL / MariaDB | `information_schema.processlist` | `KILL <id>` |
| SQL Server | `sys.dm_exec_sessions`，`is_user_process = 1` | `KILL <session_id>` |
| Oracle | `v$session`，**必须** `TYPE = 'USER'` | `ALTER SYSTEM KILL SESSION '<sid>,<serial#>'` |
| ClickHouse | `system.processes`（只有正在跑的查询，**无连接级会话**） | `KILL QUERY WHERE query_id = '<id>'` |
| Trino | `system.runtime.queries`，**必须**过滤 `state` | `CALL system.runtime.kill_query('<query_id>')` |
| SQLite / Redis / DuckDB / MongoDB | 不建模会话 | 不支持（`sessionListSQL` 返回 false） |

### 7.1 会话视图必须排除服务端后台进程（2026-12-17 真机实测）

**证据**：PG 16 / MySQL 8.4.13 / SQL Server 2022 / Oracle Free 23，均本机容器；
探针按 `sessionListSQL` 原样执行并读回行数。

- **PostgreSQL**：`pg_stat_activity` 里 `checkpointer` / `walwriter` / `autovacuum launcher` /
  `logical replication launcher` / `background writer` 的 `usename` 与 `state` **就是 NULL**
  （实测 5 行后台进程，两列全 NULL）。全量返回会让「会话」页被后台进程占满，
  用户列与状态列显示成 NULL 标记 `␀`，且对它们 kill 没有意义。
  → 必须 `backend_type = 'client backend'`；实测该条件下能看到真实连接
  （`128|postgres|-|dbcore|active`）。该列对本应用不可见时（PG < 10）应报不支持而非静默降级。
- **Oracle**：`v$session` 实测 **83 行**，绝大多数 `TYPE='BACKGROUND'`、`USERNAME` 为 NULL；
  过滤 `TYPE = 'USER'` 后只剩真实用户会话（实测 1 行）。另：`logon_time` 需 `TO_CHAR`
  格式化，否则显示随会话区域设置漂移。
- **MySQL**：`information_schema.processlist` 会带出 `event_scheduler`（`Command='Daemon'`）。
  它是真实进程但不可 kill，界面按普通会话列出属于引擎事实，**不额外过滤**
  （与 DBeaver 行为一致）；只是不要把它当作用户会话去 kill。
- **SQL Server**：`is_user_process = 1` 已排除系统会话（实测 2 行：`NT AUTHORITY\SYSTEM` 等）。

**kill 语法实测**（用不存在的目标 id，期望「找不到目标」而非语法错误）：
`SELECT pg_terminate_backend(999999999)` 返回正常（PG 对不存在的 pid 返回 false 而不报错）、
`KILL 999999999` → `Error 1094 Unknown thread id`、`KILL 9999` →
`Process ID 9999 is not an active process ID (6106)`、
`ALTER SYSTEM KILL SESSION '9999,9999'` → `ORA-00026 missing or invalid session ID`。
四条都证明**语句本身被服务器接受**，语法形状正确。

### 7.2 ClickHouse 与 Trino（2026-12-17 真机实测）

**证据**：ClickHouse 24.8.14.39、Trino 476，均本机容器，探针经插件进程执行并读回。

- **ClickHouse**：没有连接级会话概念，`system.processes` 里**每条正在执行的查询是一行**
  （`query_id` 唯一）。实测该表只有 1 行——就是探针自己那条查询，说明它反映的是
  「此刻在跑什么」而不是「谁连着」。因此 `Started` 列必须留空：该表只有 `elapsed`
  （秒数），拿它当开始时间会显示成无意义的数字。
  kill 用 `KILL QUERY WHERE query_id = '<id>'`；实测对不存在的 id **返回成功（0 行）而不报错**，
  所以「kill 没报错」不等于「kill 到了东西」。`SYNC` 后缀同样被接受，但不采用：
  kill 应当异步返回，界面不该为别人的查询阻塞。`KILL MUTATION` 是另一条路径（改数据用），
  与会话无关。
- **Trino**：`system.runtime.queries` 保存**全部查询含历史**——实测 52 行，其中绝大多数
  `state='FINISHED'`，而同一时刻真正 RUNNING 的只有 1 行。所以必须
  `WHERE state <> 'FINISHED' AND state <> 'FAILED'`，否则会话页全是历史。
  `source` 列实测为 NULL（不兜底就会显示 `␀`）。Trino 没有连接级会话，kill 的单位是
  `query_id`：`CALL system.runtime.kill_query('<id>')`，实测对不存在的 id 报
  `Invalid id` —— 语法对、目标不存在。`created` 是 timestamp，用 `TO_ISO8601` 格式化。

## 8. 能力缺口（一律返回 `ErrNotSupported`，**绝不返回空列表**）
- Trino / MongoDB / ClickHouse：不建模索引与外键 → 索引、外键页签不可用。
- 插件连接的 `ListIndexes` / `ListForeignKeys` 恒返回 `ErrNotSupported`
  （索引/外键页签在插件引擎上是空的）→ 属内核侧待修，见 issues 文件。

## 8.1 Trino 的 connector 能力分层（2026-12-17 真机实测，Trino 476）

**`memory` 不是 Trino 的代表，它只是能写的那一个。** 同一台 coordinator 上
`SHOW CATALOGS` → jmx / memory / system / tpcds / tpch，逐能力实测：

| 能力 | `memory` | `tpch` / `tpcds` |
|---|---|---|
| `SHOW SCHEMAS` / `SHOW TABLES` / `SHOW COLUMNS` | ✅ | ✅ |
| `information_schema.columns` / `.tables` | ✅ | ✅ |
| `information_schema.table_constraints` | ✅ | ❌ **该表不存在** |
| 读数据（SELECT / WHERE / ORDER BY / LIMIT） | ✅ | ✅ |
| `CREATE TABLE` | ✅ | ❌ `This connector does not support creating tables` |
| `INSERT` | ✅ | ❌ `This connector does not support inserts` |
| `DROP TABLE` | ✅ | ❌ `This connector does not support dropping tables` |
| `ALTER COLUMN … SET DATA TYPE` | ❌ `does not support setting column types` | 未测 |

所以「Trino 支不支持 X」**没有单一答案**：读路径全 catalog 一致，写路径逐 connector 而定。
客户端不得为 Trino 造任何「写一定能成」的假定；connector 的拒绝按原样呈现（既有做法），
不造替代形态。

**列类型原样报告**（与既有结论一致，非 memory 上也成立）：`bigint` / `varchar(25)` /
`char(16)` / `date` / `integer` / `double`。注意 tpch 的 `lineitem` 里价格列是 `double`
而不是 decimal——这是该 connector 自己的选型，不是驱动归一。

**`information_schema` 里没有约束目录**：非 memory connector 上只有
`applicable_roles / columns / enabled_roles / roles / schemata / table_privileges / tables / views`
——没有 `table_constraints`。这与「Trino 不建模主键」互相印证。

## 8.2 Trino 的分页语法（`LIMIT m OFFSET n` 不存在）

⚠️ 容易按其它引擎的习惯写错。Trino 476 实测：

| 写法 | 结果 |
|---|---|
| `ORDER BY x LIMIT 3` | ✅ 第一页 |
| `ORDER BY x LIMIT 3 OFFSET 3` | ❌ `mismatched input 'OFFSET'. Expecting: <EOF>` |
| `ORDER BY x LIMIT ALL OFFSET 3` | ❌ 同上 |
| `ORDER BY x LIMIT 3, 3` | ❌ `mismatched input ','` |
| `ORDER BY x OFFSET 3` | ✅ 返回 3 之后的全部 |
| `ORDER BY x OFFSET 3 ROWS FETCH FIRST 3 ROWS ONLY` | ✅ **正确的分页形态** |

即：**Trino 用 `OFFSET … FETCH FIRST …`，不用 `LIMIT … OFFSET …`**。写成后者时错误
发生在解析器而非执行期，所以报错位置指着 `OFFSET` 那个词。

现状：内核 `trino/dialect.go:43` 渲染的正是 `LIMIT %d OFFSET %d`，且它的 `trino_test.go:131`
把这个错形态钉成了回归目标。叠加「浏览线协议没有翻页腿」，实际后果是**插件引擎的
翻页静默重复第一页**（不报错）——见 `docs/upstream-dbcore-issues.md` 缺陷 5，
本客户端无法修，已登记。

### 8.2.1 翻页缺口对整库同步/导出的影响（2026-12-17 实测，与方言无关）

这条不是 Trino 特有的：缺的是**线协议里的翻页腿**，所以所有插件引擎共享。
端到端实测（PG 55432 → MySQL 53306，2500 行源表 = 3 页，断言读回目标库/文件）：

| 路径 | 实测结果 |
|---|---|
| 多表导出 | 写出 **100000 行**、不同行只有 **1000**（跑到导出上限；不是短文件，是超限的重复文件） |
| 整库同步 | 120s 内读了 **7,463,000 行**、插入 **1000**；目标库读回 `COUNT=1000, MIN=0, MAX=999` |

机理值得记住：两个循环的退出条件都是「本页不足一页」，而重复的第一页永远是满页，
所以导出会一路读到上限、同步永不结束。**边界：源表 ≤ 一页（1000 行）时一切正常**
（30 行源表实测目标 30 行、文件 30 行）——这是它长期未被发现的原因。

## 8.3 DuckDB 能力探针（2026-12-26，本地文件真机）

本地 `build\` 下 DuckDB 文件经插件进程（`build/vivastudio-sqlplugin.exe;duckdb`）真机探测，读回验证：

| 事实 | 实测回执 |
|---|---|
| 注释 | `COMMENT ON TABLE t IS 'probe'` / `COMMENT ON COLUMN t.id IS 'probe-id'` 均 OK；`SELECT table_name, comment FROM duckdb_tables()` 读回 `probe`，`duckdb_columns()` 读回 `probe-id` |
| 维护 | `ANALYZE t`、`VACUUM`、`TRUNCATE TABLE t` 均 OK；`TRUNCATE` 前 `count(*)=2`、后读回 `0` |
| 不支持 | `REINDEX` → `Parser Error: syntax error at or near "REINDEX"`；`ALTER TABLE t ADD CONSTRAINT ck CHECK (...)` → `Not implemented Error: No support for that ALTER TABLE option yet!`；`SET TRANSACTION ISOLATION LEVEL SERIALIZABLE;` / `SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL ...` → `Parser Error`；`viva.servervars` → `ErrNotSupported` |
| 结论 | `capabilities.go` 的 `duckdb` 行仅置 `Comment` 与 `Maintenance`；`comment.go` 与 `maintenance.go` 按此接线（ANALYZE/VACUUM/TRUNCATE，不含 REINDEX）；`sessionListSQL` 仍返回不支持（不建模会话，见 §7 行 177） |

## 8.4 服务端事务状态探针（2026-12-26，docker exec 真机验证）

探针必须经主事务同一后端执行（宿主 `c.execOne` → 插件 `s.txOf(connID)`），不能用
`metaExecute`（独立元数据 slot 不在事务内）。

| 引擎 | 可用探针 | 真机证据 | 不可用（实测排除） |
|---|---|---|---|
| PostgreSQL 16.15 | `SELECT pg_current_xact_id_if_assigned()::text`，非空=`txActive`、NULL=`txIdle` | `BEGIN; INSERT` 后返回 `808`；`COMMIT` 后 NULL | `pg_stat_activity.state` 恒 `active`，不能作事务证据 |
| MySQL 8.4 | `SELECT COUNT(*) FROM performance_schema.events_transactions_current WHERE THREAD_ID = PS_CURRENT_THREAD_ID() AND STATE = 'ACTIVE'`，1=`txActive`、0=`txIdle` | `START TRANSACTION` 后 `1`；`COMMIT` 后 `0` | `@@in_transaction` 不存在；`information_schema.innodb_trx` 在无写入事务中恒 `0` |
| Oracle 26ai (FREE) | `SELECT COUNT(*) FROM v$transaction t JOIN v$session s ON t.ses_addr = s.saddr WHERE s.audsid = SYS_CONTEXT('USERENV','SESSIONID')`，1=`txActive`、0=`txIdle` | 普通用户 `system`：`CREATE/INSERT` 后 `1`；`ROLLBACK` 后 `0`（`SYSDBA` 下同样成立） | 需对 `v$transaction`/`v$session` 有读权限（`system` 已验证） |
| SQL Server 2022 | `SELECT @@TRANCOUNT`，>0=`txActive`、0=`txIdle` | `BEGIN TRAN` → `1`；`COMMIT` → `0` | — |

**剩余引擎真机探针（2026-12-26，WSL `docker exec`）**：这四款均无可靠的无状态服务端
事务读回，`sessionProbes` 不放行，按铁律二返回 `txUnknown` + 显式错误（不是漏做）。

| 引擎 | 实测证据（为什么没有可用探针） |
|---|---|
| DM8 20241022 | `V$TRANSACTION` / `V$SESSION` 不存在（`Invalid table or view name`），`V$IFUN` 里的 `SF_TRX_GET_TRXID` 在 SQL 中 `Member access unresolved`；`V$SESSIONS.TRX_ID` 即使 `AUTOCOMMIT ON` 的只读 SELECT 也会分配新值；`V$TRX` 对当前会话恒有一行（SELECT 自身即事务），其 `INS_CNT/UPD_CNT/DEL_CNT` 只在 DML 开启的事务中非零、提交后归零，无法区分只读事务与无事务 |
| ClickHouse 24.8.14 | `BEGIN TRANSACTION` → `Code 48: Transactions are not supported (NOT_IMPLEMENTED)`；`system.functions` 无事务状态函数；引擎根本没有事务概念 |
| Trino 476 | `BEGIN` → `SYNTAX_ERROR`（parser 期望 `START`/`COMMIT`/`ROLLBACK`）；无事务状态 API |
| MariaDB | 本机未布防 MariaDB 容器（镜像未拉取），`events_transactions_current` 未在 MariaDB 上真机验证，不套用 MySQL 8.4 结论 |

SQLite 用宿主本地 `InManualTx()`（`sqlite3_get_autocommit` 不存在、`PRAGMA transaction_list` 读到池化连接）。

## 9. 待验证（不许当事实用）
- [x] ~~PostgreSQL / MySQL / SQL Server / Oracle 的会话视图与 kill 语句~~ → 见 §7 / §7.1（2026-12-17 实测）
- [x] ~~ClickHouse（`system.processes`）与 Trino（`system.runtime.queries`）的会话视图与 kill~~
      → 见 §7 / §7.2（2026-12-17 实测，两款引擎已接入 `sessionListSQL`/`killSessionSQL`）
- [x] ~~Trino 除 `memory` 外的 connector 行为~~ → 见 §8.1（2026-12-17 实测 tpch/tpcds：
      读全通、写全拒、无 `table_constraints`）；分页语法另立 §8.2
- [x] ~~Trino / ClickHouse 的「主键」与 `ORDER BY` 语义差异，是否需在向导里区分~~
      → **2026-12-17 两侧均已真机测完**：
      Trino 无 `PRIMARY KEY` 语法、`information_schema` 也无约束目录，故勾选按
      `keyClauseSupported` 隐藏（不是缺文案）；
      ClickHouse 见 **§6.1**——排序键与主键是两个概念，但向导的映射落在两者相等的
      特例上，**不需拆成两个输入**，需告知「它不是主键、不去重」。
      告知文案**已落地**（`create_table_ui.go`：CH 且勾了主键时在 DDL 预览上方显示
      Accent 色说明；`TestCreateTableClickHouseKeyIsSortingNotUniqueness` 钉住语句形态
      与「只在 CH 出现」两个方向）。
      顺带测出 CH 的空值性走 `DEFAULT NULL`（读回 `Nullable(T)`）而 `NOT NULL` 是
      空操作（§6.1 末；**2026-12-18 重测推翻了本节初版「可空勾选无效」的说法**）。
      **未做**：建表/同步路径靠 `DEFAULT NULL` 副作用而非 `wrapNullable` 显式表达
      可空性，两条路该不该归一需拍板（§6.1 末）。
- [x] ~~MSSQL nvarchar 长度折半的具体触发条件（属内核缺陷 2）~~ → 2026-12-17 真机实测：
      **对所有定长 `nchar`/`nvarchar`（非 `max`）生效**。`INFORMATION_SCHEMA.COLUMNS.CHARACTER_MAXIMUM_LENGTH`
      已是字符数（nvarchar(200)→200、nchar(20)→20），内核却 `/2` 当成字节 → 读成
      `nvarchar(100)` / `nchar(10)`。`nvarchar(max)`（-1）与 `varchar` 不受影响。
      证据见 `docs/upstream-dbcore-issues.md` 缺陷 2（已补「触发条件」小节）
