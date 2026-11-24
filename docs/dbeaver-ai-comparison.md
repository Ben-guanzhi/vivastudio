# DBeaver AI 功能 vs VivaStudio —— 逐项对比

> 分析日期：2026-11-25。DBeaver 侧事实全部来自**官方一手资料**（发布公告、docs、Release Notes，每条附 URL）；VivaStudio 侧事实**以当前工作区源码为准**，不以文档自述为准。
> 结论：**VivaStudio 在「生成」这一环节已接近 DBeaver 的 CE 水平并有若干超出，但在「理解/修复」与「隐私可控性」两个方向存在明确缺口**；最该补的是 DBeaver CE 也有的 `@ai` 编辑器内命令，以及 DBeaver 强制要求的「首次发送元数据需确认」。

---

## 1. DBeaver 的 AI 功能全景（一手核实）

### 1.1 版本边界（关键：CE 并没有全部 AI 功能）

| 能力 | CE | PRO/Team/Enterprise/Ultimate | 来源 |
|---|---|---|---|
| AI smart completion（自然语言 → SQL，SQL 编辑器侧边按钮） | ✅ | —（PRO 用 AI Chat 代替）| [Smart completion 25.1](https://dbeaver.com/docs/dbeaver/25.1/AI-smart-completion) |
| AI Command `@ai`（在编辑器里直接输入请求生成 SQL） | ✅ | ✅ | [AI for SQL Coding](https://dbeaver.com/?p=580993) |
| AI Assistant 弹窗（一次性请求，不保留历史） | ✅ 基础版 | ✅ 高级 | [AI for SQL Coding](https://dbeaver.com/?p=580993)、[dbeaver.io 版本对照](https://dbeaver.io) |
| AI Chat（会话式追问、修改查询） | — | ✅ | [AI assistance 25.2](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/) |
| AI query explanation（用自然语言解释查询） | — | ✅ | [PRO 25.1 发布公告](https://dbeaver.com/?p=524714/) |
| AI error explanation / **Explain and Fix**（失败查询诊断并给修复） | — | ✅ | [PRO 25.1 发布公告](https://dbeaver.com/?p=524714/)、[AI assistance 25.2](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/) |
| Smart Metadata Descriptions / Describe object with AI（表/过程的对象说明） | — | ✅ | [PRO 25.1 发布公告](https://dbeaver.com/?p=524714/) |
| Map with AI（数据传输时自动映射源/目标表与列） | — | ✅ | [AI assistance 25.2](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/) |
| AI query suggestion（随输入给建议，26.1 起带 SQL 上下文、按脚本逻辑插入） | — | ✅ | [Ultimate Release Notes 26.1](https://dbeaver.com/dbeaver-ultimate-release-notes/) |
| AI speech recognition（语音转 SQL，Whisper / GPT-4o mini Transcribe / Gemini 2.5 Flash） | — | ✅ | [AI for SQL Coding](https://dbeaver.com/?p=580993) |
| 多 AI 引擎（OpenAI / Azure / Gemini / GitHub Copilot / Ollama / Grok） | 基础（OpenAI、Copilot） | 全部 | [dbeaver.io 版本对照](https://dbeaver.io)、[Ultimate 26.2](https://dbeaver.com/dbeaver-ultimate-release-notes/) |
| 每会话切换不同 AI 引擎 / 引擎订阅（免个人 token）/ MCP 工具与 allowlist / AI 反问用户 | — | ✅ 26.2/26.1 | [Ultimate Release Notes 26.2](https://dbeaver.com/dbeaver-ultimate-release-notes/)、[26.1](https://dbeaver.com/dbeaver-ultimate-release-notes/) |

### 1.2 DBeaver 的隐私设计（值得逐条对齐）

来自 [AI smart assistance 23.3](https://dbeaver.com/docs/dbeaver/23.3/AI-Smart-Assistance/) 与 [AI assistance 25.2](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/)：

- **默认只发送表名与列名，不发送表内数据**；
- **首次对某个连接使用 AI 时强制弹确认**（mandatory consent）——DBeaver 文档明确这是使用前提；
- **Scope 选择器**：Current Schema / Current Database / Connection / Custom（可精确到某张表），用于「选择性元数据共享」；
- **Write GPT queries to debug log**：整条请求可记入日志供审计；
- 26.1 起：**只发送当前请求真正需要的信息**以降低 token，并把**只读连接标志通过 system prompt 传给 AI**，让生成结果尊重权限；
- PRO 侧上下文开关：是否发送外键、唯一键与索引；以及 temperature、SQL 格式化、JOIN 规则（显式 JOIN / 子查询）等设置。

---

## 2. VivaStudio 现状（源码核对）

| DBeaver 能力 | VivaStudio | 代码证据 | 差距性质 |
|---|---|---|---|
| 自然语言 → SQL | ✅ | `ai.go` `aiPrompt()`、`ai_ui.go` `aiRun()` | 已对齐 |
| AI Chat 会话式追问 | ✅ | `aihistory.go`：`aiHistory` turn 列表、重试、追问、回填 | **超出 CE**（CE 只有一次性请求）|
| 多 AI 引擎 | ✅ 3 种 | `aiprovider.go`：ollama / OpenAI 兼容 / Anthropic；密钥存 OS 凭据库 | 协议覆盖面窄于 DBeaver 全量（无 Azure/Gemini/Copilot/Grok），但**协议族已覆盖绝大多数兼容端点** |
| 只发元数据、不发数据 | ✅ | `aiSchemaContext()` 仅输出 `表名(schema): 列1, 列2`，无行数据 | 已对齐 |
| 上下文只发所需 + 降低 token | ✅ | `aiSchemaBudget` 8k 字符上限 + 超限时明确标注「N more tables omitted」；`maxTables=60` | 与 26.1 方向一致 |
| token 用量可见 | ✅（DBeaver 文档未宣称） | `aiUsage`：OpenAI/Anthropic usage + 缓存命中，会话累计 | 超出 |
| 异步生成 + 可取消 | ✅ | `EffectState` + `aiCancel()` | 超出（DBeaver 未公开此类细节）|
| 自动重试 429/5xx | ✅ | `airetry.go`，指数退避 + full jitter | 超出 |
| 结果需人工核对后才执行 | ✅ | 生成结果只进编辑器/新控制台，**从不自动执行** | 已对齐（且比 DBeaver「Execute SQL immediately」默认更保守）|
| **`@ai` 编辑器内命令** | ❌ | grep `@ai` = 0 处 | **CE 也有，最该补** |
| **首次发送元数据的强制确认** | ❌ | grep `consent` = 0 处 | **DBeaver 明列 mandatory，安全/合规缺口** |
| **请求可审计（debug log）** | ❌ | grep `debug log` = 0 处 | 隐私透明度缺口 |
| **AI 解释查询（query explanation）** | ❌ | 无 | PRO 能力 |
| **AI 错误诊断/Explain and Fix** | ❌ | 无 | PRO 能力；本地已有 `errloc.go` 定位错误，**可做本地+AI 混合** |
| **对象智能描述** | ❌ | 无 | PRO 能力 |
| **数据传输 Map with AI** | ❌ | 无 | PRO 能力；本地已有 `transfer.go`，可做 |
| **Scope 选择器** | ⚠️ 部分 | 上下文来自「已展开的表目录」，等价于事实上的 Scope，但**无显式选择器/确认** | 半实现 |
| **temperature / FK+索引上下文 / JOIN 规则** | ❌ | 无 | PRO 设置；FK 数据本地**已有**（`joinhint.go` 的可外键推导），接入成本低 |
| **只读连接约束进 system prompt** | ❌ | grep `readOnly.*prompt` = 0 处 | 26.1 能力；本地已有只读模式（`readonly.go`）|
| AI query suggestion / 语音 / MCP / AI 反问 | ❌ | 无 | PRO/26.x 能力，属产品取舍 |

---

## 3. 结论与建议优先级

**定位判断**：VivaStudio 的 AI 已在「生成 SQL」单点上追平甚至超过 DBeaver CE——会话式追问是我们**超出 CE** 的地方（DBeaver CE 明确是一次性请求，无历史；[AI for SQL Coding](https://dbeaver.com/?p=580993)）。差距集中在两类：

**P0 — CE 就有 / DBeaver 文档称强制，应当补齐**
1. **`@ai` 编辑器内命令**：在 SQL 编辑器输入 `@ai <自然语言>` 就地生成 SQL。DBeaver **CE 也有**，且"不切换上下文"是它的核心卖点。
2. **首次发送元数据确认（consent）**：DBeaver 文档明确 mandatory。本地当前一按生成就把 schema 发给云端（尤其 api.openai.com），却没有征询——这是**真实合规缺口**，应与已保存的 API Key 状态一起做「每个 provider 一次性确认」。
3. **请求审计开关**：DBeaver 有 `Write GPT queries to debug log`。可把「本次发送的 prompt/schema」用已有的 `aiRaw` 展示机制扩展为可查看的 request 预览。

**P1 — PRO 能力中性价比最高的（本地已有数据基础）**
4. **Explain and Fix**：本地已有 `errloc.go`（定位服务端错误）+ `aiGenerateWith`（可生成），把「错误 + 语句 + schema」喂给模型要修复建议——这是 PRO 的标志性功能，且我们的错误定位数据是现成的。
5. **外键/索引进上下文**：`joinhint.go` 已能读出真实外键；DBeaver PRO 明确用 FK 信息提升 JOIN 准确率。
6. **只读约束进 system prompt**：本地已有只读模式，把标志写进 `aiPrompt()` 即可，成本极低。

**P2 — 产品取舍**
7. query explanation / 对象描述 / Map with AI / query suggestion / 语音 / MCP / AI 反问 —— 均属 PRO 或 26.x 新增，是否做取决于产品定位，不建议盲目对齐。
8. 更多 provider（Azure / Gemini / Copilot / Grok）—— 本地 OpenAI 兼容协议已覆盖 DeepSeek/Moonshot/OpenRouter 等绝大多数端点；Azure OpenAI 走兼容路径可行，Gemini/Copilot 需另写协议。

---

## 4. 来源

- [DBeaver PRO 25.1 AI 发布公告](https://dbeaver.com/?p=524714/)
- [AI smart assistance 23.3（隐私与 consent）](https://dbeaver.com/docs/dbeaver/23.3/AI-Smart-Assistance/)
- [AI assistance 25.2（功能清单与隐私）](https://dbeaver.com/docs/dbeaver/25.2/AI-Smart-Assistance/)
- [AI for SQL Coding（AI Command / 一次性请求的边界）](https://dbeaver.com/?p=580993)
- [Smart completion 25.1（CE 范围与 Scope）](https://dbeaver.com/docs/dbeaver/25.1/AI-smart-completion)
- [DBeaver Ultimate Release Notes 26.1 / 26.2](https://dbeaver.com/dbeaver-ultimate-release-notes/)
- [dbeaver.io 版本对照](https://dbeaver.io)
