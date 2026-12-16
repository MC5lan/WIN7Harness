---
id: SPEC-033
title: 交付 30 个 fixture 与旧工具回归网，作为 M2 开工资格
status: done
priority: P1
depends-on: [SPEC-021, SPEC-022, SPEC-023, SPEC-024, SPEC-025, SPEC-026, SPEC-027]
source:
  - docs/specs/SPEC-028-fixture-suite-perf-baseline.md#拆分决议
  - docs/browser-core-requirements.md#FR-1.20
  - docs/browser-core-requirements.md#NFR-5
  - docs/browser-core-m2-plan.md#0-访谈确认记录
owner: unassigned
---

# SPEC-033: 交付 30 个 fixture 与旧工具回归网，作为 M2 开工资格

## 背景

M2 要改 CDP 传输层（page 级直连 → browser 级 sessionId 路由）与 frame 定位路径。改动前如果没有一张能报警的回归网，旧 7 个工具退化与选择器行为漂移都不会被发现。

SPEC-028 已被拆分为两部分（2026-12-13 决议）：本票只交付 **AC-1（30 fixture）与 AC-4（7 工具回归）**；AC-2（flake）与 AC-3（P95）在 M2 传输层定稿后重测，不在本票范围。

## 范围

- 包含：
  - `internal/browser/page/fixtures_test.go`：30 个场景表驱动，清单按 `docs/browser-core-implementation-path.md` §4 WP5 的 30 行
  - 7 个旧工具的回归用例（`browser_open/observe/act/tabs/close/export_table/downloads` 各至少 1 条）
  - 无 Chromium 时的整包 `t.Skip` 与原因输出
  - M2 开工基线复核结论（`docs/browser-core-m2-plan.md` §2.1 的 12 条）
- 不包含：
  - SPEC-028 AC-2（flake 统计）、AC-3（P95 基线）——留待传输层定稿后重测
  - 新增产品能力、任何 `internal/browser` 生产代码改动

## 验收标准

- [x] AC-1：`go test ./internal/browser/page -run TestFixtures -count=1` 30/30 通过；缺 Chromium 时整包 `t.Skip` 并打印原因，不得 fail
- [x] AC-2：`go test ./internal/tools -run TestBrowser -count=1` 全绿，7 个工具各至少 1 条回归
- [x] AC-3：CI 的 `e2e-browser` job 对"关键用例 0 通过 / 整包 skip"判红，skip 不被计为通过
- [x] AC-4：基线复核结论落盘（12 条：目录枚举、`internal/browser` 无 `flatten`/`sessionId`、fixture 现状等），每条附命令与输出摘要
- [x] AC-5：`go build ./...` 与 `GOARCH=386 go build ./...` 通过
- [x] AC-6：本票不含任何性能或 flake 数字；若出现此类断言，视为范围蔓延

## 技术说明

- 场景表结构：`{name, page, setup, action, expect, timeout}`，每个场景自建 page 并在结束后关闭，避免相互污染。
- 跨域场景需 `cmd/browsersite` 双监听（`-addr 127.0.0.1:18080 -alt 127.0.0.1:18081`），否则 OOPIF 不成立。
- 场景 28（多 page 并行）与 29（open shadow 点击）依赖 SPEC-024/021 的既有实现，不新增能力。
- 建议复用既有的 `TestMain` 探测模式（Chromium 缺失 → `t.Skip` 带原因），与 SPEC-028 原设计一致。

## 依赖与风险

- 依赖：SPEC-021…027 全部完成（已满足）；`cmd/browsersite` 可用
- 风险：30 个场景串行执行，总耗时会拉长 CI；必要时按场景分组，但不得并行化（避免相互污染与资源争抢）
- 风险：跨域场景在小内存机器上不稳定 → 保持串行 + 显式超时

## 验证方式

```powershell
go test ./internal/browser/page -run TestFixtures -count=1 -v
go test ./internal/tools -run TestBrowser -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-13
- 代码变更：
  - 新增 `internal/browser/page/fixtures_test.go`：`package page_test`，30 个场景表驱动；每场景自建 `Context`/`Page` 并在结束后关闭；串行执行，不并行化；无 Chromium 时 `t.Skipf` 打印原因（`W7H_REQUIRE_BROWSER=1` 时改为 fail）。
  - 复核修复（2026-12-13）：场景串行复用同一 Engine，而 Engine 同时最多纳管 3 条 page 连接、关闭后的连接由 250ms 的 discovery 循环异步回收；场景 28 需要两页并行，会在回收滞后时随机报 `attach_page unsupported_capability`（本机复现：3 次独立单跑失败 1 次、`-count=5` 失败）。在测试侧新增 `waitFixturePageReaped`，每个场景结束后等本场景 page 从 Engine 注册表消失再进入下一场景；未改任何生产代码。
  - 复核补强（2026-12-13）：场景 18 原来只断言 `__animationDone`，而该标志由 `animationend` 无条件置位，点击发生在动画中途也会通过。`animated.html` 增加 click/animationend 时间戳，断言 `__moverClicks=1` 且 `__moverClickAt >= __animationEndedAt`，能真正捕获“未等待动画稳定”的退化。
  - 新增 `internal/tools/browser_regression_test.go`：`TestBrowserToolsRegression` 用 7 个 `t.Run` 覆盖 `browser_open/observe/act/tabs/export_table/downloads/close`，复用 `browser.Default()` 与本地 fixture 站。
  - 修改 `.github/workflows/ci.yml` 的 `e2e-browser` job：测试范围加入 `./internal/tools` 与 `-run ...TestFixtures|TestBrowser`，`$required` 加入 `TestFixtures`、`TestBrowserToolsRegression`；保留零 skip 与关键用例必须 pass 的既有门禁。
- 验证命令与结果：
  - `go test ./internal/browser/page -run TestFixtures -count=1 -v`：30/30 子测试通过（16.6s）。
  - `go test ./internal/browser/page -run TestFixtures -count=5 -timeout 25m`：同一进程连续 5 轮 30/30 全绿；随后连续 3 次独立 `-count=1` 均通过；补强场景 18 后再跑 `-count=5` 全绿（79.1s）、`-count=3` 全绿（47.9s）。
  - `go test ./internal/tools -run TestBrowser -count=1`：全绿，7 个工具子用例均通过（2.3s）。
  - `go test ./internal/browser/... ./internal/tools -count=1 -run '<ci.yml 同款正则>'`：全部包 ok。
  - 按 workflow 同款 JSON 事件解析本地复核：`skip=0`，`TestFixtures` 与 `TestBrowserToolsRegression` 均出现 pass 事件。
  - `go build ./...`：通过；`$env:GOARCH="386"; go build ./...`：通过。
  - `.github/workflows/ci.yml` 通过 YAML 解析；本机无 `actionlint`，未在 GitHub 上实际运行。
- 范围说明：30 行清单来自 `docs/browser-core-implementation-path.md` §4 WP5，其中不含跨域 frame/OOPIF 场景；跨域 frame 能力归 SPEC-036，本票不新增 `cmd/browsersite` 双监听断言。
- CI 变更：未在 GitHub 验证，标注为“本地校验通过”。

## 未决问题

- [x] 基线复核结论写在本票"附录"还是 `browser-core-m2-plan.md` §2 的更新版——决定：写入本票附录，避免改动仍处于“计划”状态的 `browser-core-m2-plan.md` 权威结论。

## 附录：M2 开工基线复核（2026-12-13）

| # | 结论 | 命令 | 输出摘要 |
| ---: | --- | --- | --- |
| 1 | `internal/browser/cdp/` 不存在，M2 需从零新建 | `Test-Path internal/browser/cdp`；`Get-ChildItem internal/browser -Directory -Name` | `False`；目录只有 `chromium`、`core`、`locator`、`page` |
| 2 | `internal/browser` 生产代码无 `flatten`/`sessionId`/`sendMessageToTarget` | `Get-ChildItem internal/browser -Recurse -Filter *.go`（排除 `*_test.go`）后 `Select-String -Pattern 'flatten|sessionId|sendMessageToTarget'` | 无命中 |
| 3 | `CDPConn` 为单 target 直连，无 sessionId 字段 | `Select-String internal/browser/cdp.go -Pattern '^type CDPConn struct' -Context 0,16` | 字段仅 `ws`、`nextID`、`pending`、事件订阅/通道、`done`、`closed`；`DialCDP` 只连接单个 WebSocket |
| 4 | `wsConn` / `dialWS` 可复用，M2 不引第三方 WebSocket 库 | `Select-String internal/browser/ws.go -Pattern 'type wsConn|func dialWS'` | `ws.go:28`、`ws.go:36` |
| 5 | 每个 core Page 一条独立 page 级 WebSocket | `Select-String internal/browser/core_adapter.go -Pattern 'DialCDP'`；`docs/specs/SPEC-024-multi-page-events-dialog.md:68` | `core_adapter.go:98` 在 `managerTransport.Dial` 内逐页建连；SPEC-024 记录“每个 core Page 一条独立 CDP WebSocket” |
| 6 | 唯一 sessionId 路由在探测器，且形态是 M2 禁用的 `flatten=false` + `sendMessageToTarget` | `Select-String cmd/cdp_probe/session.go -Pattern 'flatten|sendMessageToTarget'` | `session.go:16-17`、`:228`（`"flatten": false`）、`:298`（`Target.sendMessageToTarget`） |
| 7 | 能力矩阵由生成器产出，改文案必须改生成器 | `Select-String cmd/cdp_probe/matrix.go -Pattern 'cdp-capability-matrix|WriteFileAtomic'` | `matrix.go:188` 生成 `cdp-capability-matrix`，`:199/:202` 原子写 JSON/Markdown |
| 8 | `page` 包无 `frame.go` / `events.go` / `manager.go` | `Test-Path internal/browser/page/{frame,events,manager}.go` | 三个文件均 `absent` |
| 9 | fixture 已有 `oopif.html` / `oopif-child.html` / `shadow.html`（含 open + closed root），并由 `-alt` 提供跨域源 | `Get-ChildItem testdata/browsersite/{oopif,oopif-child,shadow}.html`；`Select-String cmd/browsersite/main.go -Pattern 'alt'` | 三个页面存在；`main.go:56` 定义 `-alt`，`:8` 给出 `-addr 127.0.0.1:18080 -alt 127.0.0.1:18081` 用法 |
| 10 | 无任何 cookie/localStorage 读写 fixture，M2 需新增 `context.html` | `Get-ChildItem testdata/browsersite -Filter *.html` 后 `Select-String -Pattern 'cookie|localStorage'` | 无命中 |
| 11 | open shadow 的 testid 定位已有 E2E | `Select-String internal/browser/core_e2e_windows_test.go -Pattern 'shadow-open-btn|ShadowScopeLocator'` | `:243`、`:1222`、`:1239` 覆盖 open root 与作用域限定定位 |
| 12 | 30 fixture 套件在开工前不存在，由本票新增 | `git ls-files internal/browser/page/fixtures_test.go` | 空（本票新增，尚未提交） |
