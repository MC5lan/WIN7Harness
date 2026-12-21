---
id: SPEC-059
title: 实现 Cookie 读写、删除与多格式导入导出（M5-01/M5-02）
status: done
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

- [x] AC-1：`GetCookies` 返回当前 Context 全部 Cookie（字段完整映射 name/value/domain/path/expires/httpOnly/secure/sameSite，顺序稳定）；`SetCookies` 先全量校验再发 `Storage.setCookies`，任何非法 Cookie 零 CDP 副作用。（`core/cookies_test.go::TestCookieNormalizeValidation`；`page/storage_cookies_test.go::TestCookieStoreDefaultContextParamsAndSort`、`TestCookieStoreValidationGateAndReadOnly` 断言排序/字段映射/先校验零副作用）
- [x] AC-2：`DeleteCookies` 支持按 name（必填）+ 可选 domain/path 精确过滤删除且保留其余；`ClearCookies` 清空当前 Context 全部 Cookie；隔离 Context 参数强制带正确 `browserContextId`，默认持久 Context 不携带该字段。（`TestCookieStoreDeleteFilterAndIsolatedContextID` 断言精确 domain 过滤、无命中零回写、删光只 clear、隔离 Context `ctx-1`；`TestCookieStoreDefaultContextParamsAndSort` 断言默认省略 browserContextId）
- [x] AC-3：JSON（Cookie 数组）、Netscape（含 `#HttpOnly_`、域 flag、secure、expires、空行/注释）与 Playwright storageState（`cookies` 数组）三种格式往返一致；空文件、截断/非法行、非法 SameSite、缺 name/domain、重复/超限输入返回 `storage_state_invalid` 稳定错误。（`core/cookies_test.go::TestCookieFormatsRoundTrip`、`TestCookieParseErrors`（15 类非法输入）；Netscape 不保存 SameSite 的往返语义已明确断言）
- [x] AC-4：Cookie API 在只读模式允许（上下文配置），未声明 `CapabilityStorage` 的引擎 fail closed 且零 CDP 调用；关闭 Context 后返回 `detached`。（`TestCookieStoreValidationGateAndReadOnly` 覆盖只读成功、缺能力零 browser 调用、CDP 错误 `storage_failed`、取消 `canceled`、关闭 `detached`）
- [x] AC-5：日志/审计/错误消息不出现 Cookie 值；`gofmt`、`go build` 双架构与定向 `go test` 通过。（`TestCookieStoreValidationGateAndReadOnly` 与 E2E 日志检查；本地 `go test`/双构建通过）

## 技术说明

- `Storage.getCookies/setCookies/clearCookies` 是 browser-level 方法，可带 `browserContextId`；相比 page session 的 `Network.*Cookies` 可在无页面时工作，适合 Context 创建初期导入。
- Cookie JSON tags 使用 Playwright storageState 字段名（`name/value/domain/path/expires/httpOnly/secure/sameSite`），与 SPEC-060 的 `StorageState` 复用。
- Netscape 导出采用标准 7 列 tab 分隔；session cookie 写出 expires=0，导入 `#HttpOnly_` 前缀设置 HttpOnly=true。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestCookie|TestParseCookie|TestFormatCookie' -count=1
go build ./...
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/cookies.go`（新增）：`CookieFormat`（json/netscape/storage-state 及别名）、`NormalizeSameSite`/`Cookie.Normalize`/`NormalizeCookies`、`ParseCookies`/`FormatCookies`（Netscape 7 列、`#HttpOnly_`、CRLF/注释、错误行号不回显值）、`CookieStore` 接口。
  - `internal/browser/core/context.go`：Cookie 等结构体 JSON tags 对齐 Playwright storageState。
  - `internal/browser/page/storage_cookies.go`（新增）：`Context` 实现 `CookieStore`；`Storage.getCookies/setCookies/clearCookies` browser-level 调用携带 `browserContextId`（默认持久 Context 省略）；DeleteCookies 精确 name + 可选 domain/path 过滤后 clear + 回写剩余；参数/closed/canceled 校验与 `storage_failed`/`storage_state_invalid` 包装；不记录 Cookie 值。
  - 测试：`core/cookies_test.go`、`page/storage_cookies_test.go`。
- 设计注记：
  - DeleteCookies 的 domain 过滤大小写不敏感但保留前导点差异（`example.test` 与 `.example.test` 视为不同 domain）；空 filters 为空操作，无命中不发 clear。
  - Netscape 第 4 列仅 domain flag，不保存 SameSite；往返后 SameSite 为空。JSON/storage-state 完整保留 SameSite。
  - Cookie API 在只读模式允许（上下文配置而非请求改写），与 SPEC-060 的只读口径一致。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestCookie' -count=1` → 通过
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过；双架构构建通过
- 真机 CI 证据：CI run `50719940810`（Chromium 109.0.5414.0 revision 1070054）`TestM5E2EStorageStateReuse` PASS 3.10s，覆盖 `Storage.getCookies/setCookies/clearCookies` + `browserContextId`、`document.cookie`/`/m5/echo` Cookie 头与隔离 Context 不泄漏；`E2E 通过：162 个用例，0 skip`（详见 SPEC-064/`CI-20261221-03`）。
