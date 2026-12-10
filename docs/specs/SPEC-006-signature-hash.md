---
id: SPEC-006
title: 校验作者签名与插件包哈希
status: done
priority: P1
depends-on: [SPEC-001, SPEC-002]
source:
  - docs/requirements.md#FR-7
  - docs/requirements.md#NFR-7
  - docs/plugin-spec.md#8-签名-pluginsigjson
owner: unassigned
---

# SPEC-006: 校验作者签名与插件包哈希

## 背景

插件包来自第三方，必须证明“谁发布”且内容未被篡改。采用作者 Ed25519 自签 + 索引固定公钥与 SHA256。

## 范围

- 包含：
  - `internal/plugin/verify.go`：清单签名验证、包 SHA256、公钥指纹。
  - 安装前校验链：清单哈希 → 签名 → 公钥一致 → 包哈希。
  - 公钥变更检测（升级场景）。
- 不包含：
  - 索引拉取（SPEC-007）、官方代签、证书链/时间戳。

## 验收标准

- [x] AC-1：合法签名 + 哈希一致时校验通过。
- [x] AC-2：清单字节被修改后签名验证失败，错误指出“签名不匹配”。
- [x] AC-3：包 SHA256 与期望值不一致时失败，错误指出“哈希不匹配”。
- [x] AC-4：签名公钥与索引条目 `author_pubkey` 不一致时失败。
- [x] AC-5：`plugin.sig.json` 缺字段、算法不支持、base64 非法时失败，不 panic。
- [x] AC-6：公钥指纹以稳定格式展示（如 SHA256 前 16 位十六进制）。
- [x] AC-7：升级时作者公钥变化必须返回“发布者变更”，要求显式确认后才继续。
- [x] AC-8：本地安装无索引时，允许用户提供期望公钥/哈希；缺失时不阻止安装但标记“未验证来源”。
- [x] AC-9：校验失败不写配置、不落最终目录。
- [x] AC-10：单元测试覆盖篡改清单、篡改包、换公钥、坏签名、空签名。

## 技术说明

- 使用 Go 标准库 `crypto/ed25519`、`crypto/sha256`，不引入新依赖。
- 签名对象为 `harness-plugin.json` **原始字节**；不得重新序列化后验证。
- `plugin.sig.json` 结构见 `docs/plugin-spec.md` §8。
- 公钥指纹：`sha256(pubkey)` 的前 8 字节十六进制。
- 本地安装的“未验证来源”状态写入配置 `Source=local` 并在 UI 标记。
- 不把作者私钥或签名密钥写入日志。

## 依赖与风险

- 依赖：SPEC-001（清单）、SPEC-002（安装流水线）。
- 风险：本地无索引安装无法证明来源；必须显式提示，不能默认“已验证”。
- 风险：作者公钥轮换会阻断升级；提供显式确认流程。

## 验证方式

```powershell
go test ./internal/plugin -run "Verify|Signature|Hash"
```

用测试密钥生成签名，分别构造合法/篡改/换钥用例。

## 未决问题

- [x] Q1：已确认索引强制签名（ADR-013）；本票的“未验证来源”仅用于本地无签名安装。

## 实现记录（2026-12-09）

- 新增 `internal/plugin/verify.go`：`plugin.sig.json` 严格解析、清单 SHA256、Ed25519 验签、公钥一致性、公钥指纹、整包 SHA256。
- `InstallOptions` 支持 `Source` / `ExpectedSHA256` / `ExpectedPubkey` / `RequireSignature` / `AllowPublisherChange`；`PluginConfig` 记录 `verified` 与 `pubkey_fp`。
- 安装顺序：包哈希 → 清单哈希 → 签名 → 公钥一致 → 解压 → 落盘 → 配置；任一步失败不写配置、不落最终目录。
- 发布者变更：同 ID 且双方指纹都存在且不同时返回“发布者变更”，需显式选项才继续。
- 本地无签名安装仍允许，但标记“未验证来源”；`PreviewArchive` 会先验签，坏签名不展示。
- 验证：`go test ./internal/plugin` 通过；覆盖合法签名、篡改清单、哈希不一致、错误期望公钥、缺签名、坏签名、发布者变更、指纹稳定性。
