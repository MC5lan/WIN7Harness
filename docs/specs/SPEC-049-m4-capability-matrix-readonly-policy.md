---
id: SPEC-049
title: 实测 M4 CDP 能力矩阵并定稿只读决策表与错误码
status: ready
priority: P1
depends-on: []
source:
  - docs/browser-core-m4-plan.md
  - docs/browser-core-decisions.md#ADR-009
  - docs/browser-core-requirements.md
  - docs/specs/browser-core-index.md
owner: unassigned
---

# SPEC-049: 实测 M4 CDP 能力矩阵并定稿只读决策表与错误码

## 背景

`browser-core-index.md` §2.6 将 M4 拆票挂起在两件事上：`Fetch`/`Network` 能力矩阵确认、只读 guard 与 `Fetch.fulfill` 的共存方案定稿。现有矩阵对 M4 域只实测过 `Fetch.enable` 与 `Network.getAllCookies`（`docs/cdp-capability-matrix.md:30-31`），其余关键方法均未探测。同时 index 的 M3 状态行已落后于实际完成情况（2026-12-18 用户确认），需要凭证据刷新。本票解除这两项挂起条件，是 SPEC-050..057 的开工资格。

## 范围

- 包含：
  - 扩展 `cmd/cdp_probe`，在真实 Chromium 109 上实测 12 个 M4 关键方法：`Network.enable`、`Network.getResponseBody`、`Network.emulateNetworkConditions`、`Network.setBypassServiceWorker`、`Fetch.enable(pattern)`、`Fetch.failRequest`、`Fetch.continueRequest`、`Fetch.fulfillRequest`、`Fetch.continueWithAuth`、`ServiceWorker.enable`、`ServiceWorker.unregister`，以及 `Fetch.authRequired` / `Fetch.requestPaused` 事件可达性（fixture 用 `api.html` / `auth.html`）。
  - 结论回填矩阵生成器（改 `cmd/cdp_probe/matrix.go`，不得只改生成的 md）与两份矩阵文档；缺方法项写明降级路径，不允许静默降级。
  - 定稿**只读决策表**（能力 × 模式）：m4-plan §0① 已确认的行直接录入；访谈未点名的行（SW bypass、离线/限速）按保守 deny 复核后定稿。决策表落盘后为 SPEC-052/053/054/055 的验收依据。
  - 定稿 M4 新错误码清单：建议 `har_failed`、`route_failed`、`route_pattern_invalid`、`auth_failed`，其余复用 `read_only` / `unsupported_capability` / `detached` / `canceled`；批准后各票一次加齐，票内不得散加。
  - 刷新 `docs/specs/browser-core-index.md` 至 M3 实际完成状态（SPEC-046..048 勾选、覆盖表、状态行），**必须附实现证据**（测试名/命令输出），不凭本票背景注记代勾；`SPEC-039` 维持 blocked，只解除其 M3 downloads 数据源依赖说明。
  - 将矩阵实测结论回填 ADR-009 补充证据，使其由 Proposed 转 Accepted。
- 不包含：
  - 任何 `internal/browser` 产品代码改动。
  - WebView2 侧矩阵实测（ADR-009 明确 M4 仅 Chromium 109）。
  - 决策表与错误码在实现票内的再议（落盘后以本票版本为准）。

## 验收标准

- [ ] AC-1：12 个方法在 Chromium 109 上全部有 `supported / unsupported / partial` 结论，矩阵文档含探测命令与原始响应；`cmd/cdp_probe/matrix.go` 与两份矩阵文档同步再生成，内容一致。
- [ ] AC-2：缺方法项全部写明降级路径与影响票号（例如 `Fetch.continueWithAuth` 缺失时 SPEC-053 的降级形态）。
- [ ] AC-3：只读决策表与错误码清单落盘（票据附录或 m4-plan 附录），决策表与 m4-plan §0 一致或差异逐条列明；SW bypass、离线/限速的只读归属有明确结论。
- [ ] AC-4：`browser-core-index.md` 的 M3 状态行、SPEC-046..048 勾选与覆盖表和实际完成证据一致；`SPEC-039` 状态仍为 blocked。
- [ ] AC-5：ADR-009 追加矩阵实测证据并转 Accepted；ADR-001 证据节补 M4 方法结论。

## 技术说明

- 探测命令基线见 m4-plan §8（Chromium 109 + `--site-per-process`，fixture 站双监听）。
- `Fetch.enable` 的 `patterns` 参数形态（109 是否支持按 pattern 启用）是重点观察项，结论直接决定 SPEC-052 采用服务端过滤还是客户端过滤。
- 矩阵文档由生成器产出（M2 教训：只改 md 会被下次生成覆盖）。

## 依赖与风险

- 依赖：无前置票据；需要本机 Chromium 109 运行时（`scripts/fetch_chromium109.ps1`）与 fixture 站。
- 风险：109 缺方法（`Browser.setDownloadBehavior` 先例）——本票的价值就是提前暴露，缺则走降级路径并写明。

## 验证方式

```powershell
dist\chromium109\x64\chrome.exe --headless --site-per-process --remote-debugging-port=9222 --user-data-dir=$env:TEMP\w7h109m4 about:blank
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/api.html
```

矩阵两份文档 diff 复核；index 与票据文件的状态行人工逐条对照实际证据。

## 未决问题

- [ ] 只读下离线/限速与 SW bypass 的归属（保守 deny 默认）——本票 AC-3 定稿，需用户复核决策表。
