# viva-local —— 本地 UI 框架副本

这个目录是 [github.com/vivaui/viva](https://github.com/vivaui/viva) v0.6.5 的**一份本地副本**，由 `go.mod` 的 `replace` 指令指向：

```
replace github.com/vivaui/viva => ./viva-local
```

## 为什么有它

框架的 `components.TextareaSnapshot` 有一个**私有的** `paintLine` 回调：它让应用逐行自绘文本区（着色编辑器需要的就是这个）。但字段未导出，`ui` 包也没有透出它的途径——声明式层拿不到「逐行自绘」的能力。

框架里**已经有** run 级文本绘制（`gfx.Canvas.LabelRuns`，每 run 独立颜色/粗细/斜体），只差一个把它接到文本区的公开入口。

所以这里对框架做了**若干处最小改动**（逐文件哈希比对上游 v0.6.5，仅下表所列文件不同；与 `check-viva-parity.ps1` 的白名单一一对应）：

| 文件 | 改动 |
|---|---|
| `components/textarea.go` | 把私有的 `paintLine` 字段**重命名导出**为 `PaintLine`（绘制处的两处引用一并改名）；新增 `TextareaSnapshot.EnterRouting`，命中恒为多行（`Multiline:true`），仅把 Return 路由给应用——弹窗打开时让 Enter 选中候选而不换行 |
| `ui/field.go` | 给 `ui.Field` 加公开的 `PaintLine` 并透传；`KeyHandler` + `NavKeys`（由 `Box.OnKeyArea` 安装）让多行编辑器在聚焦时把上下键交给应用；`Field`/`FieldArea` 用 `bindDone` 暴露编辑标志，使 `Box.Changed` 对文本字段真正可用 |
| `ui/table.go` | 新增**可选**接口 `TableRowTinter`（`RowTint(row) (Color, bool)`），`paintTableRows` 在源实现它时给该行画背景色，未实现时画法与原来完全一致 |
| `ui/table.go` | 新增 `TableSpec.HeaderTooltips []string`（每列一条提示），表头命中改用 `HitWithOptions` 携带 Hint——数据网格的列头悬浮显示该列的类型与注释 |
| `ui/tooltip.go` | `frame.paintTooltip` 的守卫放宽：hover 目标是带 Hint 的 canvas hit 时也放行（此前只认 frame 元素，canvas 绘制的表头被拦下；`components.HoverTooltip` 文档本就约定 Hint 声明在 hit 上） |
| `ui/effects.go` | `EffectState.Cancel()` 导出：客户端的取消按钮可以停掉在途请求（框架内部用未导出的 `cancel()` 处理页面关闭与 key 变化，逻辑不变） |
| `ui/focus_bind.go` | `ui.RequestFocus(c, id)` 导出：弹窗内的列表行只有在声明之后才知道 ID，客户端据此把焦点交给首行 |
| `ui/frame.go` | `Box.EnterRouting(bool)`：逐帧切换 TextArea 是否把 Return 路由给应用（命中恒多行，绘制/粘贴/IME 均不变），使补全弹窗能用 Enter 选中候选、关闭后 Enter 恢复换行 |
| `ui/tree.go` | 行内容回调改为 `func(i int, row Box)`：行 Box 携带行身份（`Hit`），应用把右键菜单绑在它上面；并新增 `paintOver`，在内容声明**之后**重新声明行的 hit——内容自带的 hit（菜单目标）声明在行 hit 之后，同层「最后声明者获胜」会把它遮住，导致整行没有 hover、点击也落不到行上 |

**EnterRouting 贯穿全栈（2026-12-21 按 vivaui/viva#646 评审从 `SingleLine` 重写）**：`SingleLine` 把命中的 `Multiline` 翻成 `false`，被上游维护者以三条阻塞理由驳回——连带开启单行粘贴折叠、Windows 上逐帧翻转被当成「替换输入」而取消进行中的 IME 组合、AT-SPI/`aria-multiline` 在单多行间翻转打断 CJK 输入。重写为独立的 `EnterRouting`：命中**恒多行**，只把 Return 路由给应用。标志需贯穿「hit 声明 → 组件快照 → 平台契约 → painter → 按键分发 → 各平台后端」整条链，故下列文件一并改动（与 `check-viva-parity.ps1` 白名单一一对应）：

| 文件 | 改动 |
|---|---|
| `gfx/canvas.go` | `HitOptions`/`Hit` 增加 `EnterRouting` 字段，`HitWithOptions` 透传 |
| `app/text_input.go` | `TextInputContext`/`TextInput` 增加 `EnterRouting` |
| `app/text_input_js.go` | web provider 把 context 的 `EnterRouting` 透传进 `TextInputContext` 与 native |
| `app/painter.go` | hit→context、context→native 两处构造携带 `EnterRouting`；`textEpoch` 与 `samePlatformTextInput` 判定纳入 `EnterRouting`（漏后者则标志变化被判「无变化」，平台永远收不到） |
| `app/driver.go` | `enterRoutingKey`：置于 IME 组合判断**之后**，组合中 Return 仍归 IME；否则把 Return 作为原始按键交给应用 |
| `internal/platform/contract.go` | 平台契约 `TextInput` 增加 `EnterRouting` |
| `internal/platform/darwin/native.h` | `viva_text_input_config` 增加 `enter_routing`；声明 `viva_text_input_should_interpret_key_ex` |
| `internal/platform/darwin/native.m` | `should_interpret_key_ex`（带 `enter_routing`，Return 且非组合时不归文本系统）；`_textEnterRouting` ivar 与三处赋值、按键分发改用 `_ex`（修饰键非零时不路由，Shift+Return 仍是换行） |
| `internal/platform/darwin/platform.go` | 每帧重建的 config 填 `enter_routing`；`sameTextInputPresentation` 纳入 `NavigationKeys`/`EnterRouting`（漏比则文本事件驱动的重绘被 `textInputAlreadyUpdated` 判「无变化」直接返回，`_textEnterRouting` 永不更新） |
| `internal/platform/linux/text_input_linux.go` | 会话相等纳入 `EnterRouting`；`key()` 在无修饰键 Return 且非组合时早退（交给应用） |
| `internal/platform/web/painter.go` | hit→context、input→textInput 两处透传 `EnterRouting` |
| `internal/platform/web/text_input.go` | web `TextInputContext` 增加 `EnterRouting` |
| `internal/platform/web/web.go` | keydown：`EnterRouting` 且无修饰键 Return 时交给应用并 `preventDefault`；Shift+Return 留给编辑器 |
| `internal/platform/windows/keys_windows.go` | `textKey`：`EnterRouting` 且 `mods == 0` 时 Return 早退给应用（不再合成 `TextInsertNewline`；Shift 仍走 `TextInsertLineBreak`） |

`TableRowTinter` 是**叠加式**的：现有 `TableSource` 不用改一行代码，只有需要逐行背景色的源（VivaStudio 的数据网格用它标记行）才实现它。

**为什么可以直接重命名私有字段而不必保留它**：全模块搜索确认 `paintLine` 只有声明与读取，**没有任何赋值点**——它是预留却从未接通的钩子。外部包本就碰不到私有字段，内部无人写它，所以导出重命名对任何人都不构成破坏。

`internal/instance` **不在删除清单里**：`app/singleinstance` 引用它，删掉会让本副本作为独立模块 `go build ./...` 失败（顶层 `vivastudio` 只编译被 import 的包，所以此前没暴露）。

除此之外，本目录与上游 v0.6.5 **完全一致**（复制自模块缓存，删去了测试文件与 demo/gallery 等无关的 internal 包；已用逐文件哈希比对核实，仅上述改动文件不同）。

## 效果

VivaStudio 的 SQL 编辑器因此可以**在编辑时原地着色**——关键字、字符串、数字、注释、变量各用自己的颜色，光标与选区仍由框架绘制在其上（`sqlruns.go`、`sqlruns_render_test.go`）。

## 如何同步上游

升级框架版本时：

```powershell
# 1. 取新版本到本地副本（先删旧的）
$env:GOWORK='off'
Remove-Item -Recurse -Force viva-local
$dir = go list -m -f '{{.Dir}}' github.com/vivaui/viva@v0.6.6
New-Item -ItemType Directory viva-local
Copy-Item "$dir\go.mod","$dir\go.sum" viva-local/
foreach ($d in @('app','components','field','gfx','keymap','leaks','markdown','text','ui')) {
  Copy-Item "$dir\$d" viva-local/ -Recurse
}
Copy-Item "$dir\internal" viva-local/ -Recurse

# 2. 去掉测试文件与无关的 internal 包
Get-ChildItem viva-local -Recurse -File -Filter '*_test.go' | Remove-Item -Force
foreach ($p in @('componentdemo','devreload','gallery','goldens','previewmeasure',
                 'reloadwire','textenginetest','textsharp','raster','dbus','dbusmenu',
                 'ibus','fontname','bsdiff')) {
  Remove-Item -Recurse -Force "viva-local\internal\$p" -ErrorAction SilentlyContinue
}

# 3. 解除只读（模块缓存是只读的）
Get-ChildItem viva-local -Recurse -File | ForEach-Object { $_.IsReadOnly = $false }

# 4. 重新打上上表所列各处改动（与 check-viva-parity.ps1 白名单一致），然后：
go build ./... && go test ./...
```

**建议**：把这些改动分别提给上游（[vivaui/viva](https://github.com/vivaui/viva)）——`PaintLine` 与 `EnterRouting`（原 `SingleLine`，[vivaui/viva#646](https://github.com/vivaui/viva/pull/646) 已按评审重写）已有 PR，`TableRowTinter` 等可另提纯叠加式的小 PR。上游合并后，删掉 `go.mod` 里的 `replace` 与本目录即可无缝切回官方版本。

## 许可

上游 viva 的许可条款随本目录一并适用；本目录仅是上游代码的一份拷贝，未修改其版权声明。

## TextArea 的 Enter 路由：EnterRouting 开关

多行 TextArea 的平台编辑器默认把 Enter 当换行，应用层的 OnKey 拿不到。本地框架加了 `TextareaSnapshot.EnterRouting` 与 `Box.EnterRouting(bool)`：置 true 时平台编辑器把 Return 当普通按键交给应用（补全弹窗用它选中候选），但命中**恒为多行**——布局、绘制、粘贴折叠与输入法组合都不变，组合中 Return 仍归输入法。客户端在补全弹窗打开时切换它，于是 Enter 选中候选、关闭后 Enter 恢复换行；`OnKeyArea` 则让上下键在编辑器聚焦时移动候选而不移动光标。两者配合实现了 DBeaver 式补全键盘操作，无需改上游。

> 此前这里曾是 `SingleLine` 开关（把命中的 `Multiline` 翻成 `false`）。上游评审指出它会连带开启单行粘贴折叠、在 Windows 上把逐帧翻转当成「替换输入」而取消进行中的 IME 组合、并让 AT-SPI/`aria-multiline` 在单多行间翻转，从而打断 CJK 输入；故按同一评审（vivaui/viva#646）重写为 `EnterRouting`——保持多行、只路由 Return。
>
> **2026-12-22 合入上游后的语义收窄**：PR #646 以 `c59034a9` 合入 main 时，维护者在重写版之上又收窄了一层——只有**无修饰键**的 Return 路由给应用，Shift+Enter 仍是换行（弹层打开时用户仍能换行而不误选候选）。本副本已对齐：driver 与 darwin/Linux/Windows/web 四处后端都加了修饰键判定。
