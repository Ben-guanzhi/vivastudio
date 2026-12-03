# 市场服务端 HTTP 接线排期（v2 #12）

## 现状

- 客户端：`plugincatalog.go` / `plugindl.go` 已按 JSON 目录 + SHA-256 校验安装，
  `plugin-runtime` 的 `publishgate` CLI 已可产出通过 v1 门禁的哈希。
- 服务端：**尚无 HTTP 服务**。当前目录 JSON 需人工托管到任意静态地址。
- 因此“市场服务端”只缺一个薄 HTTP 层，不是缺校验能力。

## 排期（MVP）

| 阶段 | 内容 | 验收 | 依赖 |
|---|---|---|---|
| 1（本周期） | 只读目录端点：`GET /plugins` 返回现有 catalog JSON；`GET /plugins/{engine}/{version}/{os}/{arch}` 重定向到构建 | 客户端填 URL 后能列出并下载；SHA-256 不匹配必须拒绝 | 静态托管即可先行 |
| 2（下周期） | 发布端点：`POST /publish` 接收二进制 + manifest，服务端调用 `plugin-publish-gate -json`；仅 exit 0 才入库并回填 SHA-256 | 被拒构建不产生目录条目；重复版本不可覆盖 | plugin-runtime publishgate |
| 3（按需） | 认证、审计、多平台批量发布 | 发布者身份可追溯 | 组织账号/密钥管理 |

## 明确不做

- 不在 `plugin-runtime` 内实现 HTTP 商店；它保持运行时/校验库定位（见
  `plugin-runtime/docs/DECISIONS-2026-12-04.md`）。
- 不在本周期做付费、评分、搜索等市场功能。
- 不绕过 v1 conformance gate 计算哈希；哈希必须在门禁通过之后产生。