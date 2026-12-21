---
id: SPEC-058
title: M5 契约：能力位、错误码、ContextOptions 扩展与 BrowserCaller
status: in-progress
priority: P1
depends-on: []
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md#FR-5.1
  - docs/browser-core-requirements.md#FR-5.2
  - docs/browser-core-requirements.md
owner: unassigned
---

# SPEC-058: M5 契约：能力位、错误码、ContextOptions 扩展与 BrowserCaller

## 背景

M2 在 `ContextOptions` 中预留了 `StorageState/Viewport/Permissions/Locale/TimezoneID` 并由 `validateContextOptions` 拒绝（SPEC-035 AC-7）；M5 需要实现这些字段并扩展设备/仿真选项。按既有模式，新能力走能力位 fail closed、稳定错误码与可选扩展接口，不改冻结的 `Context` 方法签名；Context 级 Cookie/Permission 操作需要 browser-level CDP 调用通道。

## 范围

- 包含：
  - `core/engine.go`：新增 `CapabilityStorage`、`CapabilityEmulation` 与 `CapabilitiesM5 = CapabilityStorage | CapabilityEmulation`；`core_adapter.go` 仅在 `chromium109` 声明 `CapabilitiesM5`；更新能力测试。
  - `core/errors.go`：新增 `storage_failed`、`storage_state_invalid`、`invalid_emulation`、`emulation_failed`、`permission_failed` 及构造器（一次性加齐，本阶段不散加）。
  - `core/context.go`：追加 `ContextOptions` 字段 `UserAgent/AcceptLanguage/Platform/Geolocation/ColorScheme/ReducedMotion/CPUThrottlingRate` 与 `Geolocation` 类型；为 Cookie/KeyValue/OriginStorage/StorageState 增加 Playwright storageState JSON tags（不改类型名与既有字段语义）。
  - `page/engine.go`：`validateContextOptions` 以能力位 fail closed 拒绝 M5 字段（错误信息点名字段）；基础语法校验占位由后续票据填充；保留 M2 AC-7 在未声明能力引擎上的 `unsupported_capability` 行为。
  - `page/transport.go` 新增可选 `BrowserCaller`（`CallBrowser(ctx, method, params, out) error`）；`managerTransport` 实现（复用 `browserConn`）；提供 Engine 辅助调用与无实现时的 `unsupported_capability`。
  - 测试：`core` 契约/能力位/错误码测试、`page` ContextOptions 能力门禁与 BrowserCaller 透传测试。
- 不包含：
  - Cookie/StorageState/仿真/权限的具体业务实现与 fixture（SPEC-059..064）。
  - WebView2 实现（保持 fail closed）。
  - 任何新模型工具（M7）。

## 验收标准

- [ ] AC-1：`CapabilitiesM5` 仅由 `chromium109` 声明；WebView2/auto/chrome/edge/cdp_url 仍为 0；`TestCoreEngineOptionsCapabilities` 更新通过。
- [ ] AC-2：未声明能力引擎对每个 M5 `ContextOptions` 字段仍返回 `unsupported_capability` 且错误信息点名字段、不留下 Context；声明 `CapabilitiesM5` 的假传输引擎在后续实现落地后可通过校验。
- [ ] AC-3：五个 M5 稳定错误码可由 `core.IsCode` 识别，消息不包含凭据内容；既有 M2–M4 错误码测试不回归。
- [ ] AC-4：`BrowserCaller` 可选接口在 `managerTransport` 上有编译期断言与参数透传测试；未实现传输调用返回 `unsupported_capability` 而非 panic/静默退化。
- [ ] AC-5：`gofmt` 干净，`go build ./...` 与 `GOARCH=386 go build ./...` 通过，相关 `go test` 通过。

## 技术说明

- `CapabilitiesM5` 必须独立于 M4，便于 M5 票内分步实现时逐票启用；M5 收尾时 `chromium109` 声明完整 M5 集。
- `ContextOptions` 只扩展字段，既有零值行为不变；M2 的 `TestContextOptionsSurface` 仍需在未声明能力引擎上通过。
- `BrowserCaller` 的 browser-level 调用只用于 Context 作用域命令（`Storage.*`、`Browser.grantPermissions/resetPermissions`），不替代页面连接。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestCapability|TestContextOptions|TestBrowserCaller' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```
