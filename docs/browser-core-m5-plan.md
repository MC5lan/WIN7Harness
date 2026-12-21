# 浏览器核心 M5 实施计划（Cookie / Storage / 仿真）

- 文档版本：1.0
- 日期：2026-12-21
- 配套：`docs/browser-core-requirements.md`、`docs/browser-core-implementation-path.md`、`docs/browser-core-decisions.md`、`docs/specs/browser-core-index.md`
- 状态：**计划（v1.0，开工口径已确定，按 SPEC-058..064 执行）**。本文件不是验收记录，未完成项一律不勾选
- 排期：单人串行，**8 个工作日**（含 1 天前置契约）
- 覆盖：FR-5.1 / FR-5.2、M5-01..M5-13、NFR-4/5/6/7/8、M5 dev gate

---

## 0. 开工口径记录（2026-12-21）

本表是 M5 范围与口径的**唯一决策来源**，按需求文档、历史 ADR 与用户「继续按照流程开工」的指示落盘；后续变更只能追加新行并注明日期，不覆盖旧行。

| # | 议题 | 决策 | 影响章节 |
| ---: | --- | --- | --- |
| ① | M5 范围 | FR-5.1（Cookie / localStorage / sessionStorage / storageState / 登录态复用）与 FR-5.2（设备、UA、语言、时区、地理位置、颜色方案、CPU/网络限速、权限）全部落地，覆盖 M5-01..M5-13；**不新增面向模型的 `browser_*` 工具**（`browser_storage`/`browser_emulate` 仍归 M7 冻结预算 11 个工具）；只交付 Go core API、fixture、E2E、selftest 与文档 | §1.1、§3 |
| ② | 引擎范围 | 仅 Chromium 109 实现；新增 `CapabilityStorage` 与 `CapabilityEmulation` 并入 `CapabilitiesM5`，仅由 `chromium109` 声明；WebView2/未声明引擎对全部 M5 能力与 `ContextOptions` 新字段返回 `unsupported_capability`（fail closed，SPEC-041 模式） | §1.2、§3 WP0 |
| ③ | 登录态策略 | 持久 profile 只给登录窗口；业务上下文一律临时隔离 Context + `StorageState`。`StorageState` 支持内存导入/导出与文件保存/加载：默认 Playwright storageState JSON，另支持 Cookie JSON 与 Netscape Cookie 文件；文件保存/加载受本地路径白名单、防覆盖、只读策略与审计约束；默认明文（文档明确警示敏感），可选 Windows DPAPI 加密（非 Windows 请求加密返回 `unsupported_capability`）；DPAPI 不改变跨机器可移植性（密文仅当前 Windows 用户可解） | §3 WP2 |
| ④ | 存储 API | Context 级可选扩展 `CookieStore`（`GetCookies/SetCookies/DeleteCookies/ClearCookies`，基于 browser-level `Storage.*` + `browserContextId` 作用于当前 Context，无页也可用）；Context 级可选扩展 `StorageStateManager`（`ExportStorageState/ImportStorageState/SaveStorageStateFile/LoadStorageStateFile`）；Page 级可选扩展 `WebStoragePage`（当前顶层 origin 的 localStorage/sessionStorage 读取/写入/删除/清空）。导入 Cookie 立即生效，localStorage 对 origin 匹配的已有页直接 JS 写入，无匹配页/无页的 origin 挂起并在新页导航时经 `Page.addScriptToEvaluateOnNewDocument` 在文档脚本执行前写入；状态内容（Cookie/值/token）不进入日志/审计/错误消息 | §3 WP1/WP2 |
| ⑤ | 仿真 API | `ContextOptions` 扩展 `UserAgent/AcceptLanguage/Platform/Geolocation/ColorScheme/ReducedMotion/CPUThrottlingRate`（原 `Viewport/Locale/TimezoneID` 一并在 M5 实现）；新增 Context 级可选扩展 `EmulationController`（`SetViewport/SetUserAgent/SetGeolocation/SetTimezone/SetLocale/SetEmulatedMedia/SetCPUThrottlingRate`），创建时应用到新页、运行时更新现有页 root session 与后续新页；`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`，运行时 `SetLocale` 同步刷新 `acceptLanguage` 覆盖（`Intl` 即时生效，已加载文档 `navigator.language` 随重载/新页刷新）；网络限速复用 M4 `NetworkEmulator`（`Network.emulateNetworkConditions`）不再造第二套；设备预设提供 `iphone-13`、`pixel-5`、`win7-small` | §3 WP3 |
| ⑥ | 权限策略 | 默认拒绝；`ContextOptions.Permissions` 在 Context 创建时显式授予；Context 级可选扩展 `PermissionManager`（`GrantPermissions(origin 可空)/ResetPermissions`）。支持名称：`geolocation`、`notifications`、`clipboard-read`（映射 `clipboardReadWrite`）、`clipboard-write`（映射 `clipboardSanitizedWrite`）；未知名称/非法 origin 返回 `permission_failed` 且零 CDP 副作用 | §3 WP4 |
| ⑦ | 只读与安全 | Cookie/Storage/Emulation/Permission 的上下文配置 API 在只读模式允许（用于登录态准备与复现环境，不直接修改目标站数据）；`StorageState` 文件保存/加载属于本地文件动作，沿用 SPEC-042 策略（白名单、规范化、链接逃逸、防覆盖、审计，只读模式拒绝）；审计只记录动作/结果/错误码，不记录 Cookie 值、localStorage 值、Geolocation 或密文；`ContextOptions.StorageState` 内存导入在只读模式允许 | §3 WP1–WP4、§7 |
| ⑧ | 能力矩阵与验收环境 | M5 关键 CDP 方法在 Chromium 109 协议清单中均已声明；以真实 Chromium 109.0.5414.0 的 M5 E2E（GitHub Actions `e2e-browser`）作为实测证据，回填 `docs/browser-core-decisions.md` 的 M5 实测补充证据；Win7 SP1 真机结论 `deferred: release gate`（ADR-006/SPEC-019）；20 轮 `-race` 稳定性压测沿用既有未验证项说明 | §6、§8 |
| ⑨ | 票据结构 | 拆为 SPEC-058..064（7 票）：契约/能力位/错误码/能力基线 → Cookie → StorageState/DPAPI → 仿真/预设 → 权限 → fixture 与 E2E → 收尾；每票先写失败测试（假 transport）再实现，E2E 在 CI 真机补跑 | §3、§5 |

---

## 1. 范围

### 1.1 本阶段交付

| 需求 | 内容 | 对应清单 |
| --- | --- | --- |
| FR-5.1 | Cookie 读取/写入/删除/清空；Cookie JSON/Netscape/Playwright storageState 导入导出；localStorage/sessionStorage 读写清空；storageState 保存/加载（cookies + origins/localStorage）；登录态跨 Context 复用；可选 DPAPI 加密 | M5-01..M5-06 |
| FR-5.2 | 设备仿真（viewport/DPR/mobile/touch）；UA/Accept-Language/platform；地理位置/时区/颜色方案/减少动画；CPU/网络限速；权限授予/重置（默认拒绝）；设备预设 | M5-07..M5-12 |
| 测试与收尾 | fixture 增量 + 真实 Chromium 109 E2E（登录态跨 context、仿真截图、时区、权限、离线）；ST84/ST85 自检；能力位、文档、索引、CI 评审 | M5-13、NFR-4/5/6/7/8 |

### 1.2 明确不做（防止范围蔓延）

- **WebView2**：不实现任何 M5 能力，统一 `unsupported_capability`（同 M2/M3/M4 口径）。
- **M7 工具**：不新增 `browser_storage` / `browser_emulate` 等模型工具；不扩展旧 7 个 `browser_*` 工具与 M4 的 `browser_har`/`browser_network`（NFR-5）。
- **M6**：trace/录屏/视觉回归、失败自动归档 HAR 不实现。
- **Cookie 策略高级项**：不做 Chrome 扩展/Partitioned Cookie（CHIPS）专用建模、不做第三方登录/密码管理器；仅支持标准 Cookie 字段。
- **设备预设**：只固化为 3 个可测试预设（`iphone-13` / `pixel-5` / `win7-small`），不做完整 Playwright device registry。
- **权限**：只映射 4 个常用名称（geolocation/notifications/clipboard-read/clipboard-write），不做全量 `Browser.PermissionType` 枚举。
- **不新增 DPAPI 配置种子/自动持久化存储**：storageState 文件由调用方显式指定路径与是否加密，不自动写入 profile。

### 1.3 与 M2–M4 的交界

M5 全部建在既有底座之上，不重写：

- `core.ContextOptions`（`StorageState/Viewport/Permissions/Locale/TimezoneID`）由 M2 预留，本阶段实现并扩字段（不改 `Context` 冻结方法签名）。
- M4 `NetworkEmulator` 已提供 `Network.emulateNetworkConditions`（离线/限速/neutral 复位），M5-10 的网络限速直接复用；M4 `CapabilityNetworkEmulation` 的 fail-closed 与只读策略不改。
- `page/engine.go` 的 Context 生命周期、隔离 Context 创建（`Target.createBrowserContext`）、OOPIF 新 session 钩子、`attachedCtx` 附加页归属、空闲回收与能力门禁（`requireCapability`）复用。
- `page/localpath.go` 的 `LocalPathPolicy`、`localPathDecision`、`AuthorizeLocalPath`、审计与只读策略复用；新增 `LocalFileStorageState` 动作，不新造第二套路径校验。
- `page/route.go` 的 `Context` 路由/认证队列不冲突；M5 Cookie 与 HAR 脱敏无耦合（HAR 脱敏仍按 SPEC-050/051 生成时执行）。
- DPAPI 先例见 `internal/core/secret_windows.go`（`CryptProtectData/CryptUnprotectData` + `LocalFree`）；page 包内复制最小封装并加 `_windows.go`/`_other.go` 构建标签，避免 page 反向依赖 `internal/core`。

---

## 2. 开工基线（2026-12-21 已核对）

### 2.1 仓库事实

| 事实 | 证据 | 对计划的影响 |
| --- | --- | --- |
| `ContextOptions` 五个 M5 字段已定义但被拒绝 | `internal/browser/core/context.go`、`internal/browser/page/engine.go`（`validateContextOptions`） | SPEC-058 替换能力门禁与校验；M2 既有 AC-7 测试继续以未声明能力引擎验证 fail closed |
| `Cookie/Viewport/Permission/KeyValue/OriginStorage/StorageState` 类型已在 core 预留 | `internal/browser/core/context.go` | M5 复用并补 JSON tag/校验/扩展方法，不改类型名 |
| 现有能力位无存储/仿真位，`chromium109` 声明 M2|M3|M4 | `internal/browser/core/engine.go`、`core_adapter.go`、`core_adapter_capabilities_test.go` | 新增 `CapabilitiesM5` 并加入 `chromium109`，WebView2/auto/chrome/edge 保持 0 |
| CDP 109 协议清单已包含 M5 关键方法（`Storage.*`、`Network.*Cookies`、`DOMStorage.*`、`Emulation.*`、`Browser.grantPermissions/resetPermissions`） | `docs/cdp-capability-matrix.json`（各域 methods，状态多为 declared） | 无需缺方法降级；由 M5 E2E 在真实 Chromium 109 上回填实测证据 |
| `ContextTransport` 只提供 Context 生命周期，不提供 browser-level 通用调用 | `internal/browser/page/transport.go`、`core_adapter.go`（`managerTransport` 已有浏览器级连接 `browserConn`） | SPEC-058 增加可选 `BrowserCaller` 扩展并由 `managerTransport` 实现，供 `Storage.*`/`Browser.grantPermissions` 使用 |
| 现有 `Manager.CorePage` 附加页归属引擎隐式 Context（`attachedCtx`） | `internal/browser/page/engine.go`、`route_fetch_test.go::TestAttachPageOwnerContextFanout` | M5 Context 级 API 在附加页上同样可用；`NewPage`/附加页初始化钩子可复用 |
| `LocalPathPolicy` 已有白名单/链接逃逸/只读/审计；写入产物用 `SaveUserArtifact` | `internal/browser/page/localpath.go`、`core/artifacts.go` | `storageState` 文件保存/加载复用 `localPathDecision`/`AuthorizeLocalPath`，新增 `LocalFileStorageState` 动作（读写均支持，只读模式拒绝） |
| fixture `context.html` 已可写 Cookie/localStorage 并探测 geolocation 权限 | `testdata/browsersite/context.html`、`cmd/browsersite` | M5-13 复用 `context.html`，新增 `emulation.html` 与 `/m5/echo` 端点；不重建已有 fixture |
| 真实 Chromium 109 运行时仅在 CI 的 `e2e-browser` 缓存/下载；本机无运行时与 CGO | `.github/workflows/ci.yml`、CI-20261221-02 记录（run `50708937053` 成功） | 本地假 transport 测试 + 双架构构建；M5 E2E 与 ST84/ST85 真机路径通过 GitHub Actions 补跑 |
| DPAPI 既有实现仅 `internal/core` 内部非导出 | `internal/core/secret_windows.go` | page 包内新增独立 DPAPI 封装（Win7+ 可用 `crypt32.dll` 稳定 API），非 Windows 返回不支持 |

### 2.2 既有边界（不得声称已完成）

| 项 | 状态 | 证据 | 处理 |
| --- | --- | --- | --- |
| `TestM4 -race -count=20` 20 轮压测 | 未验证 | SPEC-057/056 实现记录与 CI-20261221-02 | M5 不声称该项达标；如用户要求另行补跑 |
| Win7 SP1 真机 | `deferred: release gate` | ADR-006、SPEC-019 | M5 同样只做开发机 + GitHub Actions 证据；不伪造 Win7 通过 |
| WebView2 M2–M5 | fail closed | SPEC-041/048/057 | M5 在 WebView2 返回 `unsupported_capability` |

---

## 3. 工作包与工票

| 票据 | 工作包 | 工期 | 依赖 | 主要落点 |
| --- | --- | ---: | --- | --- |
| SPEC-058 | WP0 契约：能力位、错误码、ContextOptions 扩展、BrowserCaller | 1d | — | `core/{engine,errors,context}.go`、`page/{engine,transport}.go`、`core_adapter.go` |
| SPEC-059 | WP1 Cookie 读写/删除与多格式导入导出 | 1d | 058 | `core/cookies.go`、`page/storage_cookies.go` |
| SPEC-060 | WP2 localStorage/sessionStorage、storageState、DPAPI | 1.5d | 058, 059 | `core/storage_state.go`、`page/storage_page.go`、`page/storage_state*.go` |
| SPEC-061 | WP3 设备/UA/语言/时区/地理位置/媒体/CPU 仿真与预设 | 1.5d | 058 | `core/emulation.go`、`page/emulation.go` |
| SPEC-062 | WP4 权限授予/重置 | 0.75d | 058, 061 | `core/permissions.go`（可选）、`page/permissions.go` |
| SPEC-063 | WP5 fixture 增量与 M5 E2E 回归 | 1.25d | 059..062 | `cmd/browsersite`、`testdata/browsersite/emulation.html`、`internal/browser/m5_e2e_test.go` |
| SPEC-064 | WP6 收尾：能力声明、selftest ST84/ST85、文档与 CI | 1d | 063 | `internal/selftest/cases_v133.go`、文档、索引、ci-reviews、workflow 纳入评估 |

依赖顺序固定：`SPEC-058 → 059 → 060`、`058 → 061 → 062 → 063 → 064`；合计约 8 个工作日。每个工作包**先写失败测试（假 transport）再实现**，没有可观察失败的新测试不算完成。

### 验收标准（dev gate）

M5 判定完成需同时满足（对齐需求 §8 与 implementation-path §7）：

1. SPEC-058 契约与能力位落地；未声明 `CapabilitiesM5` 的引擎对全部 M5 新字段/接口 fail closed。
2. Cookie API 作用域为当前 Context（browserContextId 隔离）；JSON/Netscape/Playwright storageState 格式往返与错误输入有表驱动单测。
3. `StorageState` 导出 → 新隔离 Context 导入后 Cookie/localStorage 可见且免重新登录；DPAPI 加密文件在 Windows 可往返且密文不含明文；文件保存/加载白名单、只读、防覆盖与审计生效。
4. localStorage/sessionStorage 读写/删除/清空在真实 Chromium 109 生效；导入状态在首 page 导航前生效。
5. 仿真：viewport/DPR/mobile/touch 生效且截图尺寸随 DPR 变化；UA/Accept-Language/platform、Locale、Timezone、Geolocation、ColorScheme/ReducedMotion、CPU 限速参数正确应用，新页继承，运行时更新与 reset 语义清晰；3 个设备预设可查可用。
6. 权限：默认拒绝；显式授予 geolocation 后 `navigator.permissions` 为 granted 且可获取模拟坐标；`ResetPermissions` 后恢复默认；未知权限/非法 origin 返回 `permission_failed` 且无 CDP 副作用。
7. fixture 增量与 `TestM5E2E*` 在 GitHub Actions `e2e-browser` 真实 Chromium 109.0.5414.0 上通过并零 skip；`go build ./...` amd64/386 通过；旧工具与 M2–M4 回归不退化。
8. selftest 新增 ST84/ST85（无 Chromium 109 时 skip，总数 83→85）；文档/GUIDE/CHANGELOG/known-limitations/索引/需求 §4.3 注记/ci-reviews 同步；Win7 结论标 `deferred: release gate`。

### 回滚策略

M5 全部能力走新增 `CapabilitiesM5` 与可选扩展接口；关闭能力位/移除装配声明后行为等价于 M4。新增文件独立；`ContextOptions` 新字段仅追加、旧零值行为不变。若 CI 真机发现 CDP 109 行为差异，按票据回修并在 `browser-core-decisions.md` 追加证据，不静默降级。

---

## 4. 排期（8 个工作日）

| 累计工作日 | 工作包 | 产出 |
| ---: | --- | --- |
| 0 – 1 | WP0 | SPEC-058 契约、能力位、错误码、BrowserCaller |
| 1 – 2 | WP1 | SPEC-059 Cookie 与格式解析 |
| 2 – 3.5 | WP2 | SPEC-060 localStorage/storageState/DPAPI |
| 3.5 – 5 | WP3 | SPEC-061 仿真/预设 |
| 5 – 5.75 | WP4 | SPEC-062 权限 |
| 5.75 – 7 | WP5 | SPEC-063 fixture + M5 E2E（CI 真机验证） |
| 7 – 8 | WP6 | SPEC-064 收尾与文档/CI 评审 |

---

## 5. 追踪矩阵

| 需求/清单 | 票据 | 测试 | 证据 |
| --- | --- | --- | --- |
| M5-01 Cookie 读写删 | SPEC-059 | `core/cookies_test.go`、`page/storage_cookies_test.go` | fake browser-level 调用序列 + M5 E2E |
| M5-02 Cookie 导入导出 | SPEC-059 | 格式表驱动单测（JSON/Netscape/Playwright） | 往返与非法行用例 |
| M5-03 localStorage/sessionStorage | SPEC-060 | `core/storage_state_test.go`、`page/storage_page_test.go` | 假协议 + E2E JS 断言 |
| M5-04 storageState 保存/加载 | SPEC-060 | `page/storage_state_test.go` | 导出→导入跨 Context + 文件往返 |
| M5-05 登录态复用 | SPEC-060 / 063 | `TestM5E2EStorageStateReuse` | 新隔离 Context 免重新登录 |
| M5-06 DPAPI 加密/权限 | SPEC-060 | Windows DPAPI 往返 + 路径策略单测 | 密文不含明文、只读/白名单审计 |
| M5-07 设备仿真 | SPEC-061 / 063 | `core/emulation_test.go`、`page/emulation_test.go`、`TestM5E2EDeviceAndLocaleEmulation` | 参数断言 + 截图 DPR 尺寸 |
| M5-08 UA/Accept-Language/platform | SPEC-061 / 063 | 同上 + `/m5/echo` | JS + HTTP 头断言 |
| M5-09 地理位置/时区/颜色方案/减少动画 | SPEC-061 / 063 | 同上 | JS 断言 + geolocation 坐标 |
| M5-10 CPU/网络限速 | SPEC-061（网络复用 M4 SPEC-054） | `page/emulation_test.go` + 既有 `network_emulation_test.go` | `Emulation.setCPUThrottlingRate` 断言 + M4 回归 |
| M5-11 权限授予/重置 | SPEC-062 / 063 | `page/permissions_test.go` + E2E | 默认拒绝/授予 granted/reset prompt |
| M5-12 设备预设 | SPEC-061 | `core/emulation_test.go` + E2E | 3 个预设字段与生效断言 |
| M5-13 测试 | SPEC-063/064 | `m5_e2e_test.go`、ST84/ST85 | CI 真机日志 + selftest 输出 |
| NFR-4 双架构 | SPEC-064 | `go build ./...` amd64/386 | CI build 矩阵 |
| NFR-5 旧工具 | SPEC-064 | `internal/tools -run TestBrowser` | 回归通过 |
| NFR-6 安全 | SPEC-059/060/062 | 日志/审计零值泄漏断言 | 不含 Cookie/localStorage/坐标/密文 |
| NFR-7 路径 | SPEC-060 | `storage_state` 路径策略单测 | 白名单/逃逸/覆盖/只读审计 |
| NFR-8 结构化日志 | SPEC-058..064 | `PwError` 稳定码 + 审计动作 | `storage_failed` 等错误码与固定审计字段 |

---

## 6. 风险与回滚

| 风险 | 触发信号 | 处置 |
| --- | --- | --- |
| `Storage.setCookies`/`getCookies` 在 109 browser-level 行为与预期不符 | M5 E2E 失败 | 回退到 page root session 的 `Network.*Cookies` + 临时页；按票据修并在 decisions 记证据 |
| `DOMStorage` 在 about:blank 上对跨 origin 设置失败 | 导入首 page 后 localStorage 未生效 | 首跑真机已命中（`DOMStorage.clear` 报 `Security origin cannot access local storage`）；已按 `a809620` 改为匹配 origin 页面直接 JS 写入 + 无匹配页/无页挂起 `Page.addScriptToEvaluateOnNewDocument` 初始化脚本，load 后移除脚本并清 pending，由 E2E 验证 |
| `Emulation.setLocaleOverride` 只影响 ICU，不改变 `navigator.language` | 设置 `Locale` 后导航语言仍为默认 `en-US` / 运行时更新后页面语言未刷新 | `AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage` 下发 `setUserAgentOverride`；运行时 `SetLocale` 同步下发 `setUserAgentOverride` 与 `setLocaleOverride`；已加载文档需重载/新页刷新 `navigator.language`（`37f5941`，E2E/ST85 验证） |
| 仿真参数对 OOPIF 不生效或 CDP 拒绝 | 子 frame 断言失败/日志错误 | 明确 root session 作用域并写入限制；必要时在子 session 补发且忽略不支持错误，不静默降级 |
| 凭据/状态进入日志或错误文本 | NFR-6 grep 命中 | 生成/错误路径全走固定文案或 `redact.Text`，测试断言日志零 Cookie/localStorage 值 |
| storageState 与持久 profile 混用 | 登录态漂移 | 文档明确持久 profile 只给登录窗口，业务用临时 Context + StorageState；不提供默认 profile 自动导入 |
| 权限授予过宽 | 自动授予未请求权限 | 仅显式 `Permissions`/`GrantPermissions` 调用才发 CDP；默认零调用；E2E 默认 prompt |
| selftest 版本文件硬编码冲突 | `cases_v132_test` 精确数量断言失败 | 开工时先核对 `cases_v132_test.go`，新增 ST84/ST85 后用版本测试锁定 85 |
| CI 真机耗时/超时 | `e2e-browser` 超时或跳过 | M5 E2E 控制用例数量与等待；沿用零 Skip 门禁；如超时按票据减少重复启动 |

回滚策略：M5 能力位未声明或删除新增文件即回到 M4 行为；`ContextOptions` 旧字段在 M5 前仍返回 `unsupported_capability`，M5 后仅在能力位可用时生效。

---

## 7. 验证命令

单包（每完成一步就跑）：

```powershell
go test ./internal/browser/core/... ./internal/browser/page/... -race -count=1
go test ./internal/tools -run TestBrowser -count=1
go test ./cmd/browsersite -count=1
```

M5 验收：

```powershell
go test ./internal/browser -run 'TestM5' -count=1
go test ./internal/browser -run 'TestM5' -race -count=1
go test ./... -count=1 -timeout 15m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
python scripts/check.py
```

说明：本地 Windows 开发机通常无 Chromium 109 运行时/CGO；真实 Chromium 109 E2E 由 GitHub Actions `e2e-browser`（含 Chromium 109 缓存）执行并由日志回填；本地保证假 transport 单测、格式/契约测试、双架构构建与 skip 路径。

---

## 8. 收尾要动的文档

| 文件 | 改动 |
| --- | --- |
| `docs/specs/SPEC-058..064-*.md` | 新增 7 张 M5 票据，实现记录与 AC 勾选按实际证据填写 |
| `docs/specs/browser-core-index.md` | 状态行、M5 票据表、需求覆盖表、就绪表、变更记录 |
| `docs/browser-core-requirements.md` | §4.3 下追加 M5 计划注记（不改 FR 原文） |
| `docs/browser-core-decisions.md` | 追加 M5 口径 ADR 与 M5 实测补充证据（不回改旧 ADR） |
| `docs/known-limitations.md` | WebView2 M5 缺口、Win7 未验证、DPAPI/文件格式/仿真限制 |
| `GUIDE.md` / `CHANGELOG.md` | M5 API 示例与限制、自检 83→85 |
| `docs/win7-validation.md`、`internal/webchat/*` | 自检总数 85 同步 |
| `docs/ci-reviews.md` | M5 E2E 纳入 `e2e-browser` 的 CI 评审记录 |
| `.github/workflows/ci.yml` | 经 CI 评审记录后将 `TestM5E2E*` 纳入 `e2e-browser` 的 `-run`/`$required`（与 M4 同口径） |

---

## 9. 待确认问题

- 无阻断问题。DPAPI 加密默认关闭（敏感文件默认明文，文档警示）；若用户希望默认加密可后续追加新行调整默认，不影响既有文件读取。

---

## 10. 执行结果（2026-12-21 回填）

- 范围交付：SPEC-058..064 全部 `done`（core 可选扩展接口、CookieStore、WebStoragePage/StorageState/DPAPI、EmulationController/预设、PermissionManager、fixture `emulation.html` + `/m5/echo`、三组 `TestM5E2E*`、ST84/ST85 自检总 85）；未新增面向模型的 `browser_*` 工具（仍为 9 个）。
- 真机 CI（`CI-20261221-03`）：`.github/workflows/ci.yml` 在 `0ea7cc7` 以最小增量纳入 `TestM5E2E`；最终 run `50719940810`（head `37f5941`，Chromium 109.0.5414.0 revision 1070054）8/8 job success，`E2E 通过：162 个用例，0 skip`，三组 M5 E2E PASS（3.10s/2.86s/2.93s），staged Chromium selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`（唯一 skip 为 ST16），无 Chromium `selftest (windows)` `PASS=76 FAIL=0 SKIP=9 TOTAL=85`，`browser_smoke=pass version=109.0.5414.0`。
- 首跑修复（均已在实现记录留痕）：`a809620`（localStorage 导入改初始化脚本、`emulation.html` CSS 防 shrink-to-fit、内嵌 `time/tzdata`）；`37f5941`（`Locale` 推导 `acceptLanguage`、运行时 `SetLocale` 同步 `setUserAgentOverride`，E2E 按 `Intl` 即时/重载后 `navigator.language` 语义断言）。
- 文档：SPEC-058..064、索引、ADR-010/M5 实测证据、GUIDE/CHANGELOG/known-limitations/requirements/README/win7-validation/webchat 计数均已同步。
- 未验证：`TestM5E2E -race -count=20` 20 轮稳定性压测未执行；Win7 SP1 真机归 `SPEC-019` release gate（`deferred: release gate`），不宣称 Win7 达标。
