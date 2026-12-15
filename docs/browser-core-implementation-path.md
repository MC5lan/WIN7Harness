# 浏览器核心实施路径（M0–M7）

- 文档版本：1.0
- 日期：2026-12-10
- 配套：`docs/browser-core-requirements.md`（需求）、`docs/browser-core-decisions.md`（ADR）
- 上游清单：`docs/browser-playwright-core-construction.md`
- 模式：**单人串行**，M0/M1 任务级，M2–M7 大纲
- 原则：先加后拆、旧代码冻结、每步可验证、无 Win7 也不阻塞开发

---

## 1. 执行总顺序

```text
M0 前置验证（1w）
 └─> M1 接口层 + Locator + 多 Page（3w）  ← 垂直切片，可演示
      └─> M2 Context/Frame/Shadow（2w）
           ├─> M3 上传下载 PDF（1.5w）
           │    └─> M4 网络 HAR Mock Auth（2w）
           │         └─> M5 Storage 仿真（1.5w）
           │              └─> M6 Trace 录屏 视觉回归（2w）
           │                   └─> M7 Runner 工具 报告（2w）
           └─ 横切 C-01..C-07 在每个 M 收尾时补齐，不单独排期
```

单人串行合计 **15 周**，加 20% buffer ≈ **18 周**。M0+M1 完成即形成可演示垂直切片（约 4 周）。

### 1.1 为什么 M0 不能跳

`CDPConn` 现在没有 `sessionId`、没有 `Target.*`、没有 DOM 域（已核对 `internal/browser/cdp.go`）。多 context / OOPIF 是否可行**完全取决于 CDP 109 与 WebView2 的实际能力**。M0 的能力矩阵是 M2 的输入，跳过等于赌。

---

## 2. 落地骨架（先定结构，再填实现）

```
internal/browser/
  allowlist.go, snapshot.go, ws.go, manager*.go   ← 冻结（兼容层，只修 bug）
  cdp.go                                          ← 冻结（单 target 传输层）
  core/            ← 新增：接口与公共类型（无 CDP 依赖，可 fake 实现）
    engine.go        Engine、EngineOptions、错误码
    context.go       Context 接口
    page.go          Page 接口
    frame.go         Frame / FrameLocator
    locator.go       Locator 接口 + 选择器语法解析
    errors.go        Timeout/StrictMode/NotVisible/Detached/Blocked
    fake/            fake engine，供接口测试与上层单测
  cdp/             ← 新增：带 session 路由的传输层
    conn.go          复用现有 ws.go；新增 sessionId 路由与事件分发
    session.go       Session（target 会话）
    target.go        Target.createTarget/attachToTarget/setAutoAttach 封装
  chromium/        ← 新增：独立 Chromium 109 进程与 profile
    resolve.go       内置路径优先，外部路径覆盖
    launch.go        启动参数、端口、profile、headless
  webview2/        ← 规划位（非 M2，当前不建）：WebView2 宿主在 host_windows.go，经 --remote-debugging-port 复用 CDP
  locator/         ← 新增（M1）：选择器引擎注入脚本 + actionability
    inject.js        注入到 frame 的 selector engine + actionability 探针
    actionability.go
  page/            ← 新增（M1）：Page/Frame/Dialog/事件
  network/         ← M4
  storage/         ← M5
  emulation/       ← M5
  trace/           ← M6
  runner/          ← M7
cmd/
  cdp_probe/       ← 新增（M0）：能力矩阵探测，仿 webview2probe
  browsersite/     ← 新增（M0）：本地 fixture 测试站
  browser_run/     ← M7
testdata/browsersite/  ← 新增（M0）：静态 fixture 页面
scripts/
  fetch_chromium109.ps1   ← M0
  stage_chromium109.ps1   ← M0
third_party/chromium109/README.md  ← M0（二进制不入库）
docs/
  cdp-capability-matrix.json/.md    ← M0 产出
```

**依赖方向约束**（写进 ADR-003，代码评审检查项）：

```
internal/tools  ->  internal/browser/core  <-  internal/browser/{cdp,chromium,webview2,locator,page}
                        ^                              |
                        └────────── 实现方只依赖接口 ────┘
```

- `core` 不得 import `cdp`/`chromium`/`net/http`。
- `internal/tools` 在 M1-17/18 之前只 import 旧的 `internal/browser`；之后改为 import `core`。

---

## 3. M0 前置验证（5 个工作日）

### M0-01 锁定 Chromium 109 并打通 32/64 启动

| 项 | 内容 |
| --- | --- |
| 落点 | `third_party/chromium109/README.md`（新增，仿 `third_party/webview2/README.md`）、`scripts/fetch_chromium109.ps1`、`scripts/stage_chromium109.ps1`、`.gitignore` |
| 步骤 | 1) 选定 revision `1070054`（= `109.0.5414.0`，M109 分支点 1070088 之前）→ 2) 写 fetch 脚本（下载 + SHA256 校验 + 版本闸门 `109.*`）→ 3) 写 stage 脚本（复制到 `dist\chromium109\x64\`）→ 4) `.gitignore` 加 `/third_party/chromium109/runtime/` |
| 验证 | `powershell -File scripts\stage_chromium109.ps1 -Dist dist -Arch x64` 后启动 `dist\chromium109\x64\chrome.exe --remote-debugging-port=9222 --user-data-dir=<tmp> --no-first-run about:blank`，`curl http://127.0.0.1:9222/json/version` 返回 `HeadlessChrome/109.0.5414.0` |
| 依赖 | 无 |
| 输出证据 | 启动日志 + `/json/version` 原文，见 ADR-001 |
| 32 位 | 官方快照无 `Win_x86` 构建，x86 不走 Chromium（ADR-008） |

### M0-02 能力矩阵（`/json/version` + `/json/protocol`）

| 项 | 内容 |
| --- | --- |
| 落点 | `cmd/cdp_probe/main.go`（新增，仿 `cmd/webview2probe`）、`docs/cdp-capability-matrix.{json,md}` |
| 步骤 | 1) probe 支持 `-base http://127.0.0.1:9222 -out docs/` → 2) 拉 `/json/protocol`，按域统计 method 数 → 3) 关键方法存在性检查（见 M0-03/04 清单）→ 4) 输出 json + md |
| 验证 | `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs` 生成两份文件，md 中每域有 supported/partial/unsupported |
| 状态 | 已实现（SPEC-016，2026-12-11）：`cmd/cdp_probe` + `docs/cdp-capability-matrix.{json,md}` |
| 依赖 | M0-01 |

### M0-03 `Target.createBrowserContext` 可用性（独立 Chromium vs WebView2）

| 项 | 内容 |
| --- | --- |
| 落点 | `cmd/cdp_probe` 增加 `-probe=context` |
| 步骤 | 1) 连 browser 级 ws（`/json/version` 的 `webSocketDebuggerUrl`）→ 2) `Target.createBrowserContext` → 3) 成功则 `createTarget` 指向该 context，再 `disposeBrowserContext` → 4) 记录耗时与错误原文；5) 对 WebView2 host（`cmd/win7harness` host 模式）重复一遍 |
| 验证 | 矩阵中 `Target.createBrowserContext` 对两种引擎各有明确结论 |
| 状态 | 已实现（SPEC-016）：`-probe=context` 真实创建/销毁，Chromium 109 与 WebView2 各一份矩阵 |
| 依赖 | M0-02 |

### M0-04 OOPIF / flatten / isolated world

| 项 | 内容 |
| --- | --- |
| 落点 | `cmd/cdp_probe` 增加 `-probe=frames -url <fixture>` |
| 步骤 | 1) `Target.setAutoAttach{autoAttach:true,flatten:true,waitForDebuggerOnStart:false}` → 2) 打开跨域 iframe 页（M0-05 的 `oopif.html`）→ 3) 统计 `Target.attachedToTarget` 事件数量与 `targetInfo.type` → 4) 对子 session 调 `Page.createIsolatedWorld` |
| 验证 | 事件数 ≥ 1 且能拿到子 sessionId；isolated world 返回 `executionContextId` |
| 状态 | 已实现（SPEC-016）：`-probe=frames`；109 的 browser 级 auto-attach 只支持 `flatten=true`，子会话改用 `attachToTarget(flatten=false)` + `sendMessageToTarget`；loopback fixture 需 `--site-per-process` |
| 依赖 | M0-01、M0-05（页面可先用手写最小页面） |

### M0-05 本地测试站

| 项 | 内容 |
| --- | --- |
| 落点 | `cmd/browsersite/main.go`（两个端口，模拟跨域）、`testdata/browsersite/*.html` |
| 页面清单 | `form.html`（表单/受控输入）、`multipart.html`（多文件上传）、`download.html`（大文件下载）、`pdf.html`（长页）、`shadow.html`（open + closed root）、`oopif.html`（跨域 iframe，指向另一个端口）、`slow.html`（1.5s 后才渲染按钮）、`animated.html`（位移动画）、`blocked.html`（遮罩覆盖）、`auth.html`（401 Basic/Digest）、`sw.html`（Service Worker 注册）、`canvas.html`、`popup.html`（window.open）、`dialog.html`（alert/confirm/prompt）、`table.html`（分页表格，兼容 `browser_export_table` 回归） |
| 验证 | `go run ./cmd/browsersite -addr :18080 -alt :18081` 后浏览器可打开全部页面，页面间无控制台报错 |
| 依赖 | 无（可与 M0-01 并行做） |

### M0-06 Win7 验证入口（改为用户侧）

| 项 | 内容 |
| --- | --- |
| 落点 | `scripts/win7_validation.ps1` 新增 `-BrowserSmoke` 开关；`docs/win7-validation.md` 增加"浏览器冒烟"章节 |
| 步骤 | 1) 开关打开时：跑 `chromium109\chrome.exe --version`、以 headless 截图一个本地页、校验输出文件非空 → 2) 结果并入现有 json/md 报告，字段 `browser_smoke: pass/fail/skip` |
| 验证 | 在 Win10 上 `-AllowNonWin7 -BrowserSmoke` 得到 `smoke_ok:true`；Win7 侧待用户执行 |
| 依赖 | M0-01 |

### M0-07 ADR

| 项 | 内容 |
| --- | --- |
| 落点 | `docs/browser-core-decisions.md` 的 ADR-001/002 由 Proposed 提升为 Accepted，附 M0-02/03 实测证据 |
| 验证 | ADR 中每个决策都有"证据"小节，引用矩阵文件与命令 |
| 状态 | 已回填（SPEC-016）：ADR-001 证据小节含 3 组命令与结论（109 独立运行、OOPIF、WebView2 host） |

### M0-08 feature flag：`engine=chromium109`

| 项 | 内容 |
| --- | --- |
| 落点 | `internal/core/config_types.go`（Engine 注释）、`internal/core/config_validate.go:307`（case 增加）、`internal/browser/manager_windows.go`（`pickEngine`/`resolveBrowserExe` 增加分支）、`internal/browser/manager_other.go`（非 Windows 返回 `ErrUnsupportedPlatform`） |
| 步骤 | 1) 枚举加 `chromium109` → 2) 解析顺序：`BrowserConfig.ExecutablePath` > 内置 `third_party/chromium109` > 空（报 `ErrChromium109NotFound`） → 3) 启动分支暂时复用 `startHeadlessBrowser` 的参数拼装 → 4) 若 CDP 引擎尚未接通，`Open` 返回 `ErrEngineNotReady`（明确文案，不 panic） |
| 验证 | `go test ./internal/core/... ./internal/browser/...`；配置校验单测 3 例（`chromium109` 通过、`chromium108` 拒绝并列出取值、空值默认 auto）；`browser_open` 未安装时返回带期望路径与 fetch 命令的错误 |
| 依赖 | M0-01 |
| 状态 | 已落地（SPEC-018）：`ErrEngineNotReady` 与 `ErrChromium109NotFound` 合并（109 启动链路已接通，无"已安装未接驱动"中间态）；`auto` 不包含 109；386 进程按 ADR-008 在解析阶段返回 `ErrUnsupportedArch` |

### M0 收尾检查

```powershell
go build ./...
$env:GOARCH="386"; go build ./...; $env:GOARCH="amd64"
go test ./internal/core/... ./internal/browser/... -count=1
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs
git diff --stat   # 期望：docs/*.md + cmd/cdp_probe + cmd/browsersite + scripts + third_party README
```

**M0 完成定义**：能力矩阵落盘、Chromium 109 可启动、`engine=chromium109` 可配置、测试站可跑、386 编译通过。

---

## 4. M1 接口层 + Locator + 多 Page（3 周）

拆成 5 个工作包，顺序执行；WP4 必须在 WP2 之后，WP5 与 WP3 可交错。

### WP1 接口与选择器（M1-01..M1-05，约 4 天）

| 任务 | 落点 | 关键点 | 验证 |
| --- | --- | --- | --- |
| M1-01 Locator 接口 | `internal/browser/core/locator.go` | 方法集固定；所有方法返回 `PwError`（含错误码 + 建议） | `go test ./internal/browser/core -run TestLocatorInterface`（用 fake 实现） |
| M1-02 选择器解析 | `internal/browser/core/locator.go` | 语法：`css=`, `xpath=`, `text=`, `role=button[name="登录"]`, `label=`, `placeholder=`, `alt=`, `title=`, `testid=`；无前缀默认 css，隐式 `//` 视为 xpath | 解析器单测：每种语法 2 正 1 反 |
| M1-03 严格模式 | 同上 + `core/errors.go` | `strict` 默认 true；`nth/first/last` 返回新 Locator 不改原对象 | 多匹配 → `StrictModeViolation` |
| M1-04 注入引擎 | `internal/browser/locator/inject.js` + `inject.go` | 单次注入、幂等（`window.__w7h_sel` 存在即跳过）；通过 `Runtime.evaluate` 注入、`Runtime.callFunctionOn` 调用 | 连续两次注入后函数计数不变 |
| M1-05 open shadow 遍历 | `inject.js` | 递归 `element.shadowRoot`，深度上限 10 | shadow fixture 命中内部按钮 |

### WP2 actionability + 输入（M1-06..M1-12，约 5 天）

| 任务 | 落点 | 关键点 | 验证 |
| --- | --- | --- | --- |
| M1-06 actionability | `locator/actionability.go` | 六条件顺序检查，返回失败原因枚举；轮询间隔 50ms 起、指数退避上限 500ms | 每个条件一个 fixture |
| M1-07 遮挡检测 | 同上 | `document.elementFromPoint(cx,cy)`，命中后向上比 `contains`；`pointer-events:none` 视为不遮挡 | `blocked.html` 先报 `ElementBlocked`，移除遮罩后通过 |
| M1-08 滚动 | 同上 | 优先 `DOM.scrollIntoViewIfNeeded`（需 `DOM.getDocument` 拿 nodeId），失败回退 `scrollIntoView({block:'center'})` | 视口外元素点击成功 |
| M1-09 点击 | `page/action.go` | `Input.dispatchMouseEvent` moved→pressed→released；`buttons` 位掩码；双击 `clickCount=2`；相对坐标基于 `DOM.getBoxModel` | 右键菜单、Ctrl+点击开新页两个 fixture |
| M1-10 输入 | 同上 | `fill`：focus→全选→`Input.insertText`→派发 `input`/`change`；`type`：逐字符 + `Input.dispatchKeyEvent`；`selectOption`：设值 + `change` | 受控输入框断言值 + 框架状态同步 |
| M1-11 三类超时 | `core/engine.go` | `LocatorTimeout`(默认 5s)、`ActionTimeout`(默认 8s)、`NavigationTimeout`(默认 30s)；均可被配置覆盖 | 三例分别超时，错误码不同 |
| M1-12 错误类型 | `core/errors.go` | `ErrTimeout/ErrStrictMode/ErrNotVisible/ErrDetached/ErrBlocked`，均实现 `Unwrap` 与 `Code()` | 错误码单测 |

### WP3 多 Page / 事件 / 导航（M1-13..M1-16，约 4 天）

| 任务 | 落点 | 关键点 | 验证 |
| --- | --- | --- | --- |
| M1-13 多 Page | `page/engine.go`（旧入口 `internal/browser/manager.go` 冻结）、`page/page.go` | page 列表 + active page；每 page 独立 session；并行操作靠 session 隔离 | 两 page 并行点击不串事件 |
| M1-14 页面事件 | `page/page.go`、`page/frame_events.go`（M2 帧事件） | 订阅 `Page.loadEventFired/DOMContentLoaded/consoleAPICalled/exceptionThrown`；popup 经 `Target.attachedToTarget` 纳管 | `popup.html` 自动出现在 page 列表 |
| M1-15 Dialog | `page/dialog.go` | 未注册处理器时默认 dismiss 并记录；`prompt` 可填值 | `dialog.html` 三种弹窗各有断言 |
| M1-16 导航 | `page/nav.go` | `waitUntil` 四档；`waitForURL` 支持 glob/正则；back/forward 用 `Page.getNavigationHistory` + `navigateToHistoryEntry` | 四档耗时与触发点可辨 |

### WP4 工具层迁移（M1-17..M1-19，约 4 天）

| 任务 | 落点 | 关键点 | 验证 |
| --- | --- | --- | --- |
| M1-17 `browser_observe` | `internal/tools/browser.go` + `internal/browser/snapshot.go` | 元素行追加 `role= name= testid=`；保留编号；`include_elements` 语义不变 | `internal/tools/browser_test.go` 快照断言；老输出字段不删 |
| M1-18 `browser_act` | `internal/tools/browser.go` | 参数优先级：`selector`（新语法）> `element` 编号；编号仍走旧路径保兼容 | 两种入参都能点到同一按钮 |
| M1-19 失败产物 | `internal/browser/page/artifacts.go` | 失败时截图 + URL/标题 + DOM 摘要（截断 8KB），落盘路径进结果 | 故意超时用例产出 `failure_artifacts` |

> 切换策略：`browser_open/observe/act` 在 WP4 完成后一次性切到 `core` 接口；`browser_tabs/downloads/export_table/close` 暂留旧 `Manager`，M2 再接。

### WP5 fixture 套件（M1-20，约 3 天）

30 个场景清单（每个 = 页面 + 动作 + 断言，落在 `internal/browser/page/fixtures_test.go` 表驱动）：

| # | 场景 | # | 场景 |
| --- | --- | --- | --- |
| 1 | 单输入框 fill | 16 | 严格模式多匹配报错 |
| 2 | 受控输入框 fill | 17 | 遮挡元素自动等待 |
| 3 | 逐字符 type | 18 | 动画元素 stability 等待 |
| 4 | press Enter 触发表单 | 19 | 慢加载元素 selector 超时→成功 |
| 5 | selectOption byValue | 20 | 元素 detach 后重试 |
| 6 | selectOption byLabel | 21 | 点击打开 popup |
| 7 | checkbox 勾选/取消 | 22 | alert 默认 dismiss |
| 8 | radio 组选择 | 23 | confirm accept |
| 9 | hover 显示子菜单 | 24 | prompt 填值 |
| 10 | focus 后键盘输入 | 25 | reload 后 state 重置断言 |
| 11 | 视口外元素自动滚动 | 26 | back/forward 历史断言 |
| 12 | 双击 | 27 | waitForURL 命中 |
| 13 | 右键菜单 | 28 | 多 page 并行互不干扰 |
| 14 | text 选择器模糊匹配 | 29 | shadow open root 内点击 |
| 15 | role+name 组合选择 | 30 | 整页表格导出回归（兼容 `browser_export_table`） |

**M1 完成定义**：30/30 通过；P95 action < 150ms 有 bench 数据；旧 7 工具回归通过；`go build` amd64/386 通过。

```powershell
go test ./internal/browser/... -count=1 -timeout 10m
go test ./internal/tools/... -run TestBrowser -count=1
go test ./internal/browser/... -run TestFixtures -count=20   # flake 统计
$env:GOARCH="386"; go build ./...
```

---

## 5. M2–M7 大纲

### M2 Context / Frame / Shadow（2 周）

- **目标**：多上下文隔离、跨域 iframe/OOPIF、Shadow DOM open/closed。
- **前置**：M0-03/M0-04 结论为 supported；M2 的 browser 级 sessionId 路由已由 `cdp/conn.go` 实现（SPEC-034），M1 保持 page 级直连。
- **关键落点**：`cdp/conn.go` / `cdp/session.go` / `cdp/target.go`（browser 级连接、sessionId 路由、Target 封装）、`page/engine.go`、`page/frame.go`、`page/frame_events.go`、`page/handle.go`、`page/closed_shadow.go`、`locator/parse.go` / `locator/closed_shadow.go` / `locator/inject.js`。M2 不新建 `webview2/`；WebView2 既有宿主为 `host_windows.go`，M2 能力缺口返回 `unsupported_capability`。
- **接口预留**：`Context.Options{StorageState, Viewport, Permissions}` 在 M2 定义、M5 实现，避免 M5 改签名。
- **风险**：OOPIF 子 session 事件顺序；closed shadow root 需要 `DOM.getDocument(pierce:true)` 的 nodeId 与 frame 隔离世界对齐。
- **验收**：跨域 iframe 表单可填可提交；两个 context Cookie 互不影响；closed shadow 内按钮可点。

### M3 上传 / 下载 / PDF / 截图（1.5 周）

- **落点**：`page/filechooser.go`、`page/download.go`、`page/pdf.go`、`page/screenshot.go`。
- **接口预留**：M3 起所有产物写入统一 `Artifacts` 结构（M6 trace 复用）。
- **风险**：109 可能只有 `Page.setDownloadBehavior`；`Page.printToPDF` 的 `transferMode` 在 109 是否支持需查矩阵。
- **验收**：上传后页面读到文件名；下载给路径/大小/SHA256；PDF 页数正确；全页截图高度 = scrollHeight × DPR。

### M4 网络 / HAR / Mock / Auth（2 周）

- **落点**：`network/`（har.go、fetch.go、auth.go、throttle.go）、`internal/tools` 新增 `browser_network`（M7 统一 schema）。
- **依赖**：与现有 `InstallFetchGuard`（只读模式）**必须共存**：新路由表在旧 guard 之后执行，只读模式优先级最高。
- **风险**：`Fetch` 与 `Network` 同时启用时事件风暴；HAR 体积上限需截断。
- **验收**：HAR 可被标准工具解析；Mock 稳定；401 自动登录；HAR 无明文 Cookie。

### M5 Cookie / Storage / 仿真（1.5 周）

- **落点**：`storage/`、`emulation/`。
- **依赖**：M2 的 `Context.Options.StorageState` 落地。
- **风险**：`storageState` 与持久 profile 混用导致登录态漂移——规则：**持久 profile 只给登录窗口，业务上下文一律临时 + 导入 storageState**。
- **验收**：导出的 storageState 导入新 context 后免登录；仿真 viewport/UA/时区生效。

### M6 Trace / 录屏 / 视觉回归（2 周）

- **落点**：`trace/`（事件模型、zip、viewer html）、`trace/visual.go`（baseline/diff）。
- **依赖**：M3 的 `Artifacts`、M4 的 HAR。
- **风险**：Win7 无内置 ffmpeg → 视频默认存帧序列 PNG，WebM 编码作为可选增强包。
- **验收**：失败用例一键拿到 trace+截图+HAR；1px 改动可检出。

### M7 Runner / Agent 工具 / 报告（2 周）

- **落点**：`runner/`（scenario、worker、assert、report）、`cmd/browser_run`、`internal/tools/browser_find.go` 等。
- **依赖**：M1–M6 全部接口稳定；工具 schema 冻结后不再加必填参数。
- **风险**：11 个新工具会让工具目录膨胀 → 必须在 `toolcatalog` 分组，默认只暴露 `browser_find/act/expect`，其余按需启用。
- **验收**：20 个 E2E 串行/并行通过；HTML+JUnit 报告可用；`browser-run` CLI 可跑。

---

## 6. 横切工作落点

| 编号 | 横切项 | 落点 | 何时 |
| --- | --- | --- | --- |
| C-01 | 安全（白名单/只读/路径限制/脱敏/急停） | `core/policy.go` + `allowlist.go` 复用 | 每个 M 收尾 |
| C-02 | 兼容（能力探测/WebView2 回退/DPI） | `docs/cdp-capability-matrix.json` 作为唯一事实源 | M0 建立，后续更新 |
| C-03 | 可观测（动作日志/延迟/错误分类） | `core/obs.go` 结构化事件 | M1 起 |
| C-04 | 性能（context 复用/生命周期/内存上限） | `chromium/launch.go` + `cdp/target.go` | M2 起 |
| C-05 | 回归（旧 `browser_*` 不退化） | `internal/tools/browser_test.go` + 手工清单 | M1/M2/M3 |
| C-06 | 文档（每能力示例+限制） | `GUIDE.md` 浏览器章节、`docs/` | 每个 M 收尾 |
| C-07 | 发布（flag 灰度/回滚开关） | `core.BrowserConfig.Engine` 回退到 `webview2` | M0 起 |

---

## 7. 每个里程碑的统一收尾动作

1. `go build ./...` + `GOARCH=386 go build ./...`
2. `go test ./... -count=1 -timeout 15m`
3. `go run ./cmd/cdp_probe -base ... -out docs`（矩阵更新）
4. selftest 增加至少 2 个 `ST..` case（浏览器核心冒烟），归入新 `cases_v1xx.go`
5. 更新 `CHANGELOG.md` + `GUIDE.md` 浏览器章节
6. 在 `docs/browser-core-decisions.md` 追加本阶段实测结论（不回改旧 ADR 内容，只加"补充证据"）
7. 发布前：用户侧跑 `scripts/win7_validation.ps1 -BrowserSmoke`，报告归档到 `docs/win7-validation-*.md`

---

## 8. 单人排期表

| 周 | 内容 | 交付 |
| ---: | --- | --- |
| 1 | M0 | 能力矩阵、测试站、分发脚本、engine 枚举 |
| 2–4 | M1 WP1→WP5 | 垂直切片可演示 |
| 5–6 | M2 | 多 context / OOPIF / shadow |
| 7 | M3 | 上传下载 PDF |
| 8–9 | M4 | 网络/HAR/Mock/Auth |
| 10 | M5 | storageState/仿真 |
| 11–12 | M6 | trace/录屏/视觉回归 |
| 13–14 | M7 | runner/工具/报告 |
| 15 | buffer / Win7 真机一轮 | 发布门禁 |
| 16–18 | 20% buffer 剩余 | 返工与文档 |
