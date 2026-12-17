# build-release.ps1 — 产出可发布的 Windows 包。
#
# 这里的每一条命令都是在这台机器上跑通过的；改动了参数就请重新跑一遍，
# 不要把没验证过的命令留在脚本里。
#
#   .\build-release.ps1              产出 dist\vivastudio-<版本>-windows-amd64.zip
#   .\build-release.ps1 -Installer   额外产出 NSIS 安装包（需要 makensis）
#
# 产物里必须同时有两个 exe：主程序在自己所在目录发现插件，两者分开放就
# 连不上非 SQLite 引擎（见 BUILD.md）。--file 把插件塞进包里，所以不需要
# 手工拼目录。

[CmdletBinding()]
param(
    [switch]$Installer
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSCommandPath
Set-Location $root

# 工作区（D:\tools\db\go.work）会把依赖指向兄弟目录的检出；发布构建必须
# 只看见本仓库的 go.mod，否则构建出来的东西跟别人 clone 下来的不一样。
$env:GOWORK = 'off'

$viva = 'github.com/vivaui/viva/cmd/viva@v0.6.5'
$build = Join-Path $root 'build'
$dist = Join-Path $root 'dist'

Write-Host '== 0. 先过一遍验证 ==' -ForegroundColor Cyan
go build ./...
if ($LASTEXITCODE) { throw "go build 失败" }
go vet ./...
if ($LASTEXITCODE) { throw "go vet 失败" }
go run $viva vet .
if ($LASTEXITCODE) { throw "viva vet 失败" }
# 与 ci.yml 同一份名单（五个剪贴板测试，BUILD.md 11-27 起从三个扩到五个）；
# 两份名单分叉过一次，发布构建与 CI 就不再等价。
# 这些测试读写系统剪贴板，在无头/高负载环境里不稳定（写与读之间的竞态：
# 会读到上一个测试的残留值），本地跑发布构建时同样跳过，日常请单独跑它们。
go test -count=1 -skip 'TestCopyTableName|TestCopySelectedRowOnly|TestCopyResultAsClipboard|TestCopyResultAsKinds|TestSortThenCopyMatchesDisplayOrder' ./...
if ($LASTEXITCODE) { throw "go test 失败" }

Write-Host '== 1. 主程序 ==' -ForegroundColor Cyan
go run $viva build --target windows --arch amd64
if ($LASTEXITCODE) { throw "主程序构建失败" }

Write-Host '== 2. SQL 插件（独立 module，体积留在插件进程里）==' -ForegroundColor Cyan
Push-Location (Join-Path $root 'cmd\viva-sqlplugin')
try {
    # 插件是**独立 module**：根目录的 go test ./... 不会进到它里面，所以插件的
    # 测试（目录列表去重、让 DuckDB/ClickHouse/Trino 目录可读的作用域替换）曾经
    # 在发布前从未执行过。发布门禁的四道验证包含测试，这里补上，与 CI 同步。
    go vet ./...
    if ($LASTEXITCODE) { throw "插件 go vet 失败" }
    go test -count=1 ./...
    if ($LASTEXITCODE) { throw "插件 go test 失败" }
    go build -o (Join-Path $build 'vivastudio-sqlplugin.exe') .
    if ($LASTEXITCODE) { throw "插件构建失败" }
}
finally {
    Pop-Location
}

$plugin = Join-Path $build 'vivastudio-sqlplugin.exe'
if (-not (Test-Path $plugin)) { throw "插件产物不存在：$plugin" }

Write-Host '== 3. 打包 ==' -ForegroundColor Cyan
# 版本取自 viva.toml：包名与二进制里的版本必须同源，否则一个包对不上
# 另一个版本。
$config = Get-Content (Join-Path $root 'viva.toml') -Encoding UTF8 -Raw
$version = if ($config -match '(?m)^\s*version\s*=\s*"([^"]+)"') { $Matches[1] } else { throw "viva.toml 没有 version" }

$formats = 'zip'
if ($Installer) {
    if (-not (Get-Command makensis -ErrorAction SilentlyContinue)) {
        throw "要出 NSIS 安装包需要 makensis；未找到。去掉 -Installer 只出 zip。"
    }
    $formats = 'zip,nsis'
}

# 未签名：Windows SmartScreen 会警告下载来的安装包。要签名就配
# $WINDOWS_CERTIFICATE_FILE / $WINDOWS_CERTIFICATE_PASSWORD（viva 会用
# osslsigncode 或 signtool 签程序与安装包）。
go run $viva package --target windows --arch amd64 --format $formats --no-sign `
    -o $dist --file "$plugin=vivastudio-sqlplugin.exe"
if ($LASTEXITCODE) { throw "打包失败" }

Write-Host '== 4. 产物 ==' -ForegroundColor Cyan
Get-ChildItem $dist | ForEach-Object {
    Write-Host ("  {0}  {1:N1} MB" -f $_.Name, ($_.Length / 1MB))
}

$zip = Join-Path $dist "vivastudio-$version-windows-amd64.zip"
if (-not (Test-Path $zip)) { throw "预期的包不存在：$zip" }

# 包里没有插件就等于连不上非 SQLite 引擎；这一步是脚本存在的理由。
Add-Type -AssemblyName System.IO.Compression.FileSystem
$archive = [System.IO.Compression.ZipFile]::OpenRead($zip)
try {
    $names = @($archive.Entries | ForEach-Object { $_.Name })
    foreach ($need in @('vivastudio.exe', 'vivastudio-sqlplugin.exe')) {
        if ($names -notcontains $need) { throw "包里缺少 $need" }
    }
    Write-Host "  包内两个 exe 齐备：$($names -join ', ')" -ForegroundColor Green
}
finally {
    $archive.Dispose()
}

Write-Host '完成。' -ForegroundColor Green
