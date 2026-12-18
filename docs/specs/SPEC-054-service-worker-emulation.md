---
id: SPEC-054
title: 支持 Service Worker 控制与离线/限速仿真
status: draft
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

- [ ] AC-1：bypass 开启后 fixture SW 页面的请求绕过 SW 直达网络；unregister 后 `navigator.serviceWorker.getRegistrations()` 为空，且页面重新加载不再被旧 SW 拦截。
- [ ] AC-2：`offline` 下 `longpoll.html` 请求失败且页面状态可观察；`slow-3G` 下请求耗时落在预设区间；自定义数值生效；恢复 neutral 后行为恢复正常。
- [ ] AC-3：只读模式下按 SPEC-049 决策表：unregister 返回 `read_only`；bypass/限速按定稿结论执行；全部拒绝有审计。
- [ ] AC-4：先写失败测试（假 transport）断言参数映射（档位 → latency/throughput 数值）、恢复 neutral、per-session 下发与只读 deny，`-race` 通过。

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

- [ ] 预设档位具体数值（slow-3G/fast-3G 对应 latency/throughput）——实现时按 Chromium 官方 network conditions 基准定稿并写入本票附录。
