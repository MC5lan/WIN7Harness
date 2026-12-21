---
id: SPEC-061
title: 实现设备/UA/语言/时区/地理位置/媒体/CPU 仿真与设备预设（M5-07..M5-10、M5-12）
status: done
priority: P1
depends-on: [SPEC-058]
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md#FR-5.2
  - docs/browser-playwright-core-construction.md#M5-07..M5-10
  - docs/browser-playwright-core-construction.md#M5-12
owner: unassigned
---

# SPEC-061: 实现设备/UA/语言/时区/地理位置/媒体/CPU 仿真与设备预设（M5-07..M5-10、M5-12）

## 背景

M5-07..M5-10 与 M5-12 要求对 Context 提供可复现的设备/界面仿真：viewport/DPR/mobile/touch、UA/Accept-Language/platform、语言、时区、地理位置、颜色方案/减少动画、CPU 限速（网络限速复用 M4 `NetworkEmulator`）与 3 个设备预设。ContextOptions 已在 M2 预留部分字段，本票实现并按 Context 级状态应用到现有页与新页。

## 范围

- 包含：
  - `core/emulation.go`（新增）：`Geolocation`、`DevicePreset`/`DevicePresets`/`LookupDevicePreset`（`iphone-13`/`pixel-5`/`win7-small`）、`EmulationController` 可选 Context 接口（`SetViewport/SetUserAgent/SetGeolocation/SetTimezone/SetLocale/SetEmulatedMedia/SetCPUThrottlingRate`）与参数校验辅助。
  - `page/emulation.go`（新增）：Context 级仿真状态（mutex）与 CDP 参数映射：`Emulation.setDeviceMetricsOverride`/`clearDeviceMetricsOverride`、`setTouchEmulationEnabled`、`setUserAgentOverride`、`setLocaleOverride`、`setTimezoneOverride`、`setGeolocationOverride`/`clearGeolocationOverride`、`setEmulatedMedia`（`prefers-color-scheme`/`prefers-reduced-motion`）、`setCPUThrottlingRate`；`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`（与 Playwright 一致），运行时 `SetLocale` 同时下发 `setUserAgentOverride` 与 `setLocaleOverride`；`Context.NewPage` 在可选导航前对新页 root session 应用，运行时 setter 更新现有页 root session 与状态（后续新页继承）；能力门禁 `CapabilityEmulation`、closed/canceled 检查、错误码 `invalid_emulation`/`emulation_failed`。
  - `page/engine.go`：`validateContextOptions` 补全全部仿真参数语法校验（viewport/DPR/mobile/touch、语言、时区 IANA、地理位置、颜色方案/减少动画、CPU 比率、UA/platform/AcceptLanguage）。
  - 测试：`core/emulation_test.go`（预设与校验）、`page/emulation_test.go`（假 transport 断言每种选项/CDP 参数顺序、新页继承、运行时更新与 reset、非法参数零副作用、能力 fail closed、关闭 detached）。
- 不包含：
  - 权限授予/重置（SPEC-062）。
  - 网络限速新实现（复用 M4 `NetworkEmulator`；M5 E2E 做回归）。
  - M6 视觉回归/截图 baseline。

## 验收标准

- [x] AC-1：Context 创建时 Viewport（width/height/DPR 默认 1/mobile/touch）通过 `Emulation.setDeviceMetricsOverride` + `setTouchEmulationEnabled` 正确应用；新页继承；运行时 `SetViewport(nil)` 发送 clear 并复位状态；非法尺寸/DPR 返回 `invalid_emulation` 且零 CDP 调用。（`core/emulation_test.go::TestEmulationValidators`；`page/emulation_test.go::TestEmulationOptionsApplyAndInherit`、`TestEmulationRuntimeSettersResetsAndValidation` 断言参数/继承/clear+touch disable/非法零 CDP）
- [x] AC-2：UA/Accept-Language/platform 应用 `setUserAgentOverride`；Locale 应用 `setLocaleOverride` 且影响 `navigator.language`（E2E；`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`，显式 `AcceptLanguage` 优先）；运行时 `SetLocale` 即时更新 `Intl` locale 并刷新 `Accept-Language` 覆盖，已加载文档的 `navigator.language` 缓存在重载/新页后刷新（`37f5941`，Chromium 109 行为）；Timezone 校验 IANA 并应用 `setTimezoneOverride`；Geolocation 校验经纬度/精度并应用/clear；ColorScheme/ReducedMotion 应用 `setEmulatedMedia` 对应 features 并在空值/运行时复位；CPUThrottlingRate 校验 0/1 或 ≥1 并应用 `setCPUThrottlingRate`（0 按 rate=1 复位）。（`TestEmulationOptionsApplyAndInherit`/`TestEmulationRuntimeSettersResetsAndValidation`/`TestEmulationLocaleDerivesAcceptLanguage` 覆盖全部参数与 reset；真实 JS/HTTP 效果由 SPEC-063 E2E 覆盖）
- [x] AC-3：运行时 setter 更新已有页 root session 并保存状态供后续新页继承；关闭的 Context 返回 `detached`；未声明 `CapabilityEmulation` 引擎返回 `unsupported_capability` 且零调用。（`TestEmulationRuntimeSettersResetsAndValidation` 断言 2 个已有页 + 第 4 页继承与已复位不下发；`TestEmulationValidationCapabilityAndClosed` 覆盖能力门禁/取消/关闭）
- [x] AC-4：`iphone-13`/`pixel-5`/`win7-small` 预设字段完整且可按名查找（大小写不敏感）；`FindDevicePreset` 对未知名称返回可见 ok=false/错误。（`core/emulation_test.go::TestDevicePresets` 覆盖 3 预设/别名/Apply 独立拷贝/未知名 false）
- [x] AC-5：`gofmt`、双架构构建与定向 `go test` 通过；旧 M4 网络仿真测试不回归。（本地 `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` 通过；`TestNetworkEmulation*` 回归通过；双架构构建通过）

## 技术说明

- 仿真 CDP 命令作用于页面 root session（top-level target）；OOPIF 子 session 不重复发送（限制记入 known-limitations），避免向不支持 Emulation 域的子 session 发命令造成噪音。
- 状态与参数构建函数集中在一个 helper，便于单测直接断言参数表；runtime setter 先校验再更新状态与下发，CDP 失败返回 `emulation_failed`（并记录脱敏日志）。
- `Emulation.setCPUThrottlingRate` 的 `rate` 以 float64 发送；0 归一为 1（复位）。
- Chromium 109 的 `Emulation.setLocaleOverride` 只更新 ICU 默认 locale（`Intl`/`Date`），不改变 `navigator.language`/`navigator.languages`；后者由 `AcceptLanguage` 覆盖（`Emulation.setUserAgentOverride` 的 `acceptLanguage`）在文档创建时读取并缓存。因此 `AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`，运行时 `SetLocale` 一并下发 `setUserAgentOverride` 刷新覆盖；已加载文档的 `navigator.language` 需重载/新页才刷新，`/m5/echo` 等后续请求头即时生效。
- 网络限速继续通过 `core.NetworkEmulator.SetNetworkConditions` 使用 M4 实现，文档在 M5 指南中引用。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestEmulation|TestDevicePreset|TestViewport' -count=1
go test ./internal/browser/page -run 'TestNetworkEmulation' -count=1
go build ./...
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/emulation.go`（新增）：`EmulationController` 接口、`NormalizeViewport`（DPR 0→1、范围校验）、`ValidateGeolocation`、`NormalizeColorScheme`/`NormalizeReducedMotion`、`ValidateCPUThrottlingRate`（0 或 1..100）、`ValidateLocale`、`ValidateTimezoneID`（`time.LoadLocation`）、`ValidateEmulationText`；`DevicePreset` + `DevicePresets/LookupDevicePreset`（`iphone-13`/`pixel-5`/`win7-small`，支持别名与 Apply 深拷贝）。
  - `internal/browser/page/emulation.go`（新增）：Context 级 `emulationState`（mutex 快照）与 CDP 映射（`setDeviceMetricsOverride`/`setTouchEmulationEnabled`/`clearDeviceMetricsOverride`/`setUserAgentOverride`/`setLocaleOverride`/`setTimezoneOverride`/`setGeolocationOverride`/`clearGeolocationOverride`/`setEmulatedMedia`/`setCPUThrottlingRate`）；`newContext` 初始化状态；`NewPage` 在导航前 `applyEmulationToPage`（失败关闭页面并移除）；运行时 setter 先校验后更新所有已有页 root session 并保存供新页继承；能力门禁/closed/canceled 与 `invalid_emulation`/`emulation_failed` 包装。
  - `internal/browser/page/engine.go`：`validateM5ContextOptions` 接入 `validateEmulationOptions`，非法参数在创建 Context 前返回 `invalid_emulation`。
  - 测试：`core/emulation_test.go`、`page/emulation_test.go`。
- 设计注记：
  - 仿真命令作用于 top-level root session；OOPIF 子 session 不单独补发（限制入 known-limitations）。
  - `setTouchEmulationEnabled` 在 `HasTouch=true` 时带 `maxTouchPoints=1`，false 时不带；`SetCPUThrottlingRate(0)` 发送 rate=1 并清除状态（新页不再下发）。`SetEmulatedMedia("", "")` 发送空 features 复位。
  - `CPUThrottlingRate` 在 ContextOptions 中 0 表示未设置、1 等价关闭；范围 0 或 1..100。
  - Locale/Accept-Language（真机首跑后修复 `37f5941`）：`effectiveAcceptLanguage(acceptLanguage, locale)` 在 `AcceptLanguage` 为空时回落 `Locale`（显式 `AcceptLanguage` 优先）；`emulationCommandsForSnapshot` 与运行时 `SetUserAgent`/`SetLocale` 统一使用该 helper。`SetLocale` 依次下发 `Emulation.setUserAgentOverride`（当前 UA/platform + 有效 acceptLanguage）与 `Emulation.setLocaleOverride`，清空 locale 时复位 acceptLanguage 覆盖。`TestEmulationLocaleDerivesAcceptLanguage` 断言初始化推导、显式优先、运行时同步与清空复位；真实 Chromium 109 中运行时 `SetLocale` 后 `Intl.DateTimeFormat().resolvedOptions().locale` 立即变为 `en-US`，重载后 `navigator.language` 变为 `en-US`（原先已加载文档缓存 `zh-CN` 导致 E2E 失败）。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestDevicePreset|TestEmulation' -count=1` → 通过
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过（含 `TestNetworkEmulation*` M4 回归）；双架构构建通过
- 未验证项：真实 Chromium 109 的 JS/HTTP/截图效果由 SPEC-063 CI 真机 E2E 覆盖；已于 CI run `50719940810`（Chromium 109.0.5414.0）验证通过——`TestM5E2EDeviceAndLocaleEmulation` PASS 2.86s、`TestM5E2EDevicePresetsAndIsolation` PASS 2.93s、ST85 真机通过，`E2E 通过：162 个用例，0 skip`（详见 SPEC-064/`CI-20261221-03`）。20 轮 `-race` 压测与 Win7 真机未执行/归 release gate。
