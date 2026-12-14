# 浏览器核心 M2 实施计划（Context / Frame / Shadow）

- 文档版本：1.1
- 日期：2026-12-13
- 配套：`docs/browser-core-requirements.md`、`docs/browser-core-implementation-path.md`、`docs/browser-core-decisions.md`、`docs/specs/browser-core-index.md`
- 状态：**计划（v1.1，已过需求访谈，待拆票）**。本文件不是验收记录，未完成项一律不勾选
- 排期：单人串行，**12 个工作日**（含 2 天前置 WP-1）
- 覆盖：FR-2.1 / FR-2.2 / FR-2.3 / FR-2.4、M2-01..M2-15、NFR-4/5/8/9、C-01..C-07、SPEC-028 AC-1/AC-4（前置）

---

## 0. 访谈确认记录（2026-12-13）

本表是范围与口径的**唯一决策来源**。后续任何章节与本节冲突，以本节为准；变更只能追加新行并注明日期，不覆盖旧行。

| # | 议题 | 决策 | 影响章节 |
| ---: | --- | --- | --- |
| ① | M2 范围 | 四块全做（Context 隔离 / OOPIF / 句柄生命周期 / closed shadow），目标站点确存在跨域 iframe 与 Web Components，不砍范围 | §1.1、§3 WP1–WP4 |
| ② | SPEC-028 门禁 | **拆分**：AC-1（30 fixture）+ AC-4（7 个工具回归）作为 M2 前置，约 2 天；AC-2（flake）、AC-3（P95）延至传输层定稿后重测 | §2.2、§3 WP-1、§4、§6 |
| ③ | 资源上限 | 默认 `MaxContexts=4`、`MaxPagesPerContext=8`；空闲 **10 分钟**仅回收 `Pages()==0` 的 Context，有 Page 的一律不动；全部可配置 | §3 WP2、§6 |
| ④ | 能力缺失口径 | 立即返回 `unsupported_capability`，不重试、不跳过；只有句柄失效走最多 3 次重试。两类失败的错误码与日志字段必须分开 | §3 WP4、§6、§7 |
| ⑤ | 验收环境 | 开发机（Win10/11 + Chromium 109）跑全部 E2E；Win7 真机结果标 `deferred`，归 SPEC-019 release gate。NFR-9 的 Win7 4GB 结论在 M2 内**不声称达标** | §6、§10 |
| ⑥ | 本轮落盘范围 | `docs/browser-core-m2-plan.md`（v1.1）+ `docs/specs/SPEC-028-*.md`（拆分决议）+ `docs/specs/browser-core-index.md`（状态行）；`browser-core-requirements.md` 不动 | 全文 |

---

## 1. 范围

### 1.1 本阶段交付

| 需求 | 内容 | 对应清单 |
| --- | --- | --- |
| FR-2.1 | `BrowserContext` 创建 / 列举 / 销毁；Cookie、cache、localStorage、默认权限互相隔离 | M2-01..M2-03、M2-14 |
| FR-2.2 | browser 级单连接 + sessionId 路由；`setAutoAttach(flatten:true)` 纳管 OOPIF | M2-04..M2-07 |
| FR-2.3 | `FrameLocator` 跨 frame 定位、每 frame isolated world、元素句柄生命周期与失效重试 | M2-08..M2-13 |
| FR-2.4 | closed shadow root 经 `DOM.getDocument(pierce:true)` + `DOM.performSearch` | M2-11 |
| 测试 | M2-15 场景集 + NFR-4/5/8/9 收尾 | M2-15 |

### 1.2 明确不做（防止范围蔓延）

- **M3**：文件上传/下载、`printToPDF`、截图产物落盘。
- **M4**：`Fetch`/`Network` 路由、HAR、Mock、HTTP Auth。
- **M5**：`storageState` 读写、权限授予、设备/UA/时区仿真。M2 只**定义** `ContextOptions` 的 5 个字段（`StorageState`/`Viewport`/`Permissions`/`Locale`/`TimezoneID`，见 `internal/browser/core/context.go:9-20`），实现留 M5，且不得对外声称已生效。
- **M6/M7**：trace、录屏、视觉回归、Runner、新 Agent 工具。
- **不新建 `internal/browser/webview2/` 包**（见 §2.3）。
- 不改变旧 7 个 `browser_*` 工具的名称、参数与 JSON 外壳。

### 1.3 与 M1 的交界

M1 已交付 `core` 接口、选择器引擎、actionability、点击输入、多 Page、导航、旧工具迁移（`browser_open/observe/act`）、失败产物。M2 在**这些接口之上**扩展，不重写。

已存在的接口与实现（M2 直接复用，不改签名）：

- `core.Engine{NewContext, Contexts, Close}`、`core.Context{NewPage, Pages, Options, Close}`、`core.Frame{Locator, Frame}`、`core.FrameLocator`（`internal/browser/core/{engine,context,frame}.go`）。
- `core.ContextOptions` / `Viewport` / `Permission` / `Cookie` / `StorageState` 类型已定义（`internal/browser/core/context.go:9-63`）。
- `page.Page.Frame(selector)` 与 `frameLocator` 已存在（`internal/browser/page/page.go:427,810-835`），同源 frame 链靠注入脚本的 `contentDocument` 走通（`internal/browser/locator/inject.js:172-181`）；open shadow 走 `shadowRoot`（同文件 `:150-152`）。
- 错误码已含 `CodeUnsupported = "unsupported_capability"`（`internal/browser/core/errors.go:37`），M2 不需要新增错误码。

---

## 2. 开工基线（2026-12-13 已核对）

### 2.1 仓库事实

| 事实 | 证据 | 对计划的影响 |
| --- | --- | --- |
| `internal/browser/cdp/` **不存在** | 目录枚举 | WP1 是**从零新建**，不是改造既有包 |
| `internal/browser` 下无 `flatten` / `sessionId` / `sendMessageToTarget` | 全目录检索无命中 | 不得假定 M1 已建 sessionId 路由 |
| `CDPConn` 为单 target 直连，无 sessionId | `internal/browser/cdp.go:127` | 按 ADR-003 冻结，M2 不扩展它 |
| `wsConn` / `dialWS` 可复用 | `internal/browser/ws.go:28,36` | WP1 直接复用，不引第三方 WebSocket 库 |
| 每个 core Page 一条独立 page 级 WebSocket | `docs/specs/SPEC-024-multi-page-events-dialog.md:68,100` | M2 切换为 browser 级连接后，Page 不再各自拨号 |
| 唯一 sessionId 路由在探测器里，且形态是 M2 禁用的 | `cmd/cdp_probe/session.go:16-18`（`flatten=false` + `Target.sendMessageToTarget`） | WP1 无现成实现可抄；探测器路径必须在本阶段废弃 |
| 能力矩阵文档由生成器产出 | `cmd/cdp_probe/matrix.go:260` → `docs/cdp-capability-matrix.md:125`、`docs/cdp-capability-matrix-webview2.md:143` | 改文案必须改生成器，否则下次生成被覆盖 |
| `page` 包无 `frame.go` / `events.go` / `manager.go` | 目录枚举 | frame tree 与事件分发都在 `page.go` 内，WP3 需新增文件拆分 |
| fixture 已有 `oopif.html` / `oopif-child.html` / `shadow.html`（含 open + closed root） | `testdata/browsersite/`、`cmd/browsersite/main.go:55-56`（`-alt 127.0.0.1:18081` 提供跨域源） | WP6 **不重建**这些页面，只补 context 隔离页 |
| 无任何 cookie/localStorage 读写 fixture | `testdata/browsersite/*.html` 检索无命中 | WP6 需新增 `context.html` |
| open shadow 的 testid 定位已有 E2E | `internal/browser/core_e2e_windows_test.go:239-247` | M2-10 基本已完成，WP4 只做回归加固 |

### 2.2 M1 债务（不得写成已完成）

| 编号 | 状态 | 证据 | 处理 |
| --- | --- | --- | --- |
| SPEC-028（30 fixture + 性能/flake 基线） | `draft`（已拆分） | `docs/specs/browser-core-index.md:3`；`SPEC-028` 拆分决议节 | **M2 前置只做 AC-1/AC-4**（WP-1，2 天）；AC-2/AC-3 延至传输层定稿后重测，且不得用于判定 M2 完成 |
| SPEC-026 AC-7（WebView2 侧一致性） | 半实测 | `SPEC-026:38,97`（本机无 Fixed 109 运行时） | 不阻塞 Chromium 109 的 M2 开发，保持未勾选 |
| SPEC-019（Win7 浏览器冒烟） | `done`（入口；Win7 实机证据待 release gate） | `docs/specs/browser-core-index.md:20` | 脚本入口已交付；M2 仍不伪造 Win7 通过项 |

### 2.3 implementation-path 的三处不一致（M2 按本表执行）

`docs/browser-core-implementation-path.md` 是**规划文档**，其文件布局不是既成事实：

1. `:267` 写"`cdp/conn.go` 已有 sessionId 路由（M1-13 已建）"——该文件不存在，仓库内无此路由。同文件 `:214` 又把 M1-13 描述为 `page/manager.go`（同样不存在）。真实实现记录是 SPEC-024 的 page 级直连。
2. `:55` 把 `webview2/` 标注为"新增（M2 后）"，`:268` 又把它列为 M2 关键落点。二者矛盾：**M2 不新建 `internal/browser/webview2/`**，WebView2 的既有落点是 `internal/browser/host_windows.go`（`RunHostCLI:24`、`ResolveWebView2Runtime:133`、`webview2RuntimeVersion="109.0.1518.78":20`，经 `--remote-debugging-port` 复用 CDP）。
3. `:49/:214/:215` 列出的 `cdp/conn.go`、`page/manager.go`、`page/events.go` 均不存在。M2 拆票时以本文件 §3 的落点为准。

M2 收尾时**修正这三处文字**（只改描述，不改里程碑划分）。

---

## 3. 工作包与工期

| 编号 | 工作包 | 工期 | 依赖 | 主要落点 |
| ---: | --- | ---: | --- | --- |
| WP-1 | 前置：fixture 回归网 | 2d | — | `internal/browser/page/fixtures_test.go`、`internal/tools/browser_test.go` |
| WP0 | 基线与门禁 | 0.5d | WP-1 | SPEC-028 结论、测试环境、真实连接模型复核 |
| WP1 | CDP 会话路由 | 2d | WP0 | 新建 `internal/browser/cdp/` |
| WP2 | Context 生命周期 | 1.5d | WP1 | `cdp/target.go`、`page/engine.go`、`core/fake` |
| WP3 | Frame / OOPIF | 2d | WP2 | `page/frame.go`、`page/frame_events.go`、`locator` |
| WP4 | 句柄与 Shadow DOM | 1.5d | WP3 | `page/locator_actions.go`、`locator/inject.*`、`locator/closed_shadow.go` |
| WP5 | 旧工具迁移 | 0.75d | WP2 | `internal/tools/browser.go`、`core_adapter.go` |
| WP6 | fixture 与回归 | 1d | WP4/WP5 | `testdata/browsersite/context.html`、新增 `m2_e2e_test.go` |
| WP7 | 收尾 | 0.75d | WP6 | `host_windows.go`、CI、selftest、文档 |

依赖顺序固定：`WP-1 → WP0 → WP1 → WP2 → WP3 → WP4 → WP5 → WP6 → WP7`，合计 12 个工作日。

每个工作包**先写失败测试，再实现**。没有可观察失败的新测试不算完成。

### WP-1 前置：fixture 回归网（2d）

M2 要改传输层与定位路径，改动前必须有一张能报警的回归网。本包只补 SPEC-028 的 AC-1 与 AC-4。

- 落点：新增 `internal/browser/page/fixtures_test.go`（30 场景表驱动），扩 `internal/tools/browser_test.go`。
- 任务：
  1. 按 `docs/browser-core-implementation-path.md` §4 WP5 的 30 行清单落地场景表，字段 `{name, page, setup, action, expect, timeout}`，每场景自建 page 并关闭。
  2. 无 Chromium 时整包 `t.Skip` 并打印原因（selftest 与 `go test` 都能看到）。
  3. 7 个旧工具回归用例补齐（`browser_open/observe/act/tabs/close/export_table/downloads` 各至少 1 条）。
  4. **不做** AC-2/AC-3：flake 与 P95 基线留到传输层定稿后重测（见 §0 ②）。
- 验收：`go test ./internal/browser/page -run TestFixtures -count=1` 30/30；`go test ./internal/tools -run TestBrowser -count=1` 全绿。任一失败即为 M2 开工门禁未过。
- 回滚点：测试文件独立，删除不影响产品代码。

### WP0 基线与门禁（0.5d）

- 落点：无代码改动，只产出复核结论。
- 任务：
  1. 复核 §2.1 的每一条，留下命令输出（`git log -1`、目录枚举、检索命中）。
  2. 确认 WP-1 的 30/30 与 7 工具回归全绿；在结论里写明 AC-2/AC-3 已延期（见 §0 ②），不作为 M2 门禁。
  3. 固定测试环境：Chromium 109 + `--site-per-process`（OOPIF 必须跨进程，缺这个参数跨域 iframe 不产生独立 target）。
  4. 探测器补一次 `Target.setAutoAttach(flatten:true)` 在 109 上是否支持 `filter` 参数——SPEC-016 未覆盖。按"不支持"设计（客户端按 `TargetInfo.type` 过滤），确认支持后再简化。
- 验收：SPEC-028 结论写入 SPEC-028 票面或本节附录；`--site-per-process` 出现在测试启动参数里。

### WP1 CDP 会话路由（2d）

这是 M2 唯一没有先例的包，**从零新建**：

```
internal/browser/cdp/
  conn.go      browser 级连接：复用 internal/browser/ws.go 的 wsConn
  session.go   Session：sessionId → target 绑定、命令注入、事件分发
  target.go    Target.createBrowserContext / createTarget / attach / setAutoAttach 封装
```

- 任务：
  1. 连接地址取 `/json/version` 的 `webSocketDebuggerUrl`（`internal/browser/cdp.go:29` 已有该字段），拨 browser 级 socket。
  2. 命令统一注入 `sessionId`；响应按 `id` 回填，事件按 `sessionId` 分发到对应 Session，浏览器级事件走默认通道。
  3. attach/detach 幂等：重复 attach 返回同一 Session；`Target.detachedFromTarget` 后该 Session 全部 pending 调用以 `detached` 失败，句柄统一失效。
  4. 事件队列有界（默认 1024，超出丢最旧并计数告警），不得阻塞 reader goroutine。
  5. 断连统一失效：socket 断开后所有 Session 置失效，后续调用立即报错，不悬挂。
  6. **禁止** `Target.sendMessageToTarget` / `receivedMessageFromTarget`（探测器用的是这个形态，本包不复制）。
- 先写失败测试：`cdp/session_test.go` 用假 socket（net.Pipe 或 httptest 升级）断言——带 `sessionId` 的命令序列化、并发 attach 只产生一次会话、detach 后 pending 返回 `detached`、队列溢出计数、断连后快速失败。
- 验收：`go test ./internal/browser/cdp/... -race -count=1` 全绿；`grep -r sendMessageToTarget internal/browser` 无命中。
- 回滚点：本包不被任何人 import 时可直接删除，无外部影响。

### WP2 Context 生命周期（1.5d）

- 落点：`cdp/target.go`（`Target.createBrowserContext` / `disposeBrowserContext` / `getBrowserContexts` / `createTarget{browserContextId}`）、`page/engine.go:117,129`（`NewContext`/`Contexts`）、（如需）`core/fake/fake.go` + `core/contract_test.go`。
- 任务：
  1. `Engine.NewContext` 走 `Target.createBrowserContext`；无参默认为**持久 Context**（复用现有 user-data-dir，供登录窗口使用）。
  2. `Engine.Contexts()` 返回存活 Context；`Context.Close` 调 `disposeBrowserContext`，并关闭其下所有 Page。
  3. Page 所有权挂在 Context 上：`Target.createTarget{browserContextId}` 创建；Context 关闭后其 Page 一律失效。
  4. 隔离验证口径：Cookie、cache、localStorage、默认权限状态四项，两 Context 互不可见。
  5. `ContextOptions` 的 `StorageState/Viewport/Permissions/Locale/TimezoneID` 保持"已定义未实现"，`Options()` 原样返回；调用方传入非零值时返回 `unsupported_capability`（不要静默忽略，否则 M5 前用户会以为仿真生效）。
  6. 并发上限与回收（2026-12-13 已定，不再是建议值）：默认 `MaxContexts=4`、`MaxPagesPerContext=8`；空闲 10 分钟**仅回收 `Pages()==0` 的 Context**，有 Page 的一律不动；三项均可配置。超限返回结构化错误（不得 panic / OOM）；因回收被销毁的 Context，其后调用返回 `detached` 并在消息中说明"已因空闲回收关闭"，不得伪装成页面错误。
- 先写失败测试：`page/context_test.go`（假 transport）断言 create/list/dispose 语义、关闭 Context 时 Page 失效、超限报错；`core/contract_test.go` 补 `fake.Engine` 的同名契约用例。
- 验收：两个真实 Context 的 Cookie/localStorage 互不影响（E2E 在 WP6）；假传输单测全绿。
- 回滚点：Context 能力由 `Engine` 开关控制，回退为单默认 Context 不影响 M1 路径。

### WP3 Frame / OOPIF（2d）

- 落点：新增 `page/frame.go`（frame 注册表）、`page/frame_events.go`（事件 → frame 状态）、改 `page/page.go`（`Frame()` 委托注册表）、`locator/inject.go`（跨域分支）。
- 任务：
  1. `Page.enable` + `Page.getFrameTree` 建树；订阅 `Page.frameAttached` / `Page.frameDetached` / `Page.frameNavigated`，父 frame 失效时级联清理子 frame。
  2. browser 级 `Target.setAutoAttach{autoAttach:true, waitForDebuggerOnStart:false, flatten:true}`；收到 `Target.attachedToTarget`（`type=="iframe"`）后在**新 session** 内 `Page.enable` 并登记为对应 frame 的 OOPIF 会话。
  3. 每个 frame 一个 isolated world：`Page.createIsolatedWorld{frameId, worldName:"w7h"}` 取 `executionContextId`，配 `Page.addScriptToEvaluateOnNewDocument{source, worldName}` 让新文档自动注入；选择器引擎只在该 world 内求值，避免污染页面上下文。
  4. 事件乱序：按 `loaderId` 归并，`frameNavigated` 之前的子事件进缓冲，导航完成后按序回放；缓冲上限固定，超限丢弃并记 `frame_events_dropped`。
  5. 定位解析：同源 frame 保留现有 `contentDocument` 快路径（`inject.js:172-181`）；跨域时 `contentDocument` 必为 null，改为在该 OOPIF session 的 world 内求值。`frameLocator` 的 `Frames []string`（`inject.go:59`）语义不变。
  6. `Page.Frame(sel)` 与 `frameLocator.Frame(sel)` 返回值保持 `core.FrameLocator`，签名不变。
- 先写失败测试：`page/frame_test.go` 用假 frame 树断言父子关系、detach 级联、乱序回放、buffer 溢出计数；`locator` 侧断言跨域时不再走 `contentDocument` 分支。
- 验收：真实 Chromium 下 `oopif.html` 的 `#cross-frame` 内元素可定位、可填表、可提交；事件带正确 `TargetID/PageID/FrameID`。
- 回滚点：OOPIF 分支失败时降级为"跨域 frame 明确报 `unsupported_capability`"，不得回退到主文档解析。

### WP4 句柄与 Shadow DOM（1.5d）

- 落点：`page/locator_actions.go`、`locator/inject.js`、新增 `locator/closed_shadow.go`（CDP 侧解析）。
- 任务：
  1. 句柄记录 `{sessionId, frameId, loaderId, worldId, backendNodeId, objectId}`；**解析路径随句柄走**，不允许跨 frame/session/world 复用。
  2. 失效检测：`Page.frameNavigated`（同 frameId、新 loaderId）、`Runtime.executionContextDestroyed` / `executionContextsCleared` 时置失效。
  3. 句柄失效重试：动作总超时内重新解析（最多 3 次），仍失败返回 `detached`；不得点"看起来相似"的元素。**注意与能力缺失区分**：`detached` 才重试，`unsupported_capability` 立即返回（见 §0 ④）。
  4. open shadow：保持现状（`shadowRoot` 遍历，`inject.js:150-152`），仅补回归。
  5. closed shadow：`DOM.getDocument{depth:-1, pierce:true}` + `DOM.performSearch{query, includeUserAgentShadowDOM:true}` + `DOM.getSearchResults` → `DOM.pushNodesByBackendIdsToFrontend` → `DOM.resolveNode{backendNodeId, executionContextId}`，全程在该 frame 所属 session/world 内完成。OOPIF 的 closed root 用其自身 session。
  6. 禁止用 `element.shadowRoot` 判定 closed root（它恒为 null）；解析失败一律 fail closed，且**不重试**——能力缺失重试不会变好，只会把 3 次预算耗在结构性问题上。
  7. 两类失败必须可区分：`detached`（句柄/页面失效，可重试）与 `unsupported_capability`（引擎能力缺失，不可重试）使用不同错误码与不同日志字段，工具层 JSON 都要带 `code` 与 `target/page/frame`。
- 先写失败测试：`locator/closed_shadow_test.go` 断言 pierce 路径的调用序列与失败分支；`page/handle_test.go` 断言导航后旧句柄返回 `detached` 且重试次数封顶。
- 验收：`shadow.html` 的 `#shadow-closed-btn` 可点击并触发 `window.__shadowClosedClicks` 自增；刷新后旧句柄失效。
- 回滚点：closed shadow 能力开关关闭时，命中 closed root 的定位返回 `unsupported_capability`，open 路径不受影响。

### WP5 旧工具迁移（0.75d）

- 落点：`internal/tools/browser.go`（`browser_tabs:69`、`browser_close:82`、`browser_export_table:92`、`browser_downloads:107`）、`internal/browser/core_adapter.go`、`internal/browser/manager.go`（只读，不加能力）。
- 任务：
  1. 四个工具改走 core：`tabs` → `Context.Pages()`；`close` → `Context.Close()`；`export_table`/`downloads` 沿用现有产物路径，只把数据源换成 core Page。
  2. 工具名、参数、JSON 外壳、错误码字段完全不变（NFR-5）。
  3. 旧 `Manager` 保留为适配层；ADR-003 的冻结约定继续有效，不给它加新能力。
- 先写失败测试：`internal/tools/browser_test.go` 为四个工具各加一条"参数不变 + 输出字段不变"的用例。
- 验收：`go test ./internal/tools -run TestBrowser -count=1` 全绿；`browser_open/observe/act` 行为不退化。
- 回滚点：只回滚工具路由（改回旧 Manager），不删除新增的 core/cdp 能力。

### WP6 fixture 与回归（1d）

- 落点：新增 `testdata/browsersite/context.html`（写读 cookie + localStorage + 一个权限探针），`internal/browser/m2_e2e_test.go`，必要时扩 `cmd/browsersite/main_test.go`。
- **不重建** `oopif.html` / `oopif-child.html` / `shadow.html`（已存在且覆盖 open+closed）。
- 用例：

| 用例 | 断言 |
| --- | --- |
| Context 隔离 | 两个 Context 各写 cookie/localStorage，互不可见；cache 不复用 |
| 跨域 iframe | `oopif.html` 内填表 + 提交成功；事件 `TargetID/PageID/FrameID` 正确 |
| open shadow | `#shadow-open-btn` 可点，状态文案更新 |
| closed shadow | `#shadow-closed-btn` 可点，`__shadowClosedClicks` 自增 |
| 句柄重试 | 刷新后旧句柄 `detached`，重新定位成功且只点一次 |
| 能力缺失 | 强制关闭 auto-attach 后跨域 frame 返回 `unsupported_capability`，且不重试、不回退主文档 |
| 并行 | 2 Context + 4 Page 并行操作，事件不串号 |

- 运行要求：跨域用例必须起双监听（`-addr 127.0.0.1:18080 -alt 127.0.0.1:18081`，见 `cmd/browsersite/main.go:55-56`），否则 OOPIF 不成立。
- 验收：`go test ./internal/browser -run 'TestM2' -race -count=20` 零失败；无 Chromium 环境整包 skip 并打印原因（不 fail）。该 `-count=20` 只证明 M2 新用例稳定，**不等于** SPEC-028 AC-2 的 flake 基线——后者按 §0 ② 延至传输层定稿后重测。
- 回滚点：新增测试全部独立文件，删除即回滚。

### WP7 收尾（0.75d）

- 落点：`internal/browser/host_windows.go`（能力检测入口）、`.github/workflows/ci.yml`、`internal/selftest/cases_v130.go`（**版本文件待确认**，当前最新为 `cases_v129.go`）、`GUIDE.md`、`CHANGELOG.md`、`docs/browser-core-decisions.md`（只追加证据）。
- 任务：
  1. WebView2 侧对 Context/OOPIF/closed shadow 返回 `unsupported_capability`（错误码已存在，`core/errors.go:37`），不静默降级。
  2. CI：浏览器 E2E 在无 Chromium 的 runner 上 skip 且被断言；`amd64` + `386` 构建矩阵保持（NFR-4）。
  3. selftest 增至少 2 个 case（浏览器核心冒烟），归入新 `cases_v1xx.go`；无 Chromium 时返回 `skip` 而非 `fail`。
  4. 修正 §2.3 的三处文档不一致；更新 `cmd/cdp_probe/matrix.go:260` 的文案（不要只改生成的 md）。
  5. ADR 只追加"补充证据"，不回改旧结论。
- 验收：CI 全绿；`python scripts/check.py` 通过；文档改动可 `git diff` 复核。

---

## 4. 排期（12 个工作日）

| 累计工作日 | 工作包 | 产出 |
| --- | --- | --- |
| 0 – 2 | WP-1 | 30 fixture + 7 工具回归网（SPEC-028 AC-1/AC-4） |
| 2 – 2.5 | WP0 | 基线复核结论 + 延期口径确认 |
| 2.5 – 4.5 | WP1 | `cdp/` 包 + 会话路由单测 |
| 4.5 – 6 | WP2 | Context 生命周期 + 隔离单测 |
| 6 – 8 | WP3 | frame tree + OOPIF + isolated world |
| 8 – 9.5 | WP4 | 句柄失效重试 + closed shadow |
| 9.5 – 10.25 | WP5 | 4 个旧工具迁移 |
| 10.25 – 11.25 | WP6 | 7 组 E2E + 并行回归 |
| 11.25 – 12 | WP7 | 收尾、CI、文档修正 |

WP-1 与 WP6 是仅有的两个"没有退路"的包：前者决定 M2 改动有没有回归网兜底，后者决定能否验收。WP1 决定 M2 能否成立。其余包可压缩，这三个不建议压。

---

## 5. 追踪矩阵

| 需求 | 清单 | 工作包 | 测试 | 证据 |
| --- | --- | --- | --- | --- |
| SPEC-028 AC-1/AC-4 | 30 fixture、7 工具回归 | WP-1 | `page/fixtures_test.go`、`internal/tools/browser_test.go` | 30/30 + 全绿输出 |
| FR-2.1 | M2-01..03、M2-14 | WP2 | `page/context_test.go`、`m2_e2e_test.go::Context隔离` | 两 Context cookie/localStorage 差异快照 |
| FR-2.2 | M2-04..07 | WP1、WP3 | `cdp/session_test.go`、`m2_e2e_test.go::OOPIF` | 事件 `TargetID/FrameID` 断言 |
| FR-2.3 | M2-08..13 | WP3、WP4 | `page/frame_test.go`、`page/handle_test.go` | 刷新后 `detached` + 重试成功 |
| FR-2.4 | M2-11 | WP4 | `locator/closed_shadow_test.go`、`m2_e2e_test.go::ClosedShadow` | `__shadowClosedClicks == 1` |
| M2-15 | 测试 | WP6 | `TestM2*` `-count=20` | 20 轮零失败日志 |
| NFR-4 | amd64/386 构建 | WP7 | CI 矩阵 | 构建产物 |
| NFR-5 | 7 个工具不退化 | WP5 | `internal/tools/browser_test.go` | 全绿输出 |
| NFR-8 | 结构化日志含 target/page/frame | WP1、WP3 | 日志字段断言 | 一条 action 日志样本 |
| NFR-9 | 2 Context + 4 Page 不 OOM | WP2、WP6 | 并行用例 | 任务管理器内存截图（真机待补） |
| C-01..C-07 | 横切收尾 | WP7 | — | 逐条对照 implementation-path §6 |

---

## 6. 完成定义

M2 判定完成需同时满足（第 1 条是开工门禁，不是 M2 内部结论）：

1. WP-1 门禁全绿：30/30 fixture + 7 个旧工具回归通过。
2. 两个 Context 的 Cookie、cache、localStorage、默认权限状态互不影响。
3. 跨域 OOPIF 内可定位、填表、点击并提交；事件带正确 `TargetID/PageID/FrameID`。
4. open / closed shadow 内按钮均可操作；定位失败一律 fail closed，不回退主文档。
5. 页面刷新、frame detach 后旧句柄返回 `detached` 并重试成功；能力缺失返回 `unsupported_capability` 且不重试、不跳过。
6. 至少 2 Context + 4 Page 并行稳定；默认上限 4 Context / 8 Page，空闲 10 分钟仅回收无 Page 的 Context；超限结构化报错，不 panic、不 OOM。
7. 旧 7 个 `browser_*` 工具行为不退化；`amd64`/`386` 构建通过。
8. `-race` 与 `-count=20` 零失败；无 Chromium 环境 skip 而非 fail。该压测只证明 M2 新用例稳定，不替代 SPEC-028 AC-2。
9. Win7 真机结果仍标 `deferred: release gate`（SPEC-019）；NFR-9 的 Win7 4GB 结论在 M2 内不声称达标，本阶段不伪造通过项。

---

## 7. 风险与回滚

| 风险 | 触发信号 | 处置 |
| --- | --- | --- |
| M1 债务污染 M2 验收 | SPEC-028 的 AC-2/AC-3 延期后被遗忘 | M2 收尾时在 SPEC-028 与 index 标注"待重测"，并排进 M3 首个工作包；M2 新测试不替代基线 |
| 109 不支持 `setAutoAttach.filter` | 探测器返回 `-32602` | 客户端按 `TargetInfo.type` 过滤，不改架构 |
| OOPIF 事件乱序 / 重复 attach | 偶发 frame 状态错乱 | 幂等注册 + `loaderId` 归并 + 有界缓冲；`-race -count=20` 压测 |
| closed shadow 与 isolated world 错配 | 解析到错误节点 | 句柄绑定 session/frame/world；失败 fail closed |
| 空闲回收误杀长流程 | 任务中途 `detached` 且消息提示"因空闲回收关闭" | 只回收 `Pages()==0` 的 Context；有 Page 一律不动；回收可整体关闭 |
| 能力缺失被伪装成句柄失效 | 同一选择器反复报 `detached` 却不随刷新消失 | 错误码分流：`unsupported_capability` 不重试；日志带 frame URL/name |
| 工具迁移回归 | 四个旧工具输出字段变化 | 旧 Manager 路径保留到 M2 全量验收，只回滚路由 |
| 资源压力（Win7 4GB） | 多 Context 下内存飙升 | 限制数量 + 空闲回收；真机数据只能来自真机 |
| 文档再次漂移 | 规划文档写成既成事实 | WP7 强制修正 §2.3 三处；矩阵改生成器 |

回滚策略：M2 全部新增能力走 feature 开关；关闭后行为等价于 M1。代码回滚只需摘掉 `cdp/` 包的接线，不删除文件，便于定位。

---

## 8. 验证命令

前置门禁（WP-1）：

```powershell
go test ./internal/browser/page -run TestFixtures -count=1
go test ./internal/tools -run TestBrowser -count=1
```

单包（每完成一步就跑）：

```powershell
go test ./internal/browser/cdp/... -race -count=1
go test ./internal/browser/page/... ./internal/browser/locator/... ./internal/browser/core/... -race -count=1
go test ./internal/tools -run TestBrowser -count=1
```

M2 验收：

```powershell
go test ./internal/browser -run 'TestM2' -race -count=20
go test ./... -count=1 -timeout 15m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
python scripts/check.py
```

探测器复核（非阻断）：

```powershell
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html
```

SPEC-028 延期项（传输层定稿后执行，不属于 M2 完成判定）：

```powershell
go test ./internal/browser/page -run TestFixtures -count=1 -v
for ($i=1; $i -le 20; $i++) { go test ./internal/browser/page -run TestFixtures -count=1 }
go test ./internal/browser/page -run TestPerf -count=1 -v
```

性能数据必须在新传输层上重新采集 ≥200 次样本，写入 `docs/browser-core-perf.md` 并注明硬件；不得复用 M1 旧数据。

---

## 9. 收尾要动的文档

| 文件 | 改动 |
| --- | --- |
| `docs/browser-core-implementation-path.md` | 修正 `:55`、`:267`、`:268` 三处（见 §2.3） |
| `cmd/cdp_probe/matrix.go` | `:260` 文案改为"M2 已由 `internal/browser/cdp` 接管"，再重新生成两份矩阵文档 |
| `docs/specs/SPEC-028-fixture-suite-perf-baseline.md` | 已加拆分决议节；M2 收尾时补 WP-1 的实测证据，仍不勾 AC-2/AC-3 |
| `docs/specs/browser-core-index.md` | 已改状态行；M2 拆票后更新票据表与需求覆盖表 |
| `docs/browser-core-decisions.md` | 追加 ADR-004 的补充证据与 M2 实测结论 |
| `docs/known-limitations.md` | 记录 Win7 真机未验证项与 WebView2 能力缺口 |
| `GUIDE.md` / `CHANGELOG.md` | 新能力示例与限制 |

---

## 10. 待确认

已确认项见 §0，不再重复。以下为剩余未知，均不阻塞开工：

1. **selftest 版本文件**：`cases_v130.go` 的版本号以发布计划为准。
2. **`setAutoAttach.filter`**：109 是否支持，WP0 用探测器确认；不支持则客户端过滤（已按此设计）。
3. **AC-2/AC-3 重测时点**：传输层定稿后具体排在 M2 收尾当天还是 M3 首个工作包，排期时定。
4. **Win7 真机到位时间**：不阻塞 M2，只影响 SPEC-019 的 close 时点。
