---
id: SPEC-007
title: 读取并缓存市场索引（含离线与私有源）
status: ready
priority: P2
depends-on: [SPEC-006]
source:
  - docs/requirements.md#FR-4
  - docs/requirements.md#FR-15
  - docs/requirements.md#NFR-3
  - docs/requirements.md#NFR-5
  - docs/plugin-spec.md#9-索引-indexjson
owner: unassigned
---

# SPEC-007: 读取并缓存市场索引（含离线与私有源）

## 背景

市场需要可发现、可更新，但 Win7 常见离线/内网环境。索引必须可配置、可缓存、失败不阻塞启动。

## 范围

- 包含：
  - `internal/plugin/index.go`：索引结构、拉取、条件请求、缓存、解析、按 ID/版本选择。
  - 索引 URL 配置与恢复默认。
  - 超时、失败回退、离线标记。
- 包含：
  - 索引 Ed25519 验签（`index.sig.json`、`key_id`、内置官方公钥/私有源导入）。
- 不包含：
  - 市场 UI（SPEC-008）、依赖解析（SPEC-009）、包下载（SPEC-008）。

## 验收标准

- [ ] AC-1：首次拉取成功后写入 `.index/index.json` 与 `meta.json`（URL、ETag、时间）。
- [ ] AC-2：二次拉取带 `If-None-Match`/`If-Modified-Since`，304 时复用缓存。
- [ ] AC-3：网络超时（>10s）或失败时返回上次缓存并标记“离线/过期”，不阻塞主界面。
- [ ] AC-4：无缓存且失败时返回明确错误，市场页显示重试，不崩溃。
- [ ] AC-5：索引条目缺字段、哈希格式错误时跳过该条并记录，不影响其他条目。
- [ ] AC-6：同一 ID 多版本时按 SemVer 选择满足约束的最高版本。
- [ ] AC-7：索引 URL 可修改、可恢复默认；私有 URL 与官方 URL 走同一解析逻辑。
- [ ] AC-8：解析使用严格字段校验，未知顶层字段记录警告但不视为致命（兼容索引演进）。
- [ ] AC-9：不在启动时自动联网；只有市场页打开或用户点击检查时触发。
- [ ] AC-10：索引内容不写入日志全文，只记录条目数与耗时。
- [ ] AC-11：签名缺失、未知 `key_id`、验签失败时拒绝使用该索引；开发模式放行时 UI 标记“未验证来源”。

## 技术说明

- 缓存目录：`core.LocalDataDir()/plugins/.index/`。
- 使用现有 HTTP 客户端/代理/CA 配置；不新建网络栈。
- 索引结构见 `docs/plugin-spec.md` §9。
- `meta.json` 用于条件请求；损坏时删除并重新拉取。
- 条目选择逻辑与 SPEC-011 的版本约束共用 SemVer 工具。
- Q1 已确认（2026-12-09）：索引强制签名，见 ADR-013；本票据此实现验签。

## 依赖与风险

- 依赖：SPEC-006（哈希/公钥字段校验）。
- 风险：索引镜像被篡改；Q1 未定前不宣称安全。
- 风险：缓存过期策略未定；先按“有缓存即可用，标记过期”。

## 验证方式

```powershell
go test ./internal/plugin -run "Index|Cache|Offline"
```

用 `httptest` 模拟 200/304/超时/坏 JSON/重复 ID。

## 未决问题

- [x] Q1：索引签名强制（ADR-013），本票实现 `verifyIndexSignature`。
- [x] Q4：私有源允许自定义公钥，必须显式导入并命名 `key_id`。
