---
id: SPEC-063
title: 交付 M5 fixture 增量与端到端回归套件（M5-13）
status: done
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
    - `TestM5E2EDeviceAndLocaleEmulation`：viewport 400×300 DPR2 mobile/touch 截图 PNG 800×600；UA/Accept-Language/platform/locale/timezone/colorScheme/reducedMotion 在 JS 与 `/m5/echo` 生效；geolocation 授予后坐标匹配、ResetPermissions 后恢复默认；CPU 限速应用后页面仍正常加载；运行时 setter 更新（`Intl` locale 即时更新、重载后 `navigator.language`/UA/viewport/timezone 继承）与 reset；网络离线/恢复回归（M4 复用）。
    - `TestM5E2EDevicePresetsAndIsolation`：`iphone-13`/`pixel-5`/`win7-small` 预设作用于新 Context 并可断言 viewport/UA/touch；导入 StorageState 不影响独立新 Context；未授权 geolocation 默认拒绝/prompt。
  - 测试：`cmd/browsersite/main_test.go` 新增 `/m5/echo` 与 `emulation.html` 静态页测试。
- 不包含：
  - 重建已有 auth/sw/context 页面。
  - CI workflow 修改（由 SPEC-064/ci-reviews 统一评估与纳入）。
  - M6/M7 场景。

## 验收标准

- [x] AC-1：`emulation.html` 与 `/m5/echo` 可被 fixture 站服务并通过 `main_test.go` 路由/回显/方法断言；`README.md` 更新。（`TestAllPagesServed` 加入 `emulation.html`；`TestM5EchoEndpoint` 断言 GET/POST/OPTIONS/405 与 `accept-language`/`user-agent`/`cookie` 回显；`TestEmulationFixturePage` 断言 viewport meta 与 `__emuState/__emuRefresh/__emuGeo/__emuPermission`；`go test ./cmd/browsersite -count=1` → 通过）
- [x] AC-2：storageState 复用：Context A 写 Cookie/localStorage → 导出 → Context B 导入后无需重新登录（Cookie 随请求发送、localStorage 可见）；文件保存/加载与 DPAPI 往返在真实 Windows 上通过。（`TestM5E2EStorageStateReuse` 覆盖：SetCookies/WebStoragePage CRUD、`document.cookie` 与 `/m5/echo` Cookie 头、`ExportStorageState` Cookies+Origins、明文文件保存/加载与防覆盖/逃逸拒绝、DPAPI 密文无明文+往返、Context B 内存导入、Context C 隔离、Context D DPAPI 导入；真实 Chromium 109 CI 结果见 SPEC-064）
- [x] AC-3：仿真：viewport/DPR/mobile/touch 与截图 800×600 断言通过；UA/Accept-Language/platform/locale/timezone/colorScheme/reducedMotion 在 JS + HTTP 头生效；运行时 setter 更新与 reset 生效。（`TestM5E2EDeviceAndLocaleEmulation` 断言 `__emuState` 全字段、`/m5/echo` Accept-Language/User-Agent、`image/png.DecodeConfig` 800×600、运行时 SetViewport/SetUserAgent/SetLocale/SetTimezone/SetEmulatedMedia/SetGeolocation/SetCPUThrottlingRate 生效（运行时 `SetLocale` 后 `Intl.DateTimeFormat().resolvedOptions().locale` 立即 `en-US`，重载后 `navigator.language` 为 `en-US` 且 UA/viewport/timezone 继承）、ResetPermissions 后 prompt、M4 offline/reset 回归；真实 Chromium 109 CI 结果见 SPEC-064）
- [x] AC-4：权限与定位：默认拒绝；授予 geolocation 后权限状态 granted 且 `getCurrentPosition` 返回配置坐标；`ResetPermissions` 后恢复默认；设备预设 3 个全部生效且隔离。（`TestM5E2EDeviceAndLocaleEmulation` 断言 granted + 坐标 31.2304/121.4737 与运行时更新 40.7128/-74.006 + reset prompt；`TestM5E2EDevicePresetsAndIsolation` 逐一验证 `iphone-13`/`pixel-5`/`win7-small` 的 viewport/DPR/UA/platform/touch 与 StorageState/权限不跨 Context 泄漏；真实 Chromium 109 CI 结果见 SPEC-064）
- [x] AC-5：`go test ./cmd/browsersite -count=1` 通过；`TestM5E2E*` 在无 Chromium 环境自动 skip 而非 fail；在 CI 真实 Chromium 109.0.5414.0 上全部 PASS（由 SPEC-064 的 CI 评审记录回填证据）。（本地 `cmd/browsersite` 通过；`go test ./internal/browser -run '^TestM5' -count=1` 编译与 skip 路径通过；CI 首跑修复记录见下方实现记录，复跑结果见 SPEC-064/CI 评审）

## 技术说明

- E2E 复用 `e2eManager`/`e2eConfig`/`m4FixturePair` 或独立 fixture 对；白名单含 `127.0.0.1`/`localhost`；隔离 Context 用 `StorageState`/`Permissions`/仿真选项创建。
- 测试结束后关闭 Context/页面并清理临时目录；SW/离线等既有串行用例不受影响。
- 截图 PNG 尺寸用 `image/png.DecodeConfig` 断言；geolocation 通过页面 Promise + 显式超时避免挂死。

## 验证方式

```powershell
go test ./cmd/browsersite -count=1
go test ./internal/browser -run 'TestM5' -count=1 -v
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**（code/fixture/E2E 交付；真实 Chromium 109 CI 首跑/二轮修复与三轮全绿证据见下方追加记录与 SPEC-064）
- 代码改动：
  - `testdata/browsersite/emulation.html`（新增）：viewport meta、`#emu-box`、`window.__emuState/__emuRefresh/__emuPermission(name)/__emuGeo()`；CSS 强制宽度约束/pre 换行，避免移动仿真下长行触发 shrink-to-fit 使 innerWidth/innerHeight 放大（首跑修复）。
  - `cmd/browsersite/main.go`：新增 `handleM5Echo` 与 `/m5/echo` 路由（GET/POST 回显 method/url/全部小写 headers/body，OPTIONS 204，405 拒绝其它方法，CORS 全开）；`main_test.go` 新增 `TestM5EchoEndpoint`/`TestEmulationFixturePage` 并把 `emulation.html` 加入 pages 清单；`README.md` 更新。
  - `internal/browser/m5_e2e_test.go`（新增，`//go:build windows`）：独立 `m5FixturePair`（静态 fixture + `/m5/echo`）、`m5OpenContextPage`/`m5EchoFetch`/`m5ReadEmuState`/`m5Geo` 辅助与三个顶层用例 `TestM5E2EStorageStateReuse`/`TestM5E2EDeviceAndLocaleEmulation`/`TestM5E2EDevicePresetsAndIsolation`（均 `requireChromium109` 门控，无运行时 skip）。
  - `internal/browser/page/storage_state.go`（首跑修复 `a809620`）：无匹配页/无页 localStorage 导入由 DOMStorage 改为按 origin 的 `Page.addScriptToEvaluateOnNewDocument` + 匹配 origin load 后 `Page.removeScriptToEvaluateOnNewDocument` 与 pending 清理；匹配页直接 JS 写入。
  - `internal/browser/core/emulation.go`（首跑修复 `a809620`）：空白导入 `time/tzdata`，保证无系统 zoneinfo 的独立二进制/CI runner 仍可校验合法 IANA 时区。
- 首轮真机运行（commit `0ea7cc7`）失败项（均为可定位问题，已修复）：
  1. `TestM5E2EStorageStateReuse`/ST84：`DOMStorage.clear` 在 about:blank 页面会话报 `Security origin cannot access local storage` → 改为初始化脚本方案（`a809620`）。
  2. `TestM5E2EDeviceAndLocaleEmulation`/`TestM5E2EDevicePresetsAndIsolation`：fixture `pre` 长行导致移动仿真 shrink-to-fit 将 `innerWidth/innerHeight` 放大 4 倍（400→1600、390→1560）→ `emulation.html` CSS 修正（`a809620`）。
  3. ST85：`time.LoadLocation("Asia/Shanghai")` 在 CI 独立二进制缺 zoneinfo 失败 → 内嵌 `time/tzdata`（`a809620`）。
- 二轮真机运行（commit `a809620`）残余失败与修复（`37f5941`）：
  1. `TestM5E2EDeviceAndLocaleEmulation`：运行时 `SetUserAgent`/`SetLocale` 后已加载文档 `navigator.language` 仍缓存 `zh-CN`（Chromium 109 的 `Emulation.setLocaleOverride` 只更新 ICU，`navigator.language` 依赖 `Accept-Language` 覆盖且文档创建时读取）→ `AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`，运行时 `SetLocale` 同步下发 `setUserAgentOverride` + `setLocaleOverride`；E2E 改为断言 `Intl.DateTimeFormat().resolvedOptions().locale` 即时 `en-US`、`/m5/echo` 请求头即时更新、重载后 `navigator.language`/UA/viewport/timezone 继承。
  2. ST85：`navigator.language="en-US"` 期望 `zh-CN`（未设置 `AcceptLanguage`）→ 同 `37f5941` 的 `Locale` 推导 `acceptLanguage` 修复；提示文案更新为“检查 Locale 推导 acceptLanguage 与 Emulation.setUserAgentOverride”。
- 三轮真机运行（CI-20261221-03，run `50719940810`，head `37f5941`，Chromium 109.0.5414.0 revision 1070054）**全绿**：`E2E 通过：162 个用例，0 skip`；`TestM5E2EStorageStateReuse` PASS 3.10s、`TestM5E2EDeviceAndLocaleEmulation` PASS 2.86s、`TestM5E2EDevicePresetsAndIsolation` PASS 2.93s；staged Chromium selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`（唯一 skip 为 ST16 模型连通性，ST84/ST85 真机通过）。
- 本地验证命令与结果（Windows 开发机）：
  - `go test ./cmd/browsersite -count=1` → 通过；`go test ./internal/browser -run '^TestM5' -count=1` → 通过（无运行时 skip 路径）；`go test ./internal/browser/core ./internal/browser/page ./internal/browser ./internal/selftest -count=1` → 通过；`go build ./...`/`GOARCH=386 go build ./...` → 通过
- 未验证项：本机无 Chromium 109 运行时；真实 109 结果以 SPEC-064/CI 评审回填的 `e2e (chromium109, windows)` 日志为准（三轮 run `50719940810` 已回填）；20 轮 `-race` 压测与 Win7 真机归后续/release gate。
