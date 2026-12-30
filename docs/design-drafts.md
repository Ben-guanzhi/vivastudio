# VivaStudio 可执行设计草案：能力表显隐 · 事务态服务端探针 · AST 边界门禁

**状态**：2026-12-28 设计草案（只设计，未改代码）。对象是 `docs/architecture-studies.md` §7 中三项仍需收口的模式；
事实基线以 2026-12-28 工作树逐行核对为准。每份草案按「现状证据（带行号）→ 设计（类型/函数/文件）→ 机械门禁（测试名）→ 实施顺序 → 验收 / 回滚」组织。
规模估算：S ≤ 半天，M 1–2 天。

| 草案 | 主题 | 主要文件 | 规模 | 依赖 |
|---|---|---|---|---|
| A | 能力表驱动显隐（收口） | `capabilities.go`、`connection_dialog.go`、`app_connect.go`、`capabilities_test.go` | M | 无 |
| B | 事务态服务端探针（接线） | `sessionscope.go`、`app_init.go`、`app_adopt.go`、`app_console.go`、`layout.go`、`page.go` | M | A 的表型约定（不硬依赖） |
| C | AST 边界门禁（扩面） | `dialectguard_test.go`（或新 `archguard_test.go`）、`engines.go`、`planoracle.go` | M | A（迁移站点要用 A 的表/hleper） |

> 纪律沿用 `CLAUDE.md` 铁律：不支持显式表达（铁律二）、方言先探针后实现（铁律四）、门禁必须真断言（铁律一）。

---

## 设计 A · 能力表驱动显隐（收口）

> **实施记录（2026-12-28）**：A 已落地——`capabilities.go` 改为 `capability` iota + `capCount` 哨兵、`engineCapabilities` 数组、`capabilityLabels` 数组；新增 `tabGateTable` + `tabVisible`（`capKV` 仅 redis 落表，mongo 仍由运行时 `isKVOnly()` 兜底，不凭未验证假设改表）；`connFieldTable` 增 `File`/`FileHint` 并迁移 `connection_dialog.go`、`app_connect.go:198,431`；门禁新增 `TestEveryCapabilityHasLabel`、`TestCapabilityTablesCoverEveryEngineKind`、`TestFileEngineMatchesConnFieldTable`、`TestTabGateTableCoversVisibleTabs`、`TestKVTabRuntimeFallback`；`diagnostics_test.go` 同步（redis 现有「键值浏览」能力，零能力行改用 mongo）。`go build` / `go vet` / 相关测试全绿。

### A.0 现状与缺口（证据）

已落地（`capabilities.go`）：

- 能力矩阵 `engineCapabilityTable`（`capabilities.go:104-151`，12 个引擎 × 11 项能力）；
- 连接字段表 `connFieldTable`（`:205-217`）、`sslModesFor` / `sslModeAllowed` / `certFieldVisible`（`:223-264`）；
- tab 显隐 `visibleTabs`（`:286-315`）、会话子视图 `visibleSessionView`（`:320-327`）；
- 门禁 `capabilities_test.go` 四组（矩阵一致 `:13`、未知 fail-closed `:63`、与旧谓词一致 `:78`、与 SQL 契约一致 `:117`）；
- 次级入口已接线：`connection_dialog.go:91-126,178,227`、`app_connect.go:447`。

仍存在的缺口：

1. **同一能力集合在 5 处平行书写**：`capability` 字符串常量（`capabilities.go:33-45`）、`engineCapabilities` 结构体字段（`:49-61`）、`Has` switch（`:65-92`）、`capabilityOrder`（`:95-99`）、`capabilityLabel` switch（`:342-369`）。新增一个能力要同步 5 处；`Has` 的 `default: false` 会把「漏改」静默变成「不支持」——这是能力表最典型的假绿入口。
2. **tab 显隐仍有一处内联分支**：`visibleTabs` 的 `switch t`（`:298-313`）里 `tabKV` 用 `conn.isKVOnly() || normalizeKind(kind) != builtInKVKind` 直接判引擎，不经过任何表；`tabSessions` 的 any-of 规则放在另一个小切片 `sessionViewCapabilities`（`:273-280`），与 tab 规则分离。
3. **连接字段表缺覆盖门禁**：`connection_fields_test.go` 只钉 SSL 模式行与 Tunnel 行（`:76-85`）；没有「`engineCapabilityTable` 与 `connFieldTable` 双表都覆盖全部已知引擎」的断言，也没有「未知引擎两表都返回零值」的断言（现仅 capability 表测了 fail-closed）。
4. **连接字段仍在用引擎名分支**（`connection_dialog.go:41,46`、`app_connect.go:198,431` 的 `Kind == builtInKind || Kind == "duckdb"`）：这是「文件型引擎」字段显隐，应该在 `connFieldTable` 里，而不是在 UI/保存路径里再写一遍引擎名——它也是设计 C 的新规则要拦的站点。

### A.1 目标与不变量

- 引擎×能力矩阵、能力标签、连接字段、tab 显隐、会话子视图全部由**声明式表**回答；新增能力/引擎漏登记时，测试**变红**而不是静默返回 false。
- 未知引擎 / 越界能力仍 fail-closed（返回零值、不显示任何能力）。
- `visibleTabs(nil)` 保持全显原行为（无连接时面板要能解释手势）。

### A.2 设计

#### A.2.1 `capability` 改为 iota 索引 + `capCount` 哨兵

把「字符串常量 + struct 字段 + Has switch + order + label switch」收敛为「常量 + 数组哨兵」：

```go
// capabilities.go
type capability uint8

const (
	capSession capability = iota
	capLocks
	capMonitor
	capIsolation
	capComment
	capCheck
	capPartitionBrowse
	capDatabases
	capGrants
	capUsers
	capMaintenance
	capKV          // 新增：KV 键值浏览 tab（见 A.2.2）
	capCount       // 哨兵，永远是最后一个；只允许在它之前追加
)

type engineCapabilities [capCount]bool

func (e engineCapabilities) Has(c capability) bool { return c < capCount && e[c] }

var capabilityLabels = [capCount]string{
	capSession: "会话管理", capLocks: "锁监视", capMonitor: "服务器监控",
	capIsolation: "隔离级别", capComment: "注释编辑", capCheck: "CHECK 约束",
	capPartitionBrowse: "分区数据浏览", capDatabases: "数据库列表",
	capGrants: "权限列表", capUsers: "用户列表",
	capMaintenance: "维护动作", capKV: "键值浏览",
}

func capabilityLabel(c capability) string {
	if c < capCount && capabilityLabels[c] != "" {
		return capabilityLabels[c]
	}
	return fmt.Sprintf("capability(%d)", int(c))
}

// capabilityOrder 从哨兵派生，不再手写第二个清单。
var capabilityOrder = func() []capability {
	out := make([]capability, capCount)
	for c := capability(0); c < capCount; c++ {
		out[c] = c
	}
	return out
}()
```

表行改为索引字面量（可比较，测试仍可 `!=` 直接比）：

```go
"postgres": {
	capSession: true, capLocks: true, capMonitor: true, capIsolation: true,
	capComment: true, capCheck: true, capPartitionBrowse: true,
	capDatabases: true, capGrants: true, capUsers: true, capMaintenance: true,
},
```

测试侧加一个构造器以免 13 行 case 变长：

```go
func capabilitySet(cs ...capability) engineCapabilities {
	var e engineCapabilities
	for _, c := range cs { e[c] = true }
	return e
}
```

> 约束：**已有能力值只允许追加到 `capCount` 之前，不许重排/删除**；重排会让历史表行与测试同时错位。

#### A.2.2 tab 显隐表

```go
// tabGateTable：tab 可见 ⇔ 表为空（恒显）或引擎支持其中任一能力。
// 没有行的 tab 一律不可见（未知 fail closed）。
var tabGateTable = map[tabKind][]capability{
	tabQuery: nil, tabData: nil, tabStructure: nil, tabER: nil,
	tabPlan: nil, tabSearch: nil, tabScripts: nil, tabDiff: nil,
	tabSessions: {capSession, capLocks, capMonitor},
	tabKV:       {capKV},
	tabHistory: nil, tabAbout: nil,
}

func visibleTabs(conn *dbConn) []tabKind {
	if conn == nil {
		return tabValues // 保持原行为：无连接时全显
	}
	out := make([]tabKind, 0, len(tabValues))
	for _, t := range tabValues {
		if tabVisible(t, conn) {
			out = append(out, t)
		}
	}
	return out
}

func tabVisible(t tabKind, conn *dbConn) bool {
	caps, ok := tabGateTable[t]
	if !ok {
		return false // 未登记 tab：hide rather than guess
	}
	for _, c := range caps {
		if engineSupports(conn.Profile.Kind, c) {
			return true
		}
	}
	if len(caps) == 0 {
		return true
	}
	// 表说没有，但运行时驱动自证是 KV（第三方/未列名 KV 插件）：沿用运行时证据兜底。
	return t == tabKV && conn.isKVOnly()
}
```

- `capKV` 在 `engineCapabilityTable` 的初值来自现有运行时行为：`redis: true`、`mongo: true`（两者当前都走 `isKVOnly()` 的 KV tab）；其余 false。⚠ 这两行要在实施时用现有 `sessions_ui_test.go` 的 `wantKV` 期望逐引擎核对后落表。
- `sessionViewCapabilities` 保持不变（已表驱动）；只是 `visibleTabs` 不再需要单独的 `sessionViews` 预扫描循环，any-of 由 `tabGateTable[tabSessions]` 直接表达。

#### A.2.3 文件型引擎字段进 `connFieldTable`

```go
type connFieldCapabilities struct {
	// ...现有字段...
	File     bool   // 地址是本地文件路径（SQLite / DuckDB）
	FileHint string // 文件输入框占位提示（经 tr() 的上屏文案）
}

var connFieldTable = map[string]connFieldCapabilities{
	// ...
	"sqlite": {UserEmpty: true, File: true, FileHint: "C:\\data\\app.db（空 = :memory:）"},
	"duckdb": {UserEmpty: true, File: true, FileHint: "C:\\data\\app.duckdb（空 = 内存数据库）"},
}

func fileEngine(kind string) bool { return connFieldsFor(kind).File }
```

迁移点：

- `connection_dialog.go:41` `if m.editing.Kind == builtInKind || m.editing.Kind == "duckdb"` → `if fileEngine(m.editing.Kind)`
- `connection_dialog.go:46` 的 duckdb 专属提示 → `connFieldsFor(m.editing.Kind).FileHint`
- `app_connect.go:198`、`:431` 同样换成 `fileEngine(p.Kind)`
- `connection_dialog.go:58` 的 `case isBuiltInKind(...)` 属于 C.2.2 的插件状态迁移，与本条一并处理。

### A.3 机械门禁

| 测试 | 断言 |
|---|---|
| `TestEveryCapabilityHasLabel`（新） | `for c := 0; c < capCount; c++` 标签非空；`capabilityLabel` 对越界值返回含 `capability(` 的占位串 |
| `TestCapabilityTableCoversEveryEngineKind`（扩展现有 `TestCapabilityTableMatchesVerifiedMatrix:33-44`） | `externalEngines` 与内置引擎在 **两张表**（`engineCapabilityTable`、`connFieldTable`）均有行，不靠零值兜底 |
| `TestCapabilityTablesFailClosed`（扩展现有 `:63`） | 未知引擎两表都返回零值；`capability(99).Has` 为 false；越界能力名 fail closed |
| `TestCapabilityTableMatchesVerifiedMatrix` | 改为 `capabilitySet(...)` 写法；矩阵内容不变（含新增 `capKV` 行） |
| `TestCapabilityTableAgreesWithExistingPredicates` / `...SQLContracts` | 保留不动（切换后必须仍绿） |
| `TestTabGateTableCoversVisibleTabs`（新） | `tabValues` 每个元素在 `tabGateTable` 有行；门禁里出现的每个 capability `< capCount`；`visibleTabs` 对每个已知引擎与「any-of 能力表」逐项一致 |
| `TestKVTabRuntimeFallback`（新） | 已知引擎按表；未知 kind 但 `isKVOnly()` 的 stub 驱动仍显示 KV tab（第三方行为不回退） |
| `TestFileEngineMatchesConnFieldTable`（新） | 仅 sqlite/duckdb 的 `File` 为 true，其余（含未知）false；提示串非空 |
| `TestSSLModesMatchDriverContracts` / `TestTunnelFieldHidden…`（`connection_fields_test.go`） | 保留不动 |

### A.4 实施顺序

1. `capability` 改 iota + 哨兵 → 改 `engineCapabilities` / `Has` / 表行 / 测试字面量（机械替换，先保绿）。
2. 加 `capKV`，落 `tabGateTable`，替换 `visibleTabs`，更新 `sessions_ui_test.go` 期望。
3. 加 `connFieldTable.File/FileHint`，迁移 `connection_dialog.go` 与 `app_connect.go` 的 4 处引擎名分支。
4. 补 A.3 门禁。
5. 跑 DoD 全量。

### A.5 验收

```powershell
go build ./... ; go vet ./...
go test -count=1 -run 'TestCapability|TestTabGate|TestKVTab|TestFileEngine|TestVisibleTabs|TestSSLModes|TestTunnelField' .
```

再跑 `CLAUDE.md` DoD 全量（含插件 module）。

### A.6 回滚与风险

- 全部是纯数据/表重构，单提交或两笔提交（类型重构 / 表迁移）各自 `git revert`。
- 风险：`capability` 重排会让矩阵测试与表一起错位——A.2.1 的「只追加」注释 + `TestCapabilityTableMatchesVerifiedMatrix` 兜底。
- 不做：不把「每引擎能力」扩成 DBeaver 式 100+ 能力位；不引入运行时反射（数组编译期定长即可）。

---

## 设计 B · 事务态服务端探针（接线）

> **实施记录（2026-12-28）**：B 已落地——`sessionscope.go` 的 `txProbeTable` 按精确拼写登记（MariaDB 不再继承 MySQL 探针，fail-closed）、新增 `probeServerTxState` / `execProbe`（用 context 标记跳过手动模式 auto-BEGIN，避免探测本身开事务）、`txObservation` + `armTxProbe`/`invalidateTxProbe`/`forgetTxProbe`/`txObservationFor`/`adoptTxProbe`、`txBadgeText`/`txStateLabel`；`app_effects.go` + `app_model.go` + `app_init.go` 注册 `txProbeState` effect，`app_adopt.go` 落地并丢弃过期 gen，`app_run.go` 查询开始失效、`app_adopt.go` 查询/事务结束重新 arm，`app_connect.go` 连接切换/断开接线；`layout.go` 状态栏改用 `txBadgeText`；`diagnostics.go` 增加事务探针行；`execcontext.go` 新增 `purposeTxProbe`；`i18n_extra.go` 补词条。`page.go` 因 legacy 行数上限，把 effect 声明收进 `app_console.go:declareTxProbeEffect`（一行调用）。测试：`TestTxProbeTableUsesExactSpellings`、`TestTxProbeAliasFailsClosed`、`TestTxProbeDoesNotAutoBeginManualTx`、`TestTxBadgeText`、`TestTxProbeStaleResultDiscarded`、`TestTxProbeNotRecordedInHistory`、`TestPaintThreadNeverRunsTxProbe`、`TestTxBadgeRenderedInStatusBar`。**已知未做**：Dual 模式主连接的事务徽标仍只读本地状态（探针只跟踪 `activeTxConn`）；MariaDB 探针待真机验证（铁律四）。

### B.0 现状与缺口（证据）

- `sessionscope.go:128-133` `sessionProbes` 已有 4 个**真机验证过**的探针（PG/MySQL/Oracle/MSSQL），`probeTxState`（`:220-237`）按 `normalizeKind` 查表执行。
- **但 `probeTxState` 生产代码零调用**：全仓引用只有 `sessionscope.go` 与 `sessionscope_test.go:300,310,320,325`；状态栏（`layout.go:759-789`）只读 `localTxState`（`:207-218`），结果：插件引擎在非手动事务下**永远显示「事务状态: 未知」**，即使探针可用。
- `probeTxState` 的查表键是 `normalizeKind(c.Profile.Kind)`（`:232`），而 `normalizeKind("mariadb") == "mysql"`（`capabilities.go:161-162`）。也就是说 **MariaDB 会继承从未在 MariaDB 上验证过的 MySQL 探针 SQL**——`docs/remaining-gaps-analysis.md` B4 已写明「MariaDB 无容器未验」，这正是「未验先接」的口子。
- `probeTxState` 在 `c.InManualTx()` 时直接短路返回 active（`:224-226`），服务端读回不会执行；而 DDL 隐式提交（`ddlImplicitCommitNote`，`:244-250`）/ 用户在编辑器里手打 `BEGIN`（宿主 `InManualTx` 为 false）恰恰是本地标记与服务器事实可能不一致的场景。

### B.1 目标与不变量

- 把已验证的探针**接入状态栏**：服务端读回走后台 effect，**窗口线程只读缓存，永不发 SQL**（与 `docs/architecture.md` 设计约束 1 一致）。
- 本地已知（`InManualTx`、内置 SQLite）仍是最快的即时值；服务端读回是**叠加证据**，不是替代。
- 未知必须带原因（铁律二）：读回失败/无探针/超时 → `txUnknown` + 原因，绝不显示「空闲」。
- 探针 SQL 按 `appExec(purposeTxProbe)` 标记，**不进用户历史**（`execcontext.go:112-119` 的 `execRecorder` 只放行 `user/user`）。
- 未验证的引擎/别名**继续 fail-closed**；MariaDB 不继承 MySQL 探针，直到它自己的探针经真机验证（铁律四）。

### B.2 设计

#### B.2.1 探针表按「精确拼写」登记，不按 `normalizeKind`

```go
// sessionscope.go
// txProbeTable 按 profile 的引擎拼写查探针。刻意不用 normalizeKind：
// normalizeKind("mariadb") == "mysql" 会让未验证的 MariaDB 继承 MySQL 探针。
// MariaDB 在此表缺席 → txProbeFor 返回 false → txUnknown（铁律四）。
var txProbeTable = map[string]sessionProbe{
	"postgres":   probePostgresTx,
	"postgresql": probePostgresTx,
	"mysql":      probeMySQLTx,
	"oracle":     probeOracleTx,
	"mssql":      probeMSSQLTx,
	"sqlserver":  probeMSSQLTx,
}

func txProbeFor(engine string) (sessionProbe, bool) {
	p, ok := txProbeTable[strings.ToLower(strings.TrimSpace(engine))]
	return p, ok
}
```

`probeTxState` 末尾的查表改为 `probe, ok := txProbeFor(c.Profile.Kind)`（其余本地短路与 sqlite 分支不动）。

新增服务端专用读回（不短路本地判断，供状态栏使用）：

```go
// probeServerTxState runs the verified probe regardless of local manual-tx
// state, so "本地标记 active 而服务器读回 idle"（DDL 隐式提交）可被观察到。
// 无探针/未验证引擎返回 txUnknown + 原因。
func probeServerTxState(ctx context.Context, c *dbConn) (txState, error) {
	if c == nil {
		return txUnknown, errors.New("no session connection")
	}
	probe, ok := txProbeFor(c.Profile.Kind)
	if !ok {
		return txUnknown, fmt.Errorf(tr("%s 服务端事务状态未做读回探针，当前为未知"), engineLabel(c.Profile.Kind))
	}
	return probe(ctx, c)
}
```

#### B.2.2 观察值模型与单一文案函数

```go
// txObservation 是状态栏的一次读回快照。未知必须带 Reason。
type txObservation struct {
	State  txState // idle | active | unknown
	Source string  // "local" | "server"
	Reason string  // State==unknown 时的原因；空 = 无解释（不应出现）
	Gen    uint64  // 该观察值属于哪一代 effect 结果
}

// txBadgeText 是状态栏事务徽标的单一文案来源（纯函数，可单元测试）。
// 返回 (文案, 是否强调色)；文案均走 tr() 词条。
func txBadgeText(kind string, local, server txState, hasServer bool, reason string) (string, bool) {
	// 本地已知（手动事务）优先：徽标决定提交/回滚按钮的作用对象。
	if local == txActive {
		if hasServer && server == txIdle {
			return tr("未提交事务（服务端读回: 空闲）"), true
		}
		return tr("未提交事务"), true
	}
	if hasServer {
		switch server {
		case txActive:
			return tr("未提交事务（服务端读回）"), true
		case txIdle:
			return tr("事务状态: 空闲（服务端读回）"), false
		}
	}
	if local == txIdle {
		return tr("事务状态: 空闲"), false
	}
	_ = reason // 原因走诊断面板的「事务探针」行，不撑爆状态栏
	return tr("事务状态: 未知"), false
}
```

> 说明：各探针语义不同（PG 的 `pg_current_xact_id_if_assigned()` 在未写入事务里为 NULL；MySQL 按 `performance_schema` 的当前线程事务行），所以 `local active + server idle` 只如实并列显示，**不自动改本地标记、不弹警告**（避免把「无写入事务」误报成隐式提交）。

#### B.2.3 用现有 effect 模式接线（不阻塞窗口线程）

按 `docs/architecture.md` §3.1 的 `key + ui.Effect + Take` 约定：

```go
// app_effects.go
type txProbeKey struct {
	conn *dbConn
	gen  uint64
}

type txProbeOutcome struct {
	conn   *dbConn
	gen    uint64
	state  txState
	reason string
}
```

```go
// app_init.go（与 m.tx 并列）
m.txProbeState = ui.NewEffectKeyed(func(ctx context.Context, k txProbeKey) (o txProbeOutcome, err error) {
	defer guardEffect("txProbe", &err)
	ctx = WithExecContext(ctx, appExec(purposeTxProbe))
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	st, perr := probeServerTxState(pctx, k.conn)
	o = txProbeOutcome{conn: k.conn, gen: k.gen, state: st}
	if perr != nil {
		o.reason = firstLine(perr.Error())
	}
	return o, nil // 探针失败是「观察结果」，不是本次 effect 的运行错误
})
```

```go
// page.go（与 m.tx 的声明并列）
if m.txProbeKey.gen > 0 && m.txProbeKey.conn != nil {
	ui.Effect(c, m.txProbeState, m.txProbeKey)
}
```

模型侧（`app_model.go`）加：`txProbe *ui.EffectState[txProbeOutcome, txProbeKey]`、`txProbeKey txProbeKey`、`txObs map[*dbConn]txObservation`、`txProbeSeq uint64`（或复用 `m.gen`，沿用现有做法）。

```go
// armTxProbe 只在有已验证探针的引擎上起 effect；无探针引擎跳过（不制造无意义往返）。
func (m *model) armTxProbe(conn *dbConn) {
	if conn == nil {
		return
	}
	if _, ok := txProbeFor(conn.Profile.Kind); !ok {
		m.invalidateTxProbe(conn)
		return
	}
	m.gen++
	m.txProbeKey = txProbeKey{conn: conn, gen: m.gen}
	m.requestRepaint()
}
```

`Take()` 在 `app_adopt.go`（与 `m.tx.Take()` 同一个 adopt 函数里）：

```go
if out, err, ok := m.txProbe.Take(); ok {
	if err == nil && out.gen == m.txProbeKey.gen && out.conn == m.txProbeKey.conn {
		m.txObs[out.conn] = txObservation{
			State: out.state, Source: "server", Reason: out.reason, Gen: out.gen,
		}
		m.requestRepaint()
	}
	// out.gen 过期：runID 丢弃模式（对应 viva-local/ui/effects.go:217），不落模型。
}
```

#### B.2.4 触发 / 失效矩阵

| 事件 | 位置（现有钩子） | 动作 |
|---|---|---|
| 连接成功 / 切换活动连接 | `app_adopt.go` connect 结果落地处 | `armTxProbe(m.activeTxConn())` |
| 控制台独立会话建立完成 | `app_adopt.go` console 结果里 `sessionConn` 落地处 | `armTxProbe(con.sessionConn)` |
| 用户查询开始 | `app_run.go` `startRun` / `armConsoleRun` | `invalidateTxProbe(conn)`：gen++，旧观察立即失效（避免显示过期读回） |
| 用户查询结束 | `app_adopt.go` `applyRunOutcome` / `adoptConsoleOutcome` | `armTxProbe(m.activeTxConn())` |
| 手动提交 / 回滚完成 | `app_adopt.go` `m.tx.Take()`（`:276-284`） | `armTxProbe` |
| 切换手动提交模式 | `app_console.go` `toggleManualCommit`（`:395-417`） | 开：`armTxProbe`；关：等 `m.tx` 回滚落地后再 arm |
| 切换会话模式 / 切换控制台或连接 | `app_console.go` `toggleSessionMode`（`:447-490`）与切换处理 | `armTxProbe` |
| 连接关闭 | 关闭连接的清理路径 | `delete(m.txObs, conn)` |

`invalidateTxProbe(conn)`：`m.gen++`；`m.txProbeKey = txProbeKey{conn: conn, gen: m.gen}`（**不**设 conn 为 nil 也行，但新 key 会让旧结果不匹配）；`m.txObs[conn]` 保留但标记 `Gen` 与当前不一致 → 显示层判为无新鲜读回（`observationFresh(conn)`）。

#### B.2.5 状态栏显示（`layout.go:759-789`）

```go
// 读回新鲜度：仅当 txObs[conn].Gen == m.txProbeKey.gen 且 conn 匹配时采用。
obs, fresh := m.txObservation(conn)
text, accent := txBadgeText(conn.Profile.Kind, localTxState(conn), obs.State, fresh, obs.Reason)
```

- 现有 `txActive` 分支（`layout.go:761-763`）与 `txUnknown` 分支（`:764-767`）合并为 `txBadgeText` 一个函数；Dual 模式主连接块（`:772-789`）同样走它。
- 原因文本进诊断面板（`diagnostics.go:77-94` 能力段之后）追加一行：`事务探针: 有 / 无 · 上次读回: active|idle|unknown（reason）@时间`。状态栏保持一行。

#### B.2.6 用途标签

```go
// execcontext.go
purposeTxProbe execPurpose = "txprobe" // 事务状态读回探针

// purposeLabel 增加：case purposeTxProbe: return "事务状态探针"
```

同步 `execcontext_test.go:109-121` 的 purpose 清单；`txProbe` 走 `appExec`，`execRecorder` 天然丢弃。

#### B.2.7 MariaDB 探针的验证协议（未验不接）

- 现状：`normalizeKind("mariadb") == "mysql"` 让 MariaDB 走 MySQL 探针（未在 MariaDB 上验证）——本草案 B.2.1 把它修成 fail-closed。
- 之后若要接 MariaDB：按铁律四起一次性 `mariadb:<版本>` 容器，验证候选探测 SQL（如 `SELECT @@in_transaction`）在「空闲 / BEGIN / INSERT / COMMIT / ROLLBACK」五态的回执；逐条记录引擎版本、SQL、输出到 `docs/dialect-facts.md` §8.4；再在 `txProbeTable` 只加 `"mariadb": probeMariaDBTx` 一行并补 `TestSessionProbesDecodeVerifiedResponses` 用例。**在完成这一步之前不写任何 MariaDB 探针实现。**
- DM8 / ClickHouse / Trino 已按 `dialect-facts.md` §8.4 确认无可靠无状态读回，保持 `txUnknown` + 原因。

### B.3 机械门禁与测试

| 测试 | 断言 |
|---|---|
| `TestTxProbeTableUsesExactSpellings`（新） | `txProbeFor("postgresql")`、`("postgres")` 命中；`("mariadb")` **未命中**；未知拼写未命中；`sessionProbes` 不再存在（避免双份表） |
| `TestSessionProbesDecodeVerifiedResponses`（保留） | 4 引擎探针 SQL 与回执解析不变；新增「`mariadb` 必须 `txUnknown` 且 `executeN == 0`」 |
| `TestTxBadgeText`（新，表驱动） | 列出 `local × server × hasServer × reason` 组合，钉住文案与强调色：unknown 永不出现「空闲」 |
| `TestTxProbeStaleResultDiscarded`（新） | 旧 `gen` 结果 `Take` 后不覆盖 `txObs`；新 `gen` 才落 |
| `TestPaintThreadNeverRunsTxProbe`（新） | 不启动 effect 只 `Paint()` 时，stub 驱动 `executeN == 0`（挡住「在 layout 里顺手同步查一下」的退化） |
| `TestTxProbeNotRecordedInHistory`（新） | 探针执行后 `m.execRecorder.drain()` 为空；`ExecContextFrom` 读到 `app/txprobe` |
| `TestTxBadgeRenderedInStatusBar`（新，渲染测试） | 用现有 `newTestModel` + `open(t, m)` + `settle` 模式，stub 驱动读回 active 后状态栏出现「未提交事务（服务端读回）」；无探针引擎出现「事务状态: 未知」 |
| `TestPurposeLabelsCoverAllDeclaredPurposes`（扩展） | 把 `purposeTxProbe` 加入清单 |
| `TestTranslationCoverage` | `sessionscope.go`（已在清单）、`capabilities.go` 新增词条入字典 |

### B.4 实施顺序

1. `txProbeTable` 精确拼写 + `txProbeFor` + `probeServerTxState`；改 `probeTxState` 查表；补 B.3 前两条（先保纯逻辑绿）。
2. `purposeTxProbe` + 标签 + 测试清单。
3. effect 类型/字段/注册/`page.go` 声明/`Take` 落地。
4. 触发矩阵逐点接上（按 B.2.4 表逐行实现）。
5. `txBadgeText` + 状态栏替换 + 诊断面板行 + i18n 词条。
6. 渲染/失效/历史/线程测试补全；跑 DoD。

### B.5 验收

```powershell
go build ./... ; go vet ./...
go test -count=1 -run 'TestTxProbe|TestTxBadge|TestSessionProbes|TestPaintThreadNeverRunsTxProbe|TestPurposeLabels' .
```

再跑 DoD 全量；状态栏实际界面用现有渲染测试框架验证（`open` + `Paint` + `shows`）。

### B.6 回滚与风险

- 回滚：去掉 effect 接线与 `txObs` 使用即退回「本地 only」；`txProbeTable` 拼写修正可独立保留（它是正确性修复）。
- 风险 1：探针与长查询共用同一会话（`c.execOne` 走同一个 `*sql.Tx` / 插件 `s.txs`）；设计用 3s 超时 + 「查询开始即失效、结束才读回」规避排队阻塞；超时如实 `txUnknown` + 原因。
- 风险 2：`InManualTx` 短路与 server 读回差异的语义（PG 无写入事务）——只并列显示、不自动改状态（B.2.2 注释）。
- 风险 3：MariaDB 从「误用 MySQL 探针」变为 `txUnknown`：这是**如实收紧**，可能让 MariaDB 用户看到「未知」而非之前的（可能错误的）答案；记入交付说明。
- 不做：不做轮询定时器（用事件触发）；不做服务端 `pg_stat_activity` 读回（已在 `sessionscope.go:24-30` 论证不可作为证据）。

---

## 设计 C · AST 边界门禁（扩面）

### C.0 现状与缺口（证据）

- 现有 `dialectguard_test.go`（387 行）：
  - 扫描根目录所有非测试 `.go`，排除 `dialectOwnerFiles` 归属清单（`:30-81`）；
  - 规则只有一条：**分支条件在测引擎类型，且分支体生成/执行 SQL**（`dialectGuardSource:124-171`；`exprTestsDialect:176-200`；`nodeGeneratesSQL:247-272`）；
  - 入口 `TestDialectBoundaryInCommonLayer:277-314`，自测 `TestDialectGuardCatchesViolations:320-386`。
- 已声明的缺口（`remaining-gaps-analysis.md` §2）：**插件 module `cmd/viva-sqlplugin` 不在根 `go test` 内，门禁不覆盖**（根 `go test ./...` 不会下钻独立 `go.mod`，`ci.yml:117-133` 单独跑它）。
- 规则只拦「生成 SQL」的引擎分支：不生成 SQL 的引擎名分支仍可在公共层自由生长——实测现存站点：
  - `app_connect.go:198`、`:431`：`p.Kind == builtInKind || p.Kind == "duckdb"`
  - `connection_dialog.go:41`、`:46`：同上 + `Kind == "duckdb"`
  - `connection_dialog.go:58`：`case isBuiltInKind(m.editing.Kind)`
  - `app_init.go:537`：`if kernelKind(k.conn.Profile.Kind) == "oracle"`
  - `db.go:216`：`if p.Kind == builtInKind || p.Kind == builtInKVKind`
  - `prefs_ui.go:68`、`:81`：`kind == builtInKind`
- 扫描范围靠「根目录 + 排除法」，新增子模块/新目录不会自动被任何门禁看到（C1 拆分时也踩过「文件清单驱动的门禁静默跳过新文件」，`i18n_coverage_test.go:85-87`）。

### C.1 目标

- 同一套扫描器、多条具名规则；每条规则有 **自测（正/反例）** 与 **明确归属清单**；
- 规则不是「只有 SQL」：公共层不得出现引擎名分支（无论是否生成 SQL）；
- 覆盖插件 module；新增 `go.mod`/新源码目录未登记时**构建期变红**；
- 驱动 import 边界（引擎驱动包只能被连接层引入）。

### C.2 设计

#### C.2.1 规则模型（保留现有扫描器，叠加规则）

不重写 `dialectGuardSource`；把它抽成可复用的判定原语，新增规则块：

```go
// arch_rule.go? 仍在测试层；建议放 archguard_test.go，保留 dialectguard_test.go 的既有函数名。
type archViolation struct {
	Rule string
	Pos  string
	What string
	Fix  string // 迁移提示：应把分支搬去哪个 owner / 表
}
```

规则表（`archRules`）：

| ID | 名称 | 作用域 | 命中条件 | 归属清单 |
|---|---|---|---|---|
| `dialect-sql` | 方言分支生成 SQL（现有） | 根目录公共文件 | 引擎测试分支 + SQL 动词/构建器 | `dialectOwnerFiles`（现有） |
| `engine-branch` | 引擎名分支（新） | 根目录公共文件 + 插件模块非 owner 文件 | 测引擎类型的 `if`/`switch`/`case`/`==`/`!=`，**不要求**分支体生成 SQL | 根目录 `dialectOwnerFiles`；插件 `pluginOwnerFiles` |
| `driver-import` | 驱动包 import 边界（新） | 根目录公共文件 | import `github.com/Ben-guanzhi/dbcore/<driver>` | 仅 `db.go`（内置驱动空白 import） |

#### C.2.2 规则 `engine-branch`

判定函数扩展 `exprTestsDialect` / `engineLiteral`：

```go
// engineLiteral 追加内置引擎常量标识符（原只认字符串字面量与若干调用）：
case *ast.Ident:
	return x.Name == "builtInKind" || x.Name == "builtInKVKind"

// exprTestsDialect 追加内置判定调用：
case "isBuiltInKind", "engineSupports", "capabilitiesFor", "kernelKind", "normalizeKind", "dbcoreKind":
	found = true
```

扫描：除现有 `if`/`switch` 外，直接遍历所有 `*ast.BinaryExpr`（`==`/`!=`）与 `*ast.CaseClause`，命中即报 `engine-branch`（不再看分支体）。保留 `exprTestsDialect` 对**函数调用**的判定，因此公共文件里直接写 `if isBuiltInKind(kind)` 也会红——必须把分支搬去 owner 文件/表。

**迁移清单（实施规则前先清掉这 8 处）**：

| 站点 | 现状 | 迁到 |
|---|---|---|
| `app_connect.go:198`、`:431` | `Kind == builtInKind || Kind == "duckdb"` | 设计 A：`fileEngine(p.Kind)`（`connFieldTable.File`） |
| `connection_dialog.go:41`、`:46` | 同上 + duckdb 提示 | 设计 A：`fileEngine(...)` + `connFieldsFor(...).FileHint` |
| `connection_dialog.go:58` | `case isBuiltInKind(...)` | `engines.go` 新 helper `pluginStatusFor(kind) pluginStatus`（枚举 `pluginBuiltin/pluginReady/pluginMissing`），UI 只 switch 枚举 |
| `prefs_ui.go:68`、`:81` | `kind == builtInKind` | 同上 `pluginStatusFor(kind)` |
| `app_init.go:537` | `kernelKind(...) == "oracle"` | `planoracle.go` 新 helper `maybeParseOraclePlan(kind, raw) (*planNode, error)`（owner 文件内分支） |
| `db.go:216` | `p.Kind == builtInKind || p.Kind == builtInKVKind` | `engines.go` 新 helper `dialEngine(ctx, p, pw, sshPw, proxyPw) (*dbConn, error)`（builtin vs plugin 选择在 owner 文件） |

> 这些 helper **读表**（`fileEngine` / `connFieldsFor`）或**返回枚举**，UI 不再出现引擎名判断；这正是「隐藏优于置灰 + 表驱动」的落地方式。

#### C.2.3 规则 `driver-import`

```go
var driverImportRe = regexp.MustCompile(`^github\.com/Ben-guanzhi/dbcore/(sqlite|redis|mysql|postgresql|postgres|mssql|sqlserver|oracle|dm|dm8|clickhouse|trino|mongo|mongodb|duckdb)$`)
// owner 仅 db.go（内置驱动空白 import 是「连接层」职责）；其余公共文件命中即红
```

副作用：未来若把 `duckdb` 改为内置，必须显式在 `db.go` 的归属说明里登记，不能散落到 UI/树文件。

#### C.2.4 规则覆盖插件 module（关闭已声明的缺口）

根测试直接读 `cmd/viva-sqlplugin/*.go`（非测试）源码并跑同一解析器——**不需要跨 module import**（扫描器只看语法，不需要类型信息；两边 `package main`）：

```go
// pluginOwnerFiles：插件模块里「按引擎分支属于本职」的文件。
var pluginOwnerFiles = map[string]bool{
	"main.go":     true, // 宿主拼写 → dbcoreKind 映射（:102-120）
	"conn.go":     true, // catalogScope 的 per-engine 规则
	"dispatch.go": true, // 方法分派与 catalog scope 兜底注释（:548-551）
}

func TestPluginModuleArchBoundary(t *testing.T) {
	// 读 cmd/viva-sqlplugin/*.go（非 _test.go）；非 owner 文件跑 dialect-sql 与 engine-branch。
	// 产出位置前缀 cmd/viva-sqlplugin/<file>:<line>，与根门禁共用同一格式。
}
```

插件里新增的 `browse.go` / `results.go` 或任何新文件一旦出现引擎分支/分支生成 SQL → 根 module 的 `go test` 就红（CI 的 Test 步骤会跑到）。

#### C.2.5 规则覆盖门禁（防空目录/新模块漏扫）

```go
// archScanScope 是「门禁看到的一切源码目录」。新增含 .go 的目录/独立 go.mod
// 必须在这里登记，否则 TestArchGuardCoversEveryGoSourceDir 变红。
var archScanScope = []archScope{
	{dir: ".", apply: rootArchRules},
	{dir: "cmd/viva-sqlplugin", apply: pluginArchRules},
}
var archScopeExcluded = map[string]string{
	"viva-local": "上游框架本地副本，由 check-viva-parity.ps1 逐文件哈希门禁兜底",
}
```

`TestArchGuardCoversEveryGoSourceDir`：遍历仓库（跳过 `.git`、`build`、`dist`、`viva-local`），收集含非测试 `.go` 的目录；不在 `archScanScope` 且不在 `archScopeExcluded` 即失败并点名目录。

#### C.2.6 归属清单的语义（写死规则）

- `dialectOwnerFiles` / `pluginOwnerFiles` 是**允许清单**：文件在清单内即整文件跳过；不在 → 全文件扫描（fail-safe）。
- 清单条目必须带一行理由注释（现有 `:30-81` 已如此）；新规则对同一清单复用，不另列第二份清单。
- 不允许行内 `//nolint` 式豁免（避免门禁被局部注释掏空）；需要豁免就改清单并评审。

### C.3 测试

| 测试 | 断言 |
|---|---|
| `TestDialectBoundaryInCommonLayer`（保留） | 既有 SQL 规则零违规 |
| `TestEngineKindBranchInCommonLayer`（新） | 迁移完成后零违规；输出带 `file:line` + 迁移提示 |
| `TestPluginModuleArchBoundary`（新） | 插件非 owner 文件零违规 |
| `TestDriverImportBoundary`（新） | 根公共文件除 `db.go` 外无引擎驱动 import |
| `TestArchGuardCoversEveryGoSourceDir`（新） | 新目录未登记即红；`viva-local` 命中排除说明 |
| `TestArchGuardSelfTests`（扩展现有 `:320-386`） | 每条新规则各有 1 个正例（应命中）+ 1–2 个反例（不命中）：如 `e.Kind == "query"` 不命中、`if p.Kind == builtInKind` 命中、合法 `system` 谓词调用（`commentSupported`）不命中、SQL 规则原有 4 例保持 |

### C.4 实施顺序

1. 先落迁移（A 的 `fileEngine`/`FileHint`、`planoracle.go` helper、`engines.go` 的 `pluginStatusFor`/`dialEngine`）并保绿。
2. 抽 `archViolation`/共享判定原语；实施 `engine-branch` 规则 + 自测。
3. 实施 `driver-import` 规则 + 自测。
4. 实施 `TestPluginModuleArchBoundary`（含 `pluginOwnerFiles`）。
5. 实施 `TestArchGuardCoversEveryGoSourceDir`。
6. 跑 DoD + CI 的 Test 步骤（根 module）确认覆盖插件。

### C.5 验收

```powershell
go build ./... ; go vet ./...
go test -count=1 -run 'TestDialect|TestEngineKindBranch|TestPluginModuleArchBoundary|TestDriverImportBoundary|TestArchGuard|TestArchGuardCoversEveryGoSourceDir' .
```

故意在公共文件（如 `page.go`）加一行 `if c.Profile.Kind == builtInKind {}` 应使 `TestEngineKindBranchInCommonLayer` 变红；删掉后恢复绿（自证门禁有效）。

### C.6 回滚与风险

- 可作为多次提交：每加一条规则/一处迁移单独提交，任一条可独立 revert。
- 风险 1：`engineLiteral` 追加内置常量后可能把非引擎比较误判——自测用 `e.Kind == "query"`、`m.Kind == "column"` 等现有同类写法钉住反例；若出现新结构体的 `Kind` 恰好等于引擎名，用 owner 迁移而非放宽规则。
- 风险 2：插件模块扫描是新覆盖，可能一上来就红：先跑一遍 `TestPluginModuleArchBoundary` 看基线，把合法 per-engine 文件登记进 `pluginOwnerFiles`（逐文件写理由），不要整目录豁免。
- 不做（本批）：不改用 `go/analysis`/`singlechecker`（保持纯 `go test` 可跑、零新依赖）；不做全仓库「枚举 switch 穷尽性」通用规则（`tabGateTable`/`capabilityOrder` 的穷尽性已由 A 的表测试单独钉住，留作后续可选规则 `enum-switch`）。

---

## 三者关系与推进顺序

1. **A 先行**：它提供 `engineCapabilities` 索引表、`tabGateTable`、`connFieldTable.File`——C 的 `engine-branch` 迁移要依赖这些表/helper。
2. **B 可与 A 并行**：纯逻辑（`txProbeTable` 精确拼写）第一提交即可落；effect 接线只依赖现有 `m.tx`/`app_adopt` 模式，不依赖 A；B 的 `txBadgeText` 用四态表测试，不新增引擎分支。
3. **C 最后**：迁移当前 8 处站点（其中 4 处是 A 的产物），再打开新规则；否则规则一上来就全红。

**共同纪律**：新增能力/引擎/别名一律进表；未知一律 fail-closed 且带原因；新代码不写 `Kind == "xxx"` 分支（写表）；门禁只信真断言，不信「看起来绿」。
