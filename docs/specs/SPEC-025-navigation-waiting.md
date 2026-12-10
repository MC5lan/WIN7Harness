---
id: SPEC-025
title: 支持导航与等待条件
status: ready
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

- [ ] AC-1：`commit` 在响应开始即返回，`domcontentloaded` 在 DCL 后返回，`load` 在 load 后返回，三者耗时递增大致符合 fixture 设计（`slow.html` 有 1500ms 延迟资源）
- [ ] AC-2：`networkidle` 在最后一个请求后 500ms 静默返回；对长轮询页面（fixture 每 2s 一次 XHR）不承诺返回，需返回超时并提示改用 load
- [ ] AC-3：`waitForURL("*\/home")` 在 `history.pushState` 后命中（不依赖整页导航）
- [ ] AC-4：`GoBack` 后 URL 与 `document.title` 回到上一页；`GoForward` 恢复
- [ ] AC-5：导航到 404/500 不报错（HTTP 状态可从结果取），但导航失败（`net::ERR_NAME_NOT_RESOLVED`）返回可读错误
- [ ] AC-6：`BrowserConfig.AllowedHosts` 之外的 URL 仍被白名单拦截（复用现有 `allowlist.go`，回归）
- [ ] AC-7：导航超时错误含实际等待时长与目标 URL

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

- [ ] `waitUntil` 是否允许数组（如 `["load","networkidle"]`）— 建议 M1 只支持单值
