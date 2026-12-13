---
id: SPEC-034
title: 建立 browser 级 CDP 会话路由
status: draft
priority: P1
depends-on: [SPEC-033]
source:
  - docs/browser-core-requirements.md#FR-2.2
  - docs/browser-core-m2-plan.md#WP1-CDP-会话路由2d
  - docs/browser-core-decisions.md#ADR-004
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-034: 建立 browser 级 CDP 会话路由

## 背景

现状是每个 Page 一条 page 级 WebSocket（ADR-003 冻结的 `CDPConn`，无 `sessionId`、无 `Target.*`）。这条路径无法表达"一个浏览器、多个 target、多个子会话"，而 M2 的 Context 隔离与 OOPIF 都建立在 multi-target 之上。

仓库内唯一的 sessionId 路由在 `cmd/cdp_probe/session.go`，形态是 `flatten=false` + `Target.sendMessageToTarget`——**这是 M2 明确禁止的形态**，不可复制。

## 范围

- 包含：新建 `internal/browser/cdp/` 包
  - `conn.go`：browser 级连接，复用 `internal/browser/ws.go` 的 `wsConn`
  - `session.go`：`sessionId` → target 绑定、命令注入、事件分发
  - `target.go`：`Target.createBrowserContext` / `createTarget` / `attachToTarget` / `setAutoAttach` 封装
- 不包含：Context API 语义（SPEC-035）、frame tree 与 isolated world（SPEC-036）、任何 `internal/tools` 改动

## 验收标准

- [ ] AC-1：连接地址取自 `/json/version` 的 `webSocketDebuggerUrl`，一条 socket 同时服务多个 target
- [ ] AC-2：发往子会话的命令自动注入 `sessionId`；响应按 `id` 回填到发起方；事件按 `sessionId` 分发到对应 Session，浏览器级事件走默认通道
- [ ] AC-3：attach 幂等——并发重复 attach 同一 target 只产生一个 Session
- [ ] AC-4：`Target.detachedFromTarget` 后，该 Session 的全部 pending 调用以 `detached` 失败；句柄统一失效
- [ ] AC-5：事件队列有界（默认 1024），溢出丢最旧并计数告警，不阻塞 reader goroutine
- [ ] AC-6：socket 断开后所有 Session 立即失效，后续调用快速失败，不悬挂
- [ ] AC-7：`grep -r "sendMessageToTarget\|receivedMessageFromTarget" internal/browser` 无命中
- [ ] AC-8：结构化日志含 `session/target/page/frame` 字段（NFR-8）
- [ ] AC-9：`go test ./internal/browser/cdp/... -race -count=1` 全绿

## 技术说明

- 只依赖标准库 + 现有 `ws.go`，不引入第三方 CDP/WebSocket 库（需求文档 §7）。
- 假 socket 测试可用 `net.Pipe` 或 `httptest` 升级，断言点：注入字段、并发 attach、detach 失效、队列溢出计数、断连快速失败。
- 错误码复用 `internal/browser/core` 的 `detached` / `unsupported_capability`，不新增体系。
- 109 的 `Target.setAutoAttach` 是否支持 `filter` 参数未覆盖（SPEC-016 未测），**本票按不支持设计**，客户端按 `TargetInfo.type` 过滤；探测结果若不同，另开票简化。

## 依赖与风险

- 依赖：SPEC-033 的回归网先就位，M2 改动才有人兜底
- 风险：109 的 flatten 语义细节（attach 后事件是否先于响应到达）需在真实环境确认；假 socket 测试覆盖不到时序，需至少一条真实 Chromium 冒烟
- 风险：断连时 pending 调用的失败路径若写成阻塞等待，会把上层动作挂死——必须快速失败

## 验证方式

```powershell
go test ./internal/browser/cdp/... -race -count=1
go test ./internal/browser/cdp/... -run TestSession -count=20
```

附一条真实浏览器冒烟：连 109 → attach 一个 target → 执行 `Runtime.evaluate("1+1")` → detach，全程无 `sendMessageToTarget`。

## 未决问题

- [ ] 109 是否支持 `Target.setAutoAttach.filter`——影响：过滤方式（客户端 vs 服务端），不阻塞本票
