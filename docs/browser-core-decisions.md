# 浏览器核心决策记录（ADR）

- 文档版本：1.0
- 日期：2026-12-10
- 配套：`docs/browser-core-requirements.md`、`docs/browser-core-implementation-path.md`
- 状态说明：Proposed = 已决定但未验证；Accepted = 已决定并有实测证据；Superseded = 被替代

| ADR | 标题 | 状态 |
| --- | --- | --- |
| ADR-001 | 主引擎选用独立 Chromium 109，WebView2 降为适配器 | Accepted（x64 已实测启动 + 能力矩阵回填） |
| ADR-002 | Chromium 109 二进制采用"内置随包 + 外部路径覆盖" | Accepted |
| ADR-003 | 新建平行核心包，冻结现有 `manager.go`/`CDPConn` | Accepted |
| ADR-004 | CDP 传输层从"单 target 直连"改为"browser 级连接 + sessionId 路由" | Accepted |
| ADR-005 | engine 开关复用 `BrowserConfig.Engine` 枚举，不新增独立 feature flag 字段 | Accepted |
| ADR-006 | 无 Win7 环境下采用 dev gate / release gate 双门槛 | Accepted |
| ADR-007 | Trace/录屏产物默认存帧序列，WebM 编码作为可选增强 | Accepted（2026-12-21，落地口径 ADR-011；1080p/60s 基线见文末稳定性实测） |
| ADR-008 | 32 位 Win7 不提供独立 Chromium，改由 WebView2 x86 承担 | Accepted（官方源实测） |
| ADR-009 | M4 网络能力口径：仅 Chromium 109、只读被动、显式 HAR 与两个新工具 | Accepted（2026-12-18 SPEC-049 Chromium 109 实测回填） |

---

## ADR-001 主引擎选用独立 Chromium 109，WebView2 降为适配器

### 背景

现有实现同时支持 `webview2`（`third_party/go-webview2` 自建 host）与 `chrome`/`edge`/`cdp_url`（外部进程）。目标是 Playwright 级能力，核心依赖 `Target.createBrowserContext`、`Target.setAutoAttach(flatten)`、`Fetch`、`Page.printToPDF` 等域。

### 决策

主引擎为独立 Chromium 109（Win7 最后可用版本）；WebView2 只保留三种用途：登录窗口、轻量抓取、兼容回退。两者都实现 `core.Engine` 接口，WebView2 适配器允许能力缺失（返回 `ErrUnsupportedCapability`）。

### 理由

1. WebView2 的 `createBrowserContext` 支持情况不受我们控制，且 Fixed Version 109 无法升级。
2. 独立 Chromium 可自由控制 profile、启动参数、下载目录、权限。
3. 两者共用 CDP，适配器成本低。

### 后果

- 发布包体积 +200MB 左右（x64 运行时 zip 约 192MB，展开更大）。
- 需要处理 Chromium BSD 许可披露，并在 README 写明 109 无安全更新。
- 32 位 Win7 拿不到官方 Chromium，只能走 WebView2（见 ADR-008）。
- `engine=webview2` 仍可用，但 M2–M7 新能力不保证在 WebView2 上可用。

### 证据（M0 回填）

- x64 运行时：官方快照 revision `1070054`，`chrome.exe` FileVersion `109.0.5414.0`；
  启动后 `GET /json/version` 返回 `{"Browser":"HeadlessChrome/109.0.5414.0","Protocol-Version":"1.3"}`。
- 对照：`1070525` 的构建是 `110.0.5415.0`——V8 分支号不能用来推断里程碑，
  必须读 chrome.exe 版本资源（fetch 脚本已内置版本闸门）。
- 能力矩阵（2026-12-11，落盘 `docs/cdp-capability-matrix.{json,md}`）：
  - 命令：`dist\chromium109\x64\chrome.exe --headless --site-per-process --remote-debugging-port=9222 --user-data-dir=%TEMP%\w7h109 about:blank`，
    然后 `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html`。
  - 结论：`/json/protocol` 声明 46 个域、541 个 method；14 个关键方法全部 `supported`，包括
    `Target.createBrowserContext` / `disposeBrowserContext`（真实创建并销毁）、`Target.setAutoAttach(flatten:true)`、
    `Page.createIsolatedWorld`、`DOM.getDocument(pierce:true)`、`Page.printToPDF`（含 `transferMode=ReturnAsStream`）、
    `Fetch.enable`、`Network.getAllCookies`、`Page.startScreencast`。
  - OOPIF：跨 site iframe 会作为独立 `iframe` target 出现在 `targetCreated` / `Target.getTargets`；
    `Target.attachToTarget(flatten=false)` 后经 `Target.sendMessageToTarget` 在子 session 建 isolated world 成功（1/1）。
    本机 loopback fixture（`127.0.0.1` vs `[::1]`）需要 chrome 加 `--site-per-process` 才产生 OOPIF。
  - browser 级 auto-attach 在 109 **只接受 flatten=true**（`flatten=false` 返回
    `-32602 Only flatten protocol is supported with browser level auto-attach`）→ M2 必须实现顶层 `sessionId` 路由（ADR-004），
    不能依赖 `sendMessageToTarget`。
  - `Page.printToPDF` 的 `transferMode=ReturnAsStream` 在 109 可用（原未决问题关闭）。
- WebView2 侧（2026-12-11，落盘 `docs/cdp-capability-matrix-webview2.{json,md}`）：
  - 命令：`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS="--remote-debugging-port=9223 --remote-debugging-address=127.0.0.1"` 启动
    `cmd/webview2probe -runtime <dir>`，再 `go run ./cmd/cdp_probe -engine webview2 -base http://127.0.0.1:9223 -out docs -probe=all -url ...`。
  - 结论：go-webview2 host **会暴露 browser 级 `webSocketDebuggerUrl`**；本机为常青版 `Edg/158.0.4370.61`（非 Fixed 109），
    关键方法同样全部 `supported`。Fixed 109 运行时用 `scripts/fetch_webview2.ps1` 获取后在 Win7 侧复测（SPEC-019）。

---

## ADR-002 Chromium 109 分发：内置 + 外部路径可覆盖

### 决策

默认从 `third_party/chromium109/runtime/<arch>/` 取（发布时 stage 到 `dist/chromium109/<arch>/`）；`BrowserConfig.ExecutablePath` 优先级最高，允许用户指定其它路径。二进制不入库，沿用 `.gitignore` 忽略模式（与 `/third_party/webview2/runtime/` 同策略）。

### 理由

- Win7 现场常常离线，首次下载不可靠。
- 内部测试/客户可能已有受管 Chromium，需要覆盖。
- 与既有 WebView2 分发先例一致（`scripts/fetch_webview2.ps1` + `scripts/stage_webview2.ps1`）。

### 后果

- 新增 `scripts/fetch_chromium109.ps1`、`scripts/stage_chromium109.ps1`、`third_party/chromium109/README.md` 与 `LICENSE`。
- 解析顺序固定为：`ExecutablePath` > `WIN7H_CHROMIUM109_DIR` > 发布布局 `<exeDir>/chromium109/x64` > 仓库布局 `third_party/chromium109/runtime/<revision>/x64` > 未找到报错（`ErrNotFound`，含期望路径与 fetch 命令）。
- 钉死值：revision `1070054`、版本 `109.0.5414.0`、zip SHA256 `21796533…e19d`；换版本必须同步脚本、README 与本 ADR。

### 待确认

- 无（原 Q2 已由 ADR-008 关闭：官方无 x86 构建，不单独发布 chromium109-x86）。

---

## ADR-003 新建平行核心包，冻结现有 manager/CDPConn

### 背景

`internal/browser/manager.go` 36KB，`CDPConn` 无 session 概念。若原地重构，M1 期间旧工具存在回归风险；若全量拆分，M0–M1 无法交付可用切片。

### 决策

```
internal/browser/core     ← 接口层，只依赖标准库
internal/browser/cdp      ← 传输层（复用 ws.go，加 sessionId 路由）
internal/browser/chromium ← 进程与 profile
internal/browser/locator  ← 选择器注入与 actionability
internal/browser/page     ← Page/Frame/事件/产物
```

旧的 `manager.go`/`cdp.go`/`snapshot.go`/`ws.go` **冻结**：只接受 bugfix，不再加新能力。`internal/tools` 在 M1-17/18 一次性切到 `core`；其余 4 个工具（tabs/downloads/export_table/close）在 M2 再接。

### 依赖方向（评审检查项）

- `core` 不得 import `cdp`/`chromium`/`net/http`/`internal/tools`。
- 实现包只依赖 `core` 接口。
- `tools` 依赖 `core`，不依赖具体实现（由 `core.NewEngine` 工厂装配）。

### 后果

- 双轨期约 6 周（M1–M2），期间新增浏览器能力只进新包。
- `internal/browser/core/fake` 提供 fake engine，使上层可单测。

---

## ADR-004 CDP 传输层改为 browser 级连接 + sessionId 路由

### 背景

现有 `DialCDP(wsURL)` 连的是 page 级 ws，`Call` 不带 `sessionId`，也无 `Target.*` 调用（已核对 `internal/browser/cdp.go`）。M2 的多 context、OOPIF、多 page 并行都依赖 flatten 会话。

### 决策

新增 `internal/browser/cdp`：

- 连接层：优先连 browser 级 `webSocketDebuggerUrl`（来自 `/json/version`）。
- `Session`：持有 `sessionID`，`Call` 自动注入 `sessionId`。
- 事件路由：`Target.attachedToTarget` → 新建 Session 并派发给订阅者；`Target.detachedFromTarget` → 关闭并失效句柄。
- 保留 page 级直连作为降级路径（`cdp_url` 引擎仍走旧 `CDPConn`）。

### 理由

- 只有 browser 级连接能同时管理多 target 与多 context。
- 保留 page 级兼容，避免破坏 `engine=cdp_url` 用户。

### 后果

- 事件分发需要有界队列，避免 Win7 内存压力下积压。
- 测试需覆盖：伪造 `/json/version` + ws 服务端（扩展现有 `cdp_test.go` 的 mock 方式）。

### 补充证据（2026-12-15，M2 实测）

- 协议前提：Chromium 109 的 browser 级 auto-attach 只接受 `flatten=true`，`flatten=false` 返回 `-32602 Only flatten protocol is supported with browser level auto-attach`；实测见 `docs/cdp-capability-matrix.md` 与 ADR-001 证据。
- 传输层实现：`internal/browser/cdp/conn.go` 从 `/json/version` 建立单条 browser 级连接，为子会话命令注入顶层 `sessionId`，并按 `sessionId` 路由事件；`session.go` 处理 attach/detach/断连并使待决与后续调用返回 `detached`；`target.go` 固定使用 `flatten:true`。
- 自动化验证：`internal/browser/cdp/session_test.go` 与 `target_test.go` 覆盖 sessionId 注入、乱序响应、并发 attach 幂等、事件隔离、队列溢出、detach/断连失效及 Context/Target 参数；`internal/browser/cdp/e2e_windows_test.go` 在 Chromium 109 上完成 browser 级连接、attach、`Runtime.evaluate("1+1")` 与 detach 冒烟。SPEC-034 记录对应 race 单测与真实 E2E 均通过。
- M2 端到端结果：`internal/browser/m2_e2e_test.go` 的 7 组场景覆盖 Context 隔离、跨域 OOPIF、open/closed shadow、句柄重试、能力缺失 fail closed 与 2 Context + 4 Page 并行；`go test ./internal/browser -run 'TestM2' -race -count=20 -timeout 20m` 零失败、无 race 报告（124.645s），`-count=1 -v` 7/7 通过（8.551s），无 Chromium 环境整包 SKIP（见 `docs/specs/SPEC-040-m2-regression-suite.md`）。
- 限制：上述结果来自 Windows 11 开发机上的 Chromium 109；并行峰值 WorkingSet 约 535.8 MiB 仅为开发机观察，不构成 Win7 4GB 达标证据，Win7 真机结论仍归 SPEC-019 release gate。

---

## ADR-005 engine 开关复用 `BrowserConfig.Engine` 枚举

### 决策

不新增 `feature_flag` 字段，直接扩展 `Engine` 取值：`auto | webview2 | chromium109 | chrome | edge | cdp_url`。默认 `auto` 保持现有探测顺序，`chromium109` 需显式指定（灰度）。

### 理由

- `internal/core/config_validate.go:307` 已有枚举白名单，扩展一处即可。
- 避免两个开关造成"engine=webview2 但 flag=on"的组合歧义。

### 后果

- 配置校验需新增用例；非 Windows 平台 `chromium109` 返回 `ErrUnsupportedPlatform`（与 `manager_other.go` 现有行为一致）。
- 回滚 = 配置改回 `webview2`，无需回退代码。

---

## ADR-006 无 Win7 环境下的双门槛验收

### 背景

已确认当前无 Win7 SP1 真机/VM，开发侧只能 Win10/11。

### 决策

| 门槛 | 内容 |
| --- | --- |
| dev gate（每里程碑） | Win10/11 上 Chromium 109 跑 fixture；`go build ./...` amd64 + `GOARCH=386 go build ./...`；`go test ./...`；`cmd/cdp_probe` 矩阵更新 |
| release gate（发布前一次） | 用户侧 Win7 SP1 x86/x64 执行 `scripts/win7_validation.ps1` 并归档；浏览器冒烟仅在 x64 加 `-BrowserSmoke`，x86 的浏览器证据走 WebView2（ADR-008），不要对 386 产物执行 `-BrowserSmoke` 并期待 `pass` |

### 理由

- 不阻塞开发，同时保留真实兼容证据链。
- 386 编译 + 同版本 Chromium 能提前暴露大部分架构相关问题（句柄大小、`int` 溢出、路径编码）。

### 后果

- 每个里程碑的验收表把"Win7 32/64 通过"标记为 **deferred（release gate）**，不再作为完成条件。
- 发布说明必须写明本版本在 Win7 上的验证日期与报告文件名。

---

## ADR-007 Trace/录屏产物默认存帧序列

### 状态

Accepted（2026-12-21，M6 实施定稿；落地口径见 ADR-011：默认保存 PNG 帧序列 zip + `index.json` + 离线 `viewer.html`，WebM 仅在调用方显式提供 `FFmpegPath` 时由外部 ffmpeg 编码，不内置 ffmpeg）

### 决策草案

`Page.startScreencast` 帧默认存 PNG 序列 + `index.json`（时间戳/序号/size）；WebM 编码作为可选增强包（内置 ffmpeg 或用户提供），不作为默认依赖。

### 理由

- Win7 上打包 ffmpeg 增加体积与杀软误报面。
- 帧序列对失败复现已够用，且可用现有图像工具做视觉回归。

### 待验证

M6 实测帧率与磁盘占用（1080p、60s）。

---

## ADR-008 32 位 Win7 不提供独立 Chromium，改由 WebView2 x86 承担

### 背景

原计划是"独立 Chromium 109，Win7 SP1 32/64 位都能用"。SPEC-015 施工时对官方源做了实测。

### 实测证据

| 检查 | 结果 |
| :--- | :--- |
| `chromium-browser-snapshots/Win_x86/LAST_CHANGE` | `NoSuchKey`（桶里没有该前缀） |
| `Win_x86/1070054/chrome-win.zip`、`1070723`、`1070804` | 全部 `404` |
| `Win_x64/1070054/chrome-win.zip` | `200`，201,714,520 字节 |
| `Win_x64/1070525` 的 chrome.exe | `110.0.5415.0`（不是 109） |
| `Win_x64/1070054` 的 chrome.exe | `109.0.5414.0`（M109 分支点 1070088 之前） |

### 决策

| 平台 | 引擎 |
| :--- | :--- |
| Win7 SP1 **x64** | 独立 Chromium 109（revision 1070054） |
| Win7 SP1 **x86** | WebView2 Fixed Version 109.0.1518.78（x86 包，已有 fetch/stage 脚本） |
| Win10/11 | 同 x64 路径，可用 `ExecutablePath` 覆盖成任意 Chrome/Chromium |

`engine=chromium109` 在 386 进程中不提供能力，解析时直接返回
`ErrUnsupportedArch` 并提示改用 WebView2，不静默降级。

### 理由

1. 官方快照桶没有 32 位 Windows 构建，第三方 32 位 Chromium 109 需要额外许可与来源审查，收益不抵成本。
2. WebView2 x86 109 已随包分发并被现有登录窗口使用，32 位场景（登录、轻量抓取）本就够用。
3. 32 位 Win7 内存上限低，跑 OOPIF/多 context 本就不现实；把它留给 WebView2 更稳。

### 后果

- requirements 的 NFR-3 与 FR-0.1 明确"x64 用 Chromium、x86 用 WebView2"。
- M2 的 Context/OOPIF 能力在 32 位上不承诺；验收矩阵只在 x64 上跑 Chromium 用例。
- 如果将来确实需要 32 位 OOPIF，必须先解决"32 位 Chromium 109 的合法来源"，
  那是新 ADR，不在本计划内。

---

## ADR-009 M4 网络能力口径：仅 Chromium 109、只读被动、显式 HAR 与两个新工具

### 背景

`docs/specs/browser-core-index.md` §2.6 将 M4 拆票挂起，等待两件事：`Fetch`/`Network` 能力矩阵确认、只读 guard 与 `Fetch.fulfill` 的共存方案定稿。2026-12-18 的 M4 需求访谈（记录于 `docs/browser-core-m4-plan.md` §0）对九个主题逐一定稿，本 ADR 固化其中跨里程碑有效的口径；实现细节与工期见 m4-plan。

### 决策

| 议题 | 决策 |
| --- | --- |
| 只读共存 | `Mode=readonly` 下仅允许被动采集（Network 事件、HAR 导出）与 allow/block 被动拦截；fulfill/Mock、请求改写、Auth 自动应答、SW unregister 一律 deny，返回 `read_only` 并写审计（沿用 SPEC-044 下载 deny 先例）；SW bypass 与离线/限速按保守 deny 设计，待 SPEC-049 决策表复核 |
| 引擎范围 | M4 仅在 Chromium 109 实现；WebView2 全部 M4 能力返回 `unsupported_capability`（SPEC-041 能力位模式），不做 WebView2 矩阵实测 |
| HAR 策略 | 显式开启，作用域单 page，停止/关闭时导出；响应体默认采集、单条 1 MiB 上限，超限截断并记 truncation 元数据 |
| 路由/Mock | glob 匹配为主（可选 method/resourceType 过滤）；规则挂 context 级、自动覆盖其下全部 page 与 OOPIF；会话内临时，持久化留给 M7 |
| HTTP Auth | 凭据由调用参数传入、仅内存使用，不落盘不进配置；HAR/日志/审计强制脱敏；context 绑定自动应答，重复挑战 3 次上限后放行 401 |
| 工具面 | 新增 `browser_har` 与 `browser_network` 两个工具（总数 7→9，记入 M7 工具冻结预算） |
| SW/限速 | SW 默认启用，bypass/unregister 为显式 action；限速预设档位 + 自定义 latency/download/upload 数值 |

### 理由

1. 只读被动口径与安全/合规场景"只读=零写入零注入"的期望一致，且复用 `CodeReadOnly` 与既有 guard 装配点，不建第二套判定。
2. WebView2 的 `Fetch`/`Network` 行为不受我们控制且 Fixed 109 无法升级，纳入范围只会扩大测试面而不增加可用能力（同 ADR-001 的 WebView2 降级逻辑）。
3. HAR 显式开启 + 有界采集避免长会话内存压力（Win7 4GB 约束，NFR-9 同源风险）。
4. 凭据不落盘与"脱敏在生成时执行"（需求 §6.3）共同保证 NFR-6 无须依赖导出端自律。

### 后果

- M4 拆票为前置（矩阵实测 + 只读决策表）→ 并行能力票 → 回归/收口，编号自 SPEC-049 起，见 m4-plan §3。
- 旧 7 个 `browser_*` 工具不动（NFR-5）；M7 的 11 个 Agent 工具预算占用记 9。
- 需求 §6.2 的"只读模式扩展为对 `Fetch.fulfill` 的同步约束"按本 ADR 的 deny 口径落地。

### 证据（2026-12-18 SPEC-049 回填）

- **探测命令**：Chrome `dist\chromium109\x64\chrome.exe --headless --site-per-process --remote-debugging-port=9222 --user-data-dir=%TEMP%\w7h109m4 about:blank`（109.0.5414.0），fixture 站 `cmd/browsersite` 双监听 18080/18081；探测 `go run ./cmd/cdp_probe -base=http://127.0.0.1:9222 -out=docs -probe=all -timeout=5m -url=http://127.0.0.1:18080/api.html`（矩阵头部已含该命令）。
- **结论**：全矩阵探测 **46/47**，唯一失败为预期内的 `Target.setAutoAttach(flatten=false)@browser`（109 仅支持 `flatten=true`，M2 已知行为）。**12 个方法 + 3 个事件**（`Fetch.requestPaused`、`Fetch.authRequired`、`ServiceWorker.workerRegistrationUpdated`）在 Chromium 109 上全部 `supported`，M4 关键能力 14 行全部 `supported`，完整证据见 `docs/cdp-capability-matrix.{json,md}`：
  - `Network.enable`：requestWillBeSent=5、responseReceived=5、loadingFinished=4，页面 `__apiState=done`。
  - `Network.getResponseBody`：requestId=29936.3（/sw.js）返回 body=283 字节、base64=false（直读成功）。
  - `Network.emulateNetworkConditions`：latency/download/upload 数值被接受；offline=true 导航失败 errorText=net::ERR_INTERNET_DISCONNECTED；已恢复 neutral。
  - `Network.setBypassServiceWorker`：bypass true/false 均被接受（行为级效果归 SPEC-054 E2E）。
  - `Fetch.enable(patterns)`：patterns=[{urlPattern:*/sw.js*, requestStage:Request}] 下仅 /sw.js 触发 requestPaused（文档未暂停）→ **109 支持服务端 pattern 过滤**（回答 m4-plan §10-4：SPEC-052 可依赖服务端过滤）。
  - `Fetch.continueRequest` / `Fetch.fulfillRequest`（fulfill 200 mock 后页面呈现 #w7h-mock）/ `Fetch.failRequest`（BlockedByClient → loadingFailed net::ERR_BLOCKED_BY_CLIENT）全部可用。
  - `Fetch.authRequired(event)` 可达（realm=browsersite source=Server）。
  - `Fetch.continueWithAuth`：Default 放行 401 与 ProvideCredentials(user/pass) → 200 #protected 两形态均验证。
  - `ServiceWorker.enable` + `ServiceWorker.workerRegistrationUpdated`（scope=http://127.0.0.1:18080/）可达；`ServiceWorker.unregister` 后 getRegistrations()=0。
- **三条实测发现（SPEC-051..055 设计输入）**：
  - ① `Fetch.enable` 需显式传 `handleAuthRequests:true` 才发 `Fetch.authRequired` 事件，否则不发（SPEC-053）。
  - ② Chrome 把成功应答过的 Basic 凭据缓存在 profile 认证缓存，同 realm 不再触发挑战，109 无清除命令（SPEC-053 设计输入）。
  - ③ `ServiceWorker.unregister` 参数名为 `scopeURL`（SPEC-054）。另 `Network.getResponseBody` 在页面未消费响应体时可能返回 No data found——SPEC-051 读取时机需在请求完成后，`Fetch` 响应阶段拦截 + `Fetch.getResponseBody` 为可用回退（SPEC-052）。
- **AC-2 结论**：12 个方法（票据点名的 11 方法 + 事件可达性）在 109 上全部 supported，**无缺方法项、无需降级路径**。

---

## ADR-010 M5 存储态与仿真口径：仅 Chromium 109、Context 级可选扩展、storageState 显式文件与权限默认拒绝

### 背景

M5 需要交付 Cookie/localStorage/sessionStorage 读写、storageState 保存/加载与登录态复用、设备/UA/语言/时区/地理位置/颜色方案/CPU 仿真与权限授予/重置（FR-5.1/5.2、M5-01..M5-13）。`Context` 接口已在 M1/M2 冻结，`ContextOptions` 已有 `StorageState/Viewport/Permissions/Locale/TimezoneID` 预留字段（M2 AC-7 拒绝）；M5 的实现口径记录于 `docs/browser-core-m5-plan.md` §0，并固化跨里程碑有效部分于本 ADR。

### 决策

| 议题 | 决策 |
| --- | --- |
| 引擎范围 | 仅 Chromium 109 实现；新增 `CapabilityStorage`/`CapabilityEmulation` 并入 `CapabilitiesM5`，仅由 `chromium109` 声明；WebView2/未声明引擎 fail closed（`unsupported_capability`） |
| 接口形态 | 不改冻结 `Context` 签名，新增可选扩展 `CookieStore`、`StorageStateManager`、`EmulationController`、`PermissionManager`（Context 级）与 `WebStoragePage`（Page 级）；`ContextOptions` 仅追加字段（UserAgent/AcceptLanguage/Platform/Geolocation/ColorScheme/ReducedMotion/CPUThrottlingRate 等）；新增可选传输接口 `BrowserCaller` 承载 browser-level `Storage.*`/`Browser.grantPermissions` |
| 登录态策略 | 持久 profile 只给登录窗口；业务 Context 用临时隔离 Context + StorageState。storageState 显式导出/加载：默认 Playwright JSON，另支持 Cookie JSON/Netscape；Cookie 用 `Storage.*` + `browserContextId` 作用当前 Context；localStorage 对已有匹配 origin 直接 JS 写入，无匹配页/无页 origin 经 `Page.addScriptToEvaluateOnNewDocument` 在文档脚本执行前注入 |
| 敏感数据与 DPAPI | 凭据/状态值不进入日志、审计或错误消息；storageState 文件默认明文（文档警示敏感），可选 Windows DPAPI 加密（`Encrypt=true`，仅当前用户/机器可解；非 Windows `unsupported_capability`） |
| 文件策略 | storageState 文件保存/加载复用 SPEC-042 `LocalPathPolicy`（白名单、链接逃逸、防覆盖、读路径限制）与 `LocalFileStorageState` 审计；只读模式下文件保存/加载拒绝（`read_only`），内存 StorageState 与上下文配置 API（Cookie/WebStorage/仿真/权限）允许 |
| 仿真/权限 | 仿真参数经 ContextOptions 在创建时下发 root session 并在新页继承，运行时 `EmulationController` 更新已有页 root session 与后续新页；网络限速复用 M4 `NetworkEmulator`；设备预设固定 3 个（`iphone-13`/`pixel-5`/`win7-small`）；权限默认拒绝，仅显式 `Permissions`/`GrantPermissions` 才发 `Browser.grantPermissions`，`ResetPermissions` 复位，名称仅支持 geolocation/notifications/clipboard-read/clipboard-write |
| 工具范围 | 不新增模型工具（`browser_storage`/`browser_emulate` 仍归 M7 冻结预算 11 个）；旧 7 个与 M4 两工具不变 |

### 理由

1. 可选扩展接口与能力位沿用 M2–M4 先例，避免改冻结接口签名，同时保持 WebView2 fail closed。
2. Cookie 用 browser-level `Storage.*` + `browserContextId` 可在无页面时导入并在多 Context 间严格隔离；localStorage 用 `addScriptToEvaluateOnNewDocument` 对齐浏览器"文档脚本前可见"语义，规避 about:blank 会话上 `DOMStorage` 的 origin 访问限制（真机首跑已验证）。
3. storageState 文件按敏感资料治理：白名单/防覆盖/审计复用既有统一门禁，DPAPI 作为 Windows 可选增强；不把凭据写入日志/审计，避免 NFR-6 风险。
4. 权限默认拒绝与 4 个白名单映射限制攻击面；仿真只作用于 root session，限制明确写入文档。

### 后果

- M5 拆票顺序为 SPEC-058 契约 → SPEC-059 Cookie → SPEC-060 StorageState/DPAPI → SPEC-061 仿真 → SPEC-062 权限 → SPEC-063 fixture/E2E → SPEC-064 收尾，见 `docs/browser-core-m5-plan.md` §3。
- 仿真作用于 top-level root session，OOPIF 子 session 不单独补发；完整 device registry 与全量权限枚举不在 M5 范围。
- Win7 SP1 真机结论仍 `deferred: release gate`（ADR-006/SPEC-019）；20 轮 `-race` 压测不作为已达成声明。

---

## ADR-011 M6 Trace/录屏/视觉回归口径：仅 Chromium 109、可选 Page 扩展、生成时脱敏与显式审批

### 背景

M6 需要交付 FR-6.1..FR-6.4 / M6-01..M6-11：Trace 事件模型与每步截图/DOM/console/网络摘要、zip 与离线查看器、强制脱敏、`Page.startScreencast` 帧捕获与可选 WebM、按 locator clip 的视觉回归（baseline/diff/阈值/审批）、失败自动归档 screenshot/trace/video/HAR。`Context`/`Page` 接口自 M1 冻结，按 M4/M5 先例以可选扩展接口与能力位交付；工具预算维持 9/11，M6 不新增模型工具。

### 决策

| 议题 | 决策 |
| --- | --- |
| 引擎与能力位 | 仅 Chromium 109 实现；新增 `CapabilityTrace`/`CapabilityVideo`/`CapabilityVisual` 并入 `CapabilitiesM6`，仅由 `chromium109` 声明；WebView2/未声明引擎 fail closed（`unsupported_capability`）；失败自动归档扩展仅在声明 `CapabilityTrace` 的引擎启用，旧引擎行为与 `artifacts.json` 不变 |
| 接口形态 | 不改冻结 `Page` 签名，新增 Page 级可选扩展 `TraceRecorder`（`StartTrace/StopTrace/ExportTrace`）、`ScreencastRecorder`（`StartScreencast/StopScreencast/ExportScreencast`）、`VisualRegression`（`CaptureLocator/CompareVisual/ApproveBaseline`）；新增稳定错误码 `trace_failed`/`invalid_trace`/`video_failed`/`invalid_video`/`visual_failed`/`invalid_visual` 与产物 `trace`/`video`/`baseline`/`diff`、本地动作 `trace`/`video`/`visual_baseline`/`visual_diff` |
| Trace 口径 | 时间线 `action.start/action.end/navigation/load/domcontentloaded/console/pageerror/dialog`；每个 locator 动作步骤（结束态含失败）采集 PNG 截图 + 脱敏 DOM 摘要 + console 尾部 + 网络计数/摘要；网络摘要仅记录方法/脱敏 URL/resourceType/状态/MIME/耗时/长度/脱敏错误，不存请求头/响应体；默认有界 `MaxEvents=2000`/`MaxSteps=200`/`MaxNetworkEntries=500`（上限 10000/2000/5000）超限丢新计数；zip 含 `trace.json`、转义内嵌 JSON 的离线 `viewer.html`、`steps/` 文件；显式导出走白名单/防覆盖/只读拒绝/`trace` 审计，要求先 `stop` |
| Trace 脱敏（NFR-6） | 在采集/生成时强制脱敏、不可关闭：URL `redact.URL`，标题/console/pageerror/错误文本/Meta/Selector/StepName `redact.Text`，DOM `redact.DOMExcerpt`（移除 input value/password/textarea 内容并对文本/属性过 `redact.Text`）；viewer 内嵌 JSON 转义 `<`/`>`/`&` 且动态渲染用 `textContent`；截图像素不做 OCR/内容擦除（文档限制） |
| 录屏与 WebM（ADR-007 定稿） | `Page.startScreencast` 默认 PNG（`format=png`），有界内存 `MaxFrames=300`/`MaxBytes=64MiB`（上限 2000/256MiB、`EveryNthFrame` 1..60），逐帧异步 `Page.screencastFrameAck` 短超时；`ExportScreencast` 默认 zip 含 `frames/%06d.<ext>`、`index.json`（序号/时间戳/offset_ms/文件名/MIME/字节/帧元数据/摘要）与离线帧播放器 `viewer.html`；可选 `WebMPath` 必须同时提供显式 `FFmpegPath`（不内置/不下载 ffmpeg、不默认查 PATH），由外部 ffmpeg 从帧序列编码 libvpx-vp9 WebM，缺参 `invalid_video`/编码失败 `video_failed`；无帧导出 `video_failed` |
| 视觉回归口径 | `core/visual.go` 纯 Go PNG 解码/像素 diff/阈值/差分图（最大 4096 维度、32MiB 文件、像素上限）；`PixelThreshold` 0..255 单像素最大通道绝对差容忍；`Matched = !DimensionMismatch && (DiffPixels <= MaxDiffPixels || DiffRatio <= MaxDiffRatio)`（两个容忍上限任一满足，默认全 0 精确匹配）；尺寸不一致始终 mismatch 并生成最大画布差分图（红色差异/灰度其余）。`CaptureLocator` 复用 `Locator.perform` 匹配/actionability 与 `Screenshot` clip，clip 为文档坐标整数对齐并读取顶层 scroll；`CompareVisual` 先读白名单 baseline（缺失 `visual_failed` 提示审批），mismatch 且提供 `DiffPath` 时经 `SaveUserArtifact(ArtifactDiff)` 写差分图，匹配不写文件；`ApproveBaseline` 是唯一创建/更新 baseline 的审批入口（要求非空 `Approver`，同目录临时文件 + `os.Rename` 原子替换并返回 `Replaced/PreviousSHA256`），compare 永不改 baseline |
| 失败自动归档 | 声明 `CapabilityTrace` 时 `CaptureFailureArtifacts` 在既有 screenshot/DOM/console 外 best-effort 追加：`trace.zip`（活动/已停止 Trace 快照不打断录制，否则最小合法失败 trace）、`har.har`（活动 HAR 通过队列 marker 生成非停止快照；已停止用终结文档；否则最小合法空 entries HAR 1.2）、`video.zip`（Screencast 已有帧则保存快照不打断录制，无帧省略）；`Artifacts` 追加 `trace`/`trace_error`/`video`/`video_error`/`har`/`har_error` 可选字段；单类失败只记脱敏错误、不改变原动作错误；自动归档位于失败产物目录并按 `ArtifactsRetentionDays` 清理，显式导出产物由用户管理 |
| 路径与只读 | 显式 trace/video/visual_diff 写入与 visual_baseline 读写在只读模式拒绝（`read_only`），全部走 `LocalPathPolicy` 白名单/规范化/链接逃逸/防覆盖/用户产物不得落入失败目录/固定字段审计；仅 `ApproveBaseline` 在策略判定与二次解析同路径后允许显式原子替换既有 baseline；失败自动归档写入内部失败产物目录，只读模式仍允许作为证据 |
| 工具范围 | 不新增模型工具（`browser_trace` 等仍归 M7；浏览器工具预算维持 9/11）；旧 9 个工具行为不变 |

### 理由

1. 可选扩展接口 + 能力位沿用 M2–M5 先例，不改冻结接口、保持 WebView2 fail closed；失败归档仅按 `CapabilityTrace` 启用使旧引擎行为与既有测试零回归。
2. Trace/录屏/视觉产物统一复用 SPEC-042 产物记录、白名单、只读、防覆盖与审计，避免另造文件治理；生成时脱敏复用 `internal/browser/redact`（SPEC-050），不依赖导出端自律。
3. 不内置 ffmpeg、不默认执行 PATH 命令，避免 Win7 分发体积与杀软面；帧序列 + 离线 HTML 查看器已满足失败复现，WebM 作为显式外部增强。
4. `ApproveBaseline` 作为唯一显式覆盖入口（原子替换）解决 baseline 更新与防覆盖策略冲突；compare 不自动更新避免静默漂移。
5. 失败自动归档通过非停止快照与最小合法回退保证「一键拿到 trace+截图+HAR」；所有上限/内存约束有界并如实记入限制。

### 后果

- M6 拆票顺序为 SPEC-065 契约 → SPEC-066 Trace → SPEC-067 录屏/WebM → SPEC-068 视觉回归 → SPEC-069 失败归档 → SPEC-070 fixture/E2E → SPEC-071 收尾，见 `docs/browser-core-m6-plan.md` §3。
- Trace 只对 locator 动作建立步骤；页面级动作（goto/reload 等）以导航/load 事件进入时间线；OOPIF 网络纳入摘要。显式 trace/video/baseline/diff 只读拒绝；失败目录自动归档受保留期清理。
- 截图像素不做敏感内容打码；WebM 依赖外部 ffmpeg；1080p/60s 帧率与磁盘占用未测；Win7 SP1 真机与 20 轮 `-race` 仍 `deferred: release gate`/未执行。

---

## M3 实测补充证据（2026-12-17，Chromium 109）

> 不修改既有 ADR 原文，仅追加 M3 实现与实测依据。

- **实测条件**：Windows amd64 开发机、Go 1.20.14、本机 `third_party/chromium109/runtime/1070054/x64/chrome.exe`（`HeadlessChrome/109.0.5414.0`）；浏览器测试在非沙箱宿主环境运行（`WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`、`W7H_REQUIRE_BROWSER=1`）。真实 E2E 使用本地 loopback fixture，无外网依赖。Win7 SP1 真机尚未验证，结论不覆盖 Win7 release gate。
- **cdp_probe 实测（`-probe=all -url http://127.0.0.1:18080/oopif.html`，Chrome 以 `--site-per-process` 启动）**：生成矩阵 `probes_ok=35/36`（唯一失败为预期内的 `Target.setAutoAttach(flatten=false)@browser` — 109 仅接受 `flatten=true`）。关键 M3 方法：
  - `Page.setInterceptFileChooserDialog` = `supported`（`enabled=true` 后恢复 `false`）；`DOM.setFileInputFiles` = `supported`（用临时文件与 objectId 写入后 `input.files.length=1`，随后清理 input/objectId）。
  - `Browser.setDownloadBehavior` = `supported`（`allowAndName` + 临时 `downloadPath` + `eventsEnabled=true`，随后恢复 `default/false`）；`Page.setDownloadBehavior` = `supported`（deprecated API，`allow` + 临时目录后被接受并恢复 `default`）。
  - `Page.printToPDF` = `supported`（默认参数与 `transferMode=ReturnAsStream` 均可用）；`Page.getLayoutMetrics` = `supported`（`cssContentSize` 优先并回退 `contentSize`）；`Page.captureScreenshot` = `supported`（当前视口 PNG 返回真实 PNG 头；`clip 16x16 + captureBeyondViewport=true` 被接受）。
  - 事件 `Page.fileChooserOpened`、`Browser.downloadWillBegin`、`Browser.downloadProgress` 在 `/json/protocol` 声明存在，矩阵标记为 `declared` 并明确“事件，未触发”，不把声明写成实测支持。完整方法与事件证据见 `docs/cdp-capability-matrix.json/.md`。
- **选择依据与实测结果**：
  - **下载策略**：优先 `Browser.setDownloadBehavior(allowAndName, eventsEnabled=true)`，失败才回退 deprecated `Page.setDownloadBehavior(allow)`；这是让多 Page/Context 归属、进度事件与防同名覆盖在同一上下文可用的最小路径。`TestM3E2EDownload` 在真实 Chromium 109 观察到 `willBegin + 多次 progress + completed`，独立读取 4MiB/1MiB 文件比对大小与 SHA256，并验证同 Context 其他 Page 与同名第二次下载不覆盖；`TestM3E2ERegression` 验证 512KiB 流式下载与 `Page.Downloads()` 记录可读。
  - **PDF 策略**：`Page.printToPDF` 使用 `transferMode=ReturnAsStream`，以 64KiB `IO.read` 分块和独立 5 秒上下文的 `IO.close` 读取/关闭；目标同目录临时文件校验 `%PDF-` 头、字节数与 SHA256 后无覆盖发布。`TestM3E2EPDF` 实测 A4 4 页、`pageRanges=2-3` 2 页、Letter 纸张盒、页眉页脚/背景开关与白名单/目录联接/只读拒绝；`TestM3E2ERegression` 实测单页 `%PDF-` 与产物一致。
  - **截图策略**：`FullPage` 用 `Page.getLayoutMetrics` 的 CSS 内容尺寸向上取整并传 `captureBeyondViewport=true` 与 clip；`Clip` 按页面文档坐标（CSS 像素）直接传 clip + `captureBeyondViewport=true`（由 `getBoundingClientRect()` 构造时需加上 `window.scrollX/scrollY`）；默认当前视口保持 `captureBeyondViewport=false` 且无 clip，保证 SPEC-027 失败截图路径不回退。顶层 `Scale` 仅用于全页缩放（0/1 默认 1），非全页且未设置 `Clip` 时传其他值返回 `invalid_screenshot`；`Clip.Scale` 0 默认 1 且忽略顶层 `Scale`。实测 Chromium 109（DPR=1/2）中 clip 输出像素 = CSS 尺寸 × DPR × scale（如 120×80、DPR2、scale1 → 240×160；scale2 → 480×320），因此 `TestM3E2EScreenshot` 断言全页 `scrollWidth/scrollHeight × DPR`、元素边界 × DPR × scale，并采样底部标记像素确认完整滚动内容；另在 scrollY=100 时以 `getBoundingClientRect()+scrollX/scrollY` 构造页面坐标 clip，验证滚动后仍截到目标元素；fake 协议测试断言 `Page.captureScreenshot` 的 clip/captureBeyondViewport/quality/scale 参数与非法视口 Scale 拒绝，`Page.getLayoutMetrics` 失败文案指向实际 method。
  - **上传与安全策略**：`Upload` 使用 `Page.setInterceptFileChooserDialog` + `Page.fileChooserOpened` + 目标 session 的 `DOM.setFileInputFiles`，对所有来源先做白名单、只读、大小/类型/扩展名与二次解析校验；`TestM3E2EUpload` 12 个子场景在真实 Chromium 109 通过（含隐藏 input、多文件、非 multiple 拒绝无部分赋值、frame/shadow/OOPIF、junction 逃逸与只读拒绝），`TestM3E2ERegression` 另外验证上传内容回读与审计。
  - **能力边界**：M3 增强能力分别由 `CapabilityFileUpload`、`CapabilityPDF`、`CapabilityScreenshot` 声明，且 `CapabilitiesM3` 仅由 `chromium109` 装配；WebView2/未声明引擎返回 `unsupported_capability`，默认失败截图无需新能力位。`CapabilityScreenshot` 针对 FullPage/Clip/非 1 scale 等增强选项 fail closed，不关闭旧视口 PNG/JPEG 路径。
  - **产物与保留口径**：下载、PDF、截图统一复用 SPEC-042 的 `ArtifactRecord`（绝对路径、实际字节数、SHA256）、路径白名单、只读守卫和固定字段审计；用户产物与失败产物根分离，`TestUserArtifactsSurviveFailureArtifactRetention`、`TestPDFUserFileSurvivesFailureArtifactsRetention`、`TestScreenshotSaveArtifactAuditPolicyAndRetention`、`TestM3E2ERegression` 均在失败产物清理后验证用户产物仍存在。上传快照不复制来源文件内容。
  - **自检与回归**：新增 ST80（全页截图落盘 + 单页 PDF）与 ST81（文件上传回读 + 128KiB 流式下载校验），在有 Chromium 109 时执行通过，无运行时按既有 skip 判定返回原因；总自检用例数 81。
- **未覆盖/限制**：本次未在 Win7 SP1 x64/x86 真机执行或归档（仍由 SPEC-019 release gate 用户侧执行）；未新增 M5 设备仿真、M6 图像差异/录屏、M7 模型工具；本地 `TestM3E2EPDF/.../symlink` 子用例因账户无创建符号链接权限 skip（junction 与白名单外目录逃逸已验证）。

---

## M4 实测补充证据（2026-12-18，Chromium 109）

> 不修改既有 ADR 原文，仅追加 M4（SPEC-049）实现与实测依据；只读决策表（R1–R11）与错误码清单已定稿于 `docs/specs/SPEC-049-m4-capability-matrix-readonly-policy.md` 附录 A/B。

- **实测条件**：Windows amd64 开发机、Chromium 109.0.5414.0 headless（`--site-per-process`）；fixture 站 `cmd/browsersite` 双监听 18080/18081，M4 使用新增最小桩 `testdata/browsersite/api.html`（含跨域 iframe OOPIF 载体）。矩阵结论仅覆盖开发机 Chromium 109 headless，Win7 真机归 SPEC-019 release gate。
- **命令**：`go run ./cmd/cdp_probe -base=http://127.0.0.1:9222 -out=docs -probe=all -timeout=5m -url=http://127.0.0.1:18080/api.html`（矩阵头部已含）。全矩阵探测 **46/47**，唯一失败为预期内的 `Target.setAutoAttach(flatten=false)@browser`（109 仅接受 `flatten=true`，M2 已知行为）。
- **M4 方法结论（14 行全部 `supported`，完整矩阵见 `docs/cdp-capability-matrix.{json,md}`）**：
  - `Network.enable`：requestWillBeSent=5、responseReceived=5、loadingFinished=4，页面 `__apiState=done`。
  - `Network.getResponseBody`：requestId=29936.3（/sw.js）返回 body=283 字节、base64=false（直读成功）。
  - `Network.emulateNetworkConditions`：latency/download/upload 数值被接受；offline=true 导航失败 errorText=net::ERR_INTERNET_DISCONNECTED；已恢复 neutral。
  - `Network.setBypassServiceWorker`：bypass true/false 均被接受（行为级效果归 SPEC-054 E2E）。
  - `Fetch.enable(patterns)`：patterns=[{urlPattern:*/sw.js*, requestStage:Request}] 下仅 /sw.js 触发 requestPaused（文档未暂停）→ 109 支持服务端 pattern 过滤，SPEC-052 可依赖。
  - `Fetch.continueRequest` / `Fetch.fulfillRequest`（fulfill 200 mock 后页面呈现 #w7h-mock）/ `Fetch.failRequest`（BlockedByClient → loadingFailed net::ERR_BLOCKED_BY_CLIENT）全部可用。
  - `Fetch.authRequired(event)` 可达（realm=browsersite source=Server）。
  - `Fetch.continueWithAuth`：Default 放行 401 与 ProvideCredentials(user/pass) → 200 #protected 两形态均验证。
  - `ServiceWorker.enable` + `ServiceWorker.workerRegistrationUpdated`（scope=http://127.0.0.1:18080/）可达；`ServiceWorker.unregister` 后 getRegistrations()=0。
  - **AC-2 结论**：12 个方法 + 3 个事件全部 supported，无缺方法项、无降级路径。
- **三条实测发现（SPEC-051..055 设计输入）**：① `Fetch.enable` 需显式传 `handleAuthRequests:true` 才发 `authRequired` 事件（SPEC-053）；② Chrome 把成功应答过的 Basic 凭据缓存在 profile 认证缓存，同 realm 不再触发挑战，109 无清除命令（SPEC-053）；③ `ServiceWorker.unregister` 参数名为 `scopeURL`（SPEC-054）。另 `Network.getResponseBody` 在页面未消费响应体时可能返回 No data found——SPEC-051 读取时机需在请求完成后，`Fetch` 响应阶段拦截 + `Fetch.getResponseBody` 为可用回退（SPEC-052）。

---

## M5 实测补充证据（2026-12-21，Chromium 109）

> 不修改既有 ADR 原文，仅追加 M5（SPEC-058..064）实现与实测依据；ADR-010 的存储态/仿真口径以本补充证据为最终真机校验结果。本轮未重新生成 `docs/cdp-capability-matrix.{json,md}`（M5 用到的方法通过真实 E2E/ST84/ST85 间接验证可用，矩阵状态仍以既有声明/实测为准）。

- **实测条件**：GitHub Actions `e2e (chromium109, windows)`（windows runner，Chromium 109.0.5414.0，revision 1070054，缓存恢复 `third_party/chromium109/runtime/1070054/x64/chrome.exe`，`W7H_REQUIRE_BROWSER=1` 零 Skip 门禁）；最终 run `50719940810`（run_number 441，head `37f5941`，e2e job 03:16:04Z–03:20:13Z）。本地 Windows 开发机无 Chromium 109 运行时/CGO，仅执行单测、假传输测试、双架构构建与 skip 路径。Win7 SP1 真机尚未验证，结论不覆盖 release gate。
- **E2E 结果（真实 Chromium 109.0.5414.0）**：
  - `E2E 通过：162 个用例，0 skip`（含 M4 五组回归与新增三组 M5 E2E）。
  - `TestM5E2EStorageStateReuse` **PASS 3.10s**：`Storage.setCookies/getCookies/clearCookies` + `browserContextId` 在隔离 Context 生效；`document.cookie` 与 `/m5/echo` 的 Cookie 头可见；`WebStoragePage` localStorage/sessionStorage CRUD；`ExportStorageState`/`ImportStorageState` 跨 Context 复用（Cookie + localStorage）；明文与 Windows DPAPI 文件保存/加载（密文不含明文、往返一致）、越界路径与覆盖拒绝；Context C 隔离不泄漏；Context D 从 DPAPI 文件导入生效。ST84 真机通过。
  - `TestM5E2EDeviceAndLocaleEmulation` **PASS 2.86s**：Viewport 400×300 DPR2 mobile/touch 下 `innerWidth/innerHeight/DPR/touch` 生效且 PNG 截图解码为 800×600；UA/platform/Locale（`zh-CN`，无显式 `AcceptLanguage` 时由 `Locale` 推导）/Timezone `Asia/Shanghai`/ColorScheme dark/ReducedMotion reduce 在 `__emuState` 生效；`/m5/echo` 返回 `accept-language` 含 zh-cn 与 UA；geolocation 权限 granted 且坐标 31.2304/121.4737；运行时 `SetViewport`/`SetUserAgent`/`SetLocale`/`SetTimezone`/`SetEmulatedMedia`/`SetGeolocation`/`SetCPUThrottlingRate` 生效与复位，`SetLocale("en-US")` 后 `Intl.DateTimeFormat().resolvedOptions().locale` 立即为 `en-US` 且重载后 `navigator.language` 为 `en-US`、UA/viewport/timezone 继承，`/m5/echo` 运行时 `accept-language` 含 en-us；`ResetPermissions` 后 `navigator.permissions` 回到 `prompt`；M4 离线/恢复回归通过。
  - `TestM5E2EDevicePresetsAndIsolation` **PASS 2.93s**：`iphone-13`/`pixel-5`/`win7-small` 预设的 viewport/DPR/UA/platform/touch 在真实 Chromium 生效；StorageState 与 Permissions 不跨 Context 泄漏。
  - 既有回归：M4 五组 E2E 全部 PASS（HAR 3.09s、Route+Mock/改写 3.10s、Auth 5.23s、SW/离线/限速 5.81s、只读 2.71s）；`TestBrowser` 旧工具回归 PASS。
- **自检结果**：CI `selftest (windows)` job（无 Chromium 109）ST84/ST85 `[跳过]`、`PASS=76 FAIL=0 SKIP=9 TOTAL=85`；run `50719940810` 的 Win7 脚本步骤 staged Chromium 109 实跑 selftest `selftest: ran=True exit=0 PASS=84 FAIL=0 SKIP=1 TOTAL=85`（唯一 skip 为未配置模型的 ST16，ST84/ST85 真机通过），`browser_smoke=pass version=109.0.5414.0 (file_version)`、`smoke_ok=True`（PNG 1280x800，29087 字节，356ms）。
- **真机迭代发现与修复（均为测试/仿真语义问题，无降级路径）**：
  1. `DOMStorage.clear` 在 about:blank 页面会话报 `Security origin cannot access local storage`（首轮 run `50715689260`，`TestM5E2EStorageStateReuse`/ST84）→ 放弃 DOMStorage 方案：匹配 origin 的已有页直接 JS 写入，无匹配页/无页按 origin 挂起 `Page.addScriptToEvaluateOnNewDocument` 初始化脚本，在导航文档脚本执行前写入 localStorage，load 后 `Page.removeScriptToEvaluateOnNewDocument` 并清 pending（`a809620`）。
  2. 移动仿真下 `emulation.html` 的长 JSON `<pre>` 行触发 shrink-to-fit，使 `innerWidth/innerHeight` 放大 4 倍（400→1600、390→1560）→ fixture CSS 宽度/换行/overflow 约束（`a809620`）。
  3. CI 独立二进制无系统 zoneinfo 时 `time.LoadLocation("Asia/Shanghai")` 失败 → `core/emulation.go` 空白导入 `time/tzdata`（`a809620`）。
  4. Chromium 109 的 `Emulation.setLocaleOverride` 只更新 ICU 默认 locale（`Intl`/`Date`），不改变 `navigator.language`/`navigator.languages`；后者由 `Emulation.setUserAgentOverride` 的 `acceptLanguage` 在文档创建时读取并由 `NavigatorLanguage` 缓存，运行时覆盖不刷新已加载文档缓存（二轮 run `50717795687` 的 `TestM5E2EDeviceAndLocaleEmulation` 2.54s 失败与 ST85 失败）→ `AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`（显式 `AcceptLanguage` 优先），运行时 `SetLocale` 依次下发 `setUserAgentOverride`（当前 UA/platform + 有效 acceptLanguage）与 `setLocaleOverride`，清空 locale 时复位覆盖；E2E 改为断言 `Intl` 即时 `en-US`、请求头即时更新、重载后 `navigator.language` 为 `en-US`（`37f5941`）。
- **限制与未验证**：仿真仅作用于 top-level root session（OOPIF 子 session 不单独补发）；运行时 `SetLocale` 后已加载页面的 `navigator.language` 需重载/新页刷新；storageState 默认明文、DPAPI 仅 Windows 当前用户/机器可解；权限仅 4 个映射名、默认拒绝；`TestM5E2E -race -count=20` 20 轮稳定性压测未执行；Win7 SP1 x64/x86 真机未验证（`deferred: release gate`，SPEC-019/ADR-006）；未宣称 4GB 内存目标达标。

---

## M6 实测补充证据（2026-12-21，Chromium 109）

> 不修改既有 ADR 原文，仅追加 M6（SPEC-065..071）实现与实测依据；ADR-007 状态与落地口径以 ADR-011 为准。

- **实测条件**：GitHub Actions `e2e (chromium109, windows)`（Windows runner，Chromium 109.0.5414.0，revision 1070054，缓存恢复 `third_party/chromium109/runtime/1070054/x64/chrome.exe`，`W7H_REQUIRE_BROWSER=1` 零 Skip 门禁）；最终 run `50729138433`（run_number 444，head `13b66f1`，e2e job 04:35:23Z–04:39:48Z）。本地 Windows 开发机无 Chromium 109 运行时/CGO，仅执行假传输/内存 PNG 单测、双架构构建与 skip 路径。Win7 SP1 真机未验证，结论不覆盖 release gate。
- **E2E 结果（真实 Chromium 109.0.5414.0）**：
  - `E2E 通过：168 个用例，0 skip`（含 M2–M5 既有回归与新增三组 M6 E2E）。
  - `TestM6E2ETraceAndViewer` **PASS 2.84s**：`trace.html` 重载 + 点击动作（`StepName/Meta`）后 `StartTrace`/`StopTrace`/`ExportTrace` 产出 zip，`trace.json` 通过 `ValidateTraceDocument`，步骤含可解码 PNG 截图与脱敏 DOM 文件，时间线含 `action.start/action.end/console/navigation/load`，网络摘要包含 `/m5/echo` 且 URL `token=[REDACTED]`；`viewer.html` 含 W7H Trace Viewer/步骤名/相对图片引用/无外链；zip 全部文本条目无 `TRACE-*SECRET-M6` 明文；白名单外路径 `path_not_allowed`。
  - `TestM6E2EScreencastAndVideo` **PASS 3.27s**：`screencast.html` 活动 rAF 动画下 `Page.startScreencast` 真实产帧（默认 PNG），`StopScreencast` 调用 `Page.stopScreencast`；`video.zip` 含合法 `index.json`、`frames/` 可解码 PNG 帧、`viewer.html` 离线播放器，索引数量/字节与摘要一致；WebM 缺 `FFmpegPath` 返回 `invalid_video` 且不落盘。
  - `TestM6E2EVisualRegressionAndFailureArchive` **PASS 4.87s**：`visual.html` `CaptureLocator("#visual-target")` clip/PNG 为 160×100；baseline 缺失 `visual_failed`，`ApproveBaseline` 创建，compare 匹配（DiffPixels=0，不写 diff）；内部标记 1px 位移后 compare mismatch（DiffPixels>0）并写 160×100 差分 PNG，baseline 未变；二次 `ApproveBaseline` 原子更新（Replaced/PreviousSHA256）后重新匹配。失败归档：活动 Trace/HAR/Screencast 下失败自动产出 `screenshot.png`/`dom.html`/`trace.zip`/`har.har`/`video.zip`，trace 通过 `ValidateDocument` 含失败步骤且文本条目无 `TRACE-*SECRET-M6`/`M6-HAR-URL-SECRET`，HAR 通过 `ValidateHAR` 且 `/m5/echo` URL 脱敏、无明文 secret，video 索引含帧；无活动录制的新页面失败自动生成 screenshot+合法最小失败 trace+最小合法 HAR（entries=0）。
  - 既有回归：M2–M5 E2E 与 `TestBrowser` 旧工具回归全部 PASS；工具总数维持 9（未新增模型工具）。
- **自检结果**：最终 run `50729138433` 的 staged Chromium 109 实跑 selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`（唯一 skip 为未配置模型的 ST16，ST86/ST87 真机通过），`browser_smoke=pass version=109.0.5414.0 (file_version)`、`smoke_ok=True`；无 Chromium 的 `selftest (windows)` job ST86/ST87 `[跳过]`、`PASS=76 FAIL=0 SKIP=11 TOTAL=87`。
- **真机迭代发现与修复（均为测试/构建问题，无功能降级）**：
  1. 首轮 run `50728137399`（head `d0664ef`）`vet` 报告 `page/trace.go` StartTrace 标题超时 `cancel` 路径告警 → `13b66f1` 显式调整取消调用路径。
  2. Windows CI `test (windows-2022)` 4 个 M6 page 单测失败：3 个因 CI 临时目录规范路径与直接 `t.TempDir()` 字符串不一致（与既有 `normalizeExistingPathTree` 先例相同）→ 测试根统一 `normalizeExistingPathTree(t.TempDir())`；1 个因 screencast ack 异步 goroutine 顺序不保证 → 断言改为集合匹配。
  3. `TestM6E2EVisualRegressionAndFailureArchive` 首轮在首次审批结果断言失败（`m6_e2e_test.go:338`）：相对 baseline/diff 路径按主根落在 `DownloadsDir`（`...\003\browser-downloads\visual\base.png`），产品路径策略正确，测试误假定导出根 → `13b66f1` 改用白名单内绝对路径；`TestM6E2ETraceAndViewer`/`TestM6E2EScreencastAndVideo` 与 ST86/ST87 首轮即真机通过。
- **限制与未验证**：Trace 步骤覆盖 locator 动作（含失败步），页面级导航/console 等进入时间线；截图像素不做 OCR/打码；WebM 仅外部显式 ffmpeg（不内置）、ADR-007 的 1080p/60s 帧率/磁盘未测；显式 trace/video/baseline/diff 写入只读拒绝，失败自动归档（含自动 trace/har/video）随失败产物目录按 `ArtifactsRetentionDays` 清理；`TestM6E2E -race -count=20` 20 轮稳定性压测未执行；Win7 SP1 x64/x86 真机未验证（`deferred: release gate`，SPEC-019/ADR-006）；不宣称 4GB 内存目标达标。

---

## ADR-012 M7 口径：最小 YAML 子集、工具预算 19 与 core/full 按需加载、失败证据与权限矩阵（2026-12-21）

### 背景

FR-7.1..FR-7.6 / M7-01..M7-13 要求场景 Runner、断言、HTML/JUnit 报告、高层 Agent 工具、稳定 schema、权限模型与 `browser-run` CLI。M4–M6 阶段文档曾预估“M7 的 11 个 Agent 工具预算占用记 9 / 浏览器工具预算 9/11”；本 ADR 按 M7-08 施工清单与 M7 实现结果更新该口径，不修改既有 ADR-009/010/011 原文。仓库无可用第三方 YAML 依赖且需离线可构建；工具数量膨胀需要按需加载；失败证据与安全策略需与既有 M3–M6 接口和路径/脱敏规则一致。

### 决策

| 议题 | 决策 |
| --- | --- |
| 工具预算 | 复用既有 `browser_act`/`browser_network`（schema/行为不变），按 M7-08 落地 10 个新工具：`browser_context`、`browser_find`、`browser_expect`、`browser_upload`、`browser_download`、`browser_pdf`、`browser_storage`、`browser_emulate`、`browser_trace`、`browser_run`；浏览器工具总数 **9 → 19**。旧“11 个工具 / 预算 9/11”仅作为 M4–M6 预估口径，由本 ADR 更新，旧 ADR 原文不改 |
| 工具加载 | full profile 展示全部 19 个浏览器工具；core profile 在浏览器启用时默认只暴露旧 5 个 + `browser_find` + `browser_expect`（共 7 个），其余 12 个经 `tool_search`/`tool_load` 按需加载；浏览器未启用时 core profile 不含任何 `browser_*` |
| 场景格式 | 支持 YAML/JSON；`internal/runner` 自研最小 YAML 子集（缩进块映射/序列、`- key: value`、行内 `[]`/`{}`、引号标量、注释、`|`/`>` 块标量；拒绝锚点/别名/标签/多文档/制表符缩进）与 `encoding/json`，不引入第三方依赖；未知字段/重复键/非法步骤组合一律 `invalid_scenario`；变量优先级 `fixture < vars < Options.Vars`，内建 `${scenario.name}`/`${scenario.dir}`/`${report.dir}`，递归展开检测循环/未定义且不回显变量值 |
| Runner 执行 | 每场景每次尝试固定创建独立隔离 Context + 新 Page 并在结束时关闭；worker 池并行但结果按输入保序；整场景重试记录 attempts；场景/步骤超时（断言超时稳定归类 `expectation_failed`）；fail-fast 后未开始场景标 skipped；setup 硬失败跳过主步骤但 teardown 始终尝试；步骤覆盖 goto/action（click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait/upload/download/pdf）/wait_ms/expect/mock/storage，可选 `frame`/`nth`；断言覆盖 visible/hidden/attached/detached/text/url/count/value/attribute（exact/contains/regex 轮询），软断言失败继续并聚合且场景最终失败；新增可选 `core.ValueReader`/`ElementFinder`，不改冻结的 `Locator` 接口 |
| 失败证据与报告 | `--report` 目录（或 `browser_run report_dir`）写离线自包含 `report.html`（无外链/脚本、模板转义）、`junit.xml`、`report.json`（不写 vars/凭据）；失败场景 best-effort 导出 `artifacts/<scenario>-<hash>/screenshot.png|trace.zip|har.har`（`--video` 且抓到帧时 `video.zip`），导出失败只记证据错误不覆盖原错误；成功场景不导出；报告目录由 CLI 自动加入本次 `AllowedLocalPaths`；错误/断言不回显 value/text/attribute 的实际/期望明文 |
| 权限矩阵 | 所有写动作先检查浏览器启用与 `mode=interactive`（只读拒绝且不弹确认），再走上层确认策略（`PreApproved` 不重复弹窗；无确认通道/拒绝即拒绝）；`browser_context` 带 `storage_state`、上传、下载（非 list）、PDF、storage 写/导入/文件、emulate（非 list_devices）、trace 导出/视觉审批/写差分图、`browser_run run` 需确认；`browser_find`/`browser_expect`/只读 get/list/validate 等无需确认；本地路径全部走既有 `LocalPathPolicy`（白名单/规范化/防覆盖/只读/失败保留目录）与审计；`permTarget`/`permDetail` 不显示 Cookie/Storage 值或内联场景正文 |
| CLI 与独立运行 | `cmd/browser_run` 二进制 `browser-run`，支持场景文件前后混排参数、`--workers/--retries/--timeout/--step-timeout/--fail-fast/--tag/--exclude-tag/--shard/--var/--report/--engine/--mode/--allow-host/--allow-path/--artifact-dir/--video/--no-artifacts/--list/--validate`，退出码 0/1/2；`browser_run` 工具 run 使用 `browser.NewIsolatedManager` 与临时 profile 启动独立运行浏览器，不干扰当前活动自动化浏览器 |
| 验收与证据 | 真实 Chromium 109.0.5414.0 回归通过 CI `e2e-browser` 零 Skip 门禁执行；selftest 新增 ST88/ST89（总 89）；Win7 真机 `deferred: release gate`；20 轮 `-race` 压测不冒充已执行 |

### 后果与限制

- `browser_context` 命名隔离 Context/Page 与旧 `browser_open/observe/act/tabs` 共享活动页；`InspectTarget`/`inspectSelector` 改用活动 core.Page 评测，避免 legacy `m.conn` 指向旧目标（首跑真机发现并修复）。
- 场景固定隔离 Context 与单一主 Page；YAML 仅支持声明子集；`context.storage_state` 仅 Playwright 明文 JSON（DPAPI 文件由 `browser_storage load_state`/Go API 处理）；Runner 不推断业务危险语义；报告为静态文件；截图像素不做脱敏；失败证据 best-effort。
- WebView2/未声明引擎对 Runner/工具所需 M2–M6 能力返回 `unsupported_capability`；旧 9 工具行为回归不退化。
- `TestM7E2E -race -count=20` 未执行；Win7 SP1 真机未验证；不宣称 4GB 内存目标达标。

---

## M7 实测补充证据（2026-12-21，Chromium 109）

> 不修改既有 ADR 原文，仅追加 M7（SPEC-072..078）实现与实测依据。

- **实测条件**：GitHub Actions `e2e (chromium109, windows)`（Windows runner，Chromium 109.0.5414.0，revision 1070054，缓存恢复 `third_party/chromium109/runtime/1070054/x64/chrome.exe`，`W7H_REQUIRE_BROWSER=1` 零 Skip 门禁）；最终 run `50744187310`（run_number 447，head `93db637`，created 06:35:47Z / updated 06:40:44Z，e2e job 06:35:50Z–06:40:43Z）。本地 Windows 开发机无 Chromium 109 运行时/CGO，仅执行单测/stub、双架构构建与 skip 路径。Win7 SP1 真机未验证，结论不覆盖 release gate。
- **最终 E2E 结果（真实 Chromium 109.0.5414.0，run `50744187310`）**：
  - 8/8 job `success`：`build (amd64)`、`build (386)`、`test (windows-2022)`、`test (ubuntu-22.04)`、`selftest (windows)`、`vet`、`meta`、`e2e (chromium109, windows)`。
  - `E2E 通过：179 个用例，0 skip`（含 M2–M6 既有回归与 M7 新增 5 个顶层真机用例）。
  - `TestM7E2E20ScenariosSerialAndParallel` **PASS 30.55s**：20 个 YAML 场景 workers=1 串行 **20.33s**、workers=4 并行 **8.05s** 全部通过（20/20、0 skip），报告 `report.html`/`junit.xml`/`report.json` 落盘且 JUnit tests=20 failures=0，串/并行各自报告目录含 PDF 与下载产物；覆盖 goto/click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait/upload/download/pdf/mock/storage、shadow open/closed、跨域 OOPIF `frame`、9 类断言、软断言、setup/teardown、context 仿真与变量/fixture。
  - `TestM7E2EFailureReportArtifacts` **PASS 3.44s**：含 2 条软断言 + 1 条硬失败的敏感页场景生成 `screenshot.png`（真实 PNG）、`trace.zip`（含 `trace.json` 通过 `ValidateTraceDocument` 与 `W7H Trace Viewer`；文本条目无 DOM/console/变量密码明文）、`har.har`（HAR 1.2，entries>0，无变量密码）；HTML 报告含步骤/软断言汇总/截图/trace/HAR 链接且无外链/脚本，JUnit tests=1 failures=1，JSON 无密码明文。
  - `TestBrowserM7E2E` **PASS 5.96s**：高层工具完成命名隔离 Context 创建 → 旧 `browser_open` 共享活动页 → `browser_find`（ref/nth、password `[REDACTED]`）→ 旧 `browser_act type` 守卫（修复后）→ `browser_expect value/text` → storage（localStorage/Cookie/storageState 保存加载/清空）→ emulate（viewport + list_devices）→ 上传（多文件 + 页面 fetch 回显）→ 受控下载（白名单目录/大小）→ PDF → visual capture/approve/compare（`matched=true`）→ Trace start/stop/export（zip 无 `initial-secret`）→ `browser_run` 内联场景+工作区报告（JUnit tests=1 failures=0，独立 profile 不干扰活动浏览器）→ context use/close。
  - `TestM7CLIEndToEnd` **PASS 1.81s**：`browser-run sc1 sc2 --workers 2 --report out --engine chromium109 --mode interactive --allow-host 127.0.0.1 --var base_url=...`（参数在场景文件后）退出 0，stdout 含两场景 PASS 与汇总，`report.html`/`junit.xml`（tests=2 failures=0）/`report.json` 合格。
  - `TestM7CLIFailureArtifacts` **PASS 1.63s**：失败场景退出码 1，stdout 含 `[FAIL]` 与 `artifacts:`，报告目录 `artifacts/<scenario>-<hash>/` 含有效 `screenshot.png`（PNG）、`trace.zip`、`har.har`（HAR 1.2），JUnit tests=1 failures=1。
  - 既有回归：M2–M6 E2E、`TestBrowserToolsRegression`/`TestBrowserMigrationE2E` 全部 PASS；旧 9 工具 schema/行为不变，浏览器工具总数 19。
- **自检结果**：最终 run `50744187310` 的 staged Chromium 109 实跑 selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`（唯一 skip 为未配置模型的 ST16，ST88/ST89 真机通过），`browser_smoke=pass version=109.0.5414.0 (file_version)`、`smoke_ok=True`；无 Chromium 的 `selftest (windows)` job ST88/ST89 `[跳过]`、`PASS=76 FAIL=0 SKIP=13 TOTAL=89`。
- **真机首轮迭代与修复**：
  1. 首轮 run `50742757941`（run_number 446，head `2e3554a`，workflow 修改后 LF blob SHA256 `f6edc9550e800b3cac9ce50949ca78bcb0d6198c95dc7e689e2ff5ae377ee643`，git blob `4f6b739a7d560efcfa227a0345b8594dcf7b4ba0`）其余 7 个 job success；`e2e-browser` 中仅 3 处失败：`TestBrowserM7E2E`（`browser_act` 守卫在命名隔离 Context 切换后仍读 legacy `m.conn` 旧目标导致 `#name` not visible → `InspectTarget`/`inspectSelector` 改用 Manager 活动 `core.Page` + `evalAdapter`）、`TestM7E2E20ScenariosSerialAndParallel` 的 `07_hover_scroll`（对 `html` 根元素执行 scroll 触发句柄语义不匹配 detached → 场景改为滚动普通元素 `#far-spacer` 后点击 `#far-btn` 自动滚动入视口）、`11_download`（场景 `file_name: small.bin` 与服务端 `Content-Disposition: big.bin` 不一致超时 → 场景只按 `size: 1024` 匹配，文件名匹配由工具 E2E 自定义服务端覆盖）。同轮 `TestM7E2EFailureReportArtifacts` 及两个 CLI 真机用例如期通过。
  2. 修复提交 `93db637` 后 run `50744187310` 8/8 job success、179 用例 0 skip、M7 全 PASS、ST88/ST89 真机通过。
- **限制与未验证**：`TestM7E2E -race -count=20` 20 轮稳定性压测未执行；Win7 SP1 x64/x86 真机未验证（`deferred: release gate`，SPEC-019/ADR-006）；YAML 仅声明子集；场景固定隔离 Context/单主 Page；`context.storage_state` 仅 Playwright 明文 JSON；失败证据默认仅失败场景 best-effort 导出（`--video` 可选）；report.json/步骤输出/截图仍可能含业务数据；不宣称 4GB 内存目标达标。

---

## 稳定性与 1080p/60s 录屏实测补充证据（2026-12-21，Chromium 109）

> 不修改既有 ADR 原文，追加 M4–M7 后续 `-race -count=20` 稳定性补跑与 ADR-007「待验证：1080p、60s 帧率/磁盘占用」的实测补充；详见 `docs/browser-core-perf.md` §5 与 `docs/ci-reviews.md` CI-20261221-06。

- **实测环境**：GitHub Actions `e2e (chromium109, windows)`（Windows runner），Chromium `109.0.5414.0`（revision `1070054`），Go `1.20.14`，预装 MinGW `C:\mingw64\bin\gcc.exe`（`CC=gcc`、`CGO_ENABLED=1`、`W7H_REQUIRE_BROWSER=1`）。run `50756251492`（run_number 453，head `ca8e803`，created 08:01:47Z / updated 08:42:55Z）8/8 job `success`，其中稳定性步骤 08:06:07Z–08:42:08Z（36m01s）执行完 1080p/60s 两档录屏与六组 `-race -count=20`；同轮既有 E2E 仍 `179 个用例，0 skip`、staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`。
- **workflow 变更（本次新增补跑入口）**：`8232079` 基线 `.github/workflows/ci.yml` LF blob SHA256 `f6edc9550e800b3cac9ce50949ca78bcb0d6198c95dc7e689e2ff5ae377ee643`（git blob `4f6b739a7d560efcfa227a0345b8594dcf7b4ba0`）；`ca8e803` 修改后 LF SHA256 `9aa1099b2c4f5ecc6f467e8d2494751507fb3d1eda616ee928bfeca2f8f3fa32`（git blob `37246bbae68ec333a75043325a5687ab3fd65a71`）：仅 `e2e-browser` job 将 `timeout-minutes` 30→180，并新增仅在 push 提交信息含 `[stability]` 时运行的条件步骤（MinGW/CGO 准备、1080p/60s 测试、六项 `-race -count=20`、日志 artifact `stability-report`）；正常提交仍保持原有 E2E/零 Skip 门禁不变。
- **1080p/60s 录屏基线（`TestM6LongScreencast1080p60s`，`1920×1080` DPR=1，`screencast.html` rAF 动画 60s）**：
  - 默认上限（300 帧/64MiB）：frames=300、dropped=3298、捕获 fps=5.00（60s 内约 3598 帧提交 ≈59.96 fps）、bytes=13,613,643 B（12.98 MiB）、avg=45,378.8 B/帧、zip=13,670,050 B（13.04 MiB）、Go `HeapAlloc` 差值=14,840,288 B（14.15 MiB）、duration=60,009.8 ms。
  - 最大上限（2000 帧/256MiB）：frames=2000、dropped=1598、捕获 fps=33.33（约 3598 帧提交 ≈59.96 fps）、bytes=90,785,125 B（86.58 MiB）、avg=45,392.6 B/帧、zip=91,142,839 B（86.92 MiB）、Go `HeapAlloc` 差值=70,456,480 B（67.19 MiB）、duration=60,004.3 ms。
  - 结论：默认有界上限在 1080p/60s 下将帧数据约束在约 13–14MiB 量级（zip 13.04MiB / Go 堆 14.15MiB）但只保留约 5fps；最大上限保留 33.33fps、zip ≈86.92MiB / Go 堆 ≈67.19MiB；60fps 全量保留未达成且会超出当前最大上限。数值仅代表合成 fixture（纯色背景+移动色块）与 GitHub Actions Windows runner，未测高纹理页面最坏占用、Chromium 进程 RSS、WebM 外部 ffmpeg 开销，也不是 Win7 4GB 真机数据。
- **20 轮 `-race` 稳定性（`go test -race <pkg> -run <regex> -count=20 -v`，脚本校验退出码 0、skip=0、fail=0、代表探针 PASS=20）**：
  - `M4`（`./internal/browser -run '^TestM4'`，探针 `TestM4E2EHARPipeline`）：20/20，0 skip / 0 fail / 无 race，634,298 ms。
  - `M5`（`./internal/browser -run '^TestM5'`，探针 `TestM5E2EStorageStateReuse`）：20/20，0 skip / 0 fail / 无 race，189,160 ms。
  - `M6`（`./internal/browser -run '^TestM6E2E'`，探针 `TestM6E2ETraceAndViewer`）：20/20，0 skip / 0 fail / 无 race，230,419 ms。
  - `M7`（`./internal/browser -run '^TestM7'`，探针 `TestM7E2E20ScenariosSerialAndParallel`）：20/20，0 skip / 0 fail / 无 race，755,143 ms。
  - `M7CLI`（`./cmd/browser_run -run '^TestM7CLI'`，探针 `TestM7CLIEndToEnd`）：20/20，0 skip / 0 fail / 无 race，76,460 ms。
  - `M7Tools`（`./internal/tools -run '^TestBrowserM7E2E$'`，探针 `TestBrowserM7E2E`）：20/20，0 skip / 0 fail / 无 race，144,329 ms。
  - 六组合计墙钟 2,029,809 ms（约 33m50s），加上两档录屏约 2 分钟与 gcc 检查，稳定性步骤总计 36m01s；全部为真实 Chromium 109.0.5414.0 的 `-race -count=20`，不是此前 M2 的单独记录，也不替代 Win7 真机 30-fixture flake 基线复验。
- **仍未验证**：Win7 SP1 x64/x86 真机 release gate（ADR-006/SPEC-019）仍未执行；Win7 4GB 内存目标未实测；1080p/60s 仅合成 fixture + Go 堆观察值，未测 Chromium 总 RSS/高纹理最坏占用/WebM 编码基线。
