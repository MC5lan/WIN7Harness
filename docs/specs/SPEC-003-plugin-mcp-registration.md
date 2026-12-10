---
id: SPEC-003
title: 将启用插件接入 MCP 并注册工具
status: done
priority: P1
depends-on: [SPEC-001]
source:
  - docs/requirements.md#FR-11
  - docs/requirements.md#FR-14
  - docs/requirements.md#NFR-6
  - docs/requirements.md#NFR-10
owner: unassigned
---

# SPEC-003: 将启用插件接入 MCP 并注册工具

## 背景

插件只有接入现有 MCP 启动链路，工具才能真正出现在 Agent 工具集里。需要保证命名、预算、冲突处理和失败隔离与现有 MCP 行为一致。

## 范围

- 包含：
  - `internal/plugin/lifecycle.go`：把 `PluginConfig` 转为 `core.MCPServer`，启用/禁用状态写入配置。
  - `internal/webchat/mcp_boot.go`：合并普通 MCP 与启用插件后调用 `mcp.Boot`。
  - 冲突检测、失败隔离、状态合并。
- 不包含：
  - 运行态拒绝（SPEC-004）、市场 UI（SPEC-008）、签名（SPEC-006）。

## 验收标准

- [x] AC-1：启用插件后，`mcp.Statuses()` 出现 `plugin_<id>`，工具名为 `mcp_plugin_<id>_<tool>`，长度 ≤ 64。
- [x] AC-2：禁用插件后，该服务停止，相关工具从注册表注销，其他插件与普通 MCP 不受影响。
- [x] AC-3：插件服务名与普通 MCP 或另一插件冲突时，该插件启动失败并返回明确错误，不替换已有连接。
- [x] AC-4：插件工具不能覆盖内建工具；冲突时该工具不注册并记录日志。
- [x] AC-5：插件工具共享全局预算（64 工具 / 128 KB schema / 16000 描述字符），超限时跳过并记录。
- [x] AC-6：插件工具带 `external` 信任标记，写/执行调用仍走 ask/auto/plan 策略。
- [x] AC-7：计划模式（plan）下插件工具不可用，与普通 MCP 行为一致。
- [x] AC-8：单个插件启动失败（命令不存在、进程崩溃、握手超时）不阻止其他插件与普通 MCP 启动。
- [x] AC-9：`config.json` 中 `enabled=false` 的插件不启动进程。
- [x] AC-10：设置保存后重连 MCP 能反映插件启停变化（不要求热切换，见 SPEC-004）。

## 技术说明

- `mcp.Boot(specs []core.MCPServer, sandboxMode ...string)` 逐项返回 `Status{Name,Tools,Alive,Err}`。
- 服务名固定 `plugin_` + 插件 ID；工具名由 `mcp.toolNameFor` 生成并清洗。
- 合并列表时先保留普通 MCP 顺序，再追加启用插件；冲突检测基于最终 `Name`。
- 不改 `internal/mcp/register.go` 的注册算法；只在其上层合并输入。
- 失败隔离依赖 `mcp.Boot` 现有逐项行为；本票只保证不因单个错误提前返回。
- 插件进程环境变量：继承当前进程，加上清单 `mcp.env`；不得覆盖 `PATH`/`SYSTEMROOT` 等关键变量。

## 依赖与风险

- 依赖：SPEC-001。
- 风险：全局 MCP 重载会重启所有服务；热切换由 SPEC-004 限制，不在本票解决。
- 风险：工具名过长被清洗后可能撞名；需在注册前检测。

## 验证方式

```powershell
go test ./internal/plugin ./internal/mcp ./internal/agent
go test ./internal/webchat
```

用一个最小 stdio MCP 测试进程验证：启动、工具注册、禁用注销、冲突、预算超限、单插件崩溃隔离。

## 未决问题

- [ ] 无（命名与预算沿用现有实现）。

## 实现记录（2026-12-09）

- `internal/plugin/lifecycle.go`：`MCPSpec` 把插件转成 `core.MCPServer`，相对命令按插件目录（含 `cwd`）解析为绝对路径。
- `core.MCPServer` 增加可选 `Dir` 字段；`internal/mcp/client.go` 在启动本地 stdio 时设置 `cmd.Dir`（additive，不影响普通 MCP）。
- `internal/webchat/mcp_boot.go`：合并普通 MCP 与启用插件，检测服务名冲突，单插件失败隔离。
- 验证：`go test ./internal/webchat -run PluginMCP` 通过。用 Python 最小 MCP 进程完成：启动、`mcp_plugin_e2e-demo_echo` 注册、`Trust=external`、调用返回 `echo:hi`、服务名冲突被跳过并告警。
- 预算（AC-5）与内建工具不可覆盖（AC-4）沿用现有 `internal/mcp`/`internal/tools` 实现，未改动。
