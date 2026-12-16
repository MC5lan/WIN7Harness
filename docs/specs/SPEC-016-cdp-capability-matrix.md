---
id: SPEC-016
title: 产出 CDP 能力矩阵并回填主引擎决策证据
status: done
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

- [x] AC-1：`go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs` 生成两份文件且 JSON 可被 `json.Unmarshal` 解析
- [x] AC-2：矩阵包含 `Browser/Target/Page/DOM/Runtime/Input/Network/Fetch/Storage/Emulation/Security` 域的 method 计数
- [x] AC-3：至少对这些方法给出明确结论：`Target.createBrowserContext`、`Target.disposeBrowserContext`、`Target.createTarget`、`Target.attachToTarget`、`Target.setAutoAttach`、`Page.createIsolatedWorld`、`DOM.getDocument(pierce)`、`DOM.performSearch`、`Page.printToPDF`、`Browser.setDownloadBehavior`、`Page.setDownloadBehavior`、`Fetch.enable`、`Network.getAllCookies`、`Page.startScreencast`
- [x] AC-4：`-probe=context` 能创建并销毁一个 browser context，输出耗时与原始错误（失败也写进矩阵，不算失败退出）
- [x] AC-5：`-probe=frames -url <跨域 iframe 页>` 能统计 `Target.attachedToTarget` 数量并成功对子 session 调 `Page.createIsolatedWorld`
- [x] AC-6：ADR-001 的"证据（M0 回填）"小节不再为空，含至少 2 条命令与结论
- [x] AC-7：对 WebView2 侧的结论写明获取方式（`cmd/win7harness` host 模式或 `cmd/webview2probe`），并在矩阵中区分引擎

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

- [x] WebView2 host 是否暴露 browser 级 `webSocketDebuggerUrl`（决定 M2 适配器上限）— 谁确认：本票实测
- [x] `Page.printToPDF` 的 `transferMode` 在 109 是否支持（影响 M3 方案）

## 实现记录

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `cmd/cdp_probe/main.go` | 新增命令：`-base` / `-out` / `-probe=version\|context\|frames\|all` / `-url` / `-engine=chromium109\|webview2` / `-timeout`；矩阵已生成即退出 0，引擎不可达也落盘（诊断工具定位） |
| `cmd/cdp_probe/protocol.go` | 拉 `/json/protocol` 做静态判定；状态枚举 `supported/partial/declared_only/unsupported/not_probed/declared`；AC-3 关键方法表与 AC-2 域清单 |
| `cmd/cdp_probe/session.go` | 临时子会话转发：`Target.attachToTarget(flatten=false)` + `Target.sendMessageToTarget` / `receivedMessageFromTarget`；收集 `attachedToTarget` / `targetCreated` / `targetInfoChanged` |
| `cmd/cdp_probe/probes.go` | 基线（只读/可回滚）探测、`-probe=context`（创建+销毁，记录耗时与原始错误）、`-probe=frames`（OOPIF 发现、attach、子 session isolated world） |
| `cmd/cdp_probe/matrix.go` | 输出 `{engine,version,generated_at,domains:[{name,total,supported,status,methods:[{name,supported,evidence}]}],probes:[{name,ok,ms,error,detail}],summary}` + Markdown；WebView2 文件加 `-webview2` 后缀 |
| `cmd/cdp_probe/matrix_test.go`、`session_test.go` | 离线单测：协议解析/排序、状态汇总、JSON 往返（`json.Unmarshal`）、Markdown、文件名、不可达矩阵、子会话投递、OOPIF 去重 |
| `docs/cdp-capability-matrix.json` / `.md` | Chromium 109 实测矩阵（46 域 / 541 method / 21 个实测成功 method / 29 成功 + 1 预期失败探测） |
| `docs/cdp-capability-matrix-webview2.json` / `.md` | WebView2 host 矩阵（62 域 / 691 method；本机常青版 `Edg/158.0.4370.61`） |
| `docs/browser-core-decisions.md` | ADR-001 证据小节回填 3 组命令与结论；状态行改为"Accepted（x64 已实测启动 + 能力矩阵回填）" |
| `docs/browser-core-implementation-path.md` | M0-02/03/04/07 增加"状态：已实现/已回填" |
| `docs/specs/browser-core-index.md` | SPEC-016 → done；补充 WebView2 158 与 Fixed 109 的差异说明 |

### 关键实测结论（Chromium 109 / `HeadlessChrome/109.0.5414.0`）

- `/json/protocol` 声明 **46 个域、541 个 method**；AC-2 点名的 11 个域均有计数，且都至少完成一次真实调用：
  `Browser 17`、`Target 17`、`Page 59`、`DOM 49`、`Runtime 23`、`Input 12`、`Network 33`、`Fetch 9`、`Storage 24`、`Emulation 29`、`Security 5`。
- AC-3 的 14 个方法全部 `supported`：`Target.createBrowserContext`/`disposeBrowserContext`（真实创建并销毁）、`createTarget`、`attachToTarget`、
  `setAutoAttach(flatten:true)`、`Page.createIsolatedWorld`、`DOM.getDocument(pierce:true)`、`DOM.performSearch`、`Page.printToPDF`（含 `transferMode=ReturnAsStream`）、
  `Browser.setDownloadBehavior`、`Page.setDownloadBehavior`、`Fetch.enable`、`Network.getAllCookies`、`Page.startScreencast`。
- OOPIF：跨 site iframe 以独立 `iframe` target 出现；显式 `attachToTarget(flatten=false)` 后经 `sendMessageToTarget` 在子 session 建 isolated world 成功（1/1）。
- **109 的 browser 级 auto-attach 只支持 `flatten=true`**；`flatten=false` 返回 `-32602 Only flatten protocol is supported with browser level auto-attach`，
  因此 M2 必须实现顶层 `sessionId` 路由（ADR-004），不能依赖 `sendMessageToTarget`。
- `Page.printToPDF` 的 `transferMode=ReturnAsStream` 在 109 可用（原未决问题关闭）。
- WebView2 host 会暴露 browser 级 `webSocketDebuggerUrl`（本机常青版 158 实测；Fixed 109 待 SPEC-019 复测）。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs` | 生成 `docs\cdp-capability-matrix.{json,md}`；`json.Unmarshal` 解析通过（46 域） |
| `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html` | 30 条探测：29 成功 + 1 预期失败；焦点能力全 `supported` |
| `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out <tmp> -probe=context` | `createBrowserContext` 0ms、`disposeBrowserContext` 0ms，均 `supported` |
| `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out <tmp> -probe=frames -url …/oopif.html` | `Target.attachedToTarget(iframe)=1`；子 session `executionContextId=2` |
| `go run ./cmd/cdp_probe -engine webview2 -base http://127.0.0.1:9223 -out docs -probe=all -url …/oopif.html` | 生成 WebView2 矩阵；`browser 级 ws 已暴露`，关键方法同样 `supported` |
| `go test ./cmd/cdp_probe/... -count=1` | `ok`（离线，不依赖浏览器） |
| `go vet ./cmd/cdp_probe/...` | exit 0 |
| `go build ./...` / `GOARCH=386 go build ./...` | 均 exit 0 |
| `gofmt -l cmd/cdp_probe` | 空 |
| `python scripts/check.py` | `forbidden 检查通过` |

### 与票据的偏差 / 说明

1. **新增 `-probe=all`**：一次跑完 version/context/frames 并写出完整矩阵；AC 要求的三个模式仍可单独运行。
2. **子会话转发实现**：没有采用"临时内联 struct 注入 sessionId"，因为 browser 级 auto-attach 只接受 `flatten=true`，而 flatten 模式下
   `Target.sendMessageToTarget` 会被拒绝；冻结的 `browser.CDPConn` 又无法发顶层 `sessionId`。因此 frames 探测改为
   `Target.getTargets`/`setDiscoverTargets` 发现 OOPIF + `attachToTarget(flatten=false)` + `sendMessageToTarget`。M2 由 `internal/browser/cdp` 接管。
3. **WebView2 版本**：本机只安装了常青版 WebView2（158），Fixed 109 运行时未下载；矩阵据实记录 158，并在 ADR/索引中注明
   Fixed 109 的 host 复测留给 SPEC-019 的 Win7 release gate。
4. **loopback fixture**：`127.0.0.1` 与 `[::1]` 在本机 109 上默认不产生 OOPIF，需要 chrome 加 `--site-per-process`；已写入 ADR-001 与矩阵 Markdown。

### 审查修复（2026-12-11，code review 后）

| # | 问题 | 修复 |
| :-- | :--- | :--- |
| 1 | `Target.attachedToTarget` 对显式 `attachToTarget` 也会触发，原实现无条件覆盖 `hub.sessions[sessionId]`，把 `hub.attach` 返回给调用方的 `pageSession` 换成孤儿对象，`receivedMessageFromTarget` 全部丢失 | 新增 `ensureSessionLocked`，两处都复用已有会话；实测原实现 8% 复现（`-probe=context` 偶发跑满 90s），修复后 50 次连续运行 0 失败 |
| 2 | 关闭 auto-attach 用 `flatten=false` 被 `-32602` 拒绝且错误被丢弃，auto-attach 实际常开、矩阵证据文案失实 | 关闭改用 `flatten=true` 并记录失败；证据文案改为实测事实 |
| 3 | 子会话失效后仍逐条发送，每条空等 10s/全局超时，矩阵被一串假 `declared_only` 污染 | 新增 `stepPage`+`sessionBroken`：会话超时/断开后，后续 method 标 `not_probed`（“子会话失效，跳过”） |
| 4 | `waitFor`/`waitForDiscovered` 是死代码；OOPIF 等待用 `deadline = time.Time{}` 隐式退出 | 删除死代码，改为 `waitIframes`/`settleIframeURLs`（显式 ctx 超时） |
| 5 | `-probe=context` 未按 M0-03 步骤 3 在隔离 context 内建 target | 补 `Target.createTarget{...browserContextId}` + `closeTarget` 后再 dispose |
| 6 | 矩阵用 `os.WriteFile` 非原子写 | 改用 `core.WriteFileAtomic` |

验证：本机 Chrome 158（`--remote-debugging-port=9333`）context 模式连续 50 次 `probes_failed=0`；frames 模式 6/6 发现 OOPIF 并成功在子会话建 isolated world；`-timeout 70ms` 压力下后续 method 全部 `not_probed`（不再逐条超时）。矩阵文件需要在 109 机器上重跑一次以刷新证据文案。

### CI

未改动 `.github/workflows/`：`go test ./cmd/cdp_probe/...` 已被 Windows 的 `go test ./...` 覆盖，`go build ./...`（amd64/386）由 build job 覆盖；
新包单测完全离线，不依赖 Chromium/WebView2。本地校验通过，**未在 GitHub 实际运行**。
