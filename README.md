# VivaStudio

> **仓库定位：私有独立仓库，发布走 vivastudio 独立流程。**
> VivaStudio 是工作区 L5 生态层的「自托管发行版 + 插件市场」，
> 版本发布、插件上架与分发不跟随 dbcore/内核的发版节奏，按独立流程进行。
> （见工作区 `workspace-redesign-and-ai-prompts.md` §2.3 / §3.6 第 4 步。）

VivaStudio 是一个用 Go + Viva（GPU 桌面 UI 框架）编写的通用数据库客户端，
目标是覆盖 DBeaver Community 的高频工作流，并内置自托管插件市场。

## 快速入口

- 架构与实现现状：`docs/architecture.md`
- 插件市场：`docs/plugin-market.md`
- 交付说明：`docs/delivery-notes.md`
- 回归报告：`docs/regression-report.md`

## 依赖

- `github.com/Ben-guanzhi/dbcore`（versioned require；本地联调靠工作区 `go.work`）
- `vivaui/viva`（本地 UI 框架）

## 远程

- `origin`: https://github.com/Ben-guanzhi/vivastudio.git
