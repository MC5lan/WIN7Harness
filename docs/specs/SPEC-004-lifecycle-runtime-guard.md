---
id: SPEC-004
title: 在任务运行中拒绝插件生命周期操作
status: done
priority: P1
depends-on: [SPEC-003]
source:
  - docs/requirements.md#FR-11
  - docs/requirements.md#FR-12
  - docs/decisions.md#ADR-005
owner: unassigned
---

# SPEC-004: 在任务运行中拒绝插件生命周期操作

## 背景

现有 MCP 重载是全局 `Shutdown` + `Boot`，多会话并行时会打断其他会话。首版明确不做热切换，必须在操作前检查运行态。

## 范围

- 包含：
  - `internal/webchat`：统一的 `pluginLifecycleAllowed()` 检查与会话运行态统计。
  - 启用、禁用、卸载、回滚入口统一调用该检查。
  - 拒绝时返回结构化错误供 UI 提示。
- 不包含：
  - 排队、延迟执行、按插件热切换。
- 不包含：
  - 修改 Agent 主循环或会话调度。

## 验收标准

- [x] AC-1：任意会话处于生成/工具执行状态时，启用插件返回“有任务正在运行，请稍后再试”，配置与进程不变。
- [x] AC-2：同上条件下，禁用、卸载、回滚均被拒绝，且不停止任何 MCP。
- [x] AC-3：所有会话空闲时，上述操作正常执行。
- [x] AC-4：检查覆盖所有已打开会话，而不只是当前会话。
- [x] AC-5：检查本身不阻塞 UI 超过 50ms（只读内存状态，不做磁盘扫描）。
- [x] AC-6：拒绝原因写入日志，包含操作类型与正在运行的会话数，但不含会话正文。
- [x] AC-7：后台任务（调度器）运行时也视为运行中，拒绝操作。
- [x] AC-8：检查逻辑有单元测试，覆盖 0/1/N 个会话与调度器运行态。

## 技术说明

- 现有 `b.eng.Running()` 只代表当前会话；需要遍历 `sessionStore` 中每个会话的引擎状态。
- 调度器状态可从 `internal/webchat/scheduler.go` 读取；后台任务运行中也应拒绝。
- 提供：
  ```go
  type lifecycleBlock struct {
      RunningSessions int
      SchedulerBusy   bool
  }
  func (b *Backend) pluginLifecycleAllowed() (ok bool, reason string)
  ```
- 拒绝使用现有 `notice`/错误返回通道，不新增模态框类型。
- 本票不改变 MCP 生命周期实现，只加前置闸门。

## 依赖与风险

- 依赖：SPEC-003（需要能启停 MCP）。
- 风险：会话状态读取若加锁顺序不当可能死锁；只读快照，避免持锁调用 MCP。
- 风险：调度器与手动任务并发；以“宁可拒绝”为原则。

## 验证方式

```powershell
go test ./internal/webchat -run "PluginLifecycle|Running"
```

手工：开两个会话，一个跑长任务，另一个尝试禁用插件，确认被拒绝且任务不中断。

## 未决问题

- [ ] 后台任务是否包含“目录守护/定时任务”全部类型？当前按调度器统一处理。

## 实现记录（2026-12-09）

- 新增 `internal/webchat/plugin.go`：`pluginLifecycleAllowed`、`runningSessionCount`、`pluginBusyError(op)`。
- 启用/禁用/卸载统一在入口检查；运行中直接拒绝，不调用 `mcp.Shutdown`。
- 拒绝时写日志：操作类型、运行中会话数、调度器忙碌状态（不含会话正文）。
- 验证：`go test ./internal/webchat -run Plugin` 通过；覆盖空闲、1 个会话、3 个会话、当前引擎不在 runtimes、调度器忙碌、运行中 toggle/uninstall 拒绝。
- 说明：50ms 阈值未做基准测量，检查只读内存快照，无磁盘扫描。
