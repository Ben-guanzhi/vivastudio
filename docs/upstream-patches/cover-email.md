# 给 dbcore 维护者的邮件草稿（中英双语）

> 发送方式二选一：
> 1. **直接提 GitHub issue/PR**（token 已有 `repo` 权限，可代提）；
> 2. **邮件**发给 `ben4922@yeah.net`（dbcore 提交作者），附上本文件与 5 个 patch。
>
> 五条缺陷已全部建成 issue（见下表）。patch 只覆盖 DB1 / DB2 / DB4（修复方案明确、
> 无三方依赖）；DB3 / DB5 涉及内核+插件+宿主三方同步，建议先讨论再动手。

---

## 中文版

**标题**：vivastudio 真机验证发现的 5 条 dbcore 缺陷（已建 issue #2–#6，附 3 个 patch）

正文：

ben 你好，

vivastudio（DBeaver CE 复刻客户端）在做 MSSQL/Oracle/DM8/PG/MySQL/CH/Trino/DuckDB
的端到端真机验证时，发现 5 条 dbcore 内核缺陷。每条都有：定位到行的根因、真机复现
步骤（服务器版本与实测输出）、建议修复方案。已全部建成 issue：

| issue | 缺陷 | 严重度 | patch |
|---|---|---|---|
| [#2](https://github.com/Ben-guanzhi/dbcore/issues/2) | DM8 `ListColumns` 强制大写化表名参数，带引号小写名的表查不到列 | 高 | ✅ 已附 |
| [#3](https://github.com/Ben-guanzhi/dbcore/issues/3) | MSSQL `nvarchar`/`nchar` 长度被折半（`CHARACTER_MAXIMUM_LENGTH` 已是字符数） | 高 | ✅ 已附 |
| [#4](https://github.com/Ben-guanzhi/dbcore/issues/4) | 插件连接一律读不到索引与外键（协议无通道，底层驱动已实现） | 中高 | ⏳ 待讨论 |
| [#5](https://github.com/Ben-guanzhi/dbcore/issues/5) | 连接态线协议不携带 schema，部分引擎目录恒为空 | 中 | ✅ 已附 |
| [#6](https://github.com/Ben-guanzhi/dbcore/issues/6) | 浏览线协议没有翻页腿 + Trino 方言分页语法被服务器拒 | **高** | ⏳ 待讨论 |

三个 patch 都是**纯增量、向后兼容**的改动（`omitempty` 字段 / 单函数去 `ToUpper` /
去 `/2`），各自带了测试更新（DB2 的旧测试把错误前提锁死了，必须同步改）。已分别
在本地 `go build` / `go vet` / `go test` 通过。

**DB3 与 DB5 为什么没附 patch**：两条都需要内核、插件、宿主三方同步改（DB3 要新增
`viva.indexes`/`viva.foreignkeys` 通道；DB5 要加 `Page`/`Offset` 字段并改 Trino
方言渲染）。issue 里写了建议方案，想先听你的意见再动手——尤其 DB5 的「协议层不该
让翻页依赖 keyset cursor」那条，涉及契约设计。

**复现环境**：均为 WSL Docker 容器（MSSQL 2022 CU27 / Oracle Free 23 / DM8 20241022 /
PG 16 / MySQL 8.4 / ClickHouse 24.8 / Trino 476）。vivastudio 仓库的
`ddl_live_test.go` / `ddl_catalog_live_test.go`（门控 `build/.ddl-live`）可一键复跑。
一个环境坑：WSL 发行版空闲回收会让全部容器端口同时失效，而容器内自检仍然通过——
只有从宿主侧真实建连才能判断可用性。

详细根因、实测数据与修复建议都在各 issue 正文里。有任何一条你不认同或需要我补充
证据的，直接回复即可。

谢谢！

---

## English version

**Subject**: 5 dbcore defects found by vivastudio's live-server verification (issues #2–#6, 3 patches attached)

Hi Ben,

While running end-to-end verification of vivastudio (a DBeaver CE clone) against
live MSSQL/Oracle/DM8/PG/MySQL/CH/Trino/DuckDB servers, I found 5 defects in the
dbcore kernel. Each has a line-level root cause, a reproduction with measured
server output, and a suggested fix. All five are now filed as issues:

| issue | defect | severity | patch |
|---|---|---|---|
| [#2](https://github.com/Ben-guanzhi/dbcore/issues/2) | DM8 `ListColumns` upper-cases the table argument; quoted-lowercase tables are unreachable | high | ✅ attached |
| [#3](https://github.com/Ben-guanzhi/dbcore/issues/3) | MSSQL halves `nvarchar`/`nchar` length (`CHARACTER_MAXIMUM_LENGTH` is already in characters) | high | ✅ attached |
| [#4](https://github.com/Ben-guanzhi/dbcore/issues/4) | Plugin connections never report indexes/FKs (no wire channel; drivers implement both) | med-high | ⏳ discuss first |
| [#5](https://github.com/Ben-guanzhi/dbcore/issues/5) | Connection-oriented wire carries no schema; some engines' catalogs come back empty | medium | ✅ attached |
| [#6](https://github.com/Ben-guanzhi/dbcore/issues/6) | Browse wire has no page/offset leg + Trino dialect renders a LIMIT/OFFSET form its parser rejects | **high** | ⏳ discuss first |

The three patches are purely additive and backwards-compatible (`omitempty`
fields / dropping a `ToUpper` / dropping a `/2`), each with test updates (DB2's
old test had frozen the wrong premise and must change with the fix). All pass
`go build` / `go vet` / `go test` locally.

**Why no patches for DB3/DB5 yet**: both need kernel + plugin + host changes in
lockstep (DB3 adds `viva.indexes`/`viva.foreignkeys` channels; DB5 adds
`Page`/`Offset` fields and changes Trino's paging render). The issues sketch the
approach; I'd like your take first — especially DB5's "paging should not depend
on whether a keyset cursor was supplied", which touches the contract.

**Reproduction**: all WSL Docker containers (MSSQL 2022 CU27 / Oracle Free 23 /
DM8 20241022 / PG 16 / MySQL 8.4 / ClickHouse 24.8 / Trino 476). vivastudio's
`ddl_live_test.go` / `ddl_catalog_live_test.go` (gated by `build/.ddl-live`)
re-run everything in one shot. One environment gotcha: an idle-reclaimed WSL
distro takes every container port down at once while in-container self-checks
still pass — only a real connect from the host tells the truth.

Full root causes, measurements and fix suggestions are in each issue. If you
disagree with any of them or need more evidence, just reply.

Thanks!
