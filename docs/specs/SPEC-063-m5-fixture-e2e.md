---
id: SPEC-063
title: 交付 M5 fixture 增量与端到端回归套件（M5-13）
status: draft
priority: P1
depends-on: [SPEC-059, SPEC-060, SPEC-061, SPEC-062]
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md#FR-5.1
  - docs/browser-core-requirements.md#FR-5.2
  - docs/browser-playwright-core-construction.md#M5-13
owner: unassigned
---

# SPEC-063: 交付 M5 fixture 增量与端到端回归套件（M5-13）

## 背景

M5 的 dev gate 是"storageState 复用 + 仿真截图/时区/权限/离线"（需求 §8）。需要真实 Chromium 109 上验证 Cookie/localStorage 导入导出跨 Context 复用、viewport/DPR/mobile/touch 与截图尺寸、UA/Accept-Language/platform/locale/timezone/geolocation/媒体/CPU 限速/权限、设备预设；fixture 复用既有 `context.html`，新增 `emulation.html` 与 `/m5/echo` 端点。

## 范围

- 包含：
  - `testdata/browsersite/emulation.html`（新增）：`<meta name="viewport" content="width=device-width, initial-scale=1">`；暴露 `window.__emuState`/`window.__emuRefresh()`/`window.__emuGeo()` 读取 viewport/DPR/mobile/touch/UA/language/languages/platform/timezone/colorScheme/reducedMotion/permission 状态与 geolocation Promise 结果；页面布局含可断言尺寸元素。
  - `cmd/browsersite/main.go`：新增 `/m5/echo` JSON 端点（回显 method/url/select headers 如 `accept-language`/`user-agent`/`cookie`/`x-test` 等及 body，CORS 允许），供 HTTP 层头断言；`main_test.go` 覆盖端点方法与回显；README 更新页面/端点清单。
  - `internal/browser/m5_e2e_test.go`（新增，`//go:build windows`，`requireChromium109` 门控）：
    - `TestM5E2EStorageStateReuse`：隔离 Context A 打开 `context.html` 写入 Cookie/localStorage；CookieStore/WebStoragePage/StorageState 导出断言；Context B 以 `StorageState` 创建后打开页面可见状态且 Cookie 自动携带到 `/m5/echo`；文件保存/加载（含 Windows DPAPI 选项）与白名单拒绝/只读复核。
    - `TestM5E2EDeviceAndLocaleEmulation`：viewport 400×300 DPR2 mobile/touch 截图 PNG 800×600；UA/Accept-Language/platform/locale/timezone/colorScheme/reducedMotion 在 JS 与 `/m5/echo` 生效；geolocation 授予后坐标匹配、ResetPermissions 后恢复默认；CPU 限速应用后页面仍正常加载；运行时 setter 更新与 reset；网络离线/恢复回归（M4 复用）。
    - `TestM5E2EDevicePresetsAndIsolation`：`iphone-13`/`pixel-5`/`win7-small` 预设作用于新 Context 并可断言 viewport/UA/touch；导入 StorageState 不影响独立新 Context；未授权 geolocation 默认拒绝/prompt。
  - 测试：`cmd/browsersite/main_test.go` 新增 `/m5/echo` 与 `emulation.html` 静态页测试。
- 不包含：
  - 重建已有 auth/sw/context 页面。
  - CI workflow 修改（由 SPEC-064/ci-reviews 统一评估与纳入）。
  - M6/M7 场景。

## 验收标准

- [ ] AC-1：`emulation.html` 与 `/m5/echo` 可被 fixture 站服务并通过 `main_test.go` 路由/回显/方法断言；`README.md` 更新。
- [ ] AC-2：storageState 复用：Context A 写 Cookie/localStorage → 导出 → Context B 导入后无需重新登录（Cookie 随请求发送、localStorage 可见）；文件保存/加载与 DPAPI 往返在真实 Windows 上通过。
- [ ] AC-3：仿真：viewport/DPR/mobile/touch 与截图 800×600 断言通过；UA/Accept-Language/platform/locale/timezone/colorScheme/reducedMotion 在 JS + HTTP 头生效；运行时 setter 更新与 reset 生效。
- [ ] AC-4：权限与定位：默认拒绝；授予 geolocation 后权限状态 granted 且 `getCurrentPosition` 返回配置坐标；`ResetPermissions` 后恢复默认；设备预设 3 个全部生效且隔离。
- [ ] AC-5：`go test ./cmd/browsersite -count=1` 通过；`TestM5E2E*` 在无 Chromium 环境自动 skip 而非 fail；在 CI 真实 Chromium 109.0.5414.0 上全部 PASS（由 SPEC-064 的 CI 评审记录回填证据）。

## 技术说明

- E2E 复用 `e2eManager`/`e2eConfig`/`m4FixturePair` 或独立 fixture 对；白名单含 `127.0.0.1`/`localhost`；隔离 Context 用 `StorageState`/`Permissions`/仿真选项创建。
- 测试结束后关闭 Context/页面并清理临时目录；SW/离线等既有串行用例不受影响。
- 截图 PNG 尺寸用 `image/png.DecodeConfig` 断言；geolocation 通过页面 Promise + 显式超时避免挂死。

## 验证方式

```powershell
go test ./cmd/browsersite -count=1
go test ./internal/browser -run 'TestM5' -count=1 -v
```
