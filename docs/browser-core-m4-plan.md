# 浏览器核心 M4 实施计划（网络 / HAR / Mock / Auth）

- 文档版本：1.0
- 日期：2026-12-18
- 配套：`docs/browser-core-requirements.md`、`docs/browser-core-implementation-path.md`、`docs/browser-core-decisions.md`、`docs/specs/browser-core-index.md`
- 状态：**计划（v1.0，已过需求访谈，待拆票）**。本文件不是验收记录，未完成项一律不勾选
- 排期：单人串行，**10 个工作日**（含 1 天前置 WP0）
- 覆盖：FR-4.1 / FR-4.2 / FR-4.3、M4-01..M4-13、NFR-4/5/6/8

---

## 0. 访谈确认记录（2026-12-18）

本表是 M4 范围与口径的**唯一决策来源**。后续任何章节与本节冲突，以本节为准；变更只能追加新行并注明日期，不覆盖旧行。

| # | 议题 | 决策 | 影响章节 |
| ---: | --- | --- | --- |
| ① | 只读共存 | 沿用 M3 下载先例：`Mode=readonly` 下仅允许被动采集（Network 事件、HAR 导出）与 allow/block 被动拦截；fulfill/Mock、请求改写、Auth 自动应答、SW unregister 一律 deny，返回 `read_only` 结构化错误并写审计。SW bypass 与离线/限速访谈未点名，按保守 deny 设计，WP0 决策表复核（§10-1） | §3 WP0/WP3、§6 |
| ② | 引擎范围 | M4 仅在 Chromium 109 实现；WebView2 对全部 M4 能力返回 `unsupported_capability`（沿用 SPEC-041 能力位模式），不做 WebView2 矩阵实测 | §1.2、§3 WP7 |
| ③ | HAR 策略 | 显式开启：工具/配置 start 后才采集，作用域单 page；停止/关闭时导出。响应体默认采集，单条 1 MiB 上限，超限截断并记 truncation 元数据；文本直存、二进制 base64 | §3 WP2 |
| ④ | 路由/Mock | glob 匹配为主（可选 method/resourceType 过滤）；规则挂 context 级、自动覆盖其下所有 page（含新建 page 与 OOPIF）；会话内临时，重启失效，持久化留给 M7 | §3 WP3 |
| ⑤ | HTTP Auth | 凭据由调用参数传入，仅内存使用，不落盘不进配置；HAR/日志/审计强制脱敏。context 绑定自动应答，同一 realm 重复挑战重试上限（3 次）后放行 401，防死循环 | §3 WP4a |
| ⑥ | 工具面 | 新增两个工具：`browser_har`（start/stop/export，含请求日志查询）与 `browser_network`（路由/Mock/Auth/限速/SW，action 枚举）；工具总数 7→9，记入 M7 工具冻结预算 | §3 WP5 |
| ⑦ | SW/限速 | SW 默认启用，bypass/unregister 为显式 action；限速提供预设档位 + 自定义 latency/download/upload 数值，底层映射 `emulateNetworkConditions` | §3 WP4b |
| ⑧ | fixture 增量 | 新增两类：`api.html` + `/api/*` JSON 端点（Mock/路由/HAR body 断言）；`secure.html` + `/secure` 端点（请求带 Authorization、响应含 Set-Cookie/token 字段，供脱敏断言）。401 复用现有 `/auth/basic`，SW 复用现有 `sw.html` | §3 WP6 |
| ⑨ | 时点与结构 | M3 已彻底完成（2026-12-18 用户确认；index 状态行过时，见 §2.2），M4 立即开启；票据结构为**前置票 → 并行能力票 → 回归/收口票**，编号自 SPEC-049 起 | §3、§4 |

访谈未覆盖、按保守默认设计并在 WP0 决策表复核的项见 §10。

---

## 1. 范围

### 1.1 本阶段交付

| 需求 | 内容 | 对应清单 |
| --- | --- | --- |
| FR-4.1 | `Network` 域采集（请求/响应/失败/重定向、headers、cookies、query、postData、响应体）与 HAR 1.2 生成，生成时强制脱敏 | M4-01..M4-05、M4-12 |
| FR-4.2 | `Fetch` 路由 allow/block/fulfill/continue；Mock（JSON/HTML/文本，状态码/响应头/延迟）；请求改写（URL/method/headers/postData）；只读 guard 集成 | M4-06..M4-08 |
| FR-4.3 | HTTP Auth 自动应答；Service Worker enable/bypass/unregister；离线/限速 | M4-09..M4-11 |
| 工具 | `browser_har` + `browser_network` | M4-12 |
| 测试 | HAR 校验器、Mock 接口、401 登录、SW 页面、离线页 | M4-13 |

### 1.2 明确不做（防止范围蔓延）

- **WebView2**：不实现任何 M4 能力，统一 `unsupported_capability`（访谈 ②）。
- **M5**：`storageState` 读写、Cookie 主动注入、权限授予、设备/UA/时区仿真。M4 的网络事件与 `Network.getAllCookies` 是 M5 的前置，但不提前实现 M5 字段。
- **M6/M7**：trace、录屏、视觉回归、场景 Runner、Mock 规则持久化（YAML/配置文件）。
- 不改变旧 7 个 `browser_*` 工具的名称、参数与 JSON 外壳（NFR-5）。
- 不重建已存在的 fixture（401、SW、慢加载、长轮询，见 §2.1）。

### 1.3 与 M0–M3 的交界

M4 全部建在既有底座之上，不重写：

- browser 级 CDP 连接 + flatten `sessionId` 路由：`internal/browser/cdp/`（SPEC-034）——`Network`/`Fetch` 均按 session 启用，OOPIF 事件天然路由。
- OOPIF 自动纳管：`internal/browser/page/frame_events.go`（SPEC-036）——新 session 出现时路由规则需自动下发。
- 产物路径白名单 + 操作审计：`internal/browser/page/localpath.go`、`core/artifacts.go`（SPEC-042）——HAR 导出直接走 `AuthorizeLocalPath` + `SaveUserArtifact`，不另造路径策略。
- 只读门禁先例：`core/errors.go:49` 的 `CodeReadOnly` 与 SPEC-044 下载 deny 模式——M4 的 deny 项复用 `read_only`，不新造错误码族。
- guard 装配点：`internal/browser/core_adapter.go:419-420,451-455`（`ReadOnly`/`BlockPost`/`updateGuardLocked`）——只读决策表接入既有 guard，不建第二套 guard。
- URL 匹配先例：`page/urlmatch.go:12` `compileURLPattern`（SPEC-025 的 `/regex/`、`*` glob、子串三写法）——路由匹配在其旁新增 `compileRoutePattern`，不改 `waitForURL` 行为。
- 脱敏先例：`page/artifacts.go:162-196` 的 `redactSensitiveText`（SPEC-027）——WP1 将其提炼为共享包并扩展网络字段。
- 有界队列/慢消费者隔离先例：`page/download.go`（SPEC-044）——网络事件队列同模式。
- 能力位声明先例：SPEC-041/043/045——M4 新增能力位，WebView2 fail closed。

---

## 2. 开工基线（2026-12-18 已核对）

### 2.1 仓库事实

| 事实 | 证据 | 对计划的影响 |
| --- | --- | --- |
| 能力矩阵对 M4 域只实测过 `Fetch.enable` 与 `Network.getAllCookies` | `docs/cdp-capability-matrix.md:30-31,105,112` | `Network.enable/getResponseBody/emulateNetworkConditions/setBypassServiceWorker`、`Fetch.failRequest/continueRequest/fulfillRequest/continueWithAuth`、`ServiceWorker.enable/unregister` 均未探测 → WP0 是硬前置 |
| browser 级连接与 sessionId 路由已交付 | `internal/browser/cdp/{conn,session,target}.go`（SPEC-034 done） | 采集与路由按 session 启用，无传输层新工作 |
| fixture 已有真实 401 与 SW | `cmd/browsersite/main.go:230-234,293-307`（`/auth/basic` 挑战、`/sw.js`）；`testdata/browsersite/{auth,sw,longpoll,slow}.html` | WP6 不重建，只补 `api/secure` 两类 |
| 冻结路径已有只读 Fetch 判定先例 | `internal/browser/cdp.go:418` `DecideFetchAction`（仅旧 `CDPConn` 路径使用） | 按 ADR-003 冻结不扩展；M4 在 core/page 层新做，可参考其判定维度 |
| `Network.enable` 风暴下的事件量远超既有域 | download 事件每 page 至多数条；网络事件每导航数十至数百条 | 采集队列必须有界 + 丢弃计数（沿用 SPEC-044 模式），并给单次录制设 entries 上限 |

### 2.2 文档过时注记（不阻塞开工）

用户 2026-12-18 确认：**M3 已彻底完成**，`docs/specs/browser-core-index.md` 状态行与 SPEC-046..048 的勾选落后于实际。本计划不重述 M3 完成内容；index 刷新（含 M3 覆盖表、SPEC-039 的 M3 数据源依赖说明）归 **WP0**，且必须以实际实现证据勾选，不凭本注记代勾。

---

## 3. 工作包与工期

| 编号 | 工作包 | 工期 | 依赖 | 拟合票号 | 主要落点 |
| ---: | --- | ---: | --- | ---: | --- |
| WP0 | 前置：矩阵复核 + 只读决策表 | 1d | — | SPEC-049 | `cmd/cdp_probe`、`docs/cdp-capability-matrix.*`、`docs/specs/browser-core-index.md` |
| WP1 | 共享契约：网络脱敏引擎 | 1d | WP0 | SPEC-050 | 新建 `internal/browser/redact`（只依赖标准库） |
| WP2 | 网络采集 + HAR 1.2 | 2d | WP0、WP1 | SPEC-051 | 新建 `page/har.go`、`core/har.go` |
| WP3 | Fetch 路由 / Mock / 改写 | 2d | WP0、WP1 | SPEC-052 | 新建 `page/route.go`、`core/route.go`、`page/urlmatch.go`（旁路新增） |
| WP4a | HTTP Auth 自动应答 | 0.75d | WP3 | SPEC-053 | `page/route.go`（auth 分支）、`core/route.go` |
| WP4b | SW 控制 + 离线/限速 | 0.75d | WP0 | SPEC-054 | 新建 `page/network_emulation.go` |
| WP5 | 工具面 | 0.75d | WP2..WP4b | SPEC-055 | `internal/tools/browser.go` |
| WP6 | fixture 增量 + M4 E2E | 1.25d | WP2..WP5 | SPEC-056 | `cmd/browsersite/main.go`、`testdata/browsersite/`、`internal/browser/m4_e2e_test.go` |
| WP7 | 收口 | 0.5d | WP6 | SPEC-057 | 能力位、selftest、文档、index |

合计 10 个工作日。每个工作包**先写失败测试，再实现**；没有可观察失败的新测试不算完成。

并行拆票口径（同 M3）：WP2 与 WP3 的落点文件互斥（`har.go` vs `route.go`），可分票并行；WP4b 仅依赖 WP0，可与 WP2/WP3 并行。WP5 的 schema 可先起草，实现收口依赖能力票完成。

### WP0 前置：矩阵复核 + 只读决策表（1d）

- 任务：
  1. 扩展 `cmd/cdp_probe`，在 Chromium 109 上实测 12 个 M4 关键方法：`Network.enable/getResponseBody/emulateNetworkConditions/setBypassServiceWorker`、`Fetch.enable(pattern)/failRequest/continueRequest/fulfillRequest/continueWithAuth`、`ServiceWorker.enable/unregister`，以及 `Fetch.authRequired`/`Fetch.requestPaused` 事件可达性（fixture 用 `api.html`/`auth.html`）；结论回填矩阵生成器与两份矩阵文档（改 `cmd/cdp_probe/matrix.go`，不要只改生成的 md），并追加 ADR-001 补充证据。缺方法时按矩阵结论写明降级路径（参考 `Browser.setDownloadBehavior` 的 M3 先例），不允许静默降级。
  2. 定稿**只读决策表**（能力 × 模式矩阵），访谈 ① 已定的行直接录入；未覆盖行按保守 deny 设计（离线/限速默认 deny，见 §10），表落入本文件附录或票据附录后不再改动。
  3. 定稿 M4 新错误码清单：建议 `har_failed`、`route_failed`、`route_pattern_invalid`、`auth_failed`，其余复用 `read_only`/`unsupported_capability`/`detached`/`canceled`；批准后一次加齐，票内不得散加。
  4. 刷新 `docs/specs/browser-core-index.md` 至 M3 实际完成状态（含 SPEC-046..048 勾选、覆盖表、状态行；SPEC-039 维持 blocked 原状，只解除其 M3 downloads 数据源依赖说明）。
- 验收：12 个方法全部有 `supported/unsupported/partial` 结论且附命令与原始响应；决策表与错误码清单落盘；index 与实际一致。
- 回滚点：纯探测与文档，无产品代码。

### WP1 共享契约：网络脱敏引擎（1d）

- 落点：新建 `internal/browser/redact` 包（只依赖标准库，遵守 ADR-003 依赖方向）；`page/artifacts.go` 的既有脱敏调用改为引用共享包，行为不变。
- 任务：
  1. 从 `page/artifacts.go` 提炼 `redactSensitiveText` 及 HTML/URL 处理为共享函数，补齐需求 §6.3 网络侧必删清单：`Authorization`、`Cookie`、`Set-Cookie`、`X-Auth-Token`、任意 `*token*/*secret*/*password*` 键（header 名与 JSON body 键，大小写不敏感）、URL query 中 `token/sign/key`。
  2. 脱敏在**生成时**执行：HAR 写入、请求日志输出、审计事件、Auth 凭据字段全部经过本包；不提供"保留原文"开关。
  3. 表驱动单测覆盖 §6.3 全部字段 + NFR-6 的 grep 验收（构造含敏感字段的样例事件流，输出后按关键字扫描零命中）。
- 验收：`go test ./internal/browser/redact/... -race` 全绿；既有 SPEC-027 失败产物测试不退化。
- 回滚点：独立包，摘除接线即回滚。

### WP2 网络采集 + HAR 1.2（2d）

- 落点：新建 `internal/browser/page/har.go`（采集器 + 事件聚合）、`internal/browser/core/har.go`（`HAROptions/HARResult/HARRecorder` 类型与能力位）；复用 `cdp.Session` 与 `frame_events.go` 分发模式。
- 任务：
  1. 显式 start/stop：`Network.enable` 按该 page 的 root session 与全部 OOPIF session 开启（采集面 = page 全部 frame，entries 标注 frameId）；stop 或 page 关闭时结束录制。未 start 即 stop、重复 start 返回结构化错误。
  2. 事件聚合：`requestWillBeSent/responseReceived/loadingFailed/loadingFinished`、重定向链；事件队列有界（沿用 SPEC-044 慢消费者隔离），单次录制设 entries 上限（默认 5000，可配置，超限丢最旧并计数告警）。
  3. 响应体：`Network.getResponseBody`，单条 1 MiB 上限，超限截断并记 `_w7hTruncated` 元数据；文本直存、二进制 base64。
  4. HAR 1.2 生成：`log{version,creator,pages,entries}`、timings、`_resourceType`；**写入前过 redact 包**。
  5. 导出：路径必须通过 SPEC-042 `AuthorizeLocalPath` 白名单，经 `SaveUserArtifact` 落盘并写审计；覆盖既有文件走既有防覆盖语义。
- 先写失败测试：假 transport 回放事件流断言 entries/timings/重定向链、body 截断、脱敏字段、entries 上限、未 start 报错。
- 验收：真实 Chromium 下 `api.html`/`secure.html` 导航录制出的 HAR 通过自研校验器（必填字段 + 数值类型 + 条目数一致），且脱敏扫描零命中。
- 回滚点：能力位开关关闭后无任何采集行为。

### WP3 Fetch 路由 / Mock / 请求改写（2d）

- 落点：新建 `internal/browser/page/route.go`、`core/route.go`；`page/urlmatch.go` 旁路新增 `compileRoutePattern`（支持 `**` 跨 `/` 语义，与 `*` 区分），不改 `compileURLPattern` 行为。
- 任务：
  1. 规则模型：`{pattern(glob), method?, resourceType?, action: allow/block/fulfill/continue, fulfill?, rewrite?}`；规则挂 **context 级**，按注册序匹配、首条命中生效，未命中默认放行（不 pause）。规则数量设上限（默认 64），超出结构化报错。
  2. 下发：对 context 下全部现有 session（root + OOPIF）`Fetch.enable`；`Target.attachedToTarget` 新增 session 时自动补发（挂接 SPEC-036 的 auto-attach 钩子）；无规则时禁用 `Fetch` 域，不留空转拦截。
  3. Mock：`Fetch.fulfillRequest{responseCode, headers, body}`，支持延迟（fulfill 前定时）；content-type 由调用方给出或按 body 推断。
  4. 改写：`Fetch.continueRequest{url, method, headers, postData}`，字段缺省表示不改。
  5. 只读 guard：action=fulfill/改写的规则在注册时即返回 `read_only`（fail fast，不留半配置状态）；运行中动态切只读时（`SetGuardPolicy` 先例），已注册的 fulfill/改写规则降级为 block 并写审计，恢复交互模式不自动恢复原规则（需重新注册）。
- 先写失败测试：假 transport 断言 glob `**`/`*` 语义、首条命中、无规则时不启用 Fetch、注册序、只读 deny 与动态降级、慢事件不阻塞 reader。
- 验收：`api.html` 的 `/api/*` 请求可 block/改写/Mock；跨 OOPIF session 的请求同样命中；context 内新建 page 自动生效。
- 回滚点：规则数为 0 时行为与 M3 完全一致。

### WP4a HTTP Auth 自动应答（0.75d）

- 任务：
  1. `Fetch.authRequired` 事件触发 `Fetch.continueWithAuth`；凭据绑定 context（内存，不落盘不进配置），注册/触发均过 redact 包。
  2. 同一 realm 挑战重试上限 3 次，超限后 `continueWithAuth` 空 response 放行 401，不重试、不挂死。
  3. 只读模式下注册即返回 `read_only`。
- 先写失败测试：假 transport 断言事件到应答的调用序列、重试计数、上限放行、只读 deny。
- 验收：真实 `/auth/basic` 正确凭据登录成功、错误凭据 3 次后页面显示 `#need-auth`；任何产物 grep 不到凭据。
- 回滚点：未注册凭据时 `authRequired` 默认 `continueWithAuth`（空），行为等同 M3。

### WP4b SW 控制 + 离线/限速（0.75d）

- 落点：新建 `internal/browser/page/network_emulation.go`。
- 任务：
  1. SW bypass：`Network.setBypassServiceWorker`（per session，矩阵结论先行）；unregister：`ServiceWorker.enable` + `ServiceWorker.unregister`（按 origin）。二者均为显式 action，默认不动 SW；unregister 在只读下一律 deny，bypass 与限速按保守 deny（§10-1）。
  2. 离线/限速：`Network.emulateNetworkConditions`，预设 `offline/slow-3G/fast-3G` + 自定义 `latency/download/upload` 数值字段；支持恢复 neutral；作用域 per context（对其下全部 session 下发）。只读下默认 deny（§10 待 WP0 复核）。
- 先写失败测试：假 transport 断言参数映射与恢复；真实 `sw.html` bypass 后请求不再被 SW 拦截、unregister 后 `navigator.serviceWorker.getRegistrations()` 为空。
- 验收：离线用例下 `longpoll.html` 请求失败且页面状态可观察；限速下请求耗时落在预期档位区间。
- 回滚点：不调用 action 时不触碰这两个 CDP 域。

### WP5 工具面（0.75d）

- 落点：`internal/tools/browser.go` 新增两个工具；旧 7 个不动。
- 任务：
  1. `browser_har`：`{action: start/stop/export/list, target?, path?, include_bodies?}`；`list` 为请求日志查询（分页参数拆票时定稿）。
  2. `browser_network`：`{action: route_add/route_clear/mock/auth/offline/throttle/sw_bypass/sw_unregister, target?, ...}`；每个 action 的只读行为按 WP0 决策表。
  3. schema 写入票据并冻结要点（M7 工具预算记 9/11）；错误输出沿用 `code + target/page/frame` 结构化字段（NFR-8）。
- 先写失败测试：`internal/tools/browser_test.go` 为两个工具各写参数不变式 + 只读 deny + happy path 用例。
- 验收：`go test ./internal/tools -run TestBrowser -count=1` 全绿（含旧 7 工具回归）。
- 回滚点：摘除注册即回滚，无 core 影响。

### WP6 fixture 增量 + M4 E2E（1.25d）

- 落点：`cmd/browsersite/main.go` + `cmd/browsersite/main_test.go`、`testdata/browsersite/{api,secure}.html`、`internal/browser/m4_e2e_test.go`。**不重建** auth/sw/longpoll/slow。
- 用例（表）：

| 用例 | 断言 |
| --- | --- |
| HAR 全链路 | start → 浏览 api/secure/oopif → stop → 导出 → 校验器通过、timings/frameId 齐全 |
| HAR 脱敏 | `/secure` 的 Authorization/Cookie/Set-Cookie/token 字段在 HAR 中零明文 |
| body 截断 | 大响应体截断并带 `_w7hTruncated` |
| Mock/改写 | `/api/*` fulfill 自定义 status/headers/body/delay；改写 URL/method/headers/postData；未匹配放行 |
| 401 Auth | 正确凭据登录成功；错误凭据 3 次后 `#need-auth` |
| SW | bypass 后绕过 SW；unregister 后注册清空 |
| 离线/限速 | offline 请求失败可观察；slow-3G 耗时落区间；恢复 neutral |
| 只读组 | 决策表全部 deny 项返回 `read_only` + 审计；被动项（采集、allow/block、HAR 导出）不受影响 |
| 隔离 | context 级规则对多 page/新 page/OOPIF 全生效；HAR 按 page 不串号 |

- 运行要求：无 Chromium 整包 `t.Skip` 并打印原因（沿用既有模式）。
- 验收：`go test ./internal/browser -run 'TestM4' -race -count=20` 零失败。该 `-count=20` 只证明 M4 新用例稳定，不替代 NFR-2 的全量 flake 基线。
- 回滚点：新增测试与 fixture 独立文件，删除即回滚。

### WP7 收口（0.5d）

- 任务：
  1. 能力位：`chromium109` 声明 M4 能力位（HAR/路由/Auth/仿真），WebView2 全部 `unsupported_capability`（SPEC-041 模式，fail closed）。
  2. selftest 新增至少 2 个 case（浏览器网络冒烟；无 Chromium 时 `skip`），版本文件以开工时实际为准。
  3. 文档同步：`known-limitations.md`（Win7 未验证项、WebView2 缺口）、`GUIDE.md`/`CHANGELOG.md`（两个新工具示例）、`browser-core-index.md`（M4 票据表与覆盖表）、需求文档仅在 §4.3 表格下加一行指向本计划的注记（不改 FR 编号与原文）。
  4. CI：M4 E2E 纳入 `e2e-browser` 的 `-run`/`$required` 与双架构构建由 **stage-ci** 统一评估处理（单票不改 workflow，沿用 M2/M3 口径）。
- 验收：dev gate 汇总达成（见 §6）；`python scripts/check.py` 通过。

---

## 4. 排期（10 个工作日）

| 累计工作日 | 工作包 | 产出 |
| --- | --- | --- |
| 0 – 1 | WP0 | 12 方法矩阵结论 + 只读决策表 + 错误码清单 + index 刷新 |
| 1 – 2 | WP1 | `redact` 共享包 + NFR-6 单测网 |
| 2 – 4 | WP2 | 采集器 + HAR 1.2 生成/导出 |
| 4 – 6 | WP3 | 路由/Mock/改写 + guard 集成 |
| 6 – 6.75 | WP4a | Auth 自动应答 |
| 6.75 – 7.5 | WP4b | SW + 离线/限速 |
| 7.5 – 8.25 | WP5 | `browser_har` + `browser_network` |
| 8.25 – 9.5 | WP6 | fixture 两类 + TestM4 九组 |
| 9.5 – 10 | WP7 | 能力位、selftest、文档、收口 |

WP0 与 WP6 是仅有的两个"没有退路"的包：前者决定能力面是否成立（109 缺方法必须先知道），后者决定能否验收。WP2/WP3 决定 M4 主体，不建议压缩。

---

## 5. 追踪矩阵

| 需求 | 清单 | 工作包 | 测试 | 证据 |
| --- | --- | --- | --- | --- |
| FR-4.1（采集） | M4-01..03 | WP2 | `page/har_test.go`（假 transport） | entries/timings/body 断言输出 |
| FR-4.1（HAR 1.2） | M4-04 | WP2 | `m4_e2e_test.go::HAR全链路` | 校验器报告 + 导出文件 |
| FR-4.1/NFR-6（脱敏） | M4-05 | WP1 | `redact` 表驱动 + E2E::HAR脱敏 | grep 零命中记录 |
| FR-4.2（路由/Mock/改写） | M4-06..08 | WP3 | `page/route_test.go`、E2E::Mock/改写 | fulfill/改写前后请求对照 |
| FR-4.2（只读共存） | — | WP0、WP3 | E2E::只读组 | `read_only` 错误码 + 审计记录 |
| FR-4.3（Auth） | M4-09 | WP4a | `route_test.go` auth 分支、E2E::401 | 登录成功/3 次放行日志 |
| FR-4.3（SW） | M4-10 | WP4b | E2E::SW | getRegistrations 为空 |
| FR-4.3（离线/限速） | M4-11 | WP4b | E2E::离线/限速 | 耗时区间快照 |
| 工具 | M4-12 | WP5 | `internal/tools/browser_test.go` | 9/9 工具回归全绿 |
| 测试 | M4-13 | WP6 | `TestM4` `-count=20` | 20 轮零失败日志 |
| NFR-4 | 双构建 | WP7 | CI 矩阵 | amd64/386 产物 |
| NFR-5 | 旧工具不退化 | WP5 | `TestBrowser` | 全绿输出 |
| NFR-8 | 结构化日志 | WP2、WP3 | 日志字段断言 | 一条 action 日志样本 |

---

## 6. 完成定义（dev gate）

M4 判定完成需同时满足（需求 §8 dev gate = HAR 校验 + Mock + 401）：

1. WP0 前置全绿：12 个方法矩阵结论落盘，缺方法项已写明降级路径；只读决策表与错误码清单定稿；index 与 M3 实际状态一致。
2. HAR：start→浏览→stop→导出全链路通过自研 HAR 1.2 校验器；`/secure` 场景脱敏 grep 零明文；超限响应体带 truncation 元数据。
3. Mock/改写：glob 命中 fulfill（status/headers/body/delay）与 continueRequest 改写生效；未匹配请求正常放行；context 新建 page 与 OOPIF 自动生效。
4. 401：正确凭据自动登录成功；错误凭据 3 次挑战后放行 401；凭据在任何产物中零明文。
5. SW：bypass 生效、unregister 后注册清空；离线/限速档位生效且可恢复 neutral。
6. 只读：决策表 deny 项全部返回 `read_only` + 审计；被动项不受影响。
7. 工具：`browser_har`/`browser_network` schema 定稿；旧 7 工具回归全绿（7→9，M7 预算记 9/11）。
8. `go build ./...` amd64 与 `GOARCH=386` 均通过；`TestM4` `-race -count=20` 零失败；无 Chromium 环境 skip 而非 fail。
9. Win7 真机结果标 `deferred: release gate`（ADR-006），不伪造通过项。

---

## 7. 风险与回滚

| 风险 | 触发信号 | 处置 |
| --- | --- | --- |
| 109 缺 M4 方法（`Browser.setDownloadBehavior` 先例） | WP0 探测返回 unsupported | 按矩阵结论走降级路径并写明（如 `continueWithAuth` 缺 → Auth 票降级为仅返回 401 提示），不静默 |
| `Fetch` 拦截干扰 `Network` 采集时序 | 采集与路由同 session 并存后 HAR 丢条目 | WP2/WP3 约定：无规则不启用 Fetch；集成用例进 WP6 |
| glob `**` 与既有 urlmatch 语义混淆 | 路由误匹配或 waitForURL 回归 | 独立 `compileRoutePattern` + 双侧回归测试 |
| 网络事件风暴压垮 Win7 内存 | 长会话 entries 无限增长 | 有界队列 + 5000 entries 上限 + 丢弃计数告警 |
| 脱敏漏字段 | NFR-6 grep 扫描命中 | WP1 表驱动 + E2E 固定扫描 `/secure` 样例 |
| 动态切只读的规则降级歧义 | 交互中注册的 fulfill 规则在只读下仍生效 | WP3 定死：降级为 block + 审计，恢复不自动还原 |
| SW 缓存污染其他 E2E | TestM4 后用例偶发失败 | SW 用例独立 context/page，结束后 unregister 清理 |
| WebView2 误报支持 | 工具在 webview2 引擎下返回成功 | 能力位 fail closed，工具层先检查能力位 |
| index 刷新凭注记代勾 | WP0 只改文字不看证据 | 刷新必须附实现证据（测试名/命令输出），SPEC-039 除外维持 blocked |

回滚策略：M4 全部新增能力走能力位与规则开关；关闭后行为等价于 M3。`redact`、`har.go`、`route.go`、`network_emulation.go` 均为新增文件，摘除接线即回滚。

---

## 8. 验证命令

前置门禁（WP0）：

```powershell
dist\chromium109\x64\chrome.exe --headless --site-per-process --remote-debugging-port=9222 --user-data-dir=$env:TEMP\w7h109m4 about:blank
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/api.html
```

单包（每完成一步就跑）：

```powershell
go test ./internal/browser/redact/... -race -count=1
go test ./internal/browser/core/... ./internal/browser/page/... -race -count=1
go test ./internal/tools -run TestBrowser -count=1
```

M4 验收：

```powershell
go test ./internal/browser -run 'TestM4' -race -count=20
go test ./... -count=1 -timeout 15m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
python scripts/check.py
```

NFR-6 脱敏扫描（WP1/WP6 随测试执行，不单独留人工步骤）：

```powershell
go test ./internal/browser -run 'TestRedact|TestM4' -count=1 -v
```

---

## 9. 收尾要动的文档

| 文件 | 改动 |
| --- | --- |
| `cmd/cdp_probe/matrix.go` + 两份矩阵文档 | M4 方法结论回填（改生成器，不只改 md） |
| `docs/browser-core-decisions.md` | ADR-009 补充实测证据（WP0 后由 Proposed 转 Accepted） |
| `docs/specs/browser-core-index.md` | M3 状态刷新（WP0）+ M4 票据表/覆盖表（WP7） |
| `docs/browser-core-requirements.md` | 仅 §4.3 下加一行指向本计划的注记，不改 FR 原文 |
| `docs/known-limitations.md` | Win7 未验证项、WebView2 M4 缺口 |
| `GUIDE.md` / `CHANGELOG.md` | `browser_har`/`browser_network` 示例与限制 |

---

## 10. 待确认

已确认项见 §0，不再重复。以下为访谈未覆盖或依赖实测的未知，均不阻塞开工：

1. **只读下的离线/限速与 SW bypass**：已于 2026-12-18 由 SPEC-049 定稿（保守 deny 维持，另补充"恢复 neutral 在只读下允许"）；决策表与差异说明见 `docs/specs/SPEC-049-…-policy.md` 附录 A，落盘后不再改动。
2. **HAR 保留期**：需求 §6.1 归 M6 定义（Q5 建议 7 天），M4 只管导出，不管清理。
3. **selftest 版本文件**：以开工时实际版本文件为准，不预先写死。
4. **`Fetch.enable` 的 patterns/filter 参数形态**：由 SPEC-049 矩阵实测定（结论回填 `docs/cdp-capability-matrix.md` 的 `Fetch.enable` 证据行）。
5. **请求日志查询的分页与上限参数**：`browser_har list` 的参数细节在 SPEC-055 拆票时定稿。
