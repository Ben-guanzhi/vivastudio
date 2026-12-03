# viva-local 上游 PR 跟踪表（移除期限）

本文件跟踪 `viva-local/` 三处改动的上游合并状态。目标是在上游合并后删除
`replace` 与整个副本，无痛切回官方 `github.com/vivaui/viva`。

| # | 改动 | 上游文件 | PR 状态 | 移除期限 |
|---|---|---|---|---|
| 1 | 导出 `TextareaSnapshot.PaintLine`（含 `SingleLine`） | `components/textarea.go`、`ui/field.go` | 待提交；PR 文案见 `docs/upstream-pr-textarea-paintline.md` | 上游发布包含该改动后的下一个 minor 版本 |
| 2 | `TableRowTinter` 可选行底色接口 | `ui/table.go` | 待提交（纯叠加，`TableSource` 不需改） | 同上 |
| 3 | `TableSpec.HeaderTooltips` + hover Hint 放宽 | `ui/table.go`、`ui/tooltip.go` | 待提交 | 同上 |
| 4 | `EffectState.Cancel` / `RequestFocus` / `Box.SingleLine` 导出 | `ui/effects.go`、`ui/focus_bind.go`、`ui/frame.go` | 待提交 | 同上 |

## 规则

- 每次升级 viva 版本，先按 `viva-local/README.vivastudio.md` 重建副本，再重新应用
  表中改动；不得在副本里夹带无关修改。
- 上游合并一项后，在 vivastudio 侧删除对应补丁，但 `replace` 等全部四项都合并后
  才能移除。
- 若上游明确拒绝某项，记录拒绝理由并把该改动转为 vivastudio 侧可接受的工作区
  方案（例如自建 wrapper），不再悬挂为“待上游”。
- 每次发布记录本表的 PR 链接与合并提交；没有实际 PR 链接的项不得标记完成。