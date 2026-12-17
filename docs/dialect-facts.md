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
客户端不得为 Trino 造任何「写一定能成」的假定；connector 的拒绍按原样呈现（既有做法），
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

## 9. 待验证（不许当事实用）
- [x] ~~PostgreSQL / MySQL / SQL Server / Oracle 的会话视图与 kill 语句~~ → 见 §7 / §7.1（2026-12-17 实测）
- [x] ~~ClickHouse（`system.processes`）与 Trino（`system.runtime.queries`）的会话视图与 kill~~
      → 见 §7 / §7.2（2026-12-17 实测，两款引擎已接入 `sessionListSQL`/`killSessionSQL`）
- [x] ~~Trino 除 `memory` 外的 connector 行为~~ → 见 §8.1（2026-12-17 实测 tpch/tpcds：
      读全通、写全拒、无 `table_constraints`）；分页语法另立 §8.2
- [ ] Trino / ClickHouse 的「主键」与 `ORDER BY` 语义差异，是否需在向导里区分
      （Trino 侧已有结论：无 `PRIMARY KEY` 语法、`information_schema` 也无约束目录，
      故向导的「主键」勾选在它上按 `keyClauseSupported` 隐藏，不是缺文案；
      待补的是 ClickHouse 的排序键与「主键」的差异是否要分开表达）
- [x] ~~MSSQL nvarchar 长度折半的具体触发条件（属内核缺陷 2）~~ → 2026-12-17 真机实测：
      **对所有定长 `nchar`/`nvarchar`（非 `max`）生效**。`INFORMATION_SCHEMA.COLUMNS.CHARACTER_MAXIMUM_LENGTH`
      已是字符数（nvarchar(200)→200、nchar(20)→20），内核却 `/2` 当成字节 → 读成
      `nvarchar(100)` / `nchar(10)`。`nvarchar(max)`（-1）与 `varchar` 不受影响。
      证据见 `docs/upstream-dbcore-issues.md` 缺陷 2（已补「触发条件」小节）
