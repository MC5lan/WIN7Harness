---
id: SPEC-049
title: 实测 M4 CDP 能力矩阵并定稿只读决策表与错误码
status: done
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

- [x] AC-1：12 个方法在 Chromium 109 上全部有 `supported / unsupported / partial` 结论，矩阵文档含探测命令与原始响应；`cmd/cdp_probe/matrix.go` 与两份矩阵文档同步再生成，内容一致。
- [x] AC-2：缺方法项全部写明降级路径与影响票号（例如 `Fetch.continueWithAuth` 缺失时 SPEC-053 的降级形态）。
- [x] AC-3：只读决策表与错误码清单落盘（票据附录或 m4-plan 附录），决策表与 m4-plan §0 一致或差异逐条列明；SW bypass、离线/限速的只读归属有明确结论。
- [x] AC-4：`browser-core-index.md` 的 M3 状态行、SPEC-046..048 勾选与覆盖表和实际完成证据一致；`SPEC-039` 状态仍为 blocked。
- [x] AC-5：ADR-009 追加矩阵实测证据并转 Accepted；ADR-001 证据节补 M4 方法结论。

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

- [x] 只读下离线/限速与 SW bypass 的归属——本票 AC-3 定稿（保守 deny 维持），决策表见下方附录 A，待用户复核确认。

## 附录 A：只读决策表（能力 × 模式，2026-12-18 定稿）

> 本表为 SPEC-052/053/054/055 的**只读行为验收依据**，落盘后以本版本为准；与 `docs/browser-core-m4-plan.md` §0① 一致的部分直接录入，访谈未点名的行按保守 deny 复核定稿（差异逐条列明）。deny 一律返回 `read_only` 结构化错误并写审计（沿用 SPEC-044 下载 deny 先例）；动态切只读时已注册的 fulfill/改写规则降级为 block 并写审计，恢复交互模式不自动还原（m4-plan WP3 口径）。

| # | 能力 / 动作 | 交互模式 | 只读模式 | 依据 |
| :-- | :-- | :-- | :-- | :-- |
| R1 | Network 被动采集（Network 事件流） | 允许 | 允许 | 访谈①（被动采集） |
| R2 | HAR 导出（start/stop/export/list） | 允许 | 允许 | 访谈①（HAR 导出属被动产物） |
| R3 | 路由 allow / block（被动拦截） | 允许 | 允许 | 访谈①（allow/block 被动拦截） |
| R4 | 路由 fulfill / Mock 应答 | 允许 | **deny**（`read_only` + 审计） | 访谈① |
| R5 | 请求改写（URL/method/headers/postData） | 允许 | **deny**（`read_only` + 审计） | 访谈① |
| R6 | HTTP Auth 自动应答（`continueWithAuth` ProvideCredentials） | 允许 | **deny**（`read_only` + 审计） | 访谈① |
| R7 | SW unregister | 允许 | **deny**（`read_only` + 审计） | 访谈① |
| R8 | SW bypass（`Network.setBypassServiceWorker`） | 允许 | **deny**（保守） | 访谈未点名，按 §10-1 保守 deny，本票定稿 |
| R9 | 离线（`emulateNetworkConditions` offline=true） | 允许 | **deny**（保守） | 同上 |
| R10 | 限速（latency/download/upload 数值） | 允许 | **deny**（保守） | 同上 |
| R11 | 恢复 neutral（offline=false、清除限速） | 允许 | 允许 | **本票补充**（m4-plan 未点名）：只读切换与清理路径允许恢复默认状态，避免残留半配置的离线/限速；对应 SPEC-052/054 的动态降级实现 |

与 m4-plan §0 的差异说明：R8/R9/R10 为访谈未覆盖项，按 §10-1 的保守默认定稿为 deny，无推翻项；R11 为本票新增的恢复语义（m4-plan §0 未提及），已单列说明。

## 附录 B：M4 错误码清单（2026-12-18 定稿，待用户批准）

> 批准后由 SPEC-051..055 **各自一次加齐**，票内不得散加；本票不写入任何产品错误码（范围明确不改 `internal/browser`）。

| 错误码 | 新增/复用 | 归属票 | 语义 |
| :-- | :-- | :-- | :-- |
| `har_failed` | 新增 | SPEC-051 | 采集/聚合/HAR 生成或导出失败（含校验器拒绝） |
| `route_failed` | 新增 | SPEC-052 | Fetch 路由规则下发/应答（fail/fulfill/continue）失败 |
| `route_pattern_invalid` | 新增 | SPEC-052 | 路由 glob/参数非法，注册前 fail fast |
| `auth_failed` | 新增 | SPEC-053 | Auth 自动应答失败（含重试上限后放行 401 的显式结果） |
| `read_only` | 复用 | SPEC-052/053/054 | 决策表 R4..R10 的 deny 项 |
| `unsupported_capability` | 复用 | SPEC-055 | WebView2 或未声明引擎的 M4 能力 fail closed |
| `detached` | 复用 | SPEC-051..054 | page/frame/session 失效 |
| `canceled` | 复用 | SPEC-051..054 | 调用方取消 |

## 实现记录

- 日期：2026-12-18
- 状态：**done**
- 代码改动（探针工具与 fixture，非产品代码，`internal/browser` 无改动、`.github/workflows/` 未动）：
  - `cmd/cdp_probe/m4.go`（新增）：M4 探测实现——事件路由（requestPaused/authRequired/workerRegistrationUpdated）、12 方法/3 事件实测、`Fetch.enable` patterns 服务端过滤验证、`Fetch.continueWithAuth` Default/ProvideCredentials 双形态，以及 `-probe=m4` 模式。
  - `cmd/cdp_probe/session.go`、`cmd/cdp_probe/matrix.go`、`cmd/cdp_probe/protocol.go`、`cmd/cdp_probe/probes.go`、`cmd/cdp_probe/main.go`：事件路由与 M4 探测接入、矩阵行扩展；配套测试 `cmd/cdp_probe/matrix_test.go`、`cmd/cdp_probe/session_test.go`。
  - `testdata/browsersite/api.html`（新增）：M4 最小桩，含跨域 iframe OOPIF 载体；`cmd/browsersite/main_test.go` 页面清单加 api.html；`testdata/browsersite/README.md` 同步。
  - `docs/browser-core-m4-plan.md` §10 定稿注记；`docs/cdp-capability-matrix.{json,md}` 由生成器再生成（M2 教训：只改 md 会被下次生成覆盖），当前即为最终版。
  - 文档落盘：ADR-009 转 Accepted 并追加 M4 证据（`docs/browser-core-decisions.md`），ADR-001 证据脉络补 M4 方法结论（同文件「## M4 实测补充证据」）；本票附录 A（R1–R11）/附录 B 错误码定稿保持原样；`docs/specs/browser-core-index.md` 与 `docs/specs/index.md` 状态刷新。
- 验证命令与结果：
  - 探测：`go run ./cmd/cdp_probe -base=http://127.0.0.1:9222 -out=docs -probe=all -timeout=5m -url=http://127.0.0.1:18080/api.html`（Chromium 109.0.5414.0 headless `--site-per-process`，fixture 站双监听 18080/18081）→ 全矩阵 **46/47**（唯一失败为预期内 `Target.setAutoAttach(flatten=false)@browser`），M4 关键能力 14 行全部 `supported`。
  - `go test ./cmd/cdp_probe ./cmd/browsersite` → 全部 PASS。
  - gofmt / `go vet` → 无 diff、无告警。
  - M3 E2E 复核（合并 SPEC046 分支后本机复跑）：`W7H_REQUIRE_BROWSER=1 go test ./internal/browser -run 'TestM3E2E' -count=1` → 全 PASS（PDF/Screenshot/Upload，ok 25.291s）；`W7H_REQUIRE_BROWSER=1 go test ./internal/browser -run 'TestM3E2EDownload|TestM3E2ERegression' -count=1` → ok 10.864s。
- AC-2 结论：12 个方法（票据点名的 11 方法 + 事件可达性）在 Chromium 109 上全部 `supported`，**无缺方法项、无需降级路径**。三条设计输入（均为 SPEC-051..055 输入，含 SPEC-051/052/053/054）：① `Fetch.enable` 需显式传 `handleAuthRequests:true` 才发 `authRequired` 事件（SPEC-053）；② Chrome 把成功应答过的 Basic 凭据缓存在 profile 认证缓存，同 realm 不再触发挑战，109 无清除命令（SPEC-053）；③ `ServiceWorker.unregister` 参数名为 `scopeURL`（SPEC-054）。另 `Network.getResponseBody` 在页面未消费响应体时可能返回 No data found——SPEC-051 读取时机需在请求完成后，`Fetch` 响应阶段拦截 + `Fetch.getResponseBody` 为可用回退（SPEC-052）。
- CI 影响：**无**。依据：`cmd/cdp_probe` 是手工诊断工具，不进 CI 回归；本票未新增测试命令、未改运行时与依赖（`internal/browser` 无改动），也未改 `.github/workflows/`。
- 未覆盖项：GitHub Actions 未实跑；Win7 真机 release gate 归 SPEC-019；矩阵结论仅覆盖开发机 Chromium 109 headless。
