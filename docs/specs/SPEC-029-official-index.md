---
id: SPEC-029
title: 官方签名索引与默认市场源
status: done
priority: P1
depends-on: [SPEC-007, SPEC-008, SPEC-013]
source:
  - docs/requirements.md#FR-4
  - docs/decisions.md#ADR-009
owner: unassigned
---

# SPEC-029: 官方签名索引与默认市场源

## 背景

SPEC-007/008 已经能读取、缓存、验签和安装市场索引，但官方索引 URL/公钥一直为空，开箱市场不可用。本票把官方静态索引、信任根、示例包和 CI 校验落进仓库，让客户端默认指向真实可验证的官方源。

## 范围

- 包含：
  - `registry/index.json` + `index.sig.json`（`key_id=official`）
  - `registry/trust/` 官方索引公钥和示例作者公钥
  - `registry/plugins/example-echo-1.0.0.zip` 双架构示例插件
  - `DefaultIndexURL` / `OfficialIndexPubkey` 默认值
  - `scripts/build-registry.ps1` 重建/重签/自检
  - 客户端首次打开扩展页自动检查、恢复默认后重新检查
  - CI/Release 的 `plugincheck` 校验
- 不包含：
  - registry 运营后台、自助上传、审核 SLA
  - 多插件上架运营、评分/下载量/付费
  - 索引密钥自动轮换服务

## 验收标准

- [x] AC-1：官方索引带 `key_id=official` 的 Ed25519 签名，客户端内置公钥可验签。
- [x] AC-2：索引条目固定整包 SHA256、size 和作者公钥；`plugincheck` 严格模式通过。
- [x] AC-3：示例包同时包含 amd64/386 MCP 服务，`run.cmd` 按架构选择；本机 WOW64 生命周期通过。
- [x] AC-4：默认 URL/公钥进入客户端；打开扩展页会自动检查，恢复默认会重新检查。
- [x] AC-5：构建脚本可重建索引/签名/示例包，并在写入后自检。
- [x] AC-6：CI 与 Release 在构建前校验 `registry/index.json` 和示例包。
- [x] AC-7：默认 URL、内置公钥、`registry/trust/index.pub` 三处一致；单测兜底。
- [x] AC-8：在 Win7 SP1 VM 上完成官方索引拉取、官方包安装/生命周期和断网缓存回归。该 VM 的公网 DNS 无法解析 GitHub/Gitee，拉取通过 VirtualBox NAT 宿主地址 `10.0.2.2` 的本地 HTTP 镜像完成（amd64/386 在线验签通过，amd64 断网缓存通过）；默认公网 URL 的可达性仍受 VM 网络限制。

## 技术说明

- 默认索引：`https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`
- 镜像索引：`https://github.tbap.top/https://raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/main/registry/index.json`（2026-12-23 起改用 github.akams.cn 代理列表的多线镜像，github.tbap.top 优先、直连兜底；2026-12-22 起替换原 Gitee 镜像）
- 私钥只放本机 `keys/registry-index.key` / `keys/registry-example-author.key`，`.gitignore` 已排除。
- 官方索引公钥指纹：`296bd9c246bfdbc9`；示例作者指纹：`53a98e414547a526`。
- `registry/index.json` 必须保持 LF：`.gitattributes` 已设 `*.json text eol=lf`，签名按原始字节校验。

## 依赖与风险

- 依赖 SPEC-007/008/013。
- 风险：官方私钥泄露可签发恶意索引；必须离线备份，最好放 CI secret/硬件密钥库。
- 风险：轮换索引公钥需要发布新版客户端；旧客户端无法验证新索引。
- 风险：官方市场目前只有示例插件；运营后台/审核流程未建，不能把“市场”当成熟生产功能。（后续注记：官方市场已发布 7 个插件，registry 托管服务/审核后台与自助上传由 SPEC-030 交付；病毒扫描引擎与审核运营仍属部署配置。）

## 验证方式

```powershell
go test ./internal/plugin -run TestOfficial -count=1
go run ./cmd/plugincheck -index registry\index.json `
  -packages registry\plugins -keys registry\trust\index.keys -offline
go run ./cmd/plugine2e -zip registry\plugins\example-echo-1.0.0.zip `
  -id example-echo -tool echo -text hi -home C:\win7h-go\w7h-e2e-official
```

## 实现记录（2026-12-10）

- 新增 `registry/`：官方索引、签名、信任根、双架构示例插件和说明。
- `internal/plugin` 默认指向官方 URL 和公钥；新增 `TestOfficialIndexDefaults` / `TestCommittedOfficialIndex`。
- 扩展页首次打开自动检查官方索引；恢复默认后重新检查。
- `build.sh` / `build-release.ps1` 支持 `PLUGIN_INDEX_URL` / `PLUGIN_INDEX_PUBKEY` 覆盖。
- CI/Release 增加官方索引校验。
- 推送后在 Windows 11 宿主机上通过客户端默认 raw URL 拉取并验签成功，缓存 `meta.json` 为 `verified=true / key_id=official`；当时的 UI 探针 270/270（后续浏览器 PR 增加检查后为 272 项）。
- 2026-12-11：Win7 SP1 x64 VM 的 DNS 把 GitHub 解析到 `127.0.0.1`，Gitee CDN 在 Win7 上 HTTPS 超时（百度正常）。改用 VirtualBox NAT 宿主地址 `10.0.2.2` 的本地 HTTP 镜像后：amd64/386 在线拉取验签通过，amd64 断网缓存通过。默认公网 URL 的可达性仍受该 VM 网络限制。
- 2026-12-11：补齐离线可验证的客户端路径：`FetchIndex` 默认使用 `DefaultIndexURL`，用仓库内真实官方索引/签名在本地 HTTP 服务上完成拉取、验签、缓存单测；`registry/trust/index.pub` 与内置公钥的一致性也有单测。
- 2026-12-11：官方示例包在 Win7 SP1 x64 VM 上跑生命周期：amd64 与 386（WOW64）全部步骤 PASS。`VBoxManage guestcontrol` 有时报告 `0xC0000374`，但用 `cmd.exe` 包裹时 `PLUGIN_E2E_EXIT=0`/`MARKET_EXIT=0`，说明是 guestcontrol 会话退出码，不是被测进程失败；同时修复了 MCP 关闭路径重复 `exec.Cmd.Wait` 和重复 `TerminateProcess` 的竞态。
