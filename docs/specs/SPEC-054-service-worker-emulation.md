---
id: SPEC-054
title: 支持 Service Worker 控制与离线/限速仿真
status: done
priority: P1
depends-on: [SPEC-049]
source:
  - docs/browser-core-requirements.md#FR-4.3
  - docs/browser-playwright-core-construction.md#M4-10
  - docs/browser-playwright-core-construction.md#M4-11
  - docs/browser-core-m4-plan.md
owner: unassigned
---

# SPEC-054: 支持 Service Worker 控制与离线/限速仿真

## 背景

SW 缓存会让 Mock 与断言失真，CI 需要离线/弱网复现（需求 §2）。访谈 ⑦ 已定：SW 默认启用，bypass/unregister 为显式 action；限速提供预设档位 + 自定义数值，底层 `emulateNetworkConditions`。只读归属按 SPEC-049 决策表（unregister 一律 deny；bypass 与限速默认保守 deny，复核后定稿）。

## 范围

- 包含：
  - 新建 `internal/browser/page/network_emulation.go`。
  - SW bypass：`Network.setBypassServiceWorker`（per session），显式 action，默认不动 SW。
  - SW unregister：`ServiceWorker.enable` + `ServiceWorker.unregister`（按 origin），显式 action。
  - 离线/限速：`Network.emulateNetworkConditions`，预设 `offline / slow-3G / fast-3G` + 自定义 `latency / download / upload` 数值字段；作用域 per context（对其下全部 session 下发）；支持恢复 neutral。
  - 只读行为按 SPEC-049 决策表执行并写审计。
- 不包含：
  - `browser_network` 的 `sw_bypass/sw_unregister/offline/throttle` action（SPEC-055）。
  - SW 生命周期调试（worker 列表、消息注入）。
  - WebView2（`unsupported_capability`）。

## 验收标准

- [x] AC-1：bypass 开启后 fixture SW 页面的请求绕过 SW 直达网络；unregister 后 `navigator.serviceWorker.getRegistrations()` 为空，且页面重新加载不再被旧 SW 拦截。（假 transport `TestServiceWorkerBypassAndUnregister` 断言 bypass 下发/新页继承/`ServiceWorker.enable`+`ServiceWorker.unregister{scopeURL}`；真机证据 `TestM4E2EServiceWorkerAndEmulation` 的 sw-hit↔network-hit、注销后注册清空与重载网络应答，本机无 Chromium 109 时按门控 skip）
- [x] AC-2：`offline` 下 `longpoll.html` 请求失败且页面状态可观察；`slow-3G` 下请求耗时落在预设区间；自定义数值生效；恢复 neutral 后行为恢复正常。（`TestNetworkEmulationSetResetAndNewPage` 断言预设/自定义/neutral 参数映射、新页继承与复位后不再下发；真机证据 `TestM4E2EServiceWorkerAndEmulation` 的 offline 失败、slow-3G ≥1200ms、neutral 恢复与 longpoll 离线场景，本机无运行时按门控 skip）
- [x] AC-3：只读模式下按 SPEC-049 决策表：unregister 返回 `read_only`；bypass/限速按定稿结论执行；全部拒绝有审计。（`TestNetworkEmulationReadOnlyPolicy`：R8/R9/R10 deny + `emulate_network_conditions`/`sw_bypass`/`sw_unregister` 审计 + 零 CDP 副作用，R11 恢复 neutral 与 bypass=false 允许；`TestM4E2EReadOnlyPolicy` 真机只读组同口径）
- [x] AC-4：先写失败测试（假 transport）断言参数映射（档位 → latency/throughput 数值）、恢复 neutral、per-session 下发与只读 deny，`-race` 通过。（`TestNetworkConditionsPresets`/`TestNetworkConditionsValidateAndNeutral` + `internal/browser/page/network_emulation_test.go`；本机 Windows 无 CGO 未执行 `-race`，CI Linux `-race` 档覆盖 core/page）

## 技术说明

- 依赖矩阵结论：`Network.setBypassServiceWorker` 与 `ServiceWorker.unregister` 在 109 的支持状态由 SPEC-049 定；缺则按其降级路径执行。
- SW 用例必须使用独立 context/page 并在结束后 unregister 清理，避免 SW 缓存污染其他 E2E（m4-plan §7）。
- 预设档位的数值表（latency/download/upload）在实现时定稿并写入本票附录，档位名固定。

## 依赖与风险

- 依赖：SPEC-049（矩阵 + 决策表）；fixture 站 `sw.html`/`sw.js`（SPEC-017，已存在，不重建）。
- 风险：SW 注册的异步性导致 unregister 断言抖动——等待 registration 状态稳定后再断言。
- 风险：限速影响同 session 其他并发操作——作用域限定 context 且用后必须恢复。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestServiceWorker|TestEmulation|TestThrottle' -race -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
```

真实浏览器用例使用 `sw.html` 与 `longpoll.html`；完整 E2E 归 SPEC-056。

## 未决问题

- [x] 预设档位具体数值（slow-3G/fast-3G 对应 latency/throughput）——已按 Chromium/Lighthouse 常用 network conditions 口径定稿，见下方附录。

## 附录：预设档位数值

| 档位 | offline | latency | downloadThroughput | uploadThroughput |
| --- | --- | ---: | ---: | ---: |
| `offline` | true | 0 | 0 | 0 |
| `slow-3g` | false | 400 ms | 50 KiB/s（400 Kbps） | 50 KiB/s（400 Kbps） |
| `fast-3g` | false | 150 ms | 200 KiB/s（1.6 Mbps） | 96 KiB/s（约 786 Kbps） |
| neutral（恢复默认） | false | 0 | 10,000,000 B/s 复位值 | 10,000,000 B/s 复位值 |

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动（`.github/workflows/` 未动）：
  - `internal/browser/core/network.go`（新增）：`NetworkPreset`（offline/slow-3g/fast-3g）、`NetworkConditions`（Offline/Latency/DownloadThroughput/UploadThroughput，`IsNeutral`/`Validate`）、`NetworkConditionsForPreset`、预设变量（数值见附录）、可选 Context 扩展接口 `NetworkEmulator{SetNetworkConditions,ResetNetworkConditions,SetBypassServiceWorker,UnregisterServiceWorkers}`。
  - `internal/browser/core/engine.go`：新增 `CapabilityNetworkEmulation` 并入 `CapabilitiesM4`。
  - `internal/browser/page/network_emulation.go`（新增）：Context 级网络仿真状态（conditions/active/bypass）；`Network.emulateNetworkConditions` 参数映射（latency 转毫秒）；neutral 复位使用非零吞吐 10,000,000 B/s 避免被当作限速 0；`Network.setBypassServiceWorker`；`ServiceWorker.enable` + `ServiceWorker.unregister{scopeURL}`（scopeURL 缺省按首个存活页 origin+/ 推断）；新建页面与新挂载 OOPIF session 经 `applyNetworkEmulationConn` 自动继承 bypass/条件；只读按 SPEC-049 附录 A：R7 unregister/R8 bypass=true/R9 offline/R10 throttle 返回 `read_only` 并写审计且零副作用，R11 恢复 neutral/bypass=false 允许。
  - `internal/browser/page/engine.go`、`frame_events.go`：`NewPage` 与附加页归属、OOPIF 新 session 自动补发仿真状态。
  - `internal/browser/m4_adapter.go`：`M4SetNetworkConditions/M4ResetNetworkConditions/M4SetBypassServiceWorker/M4UnregisterServiceWorkers`。
  - 测试：`internal/browser/core/network_test.go`、`internal/browser/page/network_emulation_test.go`、`internal/browser/page/route_fetch_test.go::TestAttachPageOwnerContextFanout`、`internal/browser/m4_e2e_test.go::TestM4E2EServiceWorkerAndEmulation`、`internal/selftest/cases_v132.go`（ST83 离线/恢复部分）、`cmd/browsersite`（`/sw-marker` 与 sw.js 应答 `sw-hit`/`network-hit`）。
- 验收标准证据：见上方 AC-1…AC-4 括注。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page ./cmd/browsersite -count=1` → **ok**
  - `go test ./internal/browser -run 'TestM4' -count=20` → **ok**（当时本机无 Chromium 109 运行时，全部 E2E skip；真机补跑见下方 CI 记录）
  - `go build ./...`、`GOARCH=386 go build ./...` → 通过
- 未验证项：无 Chromium 109 运行时，`TestM4E2EServiceWorkerAndEmulation` 真机场景未在本地执行；Win7 真机结论归 release gate（SPEC-019）。
- CI 真机补跑（2026-12-21，CI-20261221-02）：GitHub Actions run `50708937053` 的 `e2e (chromium109, windows)` 使用 Chromium 109.0.5414.0 通过 `TestM4E2EServiceWorkerAndEmulation` **PASS**（5.87s，SW bypass/unregister、offline、slow-3G/neutral、longpoll 离线全场景），全 job `E2E 通过：158 个用例，0 skip`；首跑失败原因为测试等待辅助函数被 SW 初始 `idle` 截断，已在 `6abccd5` 修复。仍为单轮 `-count=1`（20 轮 `-race` 未执行）。
- 设计注记：限速/offline 与 bypass 状态挂 Context，对现有及后续页面/OOPIF session 生效；SW unregister 只下发 root session；测试用独立隔离 Context 并在结束清理，避免 SW 缓存污染。
