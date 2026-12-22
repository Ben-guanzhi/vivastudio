#Requires -Version 5
<#
  viva-local 与上游 viva 的逐文件一致性门禁。

  AGENTS.md 规则 1 的白名单是**有条件**的：副本须与上游逐文件哈希一致，只有
  改动清单列出的文件可以不同。这个脚本把那句话变成可执行的检查——否则有人往
  viva-local/ 夹带一句无关改动，例外就悄悄不再「最小」，而没有任何东西会红。

  判定（三种违规，任一即 FAIL）：
    1. 复制件里有文件与上游哈希不同，且不在改动清单里      —— 夹带修改
    2. 复制件里有文件上游没有                              —— 夹带新文件
    3. 上游有文件复制件里没有，且既非 *_test.go 也非清单列出的删除目录 —— 偷删代码

  复制件按 README.vivastudio.md 的重建步骤省略了测试文件与 demo/gallery 等
  internal 包，这些删除是清单认可的，不算违规。

  用法：pwsh ./check-viva-parity.ps1 [-Version v0.6.5] [-Local viva-local]
#>
param(
    [string]$Version = 'v0.6.5',
    [string]$Local = 'viva-local'
)

$ErrorActionPreference = 'Stop'

# 改动清单（AGENTS.md 规则 1 例外清单 + docs/upstream-viva-prs.md）。只能由
# 人类批准后增删，且必须同步那两处文档，否则这个门禁会挡住合法改动。
$changed = @(
    'components/textarea.go'   # 1 PaintLine / EnterRouting（#646 从 SingleLine 重写：恒多行，仅路由 Return）
    'ui/field.go'              # 1 PaintLine 透传 + OnKeyArea
    'ui/table.go'              # 2 TableRowTinter / 3 HeaderTooltips
    'ui/tooltip.go'            # 3 hover Hint 放宽
    'ui/effects.go'            # 4 EffectState.Cancel
    'ui/focus_bind.go'         # 4 RequestFocus
    'ui/frame.go'              # 4 Box.EnterRouting（#646 从 Box.SingleLine 重写）
    'ui/tree.go'               # 5 行内容回调带 row Box + paintOver 重新声明行 hit
                                   #   （对象树 hover/点击被内容 hit 遮蔽的修复；README 已记，此处曾漏）
    # —— 2026-12-21 #646 按维护者评审从 SingleLine 重写为 EnterRouting，标志贯穿全栈 ——
    # （人类已批准扩白名单；README.vivastudio.md 与 docs/upstream-viva-prs.md 已同步）
    'gfx/canvas.go'                     # HitOptions/Hit 增加 EnterRouting
    'app/text_input.go'                 # TextInputContext/TextInput 增加 EnterRouting
    'app/text_input_js.go'              # web provider 透传 EnterRouting
    'app/painter.go'                    # context/native 构造 + textEpoch 判定携带 EnterRouting
    'app/driver.go'                     # enterRoutingKey：IME 组合判断之后把 Return 路由给应用
    'internal/platform/contract.go'     # 平台契约 TextInput 增加 EnterRouting
    'internal/platform/darwin/native.h' # config.enter_routing + should_interpret_key_ex 声明
    'internal/platform/darwin/native.m' # should_interpret_key_ex + _textEnterRouting ivar/赋值/分发
    'internal/platform/darwin/platform.go'  # config 填 enter_routing
    'internal/platform/linux/text_input_linux.go' # 会话相等 + Return 早退
    'internal/platform/web/painter.go'  # context/native 透传 EnterRouting
    'internal/platform/web/text_input.go' # web TextInputContext 增加 EnterRouting
    'internal/platform/web/web.go'      # keydown：EnterRouting 时把 Return 交给应用（preventDefault）
    'internal/platform/windows/keys_windows.go' # textKey：EnterRouting 时 Return 早退给应用
)

# 重建步骤里被有意删掉的 internal 子包（demo / gallery / 平台后端等）。
$omittedInternal = @(
    'componentdemo', 'devreload', 'gallery', 'goldens', 'instance',
    'previewmeasure', 'reloadwire', 'textenginetest', 'textsharp',
    'raster', 'dbus', 'dbusmenu', 'ibus', 'fontname', 'bsdiff'
)

# 副本自带、上游没有的文件：只有说明文档。
$copyOwned = @('README.vivastudio.md')

# 重建步骤只复制这些顶层条目（见 README.vivastudio.md 的同步脚本）。上游另有
# website/ docs/ cmd/ 等目录根本不进副本，不复制它们不是「偷删代码」。
$copiedRoots = @(
    'app', 'components', 'field', 'gfx', 'keymap', 'leaks',
    'markdown', 'text', 'ui', 'internal'
)

function RelOf([string]$Base, [string]$Full) {
    $b = [System.IO.Path]::GetFullPath($Base).TrimEnd('\', '/') + '\'
    $f = [System.IO.Path]::GetFullPath($Full)
    if (-not $f.StartsWith($b, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "not under base: $Full"
    }
    return $f.Substring($b.Length).Replace('\', '/')
}

$root = $PSScriptRoot
Push-Location $root
try {
    $env:GOWORK = 'off'
    $raw = go mod download -json "github.com/vivaui/viva@$Version" | Out-String
    $up = ($raw | ConvertFrom-Json).Dir
    if (-not $up -or -not (Test-Path $up)) {
        throw "上游 $Version 未取到（replace 指向本地副本时需显式 @版本）：`n$raw"
    }
    Write-Host "upstream  $up"
    Write-Host "copy      $Local"
    Write-Host "version   $Version"
    Write-Host ""

    $bad = New-Object System.Collections.Generic.List[string]
    $diff = 0
    $same = 0

    foreach ($f in (Get-ChildItem $Local -Recurse -File)) {
        $rel = RelOf $Local $f.FullName
        $upFile = Join-Path $up ($rel -replace '/', '\')
        if (-not (Test-Path $upFile)) {
            if ($copyOwned -notcontains $rel) { $bad.Add("[smuggled]  $rel") }
            continue
        }
        $a = (Get-FileHash $f.FullName -Algorithm SHA256).Hash
        $b = (Get-FileHash $upFile -Algorithm SHA256).Hash
        if ($a -eq $b) { $same++; continue }
        if ($changed -contains $rel) { $diff++; continue }
        $bad.Add("[modified]  $rel")
    }

    foreach ($f in (Get-ChildItem $up -Recurse -File)) {
        $rel = RelOf $up $f.FullName
        if (Test-Path (Join-Path $Local ($rel -replace '/', '\'))) { continue }
        $parts = $rel -split '/'
        if ($parts.Count -eq 1) {
            if ($rel -in @('go.mod', 'go.sum') -and -not (Test-Path (Join-Path $Local $rel))) {
                $bad.Add("[missing]   $rel")
            }
            continue
        }
        if ($copiedRoots -notcontains $parts[0]) { continue }
        if ($rel -like '*_test.go') { continue }
        if ($parts[0] -eq 'internal' -and $omittedInternal -contains $parts[1]) { continue }
        $bad.Add("[missing]   $rel")
    }

    Write-Host ("unchanged {0} files, changed(in list) {1} files" -f $same, $diff)
    foreach ($line in $changed) {
        if (-not (Test-Path (Join-Path $Local ($line -replace '/', '\')))) {
            $bad.Add("[absent]    $line")
        }
    }

    if ($bad.Count -gt 0) {
        Write-Host ""
        foreach ($line in $bad) { Write-Host "  $line" }
        Write-Host ""
        Write-Host ("FAIL: viva-local 与上游 {0} 不一致，{1} 处超出改动清单" -f $Version, $bad.Count)
        exit 1
    }
    Write-Host ""
    Write-Host ("PASS: viva-local 与上游 {0} 一致，差异恰为改动清单的 {1} 个文件" -f $Version, $changed.Count)
    exit 0
}
finally {
    Pop-Location
}
