# viva-local 上游 PR 跟踪表（移除期限）

本文件跟踪 `viva-local/` 三处改动的上游合并状态。目标是在上游合并后删除
`replace` 与整个副本，无痛切回官方 `github.com/vivaui/viva`。

| # | 改动 | 上游文件 | PR 状态 | 移除期限 |
|---|---|---|---|---|
| 1 | 导出 `TextareaSnapshot.PaintLine`（含 `SingleLine`） | `components/textarea.go`、`ui/field.go` | **2026-12-18 审计推翻原前提**：钩子本体已上游化（`components` 已有 `PaintLine` 字段 + 测试），但声明式路径设不进去。已提交仍缺的那块：[vivaui/viva#644](https://github.com/vivaui/viva/pull/644)（`Field.PaintLine` + `FieldArea` 透传）。`SingleLine` 仍缺、未提交 | 上游发布包含该改动后的下一个 minor 版本 |
| 2 | `TableRowTinter` 可选行底色接口 | `ui/table.go` | 待提交（纯叠加，`TableSource` 不需改）；main 已重构为 `base/`+`components/`，需按新结构重写，不能照 v0.6.5 补丁直接提 | 同上 |
| 3 | `TableSpec.HeaderTooltips` + hover Hint 放宽 | `ui/table.go`、`ui/tooltip.go` | 待提交；main 的 tooltip 已改走 `components.HoverTooltip`（读任意 hit 的 Hint），需先验证是否仍缺 | 同上 |
| 4 | `EffectState.Cancel` / `RequestFocus` / `Box.SingleLine` 导出 | `ui/effects.go`、`ui/focus_bind.go`、`ui/frame.go` | `RequestFocus` **已上游化**（main 有 `Box.RequestFocus()`）；`EffectState.Cancel`、`Box.SingleLine` 仍缺、待提交 | 同上 |

> **2026-12-18 审计结论**：viva 上游 main 已从 v0.6.5 前进到 v0.7.1（+50 提交，重构为
> `base/`+`components/`）。fork 的多项改动要么已上游化（`PaintLine` 钩子、`bindDone`/`Changed`、
> `RequestFocus`），要么已被 main 的更好惯用法取代（`Box.OnKey`+`NavigationKeys`、
> `LabelFor(RowID(i))`+`PaintTreeRow`）。逐项对照表见 `docs/roadmap.md` M15。
> 真正仍缺且已提交的是 #1 的声明式透传（PR #644）；其余仍缺项需逐个按 main 新架构评估后再提。

## 规则

- 每次升级 viva 版本，先按 `viva-local/README.vivastudio.md` 重建副本，再重新应用
  表中改动；不得在副本里夹带无关修改。
- 上游合并一项后，在 vivastudio 侧删除对应补丁，但 `replace` 等全部四项都合并后
  才能移除。
- 若上游明确拒绝某项，记录拒绝理由并把该改动转为 vivastudio 侧可接受的工作区
  方案（例如自建 wrapper），不再悬挂为“待上游”。
- 每次发布记录本表的 PR 链接与合并提交；没有实际 PR 链接的项不得标记完成。