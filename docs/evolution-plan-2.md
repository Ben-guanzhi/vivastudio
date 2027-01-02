# VivaStudio 演进计划·第二程（收口 → 减负 → 解锁）

**状态**：2026-12-26 建档并开始实施。第一程（[`evolution-plan.md`](evolution-plan.md)，架构研读落地版）
六阶段已基本收口，DBeaver CE 复刻也「可做的都做完了」，本程不再堆功能。

**与既有文档的关系**：`CLAUDE.md` 的铁律与 DoD 不变；里程碑见 [`roadmap.md`](roadmap.md)；
第一程的残留项见 [`remaining-gaps-analysis.md`](remaining-gaps-analysis.md)。本文只管此后的顺序、验收与回滚。
每阶段收尾沿用「改动文件 / 测试数量变化 / 真机或端到端证据 / 已知限制与未做清单」四件套，日志落 `BUILD.md`。

---

## 0. 进度

| 阶段 | 内容 | 状态 |
|---|---|---|
| A | 落盘收口：格式债、分组提交、CI 门禁、文档快照、推送与 tag | 已完成（CI run 51971779177 于 `34909ec` 转绿，2026-12-26） |
| B | 上游收口：dbcore 7 个 PR 合并与发版、删除宿主侧绕行、wire 级取消 | 已完成（2026-12-31）：#10/#7/#8/#9/#12/#13/#14/#15 合入、v0.22.0 发版、vivastudio 升级删三处绕行、cancel 接线；live 三条验收未布防 |
| C | 结构减负：拆 `app.go` / `cmd/viva-sqlplugin/main.go` / `BUILD.md`，杂项归位 | C1 / C2 / C3 / C5 已完成（2026-12-26）；C4（可选）未做 |
| D | 安全补齐：SSH 隧道主机密钥校验 | 已完成（2026-12-26） |
| E | viva 升级并删除 `viva-local/` | 触发式（等上游发布含 `c59034a9` 的 tag） |
| F | 生态与残余：市场一期、第二个插件、残余功能项、性能基线 | F1 / F2 完成（2026-12-27，`build-log/037.md`）；F3 连接对话框字段显隐完成（2026-12-27，`build-log/036.md`）；F3 三引擎服务端归因、跨控制台结果槽与 F4 性能基线完成（2026-12-31，`build-log/039.md`；归因仅验证到 DSN→驱动解析层，无真机监听） |

---

## 1. 涉及层级

| 层 | 内容 |
|---|---|
| **L5 vivastudio** | 阶段 A、C、D、F 的全部改动 |
| **L1 dbcore** | 阶段 B：合并 7 个 PR 并发版 |
| **L0 / 治理面** | 规则 3（wire 改动须 bump 协议并更新 conformance）；删 `viva-local` 时同步 `AGENTS.md` 规则 1 例外表与 `docs/workspace-exceptions.json` |

不涉及 L2（host-sdk / plugin-runtime / mcp-facade）代码改动，不涉及 L3。

---

## 2. 现状基线（2026-12-26 实测，非推断）

| 项 | 结果 |
|---|---|
| 构建 / vet / `viva vet` | 通过（build 9s） |
| DoD 测试 | 根 module `ok 39.5s`：1,016 PASS / 0 FAIL / 33 SKIP（全部为未布防的 live）；插件 module 通过 |
| `-race`（CI 有、本地 DoD 没有） | `ok 57.0s`，0 DATA RACE |
| CI 门禁 | parity / build / vet / test / race / viva vet / 打包齐全；**无 gofmt、无 govulncheck** |
| 版本控制 | `origin/main` 停在 12-23；此后 5 个提交未推送，另有 62 个未提交文件（阶段 1–4/6 的产物）；唯一 tag 是 `zz-backup-main-20261217` |
| 上游 dbcore | ✅ 2026-12-31 更新：PR #7/#8/#9/#10/#12/#13/#14/#15 全部合入 main，tag `v0.22.0` 已发版（更早观测：#7–#14 全部 open、最新 tag v0.21.0、无一标注 `freeze-exception`） |
| 上游 viva | 五个 PR 已全部合入 main（#646 于 12-22 以 `c59034a9` 合入）；最新发布 v0.7.1（12-16）不含它们 |
| 凭据 | 数据库口令与 AI key 走 OS keyring；TLS 无 `InsecureSkipVerify` |
| SSH | `ssh.go:99` `HostKeyCallback: ssh.InsecureIgnoreHostKey()` |
| 结构 | `app.go` 6,795 行 / 193 个方法：`model` 结构体 850 行（L471–1320）、`newModel` 829 行、`adopt` 696 行、约 40 个 effect key/outcome 类型（L95–462）；`BUILD.md` 1,852 行 / 215KB，最新日志在文件末尾 |
| govulncheck@v1.11.0 | 根 module 4 项可达（GO-2026-7052 / 7051 / 7049 / 7038，均 go1.27.4 标准库，go1.27.5 修复）；插件 module 另有 GO-2026-6888（brotli v1.2.0，v1.2.7 修复） |
| 工作区健康检查 | 27 项 0 FAIL |

量级粗估：S ≤ 半天，M 1–2 天，L ≥ 3 天。

---

## 3. 阶段 A · 落盘收口（P0，S）

**改动清单**
- **A1** `gofmt -w` 清零格式债（不含 `viva-local/`）。已提交且本批次未改动的文件单独成笔。
- **A2** 分组提交：格式 / 代码 + 测试 / 文档 / CI。
- **A3** 推送 `main`，让 CI 首次覆盖这批代码；红了只修红。
- **A4** CI 补门禁：`gofmt -l` 硬门禁（已跟踪文件，排除 `viva-local/`，非空即红）；`govulncheck@v1.11.0` 先为提示性步骤（`continue-on-error`），转硬条件写在该步骤注释里。
- **A5** 文档快照：`regression-report.md` 顶部加当日一节并把旧节标为历史；`delivery-notes.md` 顶部加更新节并更正过时断言。
- **A6** CI 全绿后打首个 semver tag `v0.1.0`。

**验收**：CI 全绿；`git status` 干净；CI 口径（已提交 blob、LF）`gofmt -l` 为空；tag 存在于 origin。

**回滚**：均为 `main` 上的加法提交，`git revert`；tag 被消费前可删。

---

## 4. 阶段 B · 上游收口（P0，M，需所有者合并）

`remaining-gaps-analysis.md` 把 dbcore 列为「D 外部阻塞」，但仓库所有者与 vivastudio 是同一人——这是**所有者决策门**，不是外部依赖。

**改动清单**
- **B1** 合并顺序（2026-12-26 在 `--shared` 临时克隆里用真实合并穷举 24 种顺序核实，原仓库未动）：
  - `main` + #10 + #7 + #8 依次合并**全部干净**。
  - **#9 与其余三个 wire PR 两两无冲突**，可紧接着合入。
  - **#12 / #13 / #14 两两互斥**：不论先后，第二个必冲突；24 种顺序无一例外。
  - 冲突**只在 `plugindriver/driver_test.go`**（1–2 处、45–83 行，各 PR 往同一处加测试用例）；
    生产代码 `connproto.go` / `conndriver.go` 在所有组合下都能自动合并。解法二选一：逐个 rebase
    并保留双方测试后合入，或把三者并为一个 PR。
- **B1'** 每个 PR 补 `freeze-exception` 标注。#13 标题是 `feat`，需写明「不加会坏」：宿主目前只能靠私有 `viva.indexes` / `viva.foreignkeys` 通道绕行，第三方插件拿不到。
  附带一条评审意见：#13 让内核常量直接采用 `viva.*` 拼写（`MethodConnIndexes = "viva.indexes"`），
  产品名进了 L1 的 wire 契约。合并前值得决定是保留，还是内核用中性名、宿主侧继续说 `viva.*`。
- **B1''** ✅ 已核对（2026-12-26，读本地分支差异）。四个 wire PR 均**未**改 `plugindriver/proto.go` 的
  `ProtocolVersion = 1`，也**均未**更新 conformance suite（套件在 `plugin-runtime/conformance/`，没有任何 PR 触及）。
  - 不 bump 可以豁免：宿主要求 banner 版本严格相等（`plugindriver/driver.go:110`），bump 等于让所有已部署插件被拒；
    四个改动都是加字段 / 加可选方法且带 `omitempty` 与 unknown-method 回退，是唯一兼容的做法。
  - 「更新 conformance suite」这半句是实缺口：建议合并时给套件补三条用例——schema 透传（#9）、
    `page` / `offset` 翻页（#14）、`closeConn` 优先于 `close`（#12）；或在 `DECISIONS` 里登记豁免。
- **B2** 发版 v0.22.0（wire 加字段，走 minor）。
- **B3** vivastudio 升级后按 [`upstream-dbcore-issues.md`](upstream-dbcore-issues.md) 的「移除条件」删三条绕行（Trino 分页尾部渲染、`catalogScope` 兜底、直发 `closeConn`）。宿主与插件同版本配对（`plugindriver.Banner`）不放松。
- **B4** ~~宿主接上 `MethodConnCancel`（插件侧已实现、宿主零调用），收掉取消链最后一段。~~ ✅ 2026-12-31 已收口（dbcore v0.22.0，PR #15）：取消链为 `cancelQuery`/`cancelBrowse` → run ctx → 内核 `abandonNotify`（带 `requestId`）→ 插件 `cancel`/`connCancel` 按 `requestId` 取消；`TestPluginCancelQueryNotifiesPluginRequest` 绿（`build-log/038.md`）。
- **B5** 文档更正：上述「外部阻塞」表述改为「所有者决策门」。

**验收**：绕行删除后 `TestPluginLiveBrowsePagingAndMetadata` / `TestTrinoLivePagingOverVivaBrowse` / `TestPluginLiveCloseOneKeepsSibling` 真机全绿；长查询取消后服务端 `pg_stat_activity` 中该语句消失。

**回滚**：真机复验前保留绕行；`go.mod` 回退 v0.21.0（B3 已按 `build-log/038.md` 删除绕行，回退须同时恢复 `pluginbrowse.go` / 插件 `browse.go` 与 `db.go` 分派）。

---

## 5. 阶段 C · 结构减负（P1，M，排在 A 之后）

**C1 拆 `app.go`**（纯移动、同包、零逻辑改动）

| 新文件 | 内容 | 约行数 |
|---|---|---|
| `app_effects.go` | 约 40 个 effect key/outcome 类型（L95–462） | 370 |
| `app_model.go` | `model` 结构体及附属类型（L471–1419） | 950 |
| `app_init.go` | `newModel`（829）+ `adopt`（696） | 1,525 |
| 按域若干文件 | 连接档、控制台 / 会话 / 事务、运行 / 取消、网格、Redis KV、补全、导入导出、偏好 | 其余约 3,700 |
| `app.go` | 仅入口 | ≤200 |

两个坑：现有两道门禁都是**文件清单驱动**——`translationCoverageFiles()`（`i18n_coverage_test.go:76`）与
`dialectguard_test.go:32` 的方言归属表。新文件不登记，门禁就静默跳过它。另加一条行数预算测试防回流。

**C2** 拆 `cmd/viva-sqlplugin/main.go`（1,254 行）：入口与 banner、方法分派、连接生命周期分开。

**C3 拆 `BUILD.md`**：`BUILD.md` 留稳定的构建说明与索引；`docs/verification.md` 承接「验证」节（L139–346）；
`docs/build-log/` 承接修复日志。原文逐字搬（证据串要 grep 得回来，如 `拒绝访问`、`Cannot open file`），旧位置留指针；
同步改 `CLAUDE.md` 的「开工」一行。

**C4（可选）** i18n 字典（`i18n.go` + `i18n_extra.go` 约 1,900 行 Go 字面量）改为 `//go:embed` 资源。
迁移期用一次性等价测试（解码结果 deep-equal 旧字面量）兜底。

**C5** 杂项：根目录 `lscx.md`、`AIyskj.md`（M3 / M7 任务书）移入 `docs/history/`；三个 live 测试里 5 处
`D:\tools\db\vivastudio\build\...` 硬编码改为相对路径或环境变量（`ddl_live_test.go:48,116`、
`ddl_catalog_live_test.go:266`、`syncdb_cross_live_test.go:38,69`）。

**进度**：C1 提交 `7550513`、C2 提交 `ce91341`；C3/C5 见 `docs/build-log/033.md`；C4（可选项）按 §9 决策项 4 留待所有者决定。

**验收（C1）**：拆分前后 `go test -list '.*' | sort` 完全一致；build / vet / race 全绿；每个新文件带头部状态注释。

**回滚**：每个域一笔独立提交，单笔 revert。

---

## 6. 阶段 D · SSH 主机密钥校验（P1，S–M）

**现状**：`ssh.go:99` 固定 `InsecureIgnoreHostKey()`，经隧道传输的数据库凭据对中间人暴露；注释自述「known_hosts 是下一步」。

**改动清单**
- 改用 `golang.org/x/crypto/ssh/knownhosts`（`x/crypto v0.59.0` 已在依赖里，零新增）。
- known_hosts 放 profile 目录，OpenSSH 格式，可预置。
- 首次连接弹指纹确认（对齐 DBeaver 的 prompt-accept），接受即落盘。
- 密钥变更硬拒绝，并在报错里点名。
- 新文案走 `tr()`（`ssh.go` 已在 i18n 覆盖清单内）。

**验收**：无网络单测直接调 `HostKeyCallback`，覆盖四种情形——未知主机待确认、接受后落盘且再连静默通过、
同主机换钥被拒、预置匹配静默通过。UI 路径加断言：拒绝时未发起任何认证。

**进度**：已完成（2026-12-26），明细与真机（本机回环 SSH 握手）证据见 `docs/build-log/034.md`；
并行出现的第二套实现的取舍与增量移植（+6 测试，**待合并**）见 `docs/build-log/035.md`。

**回滚**：单提交 revert。升级后每个主机首次连接多一次确认，写进交付说明。

---

## 7. 阶段 E · viva 升级并删除 `viva-local/`（触发式，L）

- **触发条件**：上游发布含 `c59034a9`（2026-12-22）的 tag。
- **E0 现在可做**：在一次性 worktree 里把 require 指到上游 main 伪版本、去掉 `replace`，统计各包编译错误数，
  得到迁移规模表，测完即删（铁律四）。上游已前进 50 多个提交并重构为 `base/` + `components/`，不会是小改。
- **触发后**：删 `viva-local/`（733 文件、158,841 行）与 `replace` → 删 CI 的 parity 步骤与 `check-viva-parity.ps1` →
  同步 `AGENTS.md` 规则 1 例外表与 `docs/workspace-exceptions.json`（白名单 replace 归零）→
  用新 API 重评「多光标」与「PNG 像素回读」两项框架限制。

**回滚**：迁移在分支上过 DoD + race + 一周自用后再合；前后各打 tag。

---

## 8. 阶段 F · 生态与残余（P2）

- **F1 市场一期零服务端**：catalog JSON 放静态地址（[`plugin-market-schedule.md`](plugin-market-schedule.md) 原话「静态托管即可先行」）。
  验收：全新 profile 填 URL → 列出 → 下载 → 校验 → 安装 → 连接成功；篡改哈希被拒。
- **F2 用第二个插件证明市场链路**：目前唯一的插件就是随包的 `vivastudio-sqlplugin`。
  验收：经目录安装、升级、卸载后零孤儿进程、注册表清空、用户数据可导出（AGENTS.md 规则 10）。
- **F3 残余功能项**：~~连接对话框字段显隐走能力表~~（已完成，详见 [`build-log/036.md`](build-log/036.md)：按 dbcore `spec.go` / `tls.go` 源码裁剪 SSL 下拉模式、客户端证书、SSH/代理开关与可空用户名，并修通 Redis `Database → Params["db"]` 真生效）；~~MySQL / MSSQL / Oracle 的服务端归因~~ 已完成（`build-log/039.md`：默认 `connectionAttributes` / `app name` / `PROGRAM`，用户显式设置优先；验证到 DSN→驱动解析层，本机无三类服务端监听，真机会话页未验）；~~跨控制台结果槽~~ 已完成（共享路径按 `consoleID` 路由结果、关闭控制台取消在途查询；并修复 `loadConsole` 恢复顺序导致切回控制台读不回结果）。
- **F4 性能基线**：~~vivastudio 在工作区 `PERF-BASELINE.json` 里零条目~~ 已完成（`build-log/039.md`：登记 `BenchmarkViewOf5000x40` / `EagerProjection` / `LazyVisibleCells` / `TransposedView`，`--update-baseline` 保留该段）。

---

## 9. 待决策项

| # | 决策 | 卡住什么 |
|---|---|---|
| 1 | dbcore 7 个 PR 的合并与 `freeze-exception` 标注（#13 算修复还是特性；#12 / #13 / #14 逐个 rebase 还是并成一个 PR；#13 的 `viva.*` 命名是否保留） | 阶段 B 整段 |
| 2 | 工作区 D5 从 go1.27.4 升到 ≥ go1.27.5；插件 module brotli 升到 ≥ v1.2.7 | govulncheck 门禁转硬；本地构建产物的 4 个标准库漏洞 |
| 3 | 代码签名：CI 打包用 `--no-sign`，未签名 exe 会触发 SmartScreen | 发布分发的信任 |
| 4 | C4 i18n 资源化是否做 | 可选，不阻塞 |
