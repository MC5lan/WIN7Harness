---
id: SPEC-024
title: 支持多 Page、页面事件与弹窗处理
status: done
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

- [x] AC-1：`Page.New` 打开的第二个页面独立可操作，两页并行点击 100 次不串事件（事件里带 `page_id` 断言）
- [x] AC-2：关闭 page 后再操作该 page 返回 `ErrDetached`（不是 panic、不是超时）
- [x] AC-3：`popup.html` 中 `window.open` 产生的新 page 自动出现在列表并以 `opener` 关系标记
- [x] AC-4：未注册 handler 时 `alert` 自动 dismiss，`Page` 不挂起，动作在 1s 内继续
- [x] AC-5：注册 handler 后 `confirm` 可 accept，页面能读到 `window.__confirmResult===true`
- [x] AC-6：`prompt` 填值后页面读到该值；不填值默认 dismiss 且页面得到 `null`
- [x] AC-7：console 与 pageerror 事件可被订阅并写入 Observer（`console.error` 记 `level=error`）
- [x] AC-8：`browser_tabs` 的 list/switch/close 三个动作回归通过（`internal/tools/browser_test.go`）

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

- [x] 默认 dialog 策略为 dismiss + 记录事件；`dialog_policy=error` 作为后续可选配置，不在本票实现

## 实现记录（2026-12-12）

### 连接方案（关闭 draft 的未决项）

- 采用 **page 级直连**：每个 core Page 一条独立 CDP WebSocket，不需要 sessionId 路由（ADR-004 的 browser 级方案留 M2）。
- 连接上限：Win7 上总连接不超过 4；双轨期 Manager 保留 1 条，core 侧最多纳管 3 个 page。
- popup 发现：每 250ms 轮询 `/json/list` 拿 target/WS，再用 `Target.getTargets` 补 `openerId`；新目标建连后加入 `Engine.Pages` 并向 opener 派发 `popup` 事件。

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/page/engine.go` | `Engine`/`Context`/目标发现/注册表；`AttachPage` 复用既有页面；关闭只断连不关用户标签（owned 才关 target） |
| `internal/browser/page/page.go` | `On` 事件订阅、1024 有界队列与 `dropped_events`、console/pageerror/load/DCL、dialog 处理、关闭后 Detached |
| `internal/browser/page/page_test.go` | dialog 默认 dismiss / handler accept / prompt 填值、console level、关闭后 Detached、键位与 URL 纯函数 |
| `internal/browser/core_adapter.go` | transport 适配旧 `CDPConn`、`Target.getTargets` opener、core Engine 生命周期挂到 Manager |

### 决策

- dialog 决策不塞进 `core.Page.On`（EventHandler 无返回值）；page 包提供 `OnDialog(func(DialogInfo) DialogDecision)` 扩展，默认 dismiss，180ms 超时回退 dismiss。
- 事件分两类：内部导航/网络状态在事件回调内直接归约；用户订阅走有界队列，满时只丢通知并计数。
- `alert/confirm` 默认 dismiss；`prompt` 默认 dismiss（页面得到 null）。`dialog_policy=error` 留作后续配置项（原未决项按建议关闭）。
- `Page.Close` 对 Manager 已有页面只断连；只有 `Context.NewPage` 创建的 target 才 `Target.closeTarget`，避免关掉用户标签。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/browser/page -count=1` | ok（含 TestDialogDefaultDismiss/TestDialogHandlerAcceptAndPrompt/TestConsoleEventLevel） |
| `go test ./internal/browser -run TestCoreE2EMultiPage -count=1 -v` | PASS（console.error、alert/confirm/prompt、popup+opener、关闭后 Detached、Ctrl+点击） |
| `go test ./internal/browser -run TestCoreE2EParallelPages -count=1 -v` | PASS（两页各 50 次并行点击，事件不串） |
| `go test ./internal/browser -run TestCoreE2ETabs -count=1 -v` | PASS（list/switch/close） |
| `go test -race ./internal/browser/page -count=1` | ok |

### 已知限制

- 每个 page 一条 ws 连接，Win7 x86 上连接数较多；若实测不稳，M2 切 browser 级 sessionId 路由。
- markClosed 后不再重新纳管同名 target（页面关闭即失效，符合 AC-2）。
## 修订（2026-12-12 复查）

- 落实连接上限：Engine 最多纳管 3 个 page（Manager 另有 1 条主连接，合计 ≤4）；active 与 Context 新建的 owned 页面不参与淘汰，其余按 LRU 只断 WS，**不关闭用户标签**；无可淘汰对象时返回 `unsupported_capability`。
- 事件回调与 dialog handler 增加 recover：单个订阅方 panic 不再拖垮进程；handler panic 等价于超时未决策，按 dismiss 处理。

## 补充（2026-12-15，M2 联调与审查）

- 为 `load` / `domcontentloaded` / `console` / `pageerror` 事件补充 `Data["frameId"]`；其中 Runtime 事件按 `Runtime.executionContextCreated` 的 `executionContextId → frameId` 映射定位实际 frame，缺失映射时回退发起 session 的 root frame。
- 旧 page 级直连的 3 页总上限保留给未声明共享 browser session 的传输；共享 browser session 的 ContextTransport 改为 Context owned 配额与非 Context 3 页 LRU 分开计数（详见 SPEC-035）。