---
id: SPEC-061
title: 实现设备/UA/语言/时区/地理位置/媒体/CPU 仿真与设备预设（M5-07..M5-10、M5-12）
status: draft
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
  - `page/emulation.go`（新增）：Context 级仿真状态（mutex）与 CDP 参数映射：`Emulation.setDeviceMetricsOverride`/`clearDeviceMetricsOverride`、`setTouchEmulationEnabled`、`setUserAgentOverride`、`setLocaleOverride`、`setTimezoneOverride`、`setGeolocationOverride`/`clearGeolocationOverride`、`setEmulatedMedia`（`prefers-color-scheme`/`prefers-reduced-motion`）、`setCPUThrottlingRate`；`Context.NewPage` 在可选导航前对新页 root session 应用，运行时 setter 更新现有页 root session 与状态（后续新页继承）；能力门禁 `CapabilityEmulation`、closed/canceled 检查、错误码 `invalid_emulation`/`emulation_failed`。
  - `page/engine.go`：`validateContextOptions` 补全全部仿真参数语法校验（viewport/DPR/mobile/touch、语言、时区 IANA、地理位置、颜色方案/减少动画、CPU 比率、UA/platform/AcceptLanguage）。
  - 测试：`core/emulation_test.go`（预设与校验）、`page/emulation_test.go`（假 transport 断言每种选项/CDP 参数顺序、新页继承、运行时更新与 reset、非法参数零副作用、能力 fail closed、关闭 detached）。
- 不包含：
  - 权限授予/重置（SPEC-062）。
  - 网络限速新实现（复用 M4 `NetworkEmulator`；M5 E2E 做回归）。
  - M6 视觉回归/截图 baseline。

## 验收标准

- [ ] AC-1：Context 创建时 Viewport（width/height/DPR 默认 1/mobile/touch）通过 `Emulation.setDeviceMetricsOverride` + `setTouchEmulationEnabled` 正确应用；新页继承；运行时 `SetViewport(nil)` 发送 clear 并复位状态；非法尺寸/DPR 返回 `invalid_emulation` 且零 CDP 调用。
- [ ] AC-2：UA/Accept-Language/platform 应用 `setUserAgentOverride`；Locale 应用 `setLocaleOverride` 且影响 `navigator.language`（E2E）；Timezone 校验 IANA 并应用 `setTimezoneOverride`；Geolocation 校验经纬度/精度并应用/clear；ColorScheme/ReducedMotion 应用 `setEmulatedMedia` 对应 features 并在空值/运行时复位；CPUThrottlingRate 校验 0/1 或 ≥1 并应用 `setCPUThrottlingRate`（0 按 rate=1 复位）。
- [ ] AC-3：运行时 setter 更新已有页 root session 并保存状态供后续新页继承；关闭的 Context 返回 `detached`；未声明 `CapabilityEmulation` 引擎返回 `unsupported_capability` 且零调用。
- [ ] AC-4：`iphone-13`/`pixel-5`/`win7-small` 预设字段完整且可按名查找（大小写不敏感）；`FindDevicePreset` 对未知名称返回可见 ok=false/错误。
- [ ] AC-5：`gofmt`、双架构构建与定向 `go test` 通过；旧 M4 网络仿真测试不回归。

## 技术说明

- 仿真 CDP 命令作用于页面 root session（top-level target）；OOPIF 子 session 不重复发送（限制记入 known-limitations），避免向不支持 Emulation 域的子 session 发命令造成噪音。
- 状态与参数构建函数集中在一个 helper，便于单测直接断言参数表；runtime setter 先校验再更新状态与下发，CDP 失败返回 `emulation_failed`（并记录脱敏日志）。
- `Emulation.setCPUThrottlingRate` 的 `rate` 以 float64 发送；0 归一为 1（复位）。
- 网络限速继续通过 `core.NetworkEmulator.SetNetworkConditions` 使用 M4 实现，文档在 M5 指南中引用。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestEmulation|TestDevicePreset|TestViewport' -count=1
go test ./internal/browser/page -run 'TestNetworkEmulation' -count=1
go build ./...
```
