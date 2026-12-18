---
id: SPEC-052
title: 支持 Fetch 路由、Mock 与请求改写并集成只读守卫
status: draft
priority: P1
depends-on: [SPEC-049, SPEC-050]
source:
  - docs/browser-core-requirements.md#FR-4.2
  - docs/browser-core-requirements.md
  - docs/browser-playwright-core-construction.md#M4-06
  - docs/browser-playwright-core-construction.md#M4-07
  - docs/browser-playwright-core-construction.md#M4-08
  - docs/browser-core-m4-plan.md
owner: unassigned
---

# SPEC-052: 支持 Fetch 路由、Mock 与请求改写并集成只读守卫

## 背景

模型 Agent 与 CI 场景需要在不改目标站点的前提下 Mock 接口、改写请求与断网复现（需求 §2）。只读模式与 `Fetch.fulfill` 的共存是 index §2.6 点名的挂起条件，访谈 ① 已定口径：只读下仅 allow/block 被动拦截可用，fulfill/Mock/改写一律 deny。本票交付路由核心并接入既有 guard。

## 范围

- 包含：
  - 新建 `internal/browser/page/route.go` 与 `internal/browser/core/route.go`；在 `page/urlmatch.go` 旁新增 `compileRoutePattern`（`**` 跨 `/`、`*` 段内通配），不改 `compileURLPattern` 的 `waitForURL` 行为。
  - 规则模型：`{pattern(glob), method?, resourceType?, action: allow/block/fulfill/continue, fulfill?, rewrite?}`；可选 method/resourceType 过滤；按注册序匹配、首条命中生效；规则上限默认 64，超出结构化错误。
  - context 级作用域：规则挂 BrowserContext，对全部现有 session（root + OOPIF）`Fetch.enable`；`Target.attachedToTarget` 新增 session 时自动补发（挂接 SPEC-036 auto-attach 钩子）；新建 page 自动生效；无规则时禁用 `Fetch` 域，不留空转拦截。
  - Mock：`Fetch.fulfillRequest{responseCode, headers, body}`，支持延迟（fulfill 前定时）；content-type 由调用方给出或按 body 推断。
  - 改写：`Fetch.continueRequest{url, method, headers, postData}`，缺省字段表示不改。
  - 只读守卫：action=fulfill/改写的规则注册即返回 `read_only`（fail fast）；运行中动态切只读（`SetGuardPolicy` 先例）时已注册的 fulfill/改写规则降级为 block 并写审计，恢复交互模式不自动恢复原规则。
- 不包含：
  - `browser_network` 工具（SPEC-055）。
  - 规则持久化（配置文件/场景 YAML，归 M7）。
  - HTTP Auth 应答（SPEC-053，复用本票的 Fetch 事件分支）。
  - WebView2（`unsupported_capability`）。

## 验收标准

- [ ] AC-1：glob 匹配语义（`**` 跨 `/`、`*` 段内、method/resourceType 过滤）有表驱动单测；`compileURLPattern` 的既有 `waitForURL` 测试不退化。
- [ ] AC-2：context 内多 page、新建 page、OOPIF session 的请求全部命中同一规则表；无规则时不调用 `Fetch.enable`，行为与 M3 完全一致。
- [ ] AC-3：`block` 中断请求并使页面观察到失败；`fulfill` 返回自定义 status/headers/body 且延迟生效；`continue` 改写 URL/method/headers/postData 后服务端收到改写后请求；未匹配请求正常放行。
- [ ] AC-4：只读模式：fulfill/改写规则注册即返回 `read_only` 且不产生浏览器副作用；allow/block 规则可用；动态切只读时存量 fulfill/改写规则降级为 block 并写审计，恢复交互后不自动还原。
- [ ] AC-5：规则超上限、非法 pattern 返回 `route_pattern_invalid` / `route_failed` 稳定错误码；慢事件（大量 `requestPaused`）不阻塞 reader goroutine。
- [ ] AC-6：先写失败测试（假 transport）覆盖注册序、只读 deny、动态降级、`**` 语义，全部 `-race` 通过。

## 技术说明

- `Fetch.enable` 的 `patterns` 形态按 SPEC-049 结论实现：支持则服务端过滤，不支持则客户端过滤并在文档写明。
- 事件队列有界，沿用 SPEC-044 慢消费者隔离。
- guard 装配接入 `core_adapter.go` 既有 `updateGuardLocked`/`SetGuardPolicy` 路径，不建第二套 guard（m4-plan §1.3）。

## 依赖与风险

- 依赖：SPEC-049（矩阵结论 + 只读决策表 + 错误码）、SPEC-050（脱敏：改写内容与日志）、SPEC-034/036（已 done：session 路由与 auto-attach 钩子）。
- 风险：`Fetch` 与 `Network` 采集并存时序（SPEC-051 约定无规则不启用 Fetch；集成用例归 SPEC-056）。
- 风险：动态 OOPIF session 晚于规则注册出现——必须经 auto-attach 钩子补发并回归。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestRoute|TestFetch' -race -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go test ./internal/browser/page -run 'TestWaitForURL' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

真实浏览器对 `api.html` 的 block/改写/Mock 冒烟（完整 E2E 归 SPEC-056）。

## 未决问题

- 无阻断问题。Mock body 大小上限沿响应体 1 MiB 口径，超限拒绝（实现时如需调整先回 SPEC-049 错误码清单）。
