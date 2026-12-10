---
id: SPEC-016
title: 产出 CDP 能力矩阵并回填主引擎决策证据
status: ready
priority: P1
depends-on: [SPEC-015]
source:
  - docs/browser-core-requirements.md#FR-0.2
  - docs/browser-core-requirements.md#FR-0.3
  - docs/browser-core-requirements.md#FR-0.4
  - docs/browser-core-requirements.md#FR-0.7
  - docs/browser-core-decisions.md#ADR-001
owner: unassigned
---

# SPEC-016: 产出 CDP 能力矩阵并回填主引擎决策证据

## 背景

M2 是否可行由 109 上 CDP 的实际能力决定：`Target.createBrowserContext`、`Target.setAutoAttach(flatten)`、`Page.createIsolatedWorld`、`DOM.getDocument(pierce)`、`Fetch.*`、`Page.printToPDF` 等。现在没有任何探测代码，`cmd/webview2probe` 只探测 WebView2 host 启动。

## 范围

- 包含：
  - `cmd/cdp_probe/`：`-base`、`-out`、`-probe=version|context|frames`、`-url`
  - 输出 `docs/cdp-capability-matrix.json` 与 `.md`（每域 supported/partial/unsupported + 证据原文片段）
  - 对独立 Chromium 109 与 WebView2 host 各出一份结论
  - 回填 ADR-001 的"证据"小节（命令 + 结论 + 日期）
- 不包含：探测量化性能、生成自动化回归（矩阵是手工/按需运行的诊断工具）

## 验收标准

- [ ] AC-1：`go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs` 生成两份文件且 JSON 可被 `json.Unmarshal` 解析
- [ ] AC-2：矩阵包含 `Browser/Target/Page/DOM/Runtime/Input/Network/Fetch/Storage/Emulation/Security` 域的 method 计数
- [ ] AC-3：至少对这些方法给出明确结论：`Target.createBrowserContext`、`Target.disposeBrowserContext`、`Target.createTarget`、`Target.attachToTarget`、`Target.setAutoAttach`、`Page.createIsolatedWorld`、`DOM.getDocument(pierce)`、`DOM.performSearch`、`Page.printToPDF`、`Browser.setDownloadBehavior`、`Page.setDownloadBehavior`、`Fetch.enable`、`Network.getAllCookies`、`Page.startScreencast`
- [ ] AC-4：`-probe=context` 能创建并销毁一个 browser context，输出耗时与原始错误（失败也写进矩阵，不算失败退出）
- [ ] AC-5：`-probe=frames -url <跨域 iframe 页>` 能统计 `Target.attachedToTarget` 数量并成功对子 session 调 `Page.createIsolatedWorld`
- [ ] AC-6：ADR-001 的"证据（M0 回填）"小节不再为空，含至少 2 条命令与结论
- [ ] AC-7：对 WebView2 侧的结论写明获取方式（`cmd/win7harness` host 模式或 `cmd/webview2probe`），并在矩阵中区分引擎

## 技术说明

- 复用 `internal/browser/ws.go` 与 `internal/browser/cdp.go` 的 `DialCDP`；本票不引入 `internal/browser/cdp`（session 路由在 SPEC-020 之后才建）——若需要子 session，用临时内联 struct 注入 `sessionId`，并在票内注明"临时实现，M2 由 cdp 包接管"。
- 探测顺序：先 `/json/protocol` 静态判定 method 是否存在，再做真实调用；静态存在但调用失败要单独标 `declared_only`。
- 输出格式：`{engine, version, generated_at, domains:[{name,total,methods:[{name,supported,evidence}]}], probes:[{name,ok,ms,error}]}`。

## 依赖与风险

- 依赖：SPEC-015（可启动 109）
- 风险：WebView2 host 的 browser 级 ws 地址不确定，可能只能测 page 级；如不可测，矩阵中该引擎标 `unreachable` 并写原因

## 验证方式

```powershell
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs
Get-Content docs\cdp-capability-matrix.md -TotalCount 40
go test ./cmd/cdp_probe/... -count=1
```

## 未决问题

- [ ] WebView2 host 是否暴露 browser 级 `webSocketDebuggerUrl`（决定 M2 适配器上限）— 谁确认：本票实测
- [ ] `Page.printToPDF` 的 `transferMode` 在 109 是否支持（影响 M3 方案）
