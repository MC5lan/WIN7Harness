---
id: SPEC-052
title: 支持 Fetch 路由、Mock 与请求改写并集成只读守卫
status: done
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

- [x] AC-1：glob 匹配语义（`**` 跨 `/`、`*` 段内、method/resourceType 过滤）有表驱动单测；`compileURLPattern` 的既有 `waitForURL` 测试不退化。（`TestCompileRoutePattern`/`TestCompileRoutePatternInvalid`（`internal/browser/page/route_match_test.go`）；`TestRoutePausedMethodResourceTypeFilter`；回归 `TestURLPatterns`/`TestFailureArtifactsWaitForURL`/`TestWaitForURLRegex` 全通过）
- [x] AC-2：context 内多 page、新建 page、OOPIF session 的请求全部命中同一规则表；无规则时不调用 `Fetch.enable`，行为与 M3 完全一致。（`TestRouteFetchEnableDisableLifecycle`/`TestRouteFetchNewPageAutoAligns`/`TestRouteFetchOOPIFSessionEnable`/`TestRoutePausedResponseStageAndNoRulesPass`；真机证据 `TestM4RouteSmoke/context-fanout`）
- [x] AC-3：`block` 中断请求并使页面观察到失败；`fulfill` 返回自定义 status/headers/body 且延迟生效；`continue` 改写 URL/method/headers/postData 后服务端收到改写后请求；未匹配请求正常放行。（`TestRoutePausedFirstMatchWins`/`TestRoutePausedFulfillContentTypeInference`/`TestRoutePausedFulfillDelayTakesEffect`/`TestRoutePausedContinueRewriteParams`；真机证据 `TestM4RouteSmoke` 的 block/fulfill/rewrite/unmatched-passes 子测试）
- [x] AC-4：只读模式：fulfill/改写规则注册即返回 `read_only` 且不产生浏览器副作用；allow/block 规则可用；动态切只读时存量 fulfill/改写规则降级为 block 并写审计，恢复交互后不自动还原。（`TestRouteReadOnlyDenyAndAllowBlockRegister`/`TestRoutePausedDynamicReadOnlyDowngrade`；真机证据 `TestM4RouteSmoke/dynamic-readonly-downgrade`）
- [x] AC-5：规则超上限、非法 pattern 返回 `route_pattern_invalid` / `route_failed` 稳定错误码；慢事件（大量 `requestPaused`）不阻塞 reader goroutine。（`TestRouteLimitExceededReturnsRouteFailed`/`TestRouteInvalidRuleNoFanout`/`TestRouteQueueBoundedFailOpenDoesNotBlockReader`（队列容量 2 灌满 fail-open 且 reader 未阻塞））
- [x] AC-6：先写失败测试（假 transport）覆盖注册序、只读 deny、动态降级、`**` 语义，全部 `-race` 通过。（四阶段均 TDD：红阶段实际观察失败后再实现；`go test ./internal/browser/core ./internal/browser/page -race -count=1` 全绿）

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
go test ./internal/browser/page -run 'TestURLPatterns|TestFailureArtifactsWaitForURL' -count=1; go test ./internal/browser/core -run 'TestWaitForURLRegex' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

真实浏览器对 `api.html` 的 block/改写/Mock 冒烟（完整 E2E 归 SPEC-056）。

## 未决问题

- 无阻断问题。Mock body 大小上限沿响应体 1 MiB 口径，超限拒绝（**已落实**：`core.RouteBodyLimitBytes = 1<<20`，`RouteRule.Normalize` 对超过 1 MiB 的 fulfill body 返回 `route_pattern_invalid`，边界"恰好 1 MiB 合法"由 `TestRouteRuleNormalizeValid` 锁定）。

## 实现记录

- 日期：2026-12-20
- 状态：**done**（四阶段 TDD 交付：契约与匹配器 → 注册表与 Fetch 扇出 → requestPaused 分发 → 能力位与真机冒烟；每阶段先写失败测试实际观察红阶段后再实现）
- 代码改动（`.github/workflows/` 未动）：
  - `internal/browser/core/route.go`（新增）：`RouteAction` 四枚举（allow/block/fulfill/continue）、`FulfillOptions`（ResponseCode/Headers/Body/ContentType/Delay）、`RewriteOptions`（零值=不改该字段）、`RouteRule`（含 `Normalize`/`Validate`：pattern 空、action 非法、fulfill 缺参/body 空/超 1 MiB/状态码越界、allow/block 带 fulfill·rewrite、continue 带 fulfill 均返回 `route_pattern_invalid` 注册前 fail fast）、常量 `DefaultMaxRoutes=64`/`RouteBodyLimitBytes=1<<20`、可选 Context 扩展接口 `Router`（`AddRoute/ClearRoutes/Routes`，调用方对 `core.Context` 类型断言使用）。
  - `internal/browser/core/errors.go`：一次性加齐 `CodeRouteFailed`（`route_failed`）+ `NewRouteFailed`、`CodeRoutePatternInvalid`（`route_pattern_invalid`）+ `NewRoutePatternInvalid`（SPEC-049 附录 B，此后不再散加）。
  - `internal/browser/core/engine.go`：新增 `CapabilityRoute` 并入 `CapabilitiesM4`（chromium109 声明自动生效，webview2/auto 保持零能力 fail closed）。
  - `internal/browser/page/route_match.go`（新增）：`compileRoutePattern`——`**` 跨 `/`（`**/` 段边界允许零段）、`*` 段内 `[^/]*`、其余字面匹配（QuoteMeta 转义、按 rune 解码、大小写敏感）、空/纯空白 pattern 中文报错；不改 `urlmatch.go` 的 `waitForURL` 行为。
  - `internal/browser/page/route.go`（新增）：Context 级 `routeRegistry`（按注册序、每条缓存 matcher、容量 64 上限超限 `route_failed`）；`AddRoute`（closed 检查 → 能力门禁 `CapabilityRoute` fail closed → Normalize → glob 编译 → 只读判定（非 interactive 一律只读，沿用 `updateGuardLocked` 口径）fulfill/带内容 rewrite 返回 `read_only` 且零副作用并写 logf+redact 审计 → 入表 → 全 session 扇出 `Fetch.enable`{patterns, handleAuthRequests:false}）；`ClearRoutes`（排空消费循环后逐 session `Fetch.disable`，空表幂等）；`Routes()` 注册序副本；`requestPaused` 有界队列（容量 1024 包级变量可调小，满则逐出最旧同步 fail-open 放行并计数）、每 Context 一个消费 goroutine（首个规则注册启动、Clear/Close 排空退出）、按注册序首条命中、Method/ResourceType 大小写不敏感过滤、四种 action 执行（continue 空参/`failRequest{BlockedByClient}`/`fulfillRequest` base64+推断 Content-Type（UTF-8+json.Valid→application/json、UTF-8→text/plain; charset=utf-8、非 UTF-8→application/octet-stream）/改写缺省字段不传）、fulfill Delay（`select time.After/stop`，关停提前放行）、动态只读降级（registry 持久标记位，每规则一次性审计，恢复交互不还原）、CDP 失败 `NewRouteFailed` 计数+脱敏日志、`RouteStats{Rules,FailOpened,CallFailed,Downgraded}`。
  - `internal/browser/page/engine.go`：Context 增加 `routes` 字段；`NewPage` 设置页面归属并自动对齐 Fetch 拦截；`shutdown` 关停消费循环（排空放行，不留泄漏）。
  - `internal/browser/page/page.go`：Page 增加 `ownerCtx`（mutex 保护，仅 Context.NewPage 路径设置）；`handleEvent` 旧直连分支接入 `Fetch.requestPaused`。
  - `internal/browser/page/frame_events.go`：`handleFrameEvent` 顶部接入 `Fetch.requestPaused`；`startFrameSession` 在 HAR 先例旁对 OOPIF 新 session 补发 Fetch.enable。
  - `cmd/browsersite/main.go`：新增 `GET|POST /api/echo` 回显端点（method/url/X-* 头/body，CORS 全开 + OPTIONS 预检 204）——SPEC-056 api fixture 套件的最小种子。
  - `testdata/browsersite/oopif-child.html`：子页加载时请求自身 origin 的 `/api/echo` 并 postMessage 结果给父页（失败静默）；`testdata/browsersite/README.md` 端点清单同步。
  - `internal/browser/m4_route_e2e_windows_test.go`（新增）：`TestM4RouteSmoke` 真机冒烟（block/fulfill/改写/未匹配放行/context 扇出含第二 page 与跨域 iframe OOPIF/动态只读降级，`requireChromium109` 门控）与 `TestM4RouteFixturePair`（不依赖浏览器的 fixture 对服务器自检）。
  - 测试：`internal/browser/core/route_test.go`、`internal/browser/page/route_match_test.go`、`route_fetch_test.go`、`route_paused_test.go`、`cmd/browsersite/main_test.go`（/api/echo）。
- 验收标准证据：见上方 AC-1…AC-6 复选框括注（测试名 + 所在文件）。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `gofmt -l internal/browser cmd/browsersite` → 干净；`go vet ./internal/browser/... ./cmd/browsersite` → 无告警
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1` → **ok**（core 2.2s / page 17.5s，含全部路由单测与既有 waitForURL/HAR 回归）
  - `go test ./internal/tools -run TestBrowser -count=1` → **ok**；`go test ./cmd/browsersite -count=1` → **ok**
  - `go build ./...` → 通过；`GOARCH=386 go build ./...` → 通过
  - `go test ./internal/browser -run 'TestM4Route' -race -count=1` → `TestM4RouteFixturePair` **PASS**、`TestM4RouteSmoke` **SKIP**（本机无 Chromium 109 运行时，`dist/` 与 `third_party/chromium109` 仅有 LICENSE/README）；`W7H_REQUIRE_BROWSER=1` 复跑按门控设计 **FAIL** 并输出"先运行 scripts\fetch_chromium109.ps1"指引，CI 形态可防止"全绿全 skip"架空验收
- 设计注记（两项语义决策，后续票需遵循）：
  1. **matcher 对完整 URL 锚定匹配**：`compileRoutePattern` 对传入字符串（CDP `request.url`，含 query string）全串锚定；路径式 pattern（如 `/api/**`）不会命中 `https://host/api/x`，调用方应写 `**/api/**` 或完整 URL 形式。工具面（SPEC-055 `browser_network`）文档必须写明此约定，CDP `urlPattern` 原样传参同样受此影响。
  2. **每次成功注册重发全量 `Fetch.enable` patterns**：CDP `Fetch.enable` 的 patterns 是整组覆盖语义，仅 0→1 时启用会让第二条规则的服务端 pattern 永不生效，因此每次 AddRoute 都携带全量 patterns 重发（0↔1 边界语义保留：无规则零调用、Clear 后 disable、空表 Clear 幂等，均有测试锁定）。
- CI 影响：**无 workflow 改动**。理由：本票只新增测试面与 fixture 端点，不触碰构建/部署脚本；CI 现行 `go test ./... -count=1` 自动覆盖新单测；`TestM4RouteSmoke` 沿 `TestM4HARSmoke` 同口径门控（无运行时 skip、`W7H_REQUIRE_BROWSER=1` fail），是否纳入 `e2e-browser` 的 `-run` 清单与 `-race` 白名单由 `stage-ci` 统一收口（与 SPEC-051 同口径）。
- 未覆盖项：~~真机 `TestM4RouteSmoke` 因本机无 Chromium 109 运行时按门控 SKIP~~（2026-12-20 已下载运行时补跑并修复真机缺陷，见下方追加记录）；完整 M4 端到端回归（api fixture 套件、`Fetch`+`Network` 并存时序、慢事件真机压测）归 SPEC-056；Win7 真机归 release gate（SPEC-019）。

## 实现记录 · 追加：真机冒烟缺陷修复（2026-12-20，PR #3 CI 首跑）

- 背景：`TestM4RouteSmoke` 纳入 `e2e-browser`（阶段记录 `CI-20261220-01`）后，CI 首跑五子测试全部失败。本地下载 Chromium 109 运行时复现（`scripts/fetch_chromium109.ps1`），分级调试日志定位根因。
- **根因**：既有只读 Fetch guard（`page.start()` → `installGuard` → `core_session.go` → `cdp.go installFetchGuard`，SPEC-044 之前的全量拦截器）与路由管线在**同一 session** 上都注册了 `requestPaused` 处理：guard 收到事件即在 goroutine 里 `continueRequest` 放行（interactive 下 allow 一切），抢先消费暂停态，路由的 `failRequest`/`fulfillRequest`/改写全部收到 `CDP -32000 Invalid state for continueInterceptedRequest`。假 transport 测试未模拟 sessionConn 的 guard 链路，故单测全绿、真机必挂。
- **修复（单所有者仲裁）**：
  1. `cdp.go installFetchGuard` 新增可选 `deferToRoutes func() bool`（nil=旧行为零变化，冻结的 `CDPConn.InstallFetchGuard` 与 manager 两个旧调用点均传 nil）；处理器开头 guard 让位。
  2. `core_session.go sessionConn` 实现 `page.RouteClaimSetter`（新增可选接口，不动 `GuardInstaller`）：`SetRouteClaim` 存 live 闭包；`page/route.go fetchEnableConns` 扇出时对每个 conn 设置 `routeCount()>0`——路由活跃时 guard 让位，清零后自动恢复管辖。
  3. 路由消费循环的**未命中与 allow 路径接管 guard 同等语义**：`routeGuardAllows`（镜像 `DecideFetchAction`：Document 白名单、只读拦 PUT/DELETE/PATCH、POST 看 blockPost；纯函数表驱动 12 例），让位期间只读保护无空窗（SPEC-049 决策表 R3/R4/R5 运行时路径）。
  4. `ClearRoutes` 改为重发 guard 原始全量 `Fetch.enable{urlPattern:"*"}`（原 `Fetch.disable` 会让只读保护静默消失，guard 的 OnEvent 仍注册着）。
  5. 顺带修复两个真机才暴露的协议字段错误：`Fetch.fulfillRequest` 响应头参数名为 `responseHeaders`（`headers` 被浏览器忽略，Mock 头丢失）；`Fetch.continueRequest.postData` 为 binary 字段必须 base64（原文触发协议错误并使请求挂死）。
  6. `m4_route_e2e_windows_test.go` helpers 改传子测试 `t`，修复子测试内对父测试 Fatalf 的 panic 隐患。
- 测试：`route_paused_test.go` 新增 `routeGuardConn`（模拟完整 guard 链）与 `TestRouteGuardDefersToRoutesAndRestores`（guard 让位/恢复/只读接管）+ `TestRouteGuardAllows`；`route_fetch_test.go` ClearRoutes 断言同步。
- 真机验证（Windows 开发机 + Chromium 109.0.5414.0，`-race -count=1`）：`TestM4RouteSmoke` 六子测试全 PASS、`TestM4HARSmoke` PASS 不回归、`go test ./internal/browser -count=1` 全绿、`go build`/`GOARCH=386` 通过。
- 设计注记补充：路由与只读 guard 的共存按本记录"单所有者仲裁"实现；`installFetchGuard` 的签名扩展为可选参数且旧行为零变化，未突破 ADR-003 冻结口径（M4 判定逻辑仍在 page 层）。

## 实现记录 · 追加：合并审查修复（2026-12-20，上游 main 合并前）

- **问题**：`routeHandlePaused` 的 `action=continue` 且未带 rewrite 的纯放行路径直接 `routePass`，未像 `allow` 路径一样走 `routeGuardDispatch`；guard 让位期间只读模式下的 `PUT`/`DELETE`/`PATCH`/`blockPost` 与主文档白名单可被 continue 规则绕过。
- **修复**：纯放行 `continue` 改走 `routeGuardDispatch(ev)`，与未命中/`allow` 同口径执行 guard 语义；带 rewrite 的 continue 在只读模式仍由注册 deny 与动态降级为 block 兜底。
- **回归**：`TestRouteGuardDefersToRoutesAndRestores` 增加只读 + continue 规则断言（PUT 被 `failRequest`、GET 正常 `continueRequest`），`go test ./internal/browser/... ./cmd/browsersite -count=1` 全绿。

## 实现记录 · 追加：M4 收尾补强（2026-12-21，SPEC-056/057）

- **相对改写 URL**：`Fetch.continueRequest` 的 `url` 要求绝对 URL；`routeContinueRewrite` 新增 `resolveRewriteURL`，将相对 `Rewrite.URL` 按原请求 URL 解析为绝对 URL（绝对 URL 原样下发）；`TestRoutePausedContinueRewriteParams` 断言 `/p` 解析为 `https://t.test/p`，`browser_network` schema 说明同步。
- **附加页归属**：`Manager.CorePage`/`AttachPage` 的非 owned 附加页纳入引擎隐式 Context（`attachedCtx`），路由规则对活动页生效（`TestAttachPageOwnerContextFanout`）。
- **回归**：`go test ./internal/browser/core ./internal/browser/page -count=1` 与 `go test ./internal/browser -run 'TestM4' -count=20`（无运行时 skip）通过。
