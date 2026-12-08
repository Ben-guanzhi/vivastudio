# VivaStudio 插件目录（自有插件市场）

VivaStudio 不使用 Eclipse 插件市场（架构不同、投入产出比低）。它提供的等效能力是**自有插件目录**：一个 JSON 文档，声明每个引擎、每个平台的构建地址与 SHA-256。用户在偏好设置 →「插件管理…」填入目录 URL，客户端读取后只列出**当前平台可运行**的构建，下载到临时文件、校验 SHA-256 通过后才改名安装并注册。

## 目录格式

（T5.1 起支持 market 形状：`components[]` 按 `kind` 判别分发类型。旧的 `plugins[]` 形状继续可用。）

```json
{
  "components": [
    {
      "kind": "plugin",
      "engine": "postgres",
      "version": "1.0.0",
      "os": "windows",
      "arch": "amd64",
      "url": "https://your-host.example/plugins/viva-sqlplugin-postgres-1.0.0-windows-amd64.exe",
      "sha256": "<64 位十六进制>"
    },
    {
      "kind": "extension",
      "metadata": { "id": "com.bengz.ext.ddl-viewer", "name": "DDL Viewer", "version": "1.2.0", "vendor": "bengz", "license": "Apache-2.0" },
      "manifest": { "apiVersion": "extension/v1alpha1", "kind": "extension", "...": "见 L0 extension-manifest.schema.json" }
    }
  ]
}
```

字段说明：

| 字段 | 必填 | 含义 |
|---|---|---|
| `kind` | 是 | 分发类型：`plugin`（进程外二进制，可下载）或 `extension`（进程内，随宿主编译，不可下载） |
| `engine` | 是（plugin） | 引擎标识（小写；如 `postgres` / `mysql` / `dm`） |
| `metadata` | 是（extension） | `{id, name, version, vendor, license}`；同一 `id` 的多个条目归为一个版本历史 |
| `manifest` | 是（extension） | L0 契约 `extension-manifest.schema.json` 的 ExtensionManifest：入口点、权限（封闭词表）、卸载策略 |
| `version` | 否（plugin）/ 是（extension，在 metadata 里） | 版本；同引擎多版本时取最大的一个 |
| `os` / `arch` | 否 | 目标平台；留空表示任意平台。客户端只显示与本机匹配且版本最新的构建（仅 plugin） |
| `url` | 是（plugin） | 构建下载地址（HTTP/HTTPS） |
| `sha256` | 是（plugin） | 下载文件的 SHA-256（**64 位十六进制**）；不匹配即拒绝安装 |
| `args` | 否 | 传给插件的 argv；留空默认 `[engine]`，即通用 SQL 插件的约定 |
| `channel` | 否 | `stable`（默认）/ `beta`；beta 仅开发者预览，校验标准不降低 |

**两种类型的硬约束**（违反即整目录拒绝）：

- plugin 条目必须带 `url` + `sha256`，不得带 `manifest`（manifest 随二进制走，不随目录）；
- extension 条目必须带 `manifest`（runtime=inproc、impl 前缀一致、requires.optional=true、权限在封闭词表内），不得带 `url`/`sha256`——扩展随宿主编译，不是下载件；
- extension 不按平台过滤（它在哪跑取决于宿主构建），plugin 按平台过滤只列本机可运行的最新构建。

扩展条目在市场界面里不可下载：列表展示名称/版本/类型徽章，点「详情」看版本历史（newest first）与权限（如实列出，未声明即无——ADR-001 R8）。

## 构建插件

本仓库的 `cmd/viva-sqlplugin` 是**一个通用二进制**，按启动参数区分引擎：

```powershell
cd cmd\viva-sqlplugin
go build -o viva-sqlplugin.exe .
```

若要给单个引擎打包，可只保留该引擎依赖并固定 argv（见上表 `args`）。构建后计算哈希：

```powershell
(Get-FileHash .\viva-sqlplugin.exe -Algorithm SHA256).Hash.ToLower()
```

### Publish-time conformance gate (mandatory before filling in the hash)

Computing the hash alone only proves that the bytes match the catalog entry; it does **not**
prove that the binary actually speaks protocol v1. Before filling in `sha256`, run the
release gate (L2 `plugin-runtime/cmd/plugin-publish-gate`):

```powershell
# Build the gate once: cd plugin-runtime && go build -o publish-gate.exe ./cmd/plugin-publish-gate
.\publish-gate.exe -binary .\viva-sqlplugin.exe -manifest .\manifest.json
if ($LASTEXITCODE -ne 0) { throw "plugin did not pass the v1 conformance gate" }

# Only after exit code 0, take the hash from the gate output (or recompute it):
(Get-FileHash .\viva-sqlplugin.exe -Algorithm SHA256).Hash.ToLower()
```

The gate checks, in order: manifest metadata (`protocolVersion` / `dbcoreMinVersion` /
`engines`), the in-process protocol suite, and the real binary over stdio (banner, capability
handshake, `ERR_NOT_SUPPORTED` for unknown methods). It emits the SHA-256 **only after** every
check passes, so the hash recorded below is evidence of a v1-conforming build.

Use `-json` to obtain `Verdict.SHA256` directly for scripting. A non-zero exit means the
binary must not be published; fix it and re-run. The client-side gate in `plugindl.go`
remains as defence in depth — the publish gate does not replace it.

把哈希填进目录条目的 `sha256`，把文件上传到 `url` 指向的位置。

## 安全模型（不可绕过）

1. **无 URL 不联网**：未设置目录地址时，客户端完全不发网络请求。
2. **先校验后落名**：下载写入 `.download-*` 临时文件，SHA-256 校验通过才改名为正式文件名；失败或取消不留半成品。
3. **按平台过滤**：只列出本机 OS/Arch 可运行的构建，不会把 Windows 二进制提供给 Linux 用户。
4. **构建名带版本与平台**：`viva-sqlplugin-<engine>-<version>-<os>-<arch>[.exe]`，不同构建互不覆盖。

## 与 DBeaver 的差异（如实说明）

DBeaver 的 Eclipse 市场是插件运行时生态（任意第三方扩展点），VivaStudio 的目录只是**分发我方通用 SQL 插件的构建**。它不支持任意第三方扩展点，这是产品定位取舍，不是技术故障。
