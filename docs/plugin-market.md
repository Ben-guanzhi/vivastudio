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
| `engine` | 是（plugin） | 引擎标识。两种形状都会被小写归一（` MySQL ` → `mysql`）。**它参与拼本地文件名**，所以含 `/` `\` `:` `*` `?` `"` `<` `>` `|`、控制字符或首尾点的值直接整目录拒绝（`unsafeNameSegment`） |
| `metadata` | 是（extension） | `{id, name, version, vendor, license}`；同一 `id` 的多个条目归为一个版本历史 |
| `manifest` | 是（extension） | L0 契约 `extension-manifest.schema.json` 的 ExtensionManifest：入口点、权限（封闭词表）、卸载策略 |
| `version` | 否（plugin）/ 是（extension，在 metadata 里） | 版本；同引擎多版本时取最大的一个。同样参与拼文件名，约束与 `engine` 相同（`1`、`1.0.0-rc1` 可接受，`1.0/../poc` 不可） |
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
4. **构建名带版本与平台，且远端字节不得决定本地路径**：文件名是 `viva-sqlplugin-<engine>-<version>-<os>-<arch>[.exe]`，不同构建互不覆盖；`engine`/`version` 在解析期就被约束成安全的文件名片段（见上表），`downloadPlugin` 另外复核最终路径确实落在插件目录内——两道都过才写盘。`filepath.Join` 会清掉 `..`，所以只靠"看起来是个名字"是不够的。
5. **信任根与兼容窗口由用户决定**（`plugintrust.go`）：
   - 未配置信任根文件 → 客户端**只做结构一致性 + 摘要比对，不做签名运算**，并在插件管理对话框里这样写明；不会把"没验签"显示成"已验证"。
   - 配置了 Ed25519 公钥白名单（`settings.pluginTrustRoot`）→ `LoadAllowList` + `NewEd25519Verifier` 装配，安装时跑真签名校验；**读取或装配失败即拒绝安装**，不退回结构校验。
   - 兼容窗口（`settings.pluginRequireSignature`）默认开：缺 `attestation` 的旧目录仍可安装。关掉后缺信任包的条目一律拒收（解析期与安装期都拒）。
   - 策略在窗口线程抓取，以不可变快照（`pluginTrust` 指针）随 effect key 进 worker；worker 不回读模型字段、不读包级变量——与 `plugAttestation` 同一份数据竞争教训。
6. **`directoryDigest` 是溯源信息，不是客户端校验项**：L0 契约规定它由 publishgate v2 在 sign/SBOM/provenance 全过之后，最后一步算在**发布方的构建目录**上（`workspace-spec/schema/supply-chain-attestation.schema.json`、`plugin-runtime/conformance/publishgate/v2.go` 的 `HashDirectory`）。客户端只拿到单个文件，按契约无法复算这个摘要，因此只做格式校验并在「查看溯源」里标注「客户端无法复算」。

## 信任引导策略（2026-12-19 拍板，M13 收口）

三个子决策均为**维持现状**（最保守路线），理由与边界如下：

1. **不内置发行方公钥**：出厂默认不验签，只做 SHA-256 + 结构一致性校验，并在插件管理对话框
   如实写明「未验签」。用户要验签须自配 `settings.pluginTrustRoot` 指向 Ed25519 白名单文件。
   **不内置**的理由：公钥一旦编进客户端就成了新的信任单点，且要解决发放/轮换/吊销；当前
   目录只分发我方构建，威胁模型里「目录被掉包」已由 SHA-256 + 路径复核两道挡住，验签是
   纵深防御而非必需。若将来要内置，须先定公钥轮换与吊销机制。
2. **不抓取 `sbom.uri`**：客户端只校验条目里 `sbom.digest` 的**格式**（`plugincatalog.go`），
   不联网抓 SBOM 文档比对内容。**不抓**的理由：引入对 SBOM 托管地址的运行时依赖（多一次
   网络往返、多一个可被掉包的远端），而 SBOM 内容核对属发布方流水线（publishgate v2）的
   职责，客户端拿到的是单文件、无法复算目录摘要（见上条 `directoryDigest`）。
3. **兼容窗口默认开**：缺 `attestation` 的旧目录条目仍可安装，向后兼容优先。用户可关
   `settings.pluginRequireSignature` 收紧为「缺信任包一律拒装」。

**结论**：信任引导链已落地（`plugintrust.go` 装配、fail-closed、界面如实区分「验签/未验签」），
策略上选择「默认不验签、用户可选验签」，M13 无剩余代码工作，收口。

## 与 DBeaver 的差异（如实说明）

DBeaver 的 Eclipse 市场是插件运行时生态（任意第三方扩展点），VivaStudio 的目录只是**分发我方通用 SQL 插件的构建**。它不支持任意第三方扩展点，这是产品定位取舍，不是技术故障。
