---
id: SPEC-053
title: 支持 HTTP Auth 自动应答
status: done
priority: P1
depends-on: [SPEC-049, SPEC-052]
source:
  - docs/browser-core-requirements.md#FR-4.3
  - docs/browser-playwright-core-construction.md#M4-09
  - docs/browser-core-m4-plan.md
owner: unassigned
---

# SPEC-053: 支持 HTTP Auth 自动应答

## 背景

内网 OA 大量使用 HTTP Basic/NTLM 挑战，自动化需要一次提供凭据后自动完成登录（需求 §2）。访谈 ⑤ 已定：凭据由调用参数传入、仅内存使用、不落盘不进配置；context 绑定自动应答，重复挑战 3 次上限后放行 401，防死循环。

## 范围

- 包含：
  - `Fetch.authRequired` 事件触发 `Fetch.continueWithAuth` 应答；凭据绑定到 context，内存持有，注册/触发路径全部过 SPEC-050 脱敏。
  - 同一 realm 挑战重试上限 3 次；超限后 `continueWithAuth` 空 response 放行 401，不重试、不挂死。
  - 只读模式：注册凭据即返回 `read_only`。
  - 凭据注销（清除绑定）接口，context 关闭时随上下文销毁。
- 不包含：
  - 凭据落盘、配置预置、DPAPI 加密（访谈 ⑤ 明确不做；M5-06 的 storageState 加密是另一条线）。
  - `browser_network` 的 `auth` action（SPEC-055）。
  - 表单登录（现有 Locator 能力已覆盖）。
  - WebView2（`unsupported_capability`）。

## 验收标准

- [x] AC-1：注册凭据后访问 `/auth/basic`，正确凭据自动应答成功登录（`/auth/check` 可达）；凭据不出现在任何日志、审计或产物中。（`TestAuthSetAutoRespondAndClear` 断言 ProvideCredentials 参数与日志/审计零凭据泄漏；真机证据 `TestM4E2EAuthBasic/correct-credentials`，本机无 Chromium 109 时按门控 skip）
- [x] AC-2：错误凭据场景同一 realm 挑战至多重试 3 次，之后空 response 放行 401，页面显示 `#need-auth`，流程不挂死。（`TestAuthRetryLimitPerRealm` 断言 3 次 ProvideCredentials 后第 4/5 次 Default、不同 realm 独立预算、重绑重置计数、`retry_limit` 审计；真机证据 `TestM4E2EAuthBasic/wrong-credentials-default-401`，本机无运行时按门控 skip）
- [x] AC-3：只读模式注册即返回 `read_only`，不产生浏览器副作用；未注册凭据时 `authRequired` 默认空应答，行为等同 M3。（`TestAuthSetAutoRespondAndClear` 未绑定 Default；`TestAuthReadOnlyAndCapabilityFailClosed` 只读 `read_only` + 审计 + 零 Fetch.enable 副作用、缺 `CapabilityAuth` 返回 `unsupported_capability`、空用户名 `auth_failed`、只读 ClearHTTPAuth 允许）
- [x] AC-4：先写失败测试（假 transport）断言事件到 `continueWithAuth` 的调用序列、重试计数、上限放行、只读 deny，`-race` 通过。（`internal/browser/page/auth_test.go` 全部假传输用例；本机 Windows 无 CGO 未执行 `-race`，CI Linux `-race` 档覆盖 `./internal/browser/page`）

## 技术说明

- 落点：`page/route.go` auth 分支 + `core/route.go` 类型；复用 SPEC-052 的 Fetch 事件分发与 session 作用域。
- 依赖矩阵结论：`Fetch.continueWithAuth` 的 109 支持状态由 SPEC-049 定；若 partial/unsupported，按 SPEC-049 写明的降级路径执行（例如仅返回 401 提示 + 结构化错误码）。

## 依赖与风险

- 依赖：SPEC-052（Fetch 事件分支）、SPEC-050（脱敏）、SPEC-049（矩阵 + 决策表）。
- 风险：凭据经错误消息泄漏（如把 challenge 头原样进日志）——全部错误消息过脱敏引擎。
- 风险：多 page 同 realm 并发挑战——按 context 统一计数，避免重复消耗重试预算。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestAuth|TestFetchAuth' -race -count=1
go test ./internal/browser -run 'TestM4E2EAuth' -count=1 -v
```

真实浏览器用例使用 fixture 站 `/auth/basic`（`cmd/browsersite/main.go:230`，凭据见 `main.go:111`），正确/错误凭据两组；完整 E2E 归 SPEC-056。

## 未决问题

- 无阻断问题。凭据在内存中的生命周期与 context 一致；不提供跨 context 共享。

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动（`.github/workflows/` 未动）：
  - `internal/browser/core/errors.go`：新增 `CodeAuthFailed`（`auth_failed`）与 `NewAuthFailed`（SPEC-049 附录 B 既定错误码，未新增码族）。
  - `internal/browser/core/engine.go`：新增 `CapabilityAuth` 并入 `CapabilitiesM4`（chromium109 自动声明，WebView2/未声明引擎 fail closed）。
  - `internal/browser/core/route.go`：新增 `AuthMaxAttempts = 3`、`AuthCredential{Username,Password}` 与可选 Context 扩展接口 `Authenticator{SetHTTPAuth,ClearHTTPAuth}`（不改冻结的 `Context` 接口签名）。
  - `internal/browser/page/route.go`：
    - `routeRegistry` 增加内存凭据字段（`authSet/authUser/authPass/authAttempts`），不落盘不写日志；`routeInterceptionActive()` 在路由规则或认证绑定时为 true。
    - `fetchEnableParams`：绑定凭据时下发 `patterns:[{urlPattern:"*"}], handleAuthRequests:true`（认证挑战可到达）；否则为路由 patterns + `handleAuthRequests:false`。`ClearRoutes` 在认证仍绑定时保持消费循环并重发认证全量拦截；`ClearHTTPAuth` 在仍有路由时重发路由 patterns；全部清空后恢复 guard 全量 `Fetch.enable`。
    - `Fetch.authRequired` 事件解析（origin/scheme/realm）入同一 Context 有界队列；消费端 `routeHandleAuth` 按 `(origin, scheme, realm)` 计数，未绑定时 `Default`，未达 3 次时 `ProvideCredentials`，超限后 `Default` 并写 `retry_limit` 审计；队列满/关停/无归属 Context 的认证事件一律 `Default` 放行，不挂死。
    - `SetHTTPAuth`：closed/capability/只读/空用户名校验；凭据仅内存持有；`ClearHTTPAuth` 幂等且只读允许（恢复默认属清理路径）；Context 关闭清空凭据；审计日志不含凭据。
    - `OwnerContext()` 导出，供装配层访问 Context 级 M4 能力。
  - `internal/browser/page/engine.go`：为 `CorePage/AttachPage` 非 owned 附加页建立引擎级隐式 Context（`attachedCtx`，懒创建、随引擎关闭），把附加页纳入路由/认证/仿真扇出；新附加页自动补发当前 Fetch 拦截与网络仿真（`TestAttachPageOwnerContextFanout`）。
  - `internal/browser/page/frame_events.go`、`page/page.go`：`Fetch.authRequired` 接入 root/OOPIF/无 frameRegistry 三条事件分发路径。
  - `internal/browser/m4_adapter.go`：`M4SetHTTPAuth/M4ClearHTTPAuth` 适配 Manager.CorePage 活动页路径。
  - 测试：`internal/browser/page/auth_test.go`（假 transport：自动应答与清理/no-credentials Default、3 次上限与多 realm 独立、只读与能力门禁、新页自动对齐、关闭清凭据、ClearRoutes 与认证共存、日志脱敏）、`internal/browser/m4_e2e_test.go::TestM4E2EAuthBasic`、`internal/selftest/cases_v132.go`（ST83 认证部分）。
- 验收标准证据：见上方 AC-1…AC-4 括注。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `gofmt -l cmd internal` → 无输出；`go build ./...`、`GOARCH=386 go build ./...` → 通过
  - `go test ./internal/browser/core ./internal/browser/page -count=1` → **ok**
  - `go test ./internal/browser -run 'TestM4' -count=20` → **ok**（3.4s，当时本机无 Chromium 109 运行时，全部 M4 E2E 按门控 skip；真机补跑见下方 CI 记录）
  - `go test ./internal/tools -run 'TestBrowser' -count=1` → **ok**；`go test ./internal/selftest -count=1` → **ok**
- 未验证项：无 Chromium 109 运行时，`TestM4E2EAuthBasic` 真机双场景未在本地执行；Win7 真机结论归 release gate（SPEC-019）。
- CI 真机补跑（2026-12-21，CI-20261221-02）：GitHub Actions run `50708937053` 的 `e2e (chromium109, windows)` 使用 Chromium 109.0.5414.0 执行 `TestM4E2EAuthBasic` **PASS**（5.34s；`correct-credentials` 2.91s、`wrong-credentials-default-401` 2.43s），全 job `E2E 通过：158 个用例，0 skip`；仍为单轮 `-count=1`（20 轮 `-race` 未执行）。
- 设计注记：同一 realm 计数按 Context 统一维护（多 page 并发挑战共享预算）；每次 `SetHTTPAuth` 重置计数；认证超限后不自动重试，需重新绑定。
