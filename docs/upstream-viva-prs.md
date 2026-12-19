# viva-local 上游 PR 跟踪表（移除期限）

本文件跟踪 `viva-local/` 三处改动的上游合并状态。目标是在上游合并后删除
`replace` 与整个副本，无痛切回官方 `github.com/vivaui/viva`。

| # | 改动 | 上游文件 | PR 状态 | 移除期限 |
|---|---|---|---|---|
| 1 | 导出 `TextareaSnapshot.PaintLine`（含 `SingleLine`） | `components/textarea.go`、`ui/field.go` | **2026-12-18 审计推翻原前提**：钩子本体已上游化（`components` 已有 `PaintLine` 字段 + 测试），但声明式路径设不进去。已提交：[vivaui/viva#644](https://github.com/vivaui/viva/pull/644)（`Field.PaintLine` + `FieldArea` 透传）；`SingleLine` 声明式 setter 已提交 [vivaui/viva#646](https://github.com/vivaui/viva/pull/646)（`Box.SingleLine` + `Field` 透传，纯叠加）。**2026-12-19 状态**：#644 **已合并**（`e9a83f8d`）；#646 **仍 open**（2026-12-19 已 rebase 到最新 main 并补上 `cmd/viva/templates/textarea.go.txt` 再生成，CI 的 `test (3)`/`lint` 已绿） | 上游发布包含该改动后的下一个 minor 版本 |
| 2 | `TableRowTinter` 可选行底色接口 | `base/table.go`、`ui/table_paint.go` | **已合并** [vivaui/viva#647](https://github.com/vivaui/viva/pull/647) → 合并提交 `796803c1`（2026-12-19，维护者 t8y2：「will be released in the next version」）：按 main 新架构（`base.TableSource` + `ui.paintTableRows`）重写为可选 `base.TableRowTinter` 接口，行底色画在行状态之下、条纹之上 | 同上 |
| 3 | `TableSpec.HeaderTooltips` + hover Hint 放宽 | `base/table.go`、`ui/table_paint.go`、`ui/tooltip_paint.go` | **已合并** [vivaui/viva#648](https://github.com/vivaui/viva/pull/648) → 合并提交 `d104a382`（2026-12-19，维护者 t8y2：「preserves frame ownership for canvas hints」）：`TableSpec.HeaderTooltips`（hint 骑在表头 hit 上）+ tooltip 守卫放宽（`hitHasHint` 让带 Hint 的 canvas hit 通过；`HoverTooltip.Paint` 本就读 hit 的 Hint） | 同上 |
| 4 | `EffectState.Cancel` / `RequestFocus` / `Box.SingleLine` 导出 | `base/effects.go`、`ui/focus_bind.go`、`ui/frame.go` | `RequestFocus` **已上游化**（main 有 `Box.RequestFocus()`）；`EffectState.Cancel` **已合并** [vivaui/viva#645](https://github.com/vivaui/viva/pull/645)；`Box.SingleLine` 见 #1（PR #646，仍 open） | 同上 |

> **2026-12-18 审计结论**：viva 上游 main 已从 v0.6.5 前进到 v0.7.1（+50 提交，重构为
> `base/`+`components/`）。fork 的多项改动要么已上游化（`PaintLine` 钩子、`bindDone`/`Changed`、
> `RequestFocus`），要么已被 main 的更好惯用法取代（`Box.OnKey`+`NavigationKeys`、
> `LabelFor(RowID(i))`+`PaintTreeRow`）。逐项对照表见 `docs/roadmap.md` M15。
> **2026-12-18 提交完成**：四个仍缺项已逐个按 main 新架构评估并各提一个独立 PR——
> #645（`EffectState.Cancel` 导出）、#646（`Box.SingleLine` 声明式 setter）、
> #647（`TableRowTinter` 可选行底色接口）、#648（`HeaderTooltips` + tooltip 守卫放宽）。
> 每项都先做可证伪验证（撤掉改动对应测试必红），全量 `base`+`ui` 套件除既有的
> `TestTheGuideMentionsEveryMethod`（`Box.Fit`，与 clean main 同样红，无关）外全绿。
>
> **2026-12-19 合并进展**：#644、#645、#647、#648 四项已合并进上游 main
> （合并提交 `e9a83f8d` / `796803c1` / `d104a382` 等，维护者 t8y2 确认「will be
> released in the next version」）。**仅 #646（`Box.SingleLine`）仍 open**：
> 当日已 rebase 到最新 main（解决与已合并 #644 在 `base/field_test.go` 的同址冲突，
> 两个测试并存），并按 CI 反馈补两处真缺陷——`cmd/viva/templates/textarea.go.txt`
> 未随 `components/textarea.go` 再生成（`test (3)` 红）、`ui/table_header_tooltip_test.go`
> 缺末尾换行（`lint` 红，属 #648，已修）。三 PR 的 CI 现仅剩与 main 同红的既有项
> （`darwin`/`web`/`dev-attributes`，含 `TestTheGuideMentionsEveryMethod` 等）。
> **移除条件未变**：等上游发布包含全部改动的下一个 minor 版本，再删 `replace` 与
> `viva-local/` 副本；发布前不得提前删补丁。

## 规则

- 每次升级 viva 版本，先按 `viva-local/README.vivastudio.md` 重建副本，再重新应用
  表中改动；不得在副本里夹带无关修改。
- 上游合并一项后，在 vivastudio 侧删除对应补丁，但 `replace` 等全部四项都合并后
  才能移除。
- 若上游明确拒绝某项，记录拒绝理由并把该改动转为 vivastudio 侧可接受的工作区
  方案（例如自建 wrapper），不再悬挂为“待上游”。
- 每次发布记录本表的 PR 链接与合并提交；没有实际 PR 链接的项不得标记完成。