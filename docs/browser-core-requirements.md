# 浏览器核心（Playwright-core 路线）需求文档

- 文档版本：1.0
- 日期：2026-12-10
- 上游依据：`docs/browser-playwright-core-construction.md`（M0–M7 施工清单，版本 1.0）
- 状态：已确认（本轮只出文档，不含实现）
- 语言约定：中文；代码标识符、路径、命令保持原文

---

## 1. 背景与目标

### 1.1 背景

仓库现有浏览器能力建立在**单 target 的 CDP 直连**上：

| 组件 | 现状 |
| --- | --- |
| `internal/browser/cdp.go` | `CDPConn` 直接连 page 的 ws，`Call/Eval/Screenshot/ClickPoint/InsertText/PressKey`；**无 `sessionId`、无 `Target.*`、无 DOM 域** |
| `internal/browser/manager.go` | 单例 `Manager`，单个 `*CDPConn`；`Open/Observe/ExecuteAct/Tabs/ExportTablesCSV/PreviewPage/ListDownloads` |
| `internal/browser/snapshot.go` | 元素编号快照（`[1]`…）、Markdown 正文、`setMarksJS` 角标 |
| `internal/browser/allowlist.go` | URL / CDP 地址白名单 |
| `internal/browser/manager_windows.go` | `pickEngine` / `resolveBrowserExe` / `startWebViewHost` |
| `internal/core/config_types.go` | `BrowserConfig.Engine` 取值仅 `auto \| webview2 \| chrome \| edge \| cdp_url` |
| `internal/tools/browser.go` | 7 个工具：`browser_open/observe/act/tabs/downloads/export_table/close` |
| `third_party/webview2` + `scripts/fetch_webview2.ps1` + `scripts/stage_webview2.ps1` | 内置固定版本运行时（109.0.1518.78）的**既有先例**，二进制不入库（`.gitignore` 忽略 `/third_party/webview2/runtime/`） |
| `cmd/webview2probe` | 能力探测 CLI 的既有先例 |

这套实现能覆盖"打开页面 + 编号点击 + 导出表格"，但没有 Context 隔离、跨域 iframe、Shadow DOM、上传下载等待、HAR、storageState、trace 与 runner。

### 1.2 目标

在 Win7 SP1 上达到 Playwright 级 80–90% 的网页自动化能力，并保留未来接 Sidecar Playwright 的接口可替换性。

成功判据（可验收）：

1. 存在 `Engine → Context → Page → Frame → Locator` 五层抽象，且可被第二个实现（WebView2 适配器 / Sidecar Playwright）替换而不改调用方。
2. M1 结束时，30 个 fixture 场景在 Win10/11 + Chromium 109 上 100% 通过，`browser_observe/act` 已切到 Locator 且行为不退化。
3. 每个里程碑交付时，`go build ./...`（amd64）与 `GOARCH=386 go build ./...` 同时通过。
4. 现有 7 个 `browser_*` 工具在 M1 之后仍可用，参数向后兼容。

### 1.3 非目标（本轮明确不做）

- 100% Playwright API 兼容（不追求同名同签名）。
- M1–M7 内不做 WebKit。
- M1–M7 内不做完整 Playwright codegen / `playwright test` 替代品。
- 不把 Node.js / Playwright 运行时塞进 Win7 主程序（Sidecar 仅作为可选增强包）。
- 不做移动原生 App 自动化。

---

## 2. 用户与使用场景

| 用户 | 场景 | 期望 |
| --- | --- | --- |
| 内网 OA 操作员 | 登录 OA、填多步表单、下载附件、导出表格 | 一次登录态保存，多会话复用；下载能等到完成并拿到校验值 |
| 模型 Agent（工具调用方） | 通过高层工具完成"找元素 → 点击 → 断言" | 元素引用稳定（role/name/label/testid），失败有结构化错误码 |
| 运维/CI | 跑场景 YAML，产出 HTML/JUnit 报告 | 失败可拿 trace + 截图 + HAR 复现 |
| 安全/合规 | 审查 HAR/trace/上传下载 | 无明文 Cookie/Token；上传下载限白名单目录 |

---

## 3. 范围

### 3.1 包含

- 独立 Chromium 109 作为主引擎（内置随包 + 外部路径可覆盖）。
- WebView2 收窄为：登录窗口、轻量抓取、兼容回退。
- 五层抽象、多 Context、多 Page、Frame/OOPIF、Shadow DOM（open + closed）。
- 上传/下载/PDF/截图；HAR/请求拦截/Mock/Auth；Cookie/Storage/仿真；Trace/录屏/视觉回归；场景 Runner + Agent 工具 + 报告。
- Win7 SP1 32/64 位兼容（发布前门槛，见 §6.4）。

### 3.2 不包含

- 见 §1.3。
- 本轮（文档阶段）不落任何代码、不改 `internal/` 任何文件。

---

## 4. 功能需求

编号规则：`FR-<M序号>.<项>`；每条标注对应的施工清单项，便于双向追踪。

### 4.1 M0 前置验证

| 编号 | 需求 | 对应清单 | 验收标准 |
| --- | --- | --- | --- |
| FR-0.1 | 提供 Chromium 109 独立构建的获取与分发能力（x64；32 位 Win7 由 WebView2 承担，见 ADR-008） | M0-01 | Win10/11 上 `chrome.exe --remote-debugging-port` 启动成功并能回应 `/json/version`，`Browser` 以 `Chrome/109.` 开头；产物目录布局固定为 `<dist>\chromium109\<arch>\` |
| FR-0.2 | 输出 CDP 能力矩阵（实际支持的域/方法）到文件 | M0-02 | 生成 `docs/cdp-capability-matrix.json` + `.md`，含 `Browser/Target/Page/DOM/Runtime/Input/Network/Fetch/Storage/Emulation/Page` 各域的支持状态 |
| FR-0.3 | 验证 `Target.createBrowserContext` 在独立 Chromium 与 WebView2 上的可用性 | M0-03 | 矩阵中有明确结论（supported / unsupported / partial），并写明结论依据（命令 + 原始响应） |
| FR-0.4 | 验证 OOPIF、`Target.setAutoAttach(flatten)`、`Page.createIsolatedWorld` | M0-04 | 跨域 iframe 测试页能列出子 target/子 session；isolated world 创建成功 |
| FR-0.5 | 提供本地测试站，覆盖跨域 iframe、Shadow DOM(open/closed)、上传、下载、PDF、Auth、Service Worker、Canvas、慢加载、遮挡 | M0-05 | 测试站可在 `127.0.0.1` 启动，页面清单与 fixture manifest 一致，能被自动化打开 |
| FR-0.6 | 提供 Win7 验证入口 | M0-06 | `scripts/win7_validation.ps1` 新增浏览器冒烟开关，文档写明"在 Win7 侧执行、结果归档" |
| FR-0.7 | 固化"独立 Chromium 为主引擎、WebView2 为适配器"的决策记录 | M0-07 | `docs/browser-core-decisions.md` 中 ADR-001 状态为 Accepted，附能力矩阵引用 |
| FR-0.8 | 新增 `browser.engine=chromium109` 开关，未实现时明确报错 | M0-08 | `BrowserConfig.Engine` 接受 `chromium109`；未安装时返回可读错误而非 panic |

### 4.2 M1 Locator / actionability / 多 Page

| 编号 | 需求 | 对应清单 | 验收标准 |
| --- | --- | --- | --- |
| FR-1.1 | `Locator` 支持 `Click/Fill/Type/Press/Select/Check/Hover/Focus/Scroll/Wait/Count/Text/Attribute` | M1-01 | 方法级单测覆盖，每个方法至少 1 个 fixture 用例 |
| FR-1.2 | 支持 `css/xpath/text/role/label/placeholder/alt/title/testid` 选择器 | M1-02 | 每种选择器至少 2 个正例 + 1 个反例（不匹配） |
| FR-1.3 | 严格模式：多匹配报错，支持 `nth/first/last` | M1-03 | 多匹配返回 `StrictModeViolation` 错误码；`nth(1)` 精确定位 |
| FR-1.4 | selector engine 注入 frame（`Runtime.evaluate` / `Runtime.callFunctionOn`） | M1-04 | 注入脚本可被重复调用且不重复注册 |
| FR-1.5 | 遍历 open shadow root | M1-05 | `getByTestId` 能命中 shadow 内部元素 |
| FR-1.6 | actionability：attached/visible/stable/enabled/editable/receives events | M1-06 | 每个条件有独立失败错误码；条件满足后动作才执行 |
| FR-1.7 | 遮挡检测（`elementFromPoint` + 祖先链） | M1-07 | 被覆盖元素返回 `ElementBlocked`，解除遮挡后自动通过 |
| FR-1.8 | 自动滚动到元素 | M1-08 | 位于视口外的元素可点击成功 |
| FR-1.9 | 点击支持左/右/中、单击/双击、修饰键、相对坐标 | M1-09 | 每种变体有 fixture 断言（如右键菜单、Ctrl+点击新标签） |
| FR-1.10 | 输入支持 `fill`（设值 + 派发事件）、`type`（逐字符）、`press`、`selectOption` | M1-10 | 受控 React/Vue 风格输入框值正确；`selectOption` 支持 byValue/byLabel/byIndex |
| FR-1.11 | 三类超时：selector / action / navigation | M1-11 | 三类超时可独立配置，超时错误可区分 |
| FR-1.12 | 错误类型：Timeout / StrictMode / NotVisible / Detached / Blocked | M1-12 | 错误码枚举固定，工具层输出包含错误码字段 |
| FR-1.13 | 多 Page：创建/关闭/列出、active page、并行操作 | M1-13 | 两个 page 并行操作不串事件；`browser_tabs` 行为不退化 |
| FR-1.14 | 页面事件：load、DOMContentLoaded、console、pageerror、popup、dialog | M1-14 | 事件可订阅；popup 能自动纳管 |
| FR-1.15 | Dialog 自动处理策略 | M1-15 | alert/confirm/prompt 可按策略 dismiss/accept/填值；未处理时不挂死 |
| FR-1.16 | 导航：`goto(waitUntil)`、reload、back/forward、waitForURL | M1-16 | 四种 waitUntil（commit/domcontentloaded/load/networkidle）可区分 |
| FR-1.17 | `browser_observe` 元素清单带 role/name/label/testid | M1-17 | 输出保留编号，同时给出新属性；旧字段不删除 |
| FR-1.18 | `browser_act` 支持 locator，不再只靠编号 | M1-18 | `selector` 参数支持 `role=button[name="登录"]` 等语法；`element` 编号仍可用 |
| FR-1.19 | 失败时产出截图 + URL/标题 + DOM 摘要 | M1-19 | 任一 action 失败，结果中含 `failure_artifacts` 字段与落盘路径 |
| FR-1.20 | 30 个 fixture 场景 | M1-20 | `go test ./internal/browser/... -run TestFixtures` 30/30 通过 |

### 4.3 M2–M7（本轮只列需求轮廓，详见 implementation-path §5）

| 编号 | 需求 | 对应清单 |
| --- | --- | --- |
| FR-2.1 | `BrowserContext` create/list/dispose，隔离 Cookie/cache/localStorage/permissions | M2-01..M2-03、M2-14 |
| FR-2.2 | 多 target 与 sessionId 路由，`setAutoAttach(flatten)` 处理 OOPIF | M2-04..M2-07 |
| FR-2.3 | `FrameLocator`、每 frame isolated world、元素句柄生命周期与失效重试 | M2-08..M2-13 |
| FR-2.4 | Shadow DOM closed root 经 `DOM.getDocument(pierce:true)` + `performSearch` | M2-11 |
| FR-3.1 | 文件选择器拦截与多文件上传，路径白名单 | M3-01..M3-04、M3-12 |
| FR-3.2 | 下载行为、进度事件、按名/大小/超时等待完成、SHA256 校验 | M3-05..M3-08 |
| FR-3.3 | `printToPDF` 与截图（全页/元素 clip/格式/质量/DPR 校验） | M3-09..M3-11 |
| FR-4.1 | 网络采集与 HAR 1.2 生成，强制脱敏 | M4-01..M4-05 |
| FR-4.2 | `Fetch` 路由：allow/block/fulfill/continue，Mock 与请求改写 | M4-06..M4-08 |
| FR-4.3 | HTTP Auth 自动完成、Service Worker 控制、离线/限速 | M4-09..M4-11 |
| FR-5.1 | Cookie 与 localStorage/sessionStorage 读写，storageState 保存/加载 | M5-01..M5-05 |
| FR-5.2 | 设备/UA/语言/时区/地理位置/颜色方案仿真与权限授予 | M5-07..M5-12 |
| FR-6.1 | Trace 事件模型 + 每步截图/DOM/console/网络摘要 + zip 打包与查看器 | M6-01..M6-04 |
| FR-6.2 | 录屏（`Page.startScreencast`）与可选 WebM 编码 | M6-05..M6-06 |
| FR-6.3 | 视觉回归：baseline/diff/阈值/审批 | M6-07..M6-09 |
| FR-6.4 | 失败自动归档 screenshot/trace/video/HAR | M6-10 |
| FR-7.1 | 场景格式（YAML/JSON）与 Runner（worker 池、并行、重试、分片） | M7-01..M7-03 |
| FR-7.2 | 断言（含软断言聚合） | M7-04..M7-05 |
| FR-7.3 | HTML/JUnit 报告 | M7-06..M7-07 |
| FR-7.4 | 11 个 Agent 工具与稳定 schema | M7-08..M7-09 |
| FR-7.5 | 权限模型：只读/白名单/路径限制/危险动作确认 | M7-10 |
| FR-7.6 | CLI 入口 `browser-run scenario.yaml --workers N --report out` | M7-11 |

> 注（2026-12-21）：M4 的范围、访谈决策与 dev gate 口径见 [browser-core-m4-plan.md](browser-core-m4-plan.md)；M4 实现状态与验收证据见 `docs/specs/browser-core-index.md` 与 SPEC-049…057 票据。本注记不改动上述 FR 编号与原文。
>
> 注（2026-12-21）：M5 的范围、开工口径与 dev gate 见 [browser-core-m5-plan.md](browser-core-m5-plan.md)；M5 实现状态与验收证据见 `docs/specs/browser-core-index.md` 与 SPEC-058..064 票据。本注记不改动上述 FR 编号与原文。
>
> 注（2026-12-21）：M6 的范围、开工口径与 dev gate 见 [browser-core-m6-plan.md](browser-core-m6-plan.md)；M6 实现状态与验收证据见 `docs/specs/browser-core-index.md` 与 SPEC-065..071 票据。本注记不改动上述 FR 编号与原文。保留策略口径：显式导出的 trace/video/baseline/diff 产物由用户管理，失败自动归档（含自动 trace/video/HAR）随失败产物目录按 `browser.artifacts_retention_days`（默认 3 天）清理。
>
> 注（2026-12-21）：M7 的范围、开工口径与 dev gate 见 [browser-core-m7-plan.md](browser-core-m7-plan.md)；M7 实现状态与验收证据见 `docs/specs/browser-core-index.md` 与 SPEC-072..078 票据。工具预算口径以施工清单 M7-08 为准：复用 `browser_act`/`browser_network`，新增 10 个工具（浏览器工具总数 9→19），由 ADR-012 更新 M4–M6 阶段“9/11”预估口径；core profile 默认仅放旧 5 个 + `browser_find`/`browser_expect`，其余经 `tool_search`/`tool_load` 按需加载。本注记不改动上述 FR 编号与原文（FR-7.4 的“11 个 Agent 工具”按 M7-08 实际清单与 ADR-012 解释）。

---

## 5. 非功能需求

| 编号 | 类别 | 要求 | 验收方式 |
| --- | --- | --- | --- |
| NFR-1 | 性能 | 本地 P95 单次 action < 150ms（不含显式 wait） | M1 结束时用 bench 采集至少 200 次 click/fill 样本，写入 `docs/` |
| NFR-2 | 稳定性 | fixture 套件 flake < 1% | 连续 20 轮 `go test ./internal/browser/... -count=1`，统计失败轮次 |
| NFR-3 | 兼容 | Win7 SP1 x86/x64 + Win10/11（x64 用 Chromium 109，x86 用 WebView2 109，见 ADR-008） | 见 §6.4 双门槛 |
| NFR-4 | 兼容 | `go build ./...` 在 amd64 与 386 下均通过 | CI `ci.yml` build 矩阵（现有 ubuntu-22.04 + amd64/386） |
| NFR-5 | 回归 | 现有 7 个 `browser_*` 工具不退化 | `internal/tools/browser_test.go` + 手工回归清单，M1 结束跑一次 |
| NFR-6 | 安全 | 无明文密钥/Cookie 进入 HAR/trace/日志 | 脱敏单测 + 样例 HAR 扫描（grep 关键字） |
| NFR-7 | 安全 | 上传/下载路径限白名单目录 | 越界路径用例必须报错 |
| NFR-8 | 可观测 | 每个 action 有结构化日志（动作、耗时、错误码、target/page/frame） | 日志字段固定，可在 selftest 中断言 |
| NFR-9 | 资源 | 并行 context 有上限，空闲自动回收 | Win7 4GB 内存下同时 2 context + 4 page 不 OOM |
| NFR-10 | 可维护 | 引擎接口可被第二实现替换 | 接口测试用 fake engine 实现跑通 |

---

## 6. 数据、权限与隐私

### 6.1 数据落盘

| 数据 | 位置 | 生命周期 |
| --- | --- | --- |
| 浏览器 profile（持久登录态） | `core.LocalDataDir()` 下 profile 目录（沿用现有 `ProfileDir`） | 用户手动清理 / `ClearProfile` |
| 下载隔离目录 | 沿用 `DownloadsDir()`，新增按 context 子目录 | 空闲回收可选 |
| trace/HAR/截图/视频 | 运行目录（`exports/` 或报告目录） | 保留策略由 M6 定义 |
| 浏览器失败产物（截图/DOM 摘要/console 尾巴） | `<LocalDataDir>/browser-artifacts/`（`browser.artifacts_dir` 可配置；相对路径相对 `LocalDataDir`） | 默认保留 3 个自然日（`browser.artifacts_retention_days`；负数=不自动清理） |
| storageState | 显式导出文件；可选 DPAPI 加密（M5-06） | 用户管理 |

### 6.2 权限

- 上传/下载：路径白名单，越界报错（NFR-7）。
- 权限授予：默认拒绝，显式授予才生效（对应 M5-11）。
- 危险动作（点击提交、删除、上传敏感文件）：M7-10 引入确认位。
- 只读模式：沿用现有 `Mode=readonly` + `BlockPostInReadOnly` + `Fetch` 拦截，扩展为对 `Fetch.fulfill` 的同步约束。

### 6.3 脱敏

必删字段：`Authorization`、`Cookie`、`Set-Cookie`、`X-Auth-Token`、任何 `*token*`/`*secret*`/`*password*` 键、URL query 中 `token/sign/key`。
脱敏在**生成时**执行（不是导出时），避免中间文件残留。

### 6.4 Win7 验收的双门槛（本轮已确认的调整）

| 门槛 | 何时 | 内容 | 谁执行 |
| --- | --- | --- | --- |
| 开发门禁（dev gate） | 每个里程碑 | Win10/11 上 Chromium 109 跑 fixture；`go build ./...` amd64 + `GOARCH=386 go build ./...`；`go test ./...` | 开发侧 / CI |
| 发布门禁（release gate） | 发布前一次 | Win7 SP1 x86 + x64 真机：启动、登录窗口、fixture 子集、下载/PDF | 用户侧执行 `scripts/win7_validation.ps1`，报告归档 |

> 说明：当前无 Win7 环境（已确认），因此里程碑内的"Win7 32/64 通过"不再作为自动门禁，改为发布前一次性验证。此调整已记录为 ADR-006。浏览器冒烟（`-BrowserSmoke`）只覆盖 x64 独立 Chromium；x86 的浏览器证据走 WebView2（ADR-008），不要对 386 产物执行 `-BrowserSmoke` 并期待 `pass`。

---

## 7. 技术约束与外部集成

| 约束 | 内容 |
| --- | --- |
| 语言/运行时 | Go 1.20（Win7 最后支持版本），模块名 `win7harness` |
| 传输层 | 纯 Go WebSocket（已自建 `internal/browser/ws.go`），不引入第三方 CDP 库 |
| 浏览器 | Chromium 109 独立构建；WebView2 Fixed Version 109.0.1518.78（已内置先例） |
| 分发 | 内置随包 + 外部路径覆盖（已确认）；二进制不入库，沿用 `.gitignore` 忽略 runtime 目录 |
| CI | `.github/workflows/ci.yml`：ubuntu-22.04 amd64/386 构建 + windows-2022 selftest/bench |
| 工具层 | 沿用 `internal/tools` 注册模式，工具名 `browser_*` |
| 自检 | 沿用 `internal/selftest` 的 case 机制（`ID: "ST.."`，按版本归入 `cases_v1xx.go`） |

---

## 8. 里程碑与交付物

| 里程碑 | 交付物 | 单人周 | dev gate | release gate |
| --- | --- | ---: | --- | --- |
| M0 | 能力矩阵、测试站、分发脚本、ADR、engine 枚举 | 1 | probe 输出落盘 + 109 启动 + 386 编译 | Win7 启动 |
| M1 | 五层接口、Locator、30 fixture、工具迁移 | 3 | 30/30 + P95<150ms | fixture 子集 |
| M2 | Context/OOPIF/Shadow DOM | 2 | 跨域 iframe + 双 context 隔离 | 同上 |
| M3 | 上传/下载/PDF/截图 | 1.5 | 上传下载 PDF 断言 | 同上 |
| M4 | 网络/HAR/Mock/Auth | 2 | HAR 校验 + Mock + 401 | 同上 |
| M5 | Cookie/Storage/仿真 | 1.5 | storageState 复用 + 仿真截图 | 同上 |
| M6 | Trace/录屏/视觉回归 | 2 | trace 可开 + diff 命中 | 同上 |
| M7 | Runner/Agent 工具/报告 | 2 | 20 E2E 串并行 | 同上 |
| 合计 | | **15** | +20% buffer ≈ 18 周 | |

---

## 9. 风险与依赖

| 风险 | 影响 | 对策 | 责任 |
| --- | --- | --- | --- |
| Chromium 109 在 Win7 x86 上内存吃紧 | M2 多 context 不稳定 | 并发上限、context 复用、videoframe 关闭 | 开发 |
| CDP 109 缺方法（如 `Browser.setDownloadBehavior`） | M3/M4 部分降级 | M0 能力矩阵先行探测，按矩阵决定降级路径 | 开发 |
| WebView2 不支持 `createBrowserContext` | 适配器只能覆盖登录/轻量 | ADR-001 明确 WebView2 不做隔离上下文 | 开发 |
| 无 Win7 环境导致兼容问题后置 | 发布前返工 | dev gate 强制 386 编译 + 109 同版本；发布前集中真机一轮 | 开发 + 用户 |
| Chromium BSD 许可与"冻结 109"披露 | 合规 | 更新 `THIRD_PARTY_NOTICES.md`，README 写明无安全更新 | 开发 |
| 包体 +150MB | 发布体验 | 内置 + 外部覆盖；安装包按需下载选项 | 用户决策 |
| `Manager` 双轨期分裂 | 维护成本 | M1-17/18 一次切换，旧工具只做适配，不新增功能 | 开发 |

---

## 10. 待确认问题

| # | 问题 | 影响 | 建议 |
| --- | --- | --- | --- |
| Q1 | ~~Chromium 109 精确 build 号~~ **已关闭**：官方快照 revision `1070054` = `109.0.5414.0`（M109 分支点 `1070088` 之前最后一个可用 x64 构建）；`109.0.5414.120/.121` 是 Chrome stable，官方不提供其独立 chromium 二进制 | 复现性与矩阵可比性 | 已写入 `third_party/chromium109/README.md` 与 fetch 脚本 |
| Q2 | ~~是否单独发布 `chromium109-x86`~~ **已关闭**：官方快照桶无 `Win_x86`，32 位 Win7 走 WebView2 | 包体 | 见 ADR-008 |
| Q3 | ~~`Locator` 是否直接暴露给模型（作为 11 个 Agent 工具之一）还是只做内部实现~~ **已关闭（2026-12-21）**：不直接暴露 `Locator` 对象；M7 通过 `browser_find`（ref/nth 元素引用）、`browser_expect`、`browser_act` 等高层工具间接暴露；M7-08 实际新增 10 个工具、复用旧 `browser_act`/`browser_network`（总数 19，ADR-012 更新旧 11 个/9-11 预估口径） | M7 工具 schema | 已落地，见 `docs/browser-core-m7-plan.md` §0、ADR-012 与 SPEC-076 |
| Q4 | ~~上传/下载白名单目录默认值~~ **已关闭（2026-12-21）**：默认 `DownloadsDir()` 为白名单主根并允许 `browser.allowed_local_paths` 追加；相对输出路径以第一项为基准；显式路径均走规范化/防覆盖/只读/审计策略 | 安全与易用 | 已落地，见 SPEC-042/043/044 与 ADR-009/011 |
| Q5 | ~~trace/HAR 保留天数~~ **已关闭（2026-12-21）**：失败自动归档中的 trace/HAR/video 随失败产物目录按 `browser.artifacts_retention_days` 清理（默认 3 天，可配置，负数表示不自动清理）；用户显式导出的 trace/HAR/baseline/diff 产物由用户自行管理，不做自动清理（显式 HAR 导出按需白名单落盘） | 磁盘占用 | 已落地（默认 3 天，替代原建议 7 天），见 `docs/browser-core-m6-plan.md` §0 与 ADR-011 |
| Q6 | ~~是否需要把 fixture 测试站做成 `cmd/browsersite` 长期产品（供 selftest 复用）~~ **已关闭（2026-12-21）**：保留 `cmd/browsersite` 为长期 fixture 站，供 M2–M7 E2E、`win7_validation.ps1 -BrowserSmoke` 与页面清单回归复用；selftest 内嵌最小 `httptest` 页面（不直接启动 `cmd/browsersite`），共享 fixture 约定与断言口径 | 维护成本 | `cmd/browsersite/main_test.go` 页面清单测试与 README 维护；新增页面同步清单 |
