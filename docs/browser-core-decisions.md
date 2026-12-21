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
| ADR-007 | Trace/录屏产物默认存帧序列，WebM 编码作为可选增强 | Proposed |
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

Proposed（M6 前决定）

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
