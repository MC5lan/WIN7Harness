---
id: SPEC-053
title: 支持 HTTP Auth 自动应答
status: draft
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

- [ ] AC-1：注册凭据后访问 `/auth/basic`，正确凭据自动应答成功登录（`/auth/check` 可达）；凭据不出现在任何日志、审计或产物中。
- [ ] AC-2：错误凭据场景同一 realm 挑战至多重试 3 次，之后空 response 放行 401，页面显示 `#need-auth`，流程不挂死。
- [ ] AC-3：只读模式注册即返回 `read_only`，不产生浏览器副作用；未注册凭据时 `authRequired` 默认空应答，行为等同 M3。
- [ ] AC-4：先写失败测试（假 transport）断言事件到 `continueWithAuth` 的调用序列、重试计数、上限放行、只读 deny，`-race` 通过。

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
