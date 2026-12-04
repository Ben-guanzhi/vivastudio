# 市场 2.0 · 开发者入驻指南（v3 #13）

面向第三方插件开发者：从 0 到上架只需 **生成 → 实现 → 自检 → 提交** 四步。

## 前置：阅读契约

协议规范（唯一真相源，L0）：

- `workspace-spec/plugin-protocol/PROTOCOL-v1.md`：v1 兼容基线（永不移除
  ping/close/execute 与 Banner 现有字段）。
- `workspace-spec/plugin-protocol/PROTOCOL-v2.md`：v2 加法式演进
  （chunk 帧 / 二进制载荷 / flow 背压 / 能力协商）。

**关键认知**：v2 不是「必须升级」，而是「双方都声明才启用」。v1 插件在 v2
宿主上零改动继续跑——这是硬兼容承诺，conformance 有强制用例守着。

## 第 1 步：生成脚手架（SDK 入口）

`plugin-runtime/tools/scaffold` 是本市场的官方 SDK脚手架，产出一个最小合规
插件 + 本地 mock host：

```bash
cd plugin-runtime
go run ./tools/scaffold/cmd --plugin=my-plugin --kind=sqlite --protocol=2 -out=out
```

产物：

| 文件 | 用途 |
|---|---|
| `out/plugin/main.go` | 最小合规插件（banner + ping/close/execute + v2 协商/streamExecute）；业务逻辑在这里补 |
| `out/plugin/manifest.json` | 上架元数据（protocolVersion / dbcoreMinVersion / engines / entryPoint） |
| `out/mockhost/main.go` | 本地 mock 宿主，按协议通信，不连真实数据库 |
| `out/README.md` | 从 0 到上架的检查清单 |

脚手架只生成骨架，不提供业务实现——你的驱动逻辑仍需自己写，但不必逆向协议。

## 第 2 步：实现业务逻辑

在生成的 `plugin/main.go` 里按方法清单补齐：

- 永久方法：`ping` / `close` / `execute`（v1/v2 都必须）。
- v2 可选：`streamExecute`（声明 `supports.streaming` 后必须实现，否则不要声明）。
- 声明式动作（可选）：`connListActions` / `connRunAction`
  （见 PROTOCOL-v1.md §5.1）。不实现就回 `ERR_NOT_SUPPORTED`，宿主据此裁剪能力面。

**诚实红线**（与 `vivastudio/CLAUDE.md` 铁律一一致）：不支持的能力返回
`ERR_NOT_SUPPORTED`，不要返回空列表/空结果——空结果的语义是「有这个概念但这里
没有」，和「不支持」是两件事，混淆会让宿主与用户产生错误认知。

## 第 3 步：本地自检（publishgate 自检端）

两层自检，**开发者本地与市场 CI 跑的是同一套门禁**：

### 3.1 协议 conformance（v1 兼容 + v2 流式）

```bash
cd plugin-runtime
go test ./protocol -run TestProtocolV2Conformance   # 29 条共享用例
```

用例源在 `workspace-spec/conformance/plugin-protocol-v2.json`，语言中立，
Go/Rust runner 读同一份，判据全部来自规范条文。

### 3.2 发布门禁（publishgate）

```bash
cd plugin-runtime
go run ./cmd/plugin-publish-gate --binary=out/my-plugin --manifest=out/plugin/manifest.json -json
```

publishgate 三层判定（任一不过即拒绝入库）：

1. `registry.Validate` —— manifest 元数据合法（`protocolVersion ∈ {1,2}`、
   dbcore 下限、engines 非空且为已知引擎、表单字段类型合法）；
2. `conformance.Run` —— 进程内协议 suite；
3. `conformance.CheckPluginBinary` —— 真实二进制的线协议检查
   （banner 合法、能力协商含 execute、未知方法回 `ERR_NOT_SUPPORTED`）。

**哈希顺序不可调换**：SHA-256 只在三步全绿后计算。哈希证明字节与目录一致，
不证明行为合规；先算哈希等于给不合规构建发通行证。

### 3.3 mock host 对拍（可选但推荐）

```bash
go build -o out/mockhost ./out/mockhost   # 或在模块上下文里编译生成源码
./out/my-plugin < out/requests.ndjson     # 观察 banner / pong / chunk 帧
```

## 第 4 步：提交上架

把通过门禁的二进制 URI + SHA-256 + manifest 提交给市场维护者，由服务端按
`docs/plugin-market-schedule.md` 的阶段 2 流程入库。目录格式见
`docs/plugin-market.md`。

**版本通道**（market 2.0 新增）：目录条目的 `channel` 字段可为
`stable`（默认）/ `beta`。beta 仅用于开发者预览，客户端默认只显示 stable；
用户显式勾选「包含 beta」才列出。同一引擎同一平台的 beta 与 stable 可以并存，
各自独立校验 SHA-256（通道不是跳过门禁的理由，beta 也必须过同一套
publishgate）。

## 常见问题

- **v1 插件能上架吗？** 能。声明 `protocolVersion: 1`，只要过 v1 兼容用例即可。
- **不声明 `supports.binary` 能用二进制帧吗？** 不能，必须回退 base64 内联；
  擅自发二进制帧是协议违规，宿主会终止调用。
- **流式调用中途出错怎么办？** 发错误帧（不带 `done`）。宿主保留已收到的行
  并标记结果不完整，不重试——重试会让已交付的行重复。
