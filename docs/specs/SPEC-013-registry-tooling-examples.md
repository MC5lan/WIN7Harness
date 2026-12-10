---
id: SPEC-013
title: 产出索引规范校验工具与示例插件
status: draft
priority: P2
depends-on: [SPEC-007]
source:
  - docs/requirements.md#FR-4
  - docs/requirements.md#FR-7
  - docs/requirements.md#FR-8
  - docs/requirements.md#里程碑与交付物
  - docs/plugin-spec.md
owner: unassigned
---

# SPEC-013: 产出索引规范校验工具与示例插件

## 背景

官方 registry 仓库后续另建，但客户端交付必须附带可复用的规范、CI 校验工具和示例，否则生态无法启动。

## 范围

- 包含：
  - 校验工具：`cmd/plugincheck`（Go）或 `scripts/plugin_index_check.ps1`，供 registry CI 调用。
  - 示例：`docs/examples/plugin/`（清单、签名说明、最小 MCP 服务）与 `docs/examples/index.json`。
  - 作者文档：`docs/plugin-development.md`（从作者视角的打包/签名/上架步骤）。
  - 审核清单模板。
- 不包含：
  - 官方 registry 仓库本体、托管、审核后台。
  - 自动合并、评分、下载量统计。

## 验收标准

- [ ] AC-1：校验工具可对 `index.json` 与插件 ZIP 执行：schema、ID、版本、URL、SHA256、签名、权限枚举、依赖可解。
- [ ] AC-2：非法条目返回非零退出码并列出具体错误；合法条目返回 0。
- [ ] AC-3：工具可在无网络模式校验本地包（`-offline`）。
- [ ] AC-4：示例插件可被客户端（M1 完成后）安装并启动，提供一个只读示例工具。
- [ ] AC-5：`docs/plugin-development.md` 包含清单示例、签名命令、打包命令、上架 PR 步骤、安全红线。
- [ ] AC-6：审核清单覆盖权限一致性、无自动更新器、无混淆载荷、许可证。
- [ ] AC-7：示例与文档不包含真实私钥或可被误用的密钥。
- [ ] AC-8：CI 工具在 Windows PowerShell 与 Go 测试环境均可运行。

## 技术说明

- 优先实现 Go 工具 `cmd/plugincheck`，复用 `internal/plugin` 的解析与验签，避免 PowerShell 重写逻辑。
- CI 用法：
  ```powershell
  go run ./cmd/plugincheck -index registry\index.json -offline
  ```
- 示例插件用最小 stdio MCP（可用 Go 或 Node），只暴露 `echo`/`read_text` 之类无副作用工具。
- 文档引用 `docs/plugin-spec.md`，不复制字段表以免漂移。

## 依赖与风险

- 依赖：SPEC-007（索引结构）；Q1 未定前签名校验按可选实现。
- 风险：示例插件被误当生产插件；文档明确“仅示例”。
- 风险：CI 下载校验受网络影响；提供 `-offline` 与哈希本地缓存。

## 验证方式

```powershell
go test ./cmd/plugincheck ./internal/plugin
go run ./cmd/plugincheck -index docs\examples\index.json -offline
```

## 未决问题

- [ ] Q1：索引签名强制与否，决定校验工具默认行为。
- [ ] 示例插件用 Go 还是 Node？若用 Node，需在文档注明运行时要求。
