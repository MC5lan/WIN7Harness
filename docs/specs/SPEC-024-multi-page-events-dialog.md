---
id: SPEC-024
title: 支持多 Page、页面事件与弹窗处理
status: draft
priority: P1
depends-on: [SPEC-023]
source:
  - docs/browser-core-requirements.md#FR-1.13
  - docs/browser-core-requirements.md#FR-1.14
  - docs/browser-core-requirements.md#FR-1.15
owner: unassigned
---

# SPEC-024: 支持多 Page、页面事件与弹窗处理

## 背景

现有 `Manager` 只有一个 `*CDPConn` 与 `Tabs()`，事件只用于等待页面稳定，弹窗（alert/confirm/prompt）没有处理策略，遇到 `confirm` 会挂住。多标签并行是 M1 验收项。

## 范围

- 包含：
  - `internal/browser/page/manager.go`：Page 创建/关闭/列出、active page 切换、每 page 独立 `cdp.Session`
  - `internal/browser/page/events.go`：订阅 `Page.loadEventFired`、`DOMContentLoaded`、`Runtime.consoleAPICalled`、`Runtime.exceptionThrown`、`Target.attachedToTarget`（popup）
  - `internal/browser/page/dialog.go`：alert 默认 dismiss；confirm 默认 dismiss；prompt 可配置填值；支持注册 handler 覆盖默认策略
  - `browser_tabs` 行为保持（list/switch/close）
- 不包含：多 browser context 隔离（M2）、跨域 iframe/OOPIF（M2）

## 验收标准

- [ ] AC-1：`Page.New` 打开的第二个页面独立可操作，两页并行点击 100 次不串事件（事件里带 `page_id` 断言）
- [ ] AC-2：关闭 page 后再操作该 page 返回 `ErrDetached`（不是 panic、不是超时）
- [ ] AC-3：`popup.html` 中 `window.open` 产生的新 page 自动出现在列表并以 `opener` 关系标记
- [ ] AC-4：未注册 handler 时 `alert` 自动 dismiss，`Page` 不挂起，动作在 1s 内继续
- [ ] AC-5：注册 handler 后 `confirm` 可 accept，页面能读到 `window.__confirmResult===true`
- [ ] AC-6：`prompt` 填值后页面读到该值；不填值默认 dismiss 且页面得到 `null`
- [ ] AC-7：console 与 pageerror 事件可被订阅并写入 Observer（`console.error` 记 `level=error`）
- [ ] AC-8：`browser_tabs` 的 list/switch/close 三个动作回归通过（`internal/tools/browser_test.go`）

## 技术说明

- session 路由：本票依赖 SPEC-020 的 `Page` 接口，但真实传输仍可用 page 级直连（每 page 一个 `CDPConn`）作为最简实现；M2 再换成 browser 级 + sessionId（ADR-004）。**如果采用每 page 一直连，需要在票内记录连接数上限（Win7 上 ≤4）。**
- dialog 必须在 `Page.javascriptDialogOpening` 到达后 200ms 内响应，否则 Chromium 可能自动关闭。
- 事件投递使用有界队列（容量 1024），满时丢弃并计数 `dropped_events`，不要阻塞读循环。

## 依赖与风险

- 依赖：SPEC-023（动作已在 page 上跑通）
- 风险：每 page 一条 ws 连接在 Win7 x86 上消耗明显；如实测不稳，本票改用 browser 级连接 + flatten（提前引入 ADR-004）
- 风险：`Target.attachedToTarget` 在未 flatten 时不带 `sessionId`，popup 纳管可能拿不到独立 session

## 验证方式

```powershell
go test ./internal/browser/page -run TestMultiPage -count=1
go test ./internal/browser/page -run TestDialog -count=1
go test ./internal/tools -run TestBrowserTabs -count=1
```

## 未决问题

- [ ] 默认 dialog 策略是否可配置为"报错"（更安全）而非"dismiss"（更顺畅）— 建议默认 dismiss + 记日志，配置项 `dialog_policy=error` 可选
