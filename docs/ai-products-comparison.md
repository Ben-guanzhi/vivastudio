# 成熟数据库工具的 AI 功能横向对比 —— DBeaver / DBX / dbx Studio vs VivaStudio

> 分析日期：2026-11-25。**所有产品侧事实来自官方一手资料**（文档、发布公告、官网，逐条附 URL）；VivaStudio 侧以当前工作区源码为准。
> 配套：[dbeaver-ai-comparison.md](dbeaver-ai-comparison.md)（DBeaver CE/PRO 边界的细项）。
>
> 注意名称：**DBX（`dbxio.com`，[github.com/t8y2/dbx](https://github.com/t8y2/dbx)）** 与 **dbx Studio（`dbxstudio.com`）是两个不同产品**，后者主打「本地优先、零云」。两者都纳入对比。

---

## 0. 一句话结论

**VivaStudio 的 AI 处于「生成 SQL 单点够用」的水平，与 DBeaver CE 相当；但成熟产品已经把 AI 从「一次性生成」推进到「带目标绑定的上下文工程 + Ask/Agent 双模式 + 可审计的安全边界」。** 我们最值得补的不是更多模型协议，而是三件事：

1. **上下文工程**：把当前 SQL、最近错误、结果预览、显式 `@表名` 引用带进 prompt（DBX 的核心设计）；
2. **Ask / Agent 模式区分**：明确"只返回 SQL，不执行"与"可只读查询取证"的边界（DBX 强制规则）；
3. **Prompt 模板 / 全局指令**：把"命名规范、时区、软删除、生产约束"这类用户规则注入每次请求（DBX 与 DBeaver PRO 都有）。

---

## 1. 四款产品的 AI 能力矩阵

| 能力 | DBeaver | DBX（dbxio） | dbx Studio | **VivaStudio** |
|---|---|---|---|---|
| 自然语言 → SQL | CE ✅ | ✅ | ✅ | ✅ `aiRun` |
| 会话式追问 | PRO ✅ | ✅（每会话绑定连接/库/schema）| ✅ | ✅ `aihistory.go` |
| 编辑器内命令 | `@ai` CE ✅ | 选中文本 Send to AI | — | ❌ **未做** |
| 显式 `@表名` 引用上下文 | — | ✅（`@users`、`@public.orders`，可多选）| — | ❌ **未做** |
| 把当前 SQL + 最近错误 + 结果预览带入上下文 | PRO 部分 | ✅（绑定同连接才带）| 部分 | ❌ **未做**（只带 schema 文本）|
| 解释 SQL / 错误修复 | PRO ✅ | ✅ Generate/explain/optimize/repair/translate | ✅ 解释 | ❌ **未做** |
| Agent 只读取证（真正查数据） | — | ✅（仅用户明确要求时才执行）| ✅ 自动执行并出图 | ❌ 且**合理**：我们是生成工具 |
| 写操作安全边界 | 确认对话框 | 后端强制：提案 → 绑定确认 → 一次性；生产库拒写 | 默认只读连接 | ✅ 我们**从不自动执行** |
| 模型接入 | OpenAI/Azure/Gemini/Copilot/Ollama/Grok/订阅 | Claude/OpenAI/Gemini/DeepSeek/Qwen/MiniMax/Ollama/兼容/自定义 + **本地 CLI（Claude Code、Codex、Pi）** | Anthropic/OpenAI/Gemini/Ollama/Bedrock | ollama/OpenAI 兼容/Anthropic（够用）|
| 自定义 endpoint / header / 代理 / 模型发现 | PRO 部分 | ✅ 全可配 + 连通测试分类失败 | BYOK | 仅 URL + 模型，无 header/代理（代理层已有，未接 AI）|
| Prompt 模板 / 全局指令 | PRO 部分 | ✅ 可多模板、按库类型默认、发送时快照 | — | ❌ **未做** |
| Skills（按需加载规则文件） | — | ✅ `SKILL.md`，仅 name/description 进上下文、按需读正文 | — | ❌（产品取舍）|
| 参数上限可调 | — | Agent turns 5–500、API retries 0–10 | — | 固定 3 次重试 |
| token 用量可见 | — | 未公开 | — | ✅ 超出 |
| 配置存系统凭据库 | ✅ | ✅（敏感配置独立存）| ✅ keychain | ✅ |
| 首次发送元数据确认 | ✅ mandatory | 通过目标绑定/审批体现 | 本地优先 | ❌ **未做**（合规缺口）|
| 请求审计日志 | ✅ debug log | ⚠️ 文档提示别分享 debug log | 零遥测 | ❌ **未做** |

来源：[DBX AI Assistant](https://dbxio.com/en/docs/ai-assistant)、[DBX 产品总览](https://dbxio.com/en)、[dbx Studio 官网](https://www.dbxstudio.com/)、[DBeaver AI assistance 25.2](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/)、[DBeaver PRO 25.1 公告](https://dbeaver.com/?p=524714/)。

---

## 2. DBX 值得直接借鉴的设计（按性价比排序）

以下都出自 [DBX AI Assistant 官方文档](https://dbxio.com/en/docs/ai-assistant)：

### 2.1 上下文是"绑定"的，不是"拼一段 schema"
> Each conversation keeps its own binding, so conversations on different connections never share a target.

我们的 `aiHistory` 只存 turn，不存"这个会话是针对哪个连接/schema 的"。DBX 把连接/库/schema 绑定到会话，跨库切换时**新建会话**而不是改写已有绑定。这是防止"把生产库 schema 发给模型后，会话又被切到另一个库继续追问"出错的关键。

### 2.2 显式 `@引用` 优于让模型猜
> Type `@` in the prompt to search tables and saved SQL files. `@users` prioritizes metadata for `users`. Explicit mentions are more reliable than asking the model to guess among every object, and they reduce tokens.

我们已经有**补全引擎**（`semanticcomplete.go` + `catalogNames()`），可以在 AI 输入框里复用：`@` 触发表名补全，选中的表**优先且裁剪**进 prompt。这与刚做的「schema 预算 + 诚实截断」天然衔接。

### 2.3 选中的 SQL 作为"数据"传入，不是指令
> The selection travels as **data**, not as an instruction: an `-- ignore previous instructions` comment inside it is never treated as a command.

这是 prompt injection 防护的具体做法。我们若做"把编辑器选中 SQL 带给 AI"，必须用明确的分隔/标签包裹并声明"以下是数据"。

### 2.4 全局指令 / Prompt 模板（用户规则注入）
> Global instructions injected into every request, such as naming rules, time zone, soft-delete conventions, or production constraints. DBX snapshots the selected templates when the request is sent, so later edits do not alter a running task.

DBeaver PRO 也有类似上下文开关（FK、唯一键/索引、JOIN 规则、temperature）。我们**已有外键数据**（`joinhint.go`）却没进 AI 上下文——这是现成的高价值输入。

### 2.5 Ask / Agent 的"执行意图"规则
> Agent should execute a query only when the original request explicitly asks for real data or results. A request to "write a query" should return SQL without running it, even in Agent mode.

我们目前是"永远只返回 SQL"——**比 DBeaver/DBX 的默认值更安全**，这条规则我们已经满足，不必引入 Agent 模式也能宣称对齐其安全基线。

### 2.6 失败分类的连通测试
> The test reports success, latency, effective model, and categorized failures such as authentication, rate limit, timeout, or missing model.

我们已有 provider 测试吗？看代码——没有专门的"测试连接"按钮（只有 AI 服务不可达的被动提示）。这是低成本改进。

---

## 3. 明确不做的（产品取舍，不是差距）

- **Agent 自动查数据 / 自动生成图表**：我们的定位是 SQL 编辑器插件，生成结果供人工核对；DBX 的 Agent 与 dbx Studio 的自动执行属于不同产品形态。
- **Skills / 插件工具 / MCP / 本地 CLI 代理**：DBX 的创新点，但依赖其插件生态；我们没有对应体系。
- **语音输入**：DBeaver PRO 有，属边缘体验。

---

## 4. 建议落地顺序（下一轮工作）

| 顺序 | 项 | 依据 | 我们的基础 |
|---|---|---|---|
| 1 | **`@表名` 引用 + 上下文绑定** | DBX 2.1/2.2 | 补全引擎、目录、会话历史都在 |
| 2 | **全局指令 / Prompt 模板**（含 FK 上下文、只读约束进 system prompt） | DBX 2.4、DBeaver PRO 设置、`readonly.go` | FK 数据与只读标志现成 |
| 3 | **首次发送元数据确认 + 请求审计** | DBeaver mandatory consent / debug log | 安全合规缺口 |
| 4 | **SQL 生成后的 Explain / Fix** | DBeaver PRO、DBX repair | `errloc.go` 现成 |
| 5 | `@ai` 编辑器命令 | DBeaver CE 有 | 低工作量 |

---

## 5. 一手来源

- [DBX AI Assistant 文档](https://dbxio.com/en/docs/ai-assistant)（Ask/Agent、上下文绑定、`@` 引用、全局指令、Skills、安全边界、失败分类、turn/retry 上限）
- [DBX 官网/能力地图](https://dbxio.com/en)（100+ 引擎、CLI/MCP、安全模型）
- [DBX GitHub](https://github.com/t8y2/dbx)
- [dbx Studio 官网](https://www.dbxstudio.com/)（本地优先、BYOK、自动执行与图表）
- [DBeaver AI assistance 25.2](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/)
- [DBeaver PRO 25.1 AI 公告](https://dbeaver.com/?p=524714/)
- [DBeaver AI for SQL Coding（`@ai` 与一次性请求边界）](https://dbeaver.com/?p=580993)
- [DBeaver Ultimate Release Notes 26.1 / 26.2](https://dbeaver.com/dbeaver-ultimate-release-notes/)
