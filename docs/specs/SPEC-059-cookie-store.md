---
id: SPEC-059
title: 实现 Cookie 读写、删除与多格式导入导出（M5-01/M5-02）
status: draft
priority: P1
depends-on: [SPEC-058]
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md#FR-5.1
  - docs/browser-playwright-core-construction.md#M5-01
  - docs/browser-playwright-core-construction.md#M5-02
owner: unassigned
---

# SPEC-059: 实现 Cookie 读写、删除与多格式导入导出（M5-01/M5-02）

## 背景

内网 OA 登录态由 Cookie 承载，M5 需要给出 Context 级 Cookie API（读写删清）与可交换文件格式（Netscape、JSON、Playwright storageState），并保证 Context 隔离与凭据不落日志。

## 范围

- 包含：
  - `core/cookies.go`（新增）：`CookieStore` 可选 Context 接口（`GetCookies/SetCookies/DeleteCookies/ClearCookies`）；Cookie 校验/规范化与 CDP 字段映射辅助；`CookieFormat`（`json`/`netscape`/`storage-state`）及 `ParseCookies/FormatCookies` 表驱动实现。
  - `page/storage_cookies.go`（新增）：`Context` 实现 `CookieStore`，基于 browser-level `Storage.getCookies/setCookies/clearCookies` + `browserContextId` 作用于当前 Context；DeleteCookies 按 name/domain/path 过滤后清空并回写保留项；能力门禁 `CapabilityStorage`、closed/canceled 检查、错误包装为 `storage_failed`/`storage_state_invalid`。
  - 测试：`core/cookies_test.go`、`page/storage_cookies_test.go`（假 `BrowserCaller` 记录调用序列与参数，覆盖隔离 contextID、默认 Context 省略 browserContextId、过滤器、非法输入零副作用、能力门禁、无值泄漏）。
- 不包含：
  - localStorage/origins 的 StorageState 文件（SPEC-060，仅复用 `storage-state` 格式的 cookies 部分）。
  - Cookie 策略高级项/第三方登录/Partitioned Cookie 建模。
  - DPAPI。

## 验收标准

- [ ] AC-1：`GetCookies` 返回当前 Context 全部 Cookie（字段完整映射 name/value/domain/path/expires/httpOnly/secure/sameSite，顺序稳定）；`SetCookies` 先全量校验再发 `Storage.setCookies`，任何非法 Cookie 零 CDP 副作用。
- [ ] AC-2：`DeleteCookies` 支持按 name（必填）+ 可选 domain/path 精确过滤删除且保留其余；`ClearCookies` 清空当前 Context 全部 Cookie；隔离 Context 参数强制带正确 `browserContextId`，默认持久 Context 不携带该字段。
- [ ] AC-3：JSON（Cookie 数组）、Netscape（含 `#HttpOnly_`、域 flag、secure、expires、空行/注释）与 Playwright storageState（`cookies` 数组）三种格式往返一致；空文件、截断/非法行、非法 SameSite、缺 name/domain、重复/超限输入返回 `storage_state_invalid` 稳定错误。
- [ ] AC-4：Cookie API 在只读模式允许（上下文配置），未声明 `CapabilityStorage` 的引擎 fail closed 且零 CDP 调用；关闭 Context 后返回 `detached`。
- [ ] AC-5：日志/审计/错误消息不出现 Cookie 值；`gofmt`、`go build` 双架构与定向 `go test` 通过。

## 技术说明

- `Storage.getCookies/setCookies/clearCookies` 是 browser-level 方法，可带 `browserContextId`；相比 page session 的 `Network.*Cookies` 可在无页面时工作，适合 Context 创建初期导入。
- Cookie JSON tags 使用 Playwright storageState 字段名（`name/value/domain/path/expires/httpOnly/secure/sameSite`），与 SPEC-060 的 `StorageState` 复用。
- Netscape 导出采用标准 7 列 tab 分隔；session cookie 写出 expires=0，导入 `#HttpOnly_` 前缀设置 HttpOnly=true。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestCookie|TestParseCookie|TestFormatCookie' -count=1
go build ./...
```
