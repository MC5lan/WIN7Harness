---
id: SPEC-025
title: 支持导航与等待条件
status: done
priority: P1
depends-on: [SPEC-020, SPEC-024]
source:
  - docs/browser-core-requirements.md#FR-1.16
owner: unassigned
---

# SPEC-025: 支持导航与等待条件

## 背景

现有导航只有 `Navigate` + `waitPageStable`（启发式等待），没有 `waitUntil` 语义、没有 `waitForURL`、没有历史前进后退。M1 验收要求四档等待可区分。

## 范围

- 包含：
  - `internal/browser/page/nav.go`：`Goto(url, waitUntil)`，支持 `commit`、`domcontentloaded`、`load`、`networkidle`
  - `Reload`、`GoBack`/`GoForward`（`Page.getNavigationHistory` + `navigateToHistoryEntry`）
  - `WaitForURL(pattern)`：支持 glob（`*`）与正则（`/^https:\/\/.*\/home$/`）
  - 导航超时使用 `NavigationTimeout`（SPEC-020），超时返回 `ErrTimeout{Op:"goto"}`
- 不包含：`waitUntil=networkidle` 下的请求去抖调参（M4 网络层再做精细控制，本票用 500ms 静默窗口）

## 验收标准

- [x] AC-1：`commit` 在响应开始即返回，`domcontentloaded` 在 DCL 后返回，`load` 在 load 后返回，三者耗时递增大致符合 fixture 设计（`slow.html` 有 1500ms 延迟资源）
- [x] AC-2：`networkidle` 在最后一个请求后 500ms 静默返回；对长轮询页面（fixture 每 2s 一次 XHR）不承诺返回，需返回超时并提示改用 load
- [x] AC-3：`waitForURL("*\/home")` 在 `history.pushState` 后命中（不依赖整页导航）
- [x] AC-4：`GoBack` 后 URL 与 `document.title` 回到上一页；`GoForward` 恢复
- [x] AC-5：导航到 404/500 不报错（HTTP 状态可从结果取），但导航失败（`net::ERR_NAME_NOT_RESOLVED`）返回可读错误
- [x] AC-6：`BrowserConfig.AllowedHosts` 之外的 URL 仍被白名单拦截（复用现有 `allowlist.go`，回归）
- [x] AC-7：导航超时错误含实际等待时长与目标 URL

## 技术说明

- `waitUntil` 实现基于 `Page.lifecycleEvent`（需 `Page.setLifecycleEventsEnabled(true)`），`networkidle` 用 `Network.requestWillBeSent`/`loadingFinished` 计数 + 500ms 静默窗口。
- `commit` 用 `Page.frameNavigated` 或 `Network.responseReceived` 首帧，选一并在票内记录。
- 历史导航前必须 `Page.enable`；`navigateToHistoryEntry` 后仍需按 `waitUntil` 等待。

## 依赖与风险

- 依赖：SPEC-020（超时配置）、SPEC-024（page 与事件基础设施）
- 风险：`networkidle` 在 SPA 上极易超时，可能被误当成缺陷；文档需明确"SPA 优先 load + 显式 waitForSelector"
- 风险：109 的 `Page.lifecycleEvent` 是否默认开启需实测（SPEC-016 矩阵）

## 验证方式

```powershell
go test ./internal/browser/page -run TestNavigation -count=1
go test ./internal/browser/page -run TestHistory -count=1
```

## 未决问题

- [x] `waitUntil` M1 只支持单值；组合等待用较晚档位 + 显式 waitForSelector

## 实现记录（2026-12-12）

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/page/page.go` | `Goto` 四档 `waitUntil`、`Reload`、`GoBack/GoForward`、`WaitForURL`、HTTP 状态记录、导航超时 |
| `internal/browser/page/urlmatch.go` | glob（`*`）、`/regex/`、子串；非法正则显式报错，不静默降级 |
| `internal/browser/page/page.go` | `Network.requestWillBeSent/loadingFinished/loadingFailed` 计数 + 500ms 静默窗口实现 networkidle |
| `internal/browser/core_adapter.go` | `managerTransport.CheckURL` 复用白名单；Goto 前/后与事件回调统一校验 |
| `testdata/browsersite/longpoll.html` | 每 300ms XHR，验证 networkidle 永久不满足 |

### 决策

- `commit` = `Page.navigate` 返回（响应开始）；DCL/load 用 `document.readyState` 轮询，避免生命周期事件先到导致永久等待。
- `waitUntil` 只接受单值（关闭原未决项）；需要组合等待时按"较晚的档位 + 显式 waitForSelector"处理。
- networkidle 超时 hint 明确提示长轮询页面改用 `load`。
- 404/500 视为正常响应（记录 `LastHTTPStatus`）；`Page.navigate.errorText` 与 CDP 错误才映射 `navigation_failed`。
- 白名单在 transport 层实现（动态读取 Manager 当前配置），核心包不 import 父包。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/browser/page -run 'TestURLPatterns|TestReadyAtLeast' -count=1` | ok |
| `go test ./internal/browser -run TestCoreE2ENavigation -count=1 -v` | PASS（commit/DCL/load 耗时递增、networkidle 超时提示、pushState waitForURL、历史前进后退、404 状态、DNS 失败、白名单） |
| `go test ./internal/browser -run TestCoreE2ETabs -count=1` | PASS（历史/标签页共存） |

### 已知限制

- networkidle 在 SPA/长轮询页面容易超时，文档建议优先 `load` + 显式等待。
- 跨域 iframe 的导航事件归属留 M2；当前只处理主 frame。
## 修订（2026-12-12 复查）

- 无更早/更晚历史记录改为 `navigation_failed`（原先误用 `not_visible`）。
- `browser_act` 的 `back`/`forward` 改走 `Page.GoBack`/`GoForward`（`getNavigationHistory` + `navigateToHistoryEntry` + waitUntil），不再用 `history.back()` + 固定 500ms sleep。
- E2E 的 commit/dcl/load 墙钟顺序断言改成状态断言；确定性顺序由 `internal/browser/page` 的协议测试覆盖（共享 runner 上 load 可能快于 dcl）。