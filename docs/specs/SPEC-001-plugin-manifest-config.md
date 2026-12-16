---
id: SPEC-001
title: 定义插件清单与配置数据模型
status: done
priority: P1
depends-on: []
source:
  - docs/requirements.md#FR-1
  - docs/requirements.md#FR-2
  - docs/requirements.md#FR-17
  - docs/requirements.md#NFR-2
  - docs/requirements.md#NFR-10
owner: unassigned
---

# SPEC-001: 定义插件清单与配置数据模型

## 背景

WIN7 Harness 目前只有 MCP/技能/命令等扩展点，没有「插件」数据模型。后续安装、启停、市场都依赖统一的清单结构和配置记录，因此先建立最小、严格、可测试的模型。

## 范围

- 包含：
  - `internal/plugin/manifest.go`：清单结构、严格 JSON 解析、字段校验、转换为 `core.MCPServer`。
  - `internal/plugin/paths.go`：插件根目录、版本目录、临时目录、索引缓存目录的路径推导。
  - `internal/core/config_types.go`：新增 `PluginConfig` 与 `Config.Plugins`。
  - `internal/core/config_defaults.go`：深拷贝 `Plugins`。
  - `internal/core/config_validate.go`：ID 格式、去重、空项清理。
- 不包含：
  - ZIP 解压（SPEC-002）、签名（SPEC-006）、索引（SPEC-007）、UI（SPEC-005/008）。

## 验收标准

- [x] AC-1：清单文件包含 `schema_version/id/name/version/description/author/api_version/min_app_version/permissions/mcp` 时解析成功，字段值与 JSON 一致。
- [x] AC-2：未知字段、类型错误、缺失必填字段时返回带字段名的错误，不产生部分对象。
- [x] AC-3：`id` 不匹配 `[a-z0-9][a-z0-9_-]{0,47}` 时拒绝。
- [x] AC-4：`version`/`min_app_version` 非 SemVer 时拒绝；`min_app_version` 高于当前 `core.Version` 时拒绝。
- [x] AC-5：`api_version` 不在支持范围（见未决问题）时拒绝。
- [x] AC-6：`mcp.command` 为相对路径（`./` 开头）且解析后逃逸插件目录时拒绝；`cwd` 逃逸时拒绝。
- [x] AC-7：清单可转换为 `core.MCPServer`，服务名为 `plugin_<id>`，`Enabled` 与配置一致。
- [x] AC-8：旧 `config.json` 无 `plugins` 字段时加载成功，`Plugins` 为空切片；保存后字段可往返解析。
- [x] AC-9：`Config` 深拷贝后修改副本的 `Plugins` 不影响原对象。
- [x] AC-10：重复 ID、空白 ID、超长描述在配置校验阶段被清理或拒绝，并记录原因。

## 技术说明

- 复用 `core.Config` 的加载/保存路径；不要新增配置文件。
- 路径统一由 `core.LocalDataDir()` 推导，便携模式自动落到 `exe\data`，配置中不保存绝对路径。
- `core.MCPServer` 现有字段：`Name/Command/Args/Env/URL/Headers/Enabled`；`Env` 为 `KEY=VALUE` 数组。
- 严格解析使用 `json.Decoder.DisallowUnknownFields`，并限制 `description` ≤ 500、`name` ≤ 64、`tags` ≤ 8。
- 当前客户端版本读取 `core.Version`；比较需 SemVer 解析，不按字符串比较。
- 不在本票引入依赖解析、签名或网络。

## 依赖与风险

- 依赖：无。
- 风险：`api_version` 兼容窗口未定（Q3），先用「支持当前 N 与 N-1」实现并标注。
- 风险：权限枚举未定（Q2），先接受 5 个合法值，未知值拒绝。

## 验证方式

```powershell
go test ./internal/plugin ./internal/core
```

覆盖：清单解析成功/失败表、ID 正则、SemVer、路径逃逸、旧配置、深拷贝、转换结果。

## 未决问题

- [ ] Q2：权限枚举是否加入 `clipboard`/`ui.notify`？影响本票校验白名单。
- [ ] Q3：`api_version` 兼容窗口是 N 还是 N..N-1？影响 AC-5。

## 实现记录（2026-12-09）

- 新增 `internal/plugin/manifest.go`（严格解析、字段/路径/权限校验、`ToMCPServer`）、`semver.go`（SemVer/范围）、`paths.go`。
- `internal/core`：新增 `PluginConfig` 与 `Config.Plugins`；`Clone` 深拷贝；`Normalize` 清理非法/重复 ID。
- 验证：`go test ./internal/plugin ./internal/core` 通过；覆盖合法/未知字段、非法 ID/版本、`min_app_version`、路径逃逸、禁止覆盖 PATH、旧配置、深拷贝、去重。
- 环境：Go 1.20.14（本机未装 Go，使用临时工具链）。
