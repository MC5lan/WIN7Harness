# 浏览器核心 M6 实施计划（Trace / 录屏 / 视觉回归 / 失败自动归档）

- 文档版本：1.0
- 日期：2026-12-21
- 配套：`docs/browser-core-requirements.md`、`docs/browser-core-implementation-path.md`、`docs/browser-core-decisions.md`、`docs/specs/browser-core-index.md`、`docs/browser-playwright-core-construction.md` §9
- 状态：**计划（v1.0，开工口径已确定，按 SPEC-065..071 执行）**。本文件不是验收记录，未完成项一律不勾选
- 排期：单人串行，**8 个工作日**（含 0.5 天契约地基）
- 覆盖：FR-6.1 / FR-6.2 / FR-6.3 / FR-6.4、M6-01..M6-11、NFR-4/5/6/7/8、M6 dev gate；ADR-007 决策落地（ADR-011）

---

## 0. 开工口径记录（2026-12-21）

本表是 M6 范围与口径的**唯一决策来源**；沿用 requirements、ADR-001..010 与「继续施工」的既有流程口径。后续变更只能追加新行并注明日期，不覆盖旧行。

| # | 议题 | 决策 | 影响章节 |
| ---: | --- | --- | --- |
| ① | M6 范围 | FR-6.1（Trace 事件模型 + 每步截图/DOM/console/网络摘要 + zip + 查看器）、FR-6.2（`Page.startScreencast` 帧捕获 + 可选 WebM）、FR-6.3（按 locator clip 的视觉回归 baseline/diff/阈值/审批）、FR-6.4（失败自动归档 screenshot/trace/video/HAR）全部落地，覆盖 M6-01..M6-11；**不新增面向模型的 `browser_*` 工具**（`browser_trace` 等仍归 M7，工具预算维持 9/11），只交付 Go core API、fixture、E2E、selftest 与文档 | §1、§3 |
| ② | 引擎与能力位 | 仅 Chromium 109 实现；新增 `CapabilityTrace`、`CapabilityVideo`、`CapabilityVisual` 并入 `CapabilitiesM6`，仅由 `chromium109` 声明；WebView2/未声明引擎对全部 M6 扩展接口与产物动作 fail closed（`unsupported_capability`）；不改冻结的 `Context`/`Page` 方法签名 | §2.2、§3 WP0 |
| ③ | 错误码与接口形态 | 新增稳定错误码 `trace_failed`、`invalid_trace`、`video_failed`、`invalid_video`、`visual_failed`、`invalid_visual`；新增 Page 级可选扩展接口 `TraceRecorder`（`StartTrace/StopTrace/ExportTrace`）、`ScreencastRecorder`（`StartScreencast/StopScreencast/ExportScreencast`）、`VisualRegression`（`CaptureLocator/CompareVisual/ApproveBaseline`）；按 M4 HAR/M5 Storage 模式由调用方类型断言使用 | §3 WP0 |
| ④ | Trace 口径 | 事件模型含 `action.start/action.end`（复用 `ActionOptions.StepName/Meta`、`ActionEvent` 的 Target/Page/Frame/Duration/ErrorCode）、`navigation`/`load`/`domcontentloaded`/`console`/`pageerror`/`dialog` 时间线；每个 locator 动作步骤（结束态，含失败）抓 PNG 截图 + 脱敏 DOM 摘要 + console 尾部 + 网络计数/摘要；网络条目单独收集（不存请求头/响应体）。有界默认：`MaxEvents=2000`、`MaxSteps=200`、`MaxNetworkEntries=500`（可配置上限 10000/2000/5000），超限丢新并计数。zip 含 `trace.json`、`viewer.html`（离线内嵌转义 JSON + 相对步骤文件）、`steps/NNN-<action>.png`、`steps/NNN-<action>.html`；显式导出走白名单/防覆盖/只读拒绝/审计动作 `trace` | §3 WP1 |
| ⑤ | Trace 脱敏（NFR-6） | 在采集/生成时强制脱敏、不可关闭：URL 走 `redact.URL`，标题/console/pageerror/错误消息/Meta/selector/step name 走 `redact.Text`，DOM 走 `redact.DOMExcerpt`（移除 input value、password、textarea 内容），网络仅存方法/脱敏 URL/resourceType/状态/MIME/耗时/长度/脱敏错误文本；viewer HTML 内嵌 JSON 将 `<` 转义为 `<` 防脚本注入；截图像素内容不做 OCR/内容擦除，作为显式限制写入文档 | §3 WP1、§6 |
| ⑥ | 录屏与 WebM（ADR-007 定稿） | `Page.startScreencast` 帧默认以 PNG（`format=png`）捕获到有界内存（默认 `MaxFrames=300`、`MaxBytes=64MiB`，可配置上限 2000/256MiB；`EveryNthFrame=1`），逐帧 `Page.screencastFrameAck`；`ExportScreencast` 默认在 `Path` 生成 zip（`frames/%06d.png` + `index.json`（含序号/时间戳/offset_ms/文件名/MIME/字节数/帧元数据）+ `viewer.html` 离线帧序列播放器）；可选 `WebMPath` 需要调用方显式提供 `FFmpegPath`（不内置 ffmpeg、不默认查 PATH），由外部 ffmpeg 从帧序列编码 WebM（`-c:v libvpx-vp9 -pix_fmt yuv420p`），失败返回 `video_failed`/缺参 `invalid_video`。ADR-007 状态更新为 Accepted（见 ADR-011）；1080p/60s 帧率与磁盘占用作为未验证项如实记录 | §3 WP2、§6 |
| ⑦ | 视觉回归口径 | `core/visual.go` 提供纯 Go PNG 解码/像素 diff/阈值/差分图生成（限制最大像素数防内存放大）；阈值默认全 0 做精确匹配：`PixelThreshold`（0..255 单像素最大通道差容忍）、`MaxDiffPixels`（`>=0`）、`MaxDiffRatio`（0..1）；像素差异 = 任一通道绝对差 `> PixelThreshold`；`Matched = !DimensionMismatch && (DiffPixels <= MaxDiffPixels || DiffRatio <= MaxDiffRatio)`（两个容忍上限任一满足即在容忍范围，默认均为 0 时要求零差异像素）；尺寸不一致始终 mismatch 并生成可比较差分图。`CaptureLocator` 按 locator 匹配/actionability + `Screenshot` clip 截取元素 PNG 并返回 clip/宽高/PNG/SHA256；`CompareVisual` 读取 baseline（缺失返回 `visual_failed` 并提示先审批）、匹配时不写文件、mismatch 且提供 `DiffPath` 时通过 `SaveUserArtifact` 写差分图（`ArtifactDiff`）；`ApproveBaseline` 是唯一创建/更新 baseline 的审批入口（要求非空 `Approver`，可附 `Note`，覆盖更新为原子替换并返回 `Replaced/PreviousSHA256`，写审计），compare 绝不自动更新 baseline | §3 WP3 |
| ⑧ | 产物、路径与只读 | 新增 `ArtifactKind`：`trace`、`video`、`baseline`、`diff`；新增 `LocalFileAction`：`trace`（写）、`video`（写）、`visual_baseline`（读+写）、`visual_diff`（写）。显式导出/审批/差分图写入沿用 SPEC-042 `LocalPathPolicy`（白名单、规范化、链接逃逸、防覆盖、用户产物不得落入失败产物目录）与审计；只读模式下 M6 显式本地文件动作拒绝（`read_only`），内存采集可启动但不落盘。失败自动归档写入 `ArtifactsDir` 内部目录，不受用户白名单限制且只读模式仍允许（失败证据）；自动归档的 trace/video/HAR 随失败目录按 `ArtifactsRetentionDays`（默认 3 天）清理，显式导出产物由用户管理、不参与自动清理 | §3 WP3/WP4、§6 |
| ⑨ | 失败自动归档（M6-10） | 当引擎声明 `CapabilityTrace`（M6）时，`CaptureFailureArtifacts` 在既有 `screenshot.png`/`dom.html`/console 摘要基础上自动追加：`trace.zip`（若 Trace 正在录制/已停止则导出快照且不打断录制；否则生成仅含失败步骤的最小合法 trace，含动作/错误码/脱敏 DOM/console/截图）、`har.har`（若 HAR 正在录制则通过非停止快照生成；否则生成最小合法 HAR 1.2，仅含脱敏页面信息与空 entries；不打断活动录制）、`video.zip`（若 screencast 已捕获帧则保存帧序列快照，不打断活动录制；未启动录屏则省略）；`Artifacts` 追加 `trace/trace_error/video/video_error/har/har_error` 可选字段；归档全程 best-effort，任何单类失败只记录脱敏错误，不改变原动作错误；旧未声明 M6 能力引擎行为与既有测试不变 | §3 WP4 |
| ⑩ | 验收环境与票据 | 真实 Chromium 109.0.5414.0 的 M6 E2E 由 GitHub Actions `e2e-browser` 零 Skip 门禁补跑，并在 `docs/browser-core-decisions.md` 追加 M6 实测补充证据；`Win7` 真机 `deferred: release gate`（ADR-006/SPEC-019）；20 轮 `-race` 压测不冒充已执行。拆票 SPEC-065..071（7 票）：契约地基 → Trace → 录屏/WebM → 视觉回归 → 失败自动归档 → fixture/E2E → 收尾；每票先写假传输失败测试再实现 | §3、§4、§5、§8 |

---

## 1. 范围

### 1.1 本阶段交付

| 需求 | 内容 | 对应清单 |
| --- | --- | --- |
| FR-6.1 | Trace 事件模型（action/locator/URL/时间/结果）；每步截图 + DOM 摘要 + console/网络摘要；zip 打包与离线 HTML 查看器；生成时脱敏 | M6-01..M6-04 |
| FR-6.2 | `Page.startScreencast` 帧捕获；有界 PNG 帧序列 + `index.json` + 离线播放器；可选外部 ffmpeg WebM 编码 | M6-05..M6-06 |
| FR-6.3 | 按 locator clip 截图；baseline 存储、纯 Go 像素 diff/阈值/差分图；baseline 更新/审批流程 | M6-07..M6-09 |
| FR-6.4 | 失败自动保存 screenshot + trace + video + HAR（活动录制快照或最小合法回退） | M6-10 |
| 测试与收尾 | fixture 增量 + 真实 Chromium 109 E2E（trace 可打开、视频可播放、1px 改动能检测、失败一键归档）；ST86/ST87；文档/索引/CI 评审 | M6-11、NFR-4/5/6/7/8 |

### 1.2 明确不做（防止范围蔓延）

- **WebView2**：不实现任何 M6 能力，统一 `unsupported_capability`（同 M2–M5 口径）。
- **M7 工具与 Runner**：不新增 `browser_trace` 等模型工具（工具总数维持 9 个，M7 冻结预算 9/11）；不做场景 YAML、worker 池、HTML/JUnit 报告——M6 仅交付可供 M7 复用的 Go core API、trace/video/baseline 产物与查看器。
- **内置 ffmpeg 分发**：不随包内置 ffmpeg，不改变安装体积/杀软面；WebM 仅作为显式外部编码可选增强。
- **Win7 真机**：不伪造 Win7 结论；`deferred: release gate`。
- **20 轮 `-race` 压测**：单轮真机 + 本地单测/CI race 档，不宣称 20 轮 baseline 达标。
- **像素级敏感信息擦除**：trace 截图为页面真实像素，不做 OCR/打码；脱敏覆盖所有文本/JSON/DOM/URL/console/网络摘要。

### 1.3 与 M1–M5 的交界

- Trace 复用既有 `core.ActionEvent`/`ActionOptions.StepName/Meta`（M1 已预留）与 `ActionEvent` 的 Target/Page/Frame/Duration/ErrorCode；`Locator.perform` 是 locator 动作统一入口。
- 页面事件（navigation/load/console/pageerror/dialog）复用 `Page.emit` 事件流；网络摘要从 root+OOPIF session 的 `Network.*` 原始事件旁路收集，与 M4 `harRecorder` 互不干扰。
- 截图复用 `Page.Screenshot`（M3 增强 clip）与 `SaveUserArtifact`/`LocalPathPolicy`（M3/SPEC-042）；HAR 复用 M4 `harRecorder`（新增非停止快照）；失败产物复用 M3 `CaptureFailureArtifacts` 目录结构、保留期与 `artifacts.json`。
- 只读策略沿用 `Engine.localFilesReadOnly`/`localPathDecision`；M6 显式文件动作按 SPEC-042/M5 口径拒绝（`read_only`），失败自动归档作为证据写入不受影响。
- 脱敏统一走 `internal/browser/redact`（SPEC-050）的 `URL/Text/DOMExcerpt`，不新造脱敏规则。

---

## 2. 开工基线（2026-12-21 已核对）

### 2.1 仓库事实

| 事实 | 证据 | 对计划的影响 |
| --- | --- | --- |
| M1 已预留 trace 钩子字段 | `internal/browser/core/locator.go`（`ActionOptions.StepName/Meta`）、`internal/browser/core/obs.go`（`ActionEvent` 注释与字段） | SPEC-066 直接复用，不改冻结接口 |
| `Locator.perform` 统一发出 action.start/end ActionEvent | `internal/browser/page/locator_actions.go` | 在此挂接 trace 步骤开始/结束（失败也捕获） |
| `Page.emit` 统一派发 navigation/console/pageerror/dialog 等事件 | `internal/browser/page/page.go`、`frame_events.go` | 在此旁路通知 trace 时间线（不阻塞/不改变订阅方语义） |
| root 与 OOPIF 的 `Network.*` 事件统一进入 `harObserve` | `internal/browser/page/frame_events.go`、`page.go` | 在此旁路通知 trace 网络摘要；HAR 不受影响 |
| `harRecorder.snapshot()` 会 `stop()` 终止录制 | `internal/browser/page/har.go` | 失败自动归档需要非停止快照：新增 `liveSnapshot`（队列 marker 由消费 goroutine 生成文档副本，不置 `done`） |
| `CaptureFailureArtifacts` 已产出 screenshot/DOM/console/`artifacts.json`/`dom.html` 并保留 3 天 | `internal/browser/page/artifacts.go` | SPEC-069 扩展可选字段与 `trace.zip`/`har.har`/`video.zip`，保留原语义 |
| M3 截图支持 PNG/JPEG/FullPage/Clip；`SaveUserArtifact` 走白名单/防覆盖/审计 | `internal/browser/page/screenshot.go`、`localpath.go`、`core/artifacts.go` | SPEC-068/066/067 复用；新增 ArtifactKind/LocalFileAction |
| 核心包只依赖标准库；现有 `redact` 包共享脱敏规则 | `internal/browser/core`、`internal/browser/redact` | trace/video/visual 契约与 PNG diff 均用标准库（`archive/zip`、`image/png`、`html/template` 等） |
| `chromium109` 当前声明 `CapabilitiesM2..M5`；WebView2 为 0 | `internal/browser/core_adapter.go`、`core_adapter_capabilities_test.go` | SPEC-065 追加 `CapabilitiesM6` 并更新测试 |
| 真实 Chromium 109 仅在 CI `e2e-browser` 缓存；Chromium 109 协议支持 `Page.startScreencast` `jpeg`/`png`、`screencastFrame`/`screencastFrameAck`/`stopScreencast`、`ScreencastFrameMetadata.timestamp` 可选 | `.github/workflows/ci.yml`、Chromium 109 `browser_protocol.pdl` 核对、CI-20261221-03 | 本地假传输单测 + 双架构构建；M6 E2E/ST86/ST87 经 GitHub Actions 真机补跑 |
| 现有 fixture `screenshot.html`/`animated.html`/`sensitive.html` 可复用但缺 M6 专用动作/1px 位移/持续动画页 | `testdata/browsersite` | SPEC-070 新增 `trace.html`/`visual.html`/`screencast.html`，不改既有页面行为 |
| selftest 当前 85 项，`cases_v133_test.go` 精确断言 85 | `internal/selftest/cases_v133_test.go` | SPEC-071 改为下限兼容，新增 `cases_v134_test.go` 精确断言 87 |

### 2.2 既有边界（不得声称已完成）

| 项 | 状态 | 证据 | 处理 |
| --- | --- | --- | --- |
| `TestM5E2E -race -count=20` 20 轮压测 | 未验证 | SPEC-064 / CI-20261221-03 | M6 不声称该项达标；如用户要求另行补跑 |
| Win7 SP1 真机 | `deferred: release gate` | ADR-006、SPEC-019 | M6 同样只做开发机 + GitHub Actions 证据；不伪造 Win7 通过 |
| WebView2 M2–M5 | fail closed | SPEC-041/048/057/064 | M6 对 WebView2 返回 `unsupported_capability` |
| ADR-007 待验证：1080p/60s 帧率与磁盘占用 | 未测 | ADR-007「待验证」 | M6 只实测 fixture 观察值（帧数/字节/时长）并如实记录，不宣称 1080p 60s 基线 |

---

## 3. 工作包与工票

| 票据 | 工作包 | 工期 | 依赖 | 主要落点 |
| --- | --- | ---: | --- | --- |
| SPEC-065 | WP0 契约地基：能力位、错误码、ArtifactKind/LocalFileAction、trace/video/visual 类型与校验 | 0.5d | — | `core/engine.go`、`core/errors.go`、`core/artifacts.go`、`core/{trace,video,visual}.go`、`page/localpath.go`、`core_adapter.go` |
| SPEC-066 | WP1 Trace 采集、脱敏、zip 与 HTML 查看器（M6-01..04） | 1.75d | 065 | `page/{trace,trace_export,trace_viewer}.go`、`page/{locator_actions,page,frame_events}.go`、`page/artifacts.go`（共用截图/DOM 钩子） |
| SPEC-067 | WP2 Screencast 帧捕获与可选 WebM（M6-05..06） | 1.5d | 065 | `core/screencast.go`（或 `video.go`）、`page/screencast.go`、`page/screencast_export.go` |
| SPEC-068 | WP3 视觉回归：locator clip、baseline/diff/阈值/审批（M6-07..09） | 1.5d | 065 | `core/visual.go`、`page/visual.go`、`page/visual_diff.go` |
| SPEC-069 | WP4 失败自动归档 screenshot/trace/video/HAR（M6-10） | 1d | 066,067 | `page/artifacts.go`、`page/har.go`（liveSnapshot）、`page/{trace,screencast}_export.go` |
| SPEC-070 | WP5 fixture 增量与 M6 E2E 回归（M6-11） | 1.25d | 066..069 | `testdata/browsersite/{trace,visual,screencast}.html`、`cmd/browsersite/README.md`、`internal/browser/m6_e2e_test.go` |
| SPEC-071 | WP6 收尾：selftest ST86/ST87、文档与 CI 评审/纳入 | 1d | 070 | `internal/selftest/cases_v134.go`、文档、索引、ci-reviews、`.github/workflows/ci.yml` |

依赖顺序固定：`SPEC-065 → 066/067/068 → 069 → 070 → 071`；合计约 8 个工作日（单人串行估算，不表示真实日历耗时）。每个工作包**先写失败测试（假 transport/内存 PNG）再实现**，没有可观察失败的新测试不算完成。

### 验收标准（dev gate）

M6 判定完成需同时满足：

1. SPEC-065 契约、能力位、错误码与 ArtifactKind/LocalFileAction 落地；未声明 `CapabilitiesM6` 的引擎对全部 M6 扩展接口 fail closed 且零 CDP 副作用。
2. Trace：action.start/end 与 navigation/console/network 时间线/摘要完整；每个 locator 步骤含 PNG 截图与脱敏 DOM；console/网络摘要计数正确；zip 可被 `archive/zip` 打开且含 `trace.json`/`viewer.html`/步骤文件；脱敏前后敏感样例（Cookie/Authorization/token/password/URL query/DOM input/textarea）零明文；超限有界丢新并计数；导出走白名单/防覆盖/只读/审计。
3. 录屏：真实/假 CDP 下 `startScreencast`/`screencastFrame`（base64 解码+ack+元数据）/`stopScreencast` 正确；帧序列 zip 含 `index.json`、`viewer.html` 与 PNG 帧且序号/时间戳/大小一致；`MaxFrames/MaxBytes` 超限丢帧计数；WebM 入口校验 `FFmpegPath`/`WebMPath`，外部编码失败返回 `video_failed`（不内置 ffmpeg 依赖）。
4. 视觉回归：locator clip 截图尺寸/位置正确；纯 Go 像素 diff 对 1px 改动检出、对尺寸不一致判 mismatch 并输出差分图；阈值（PixelThreshold/MaxDiffPixels/MaxDiffRatio）语义正确；baseline 由 `ApproveBaseline` 创建/原子更新且 compare 不自动改 baseline；缺失 baseline、非法阈值、非 PNG、过大图像、只读/白名单错误均稳定错误码；审计动作 `visual_baseline`/`visual_diff` 记录。
5. 失败自动归档：声明 `CapabilityTrace` 的引擎在动作失败时自动写入 `screenshot.png`、`dom.html`、`trace.zip`、`har.har`，有活动 screencast 帧时追加 `video.zip`；活动 Trace/HAR/Screencast 录制不被终止且快照内容有效；无活动录制时 trace 为最小合法失败 trace、HAR 为最小合法 HAR 1.2；`artifacts.json` 包含新可选字段；未声明 M6 引擎旧行为与既有 M4/M5 测试不变。
6. fixture 增量与 `TestM6E2E*` 在 GitHub Actions `e2e-browser` 真实 Chromium 109.0.5414.0 上通过并零 skip：trace zip 可打开且脱敏、帧序列可播放/索引正确、1px 位移检出并经审批更新、失败自动归档齐全；`go build ./...` amd64/386 通过；旧 9 工具与 M2–M5 回归不退化。
7. selftest 新增 ST86/ST87（无 Chromium 109 时 skip，总数 85→87）；文档/GUIDE/CHANGELOG/known-limitations/索引/需求 §4.3 注记/ci-reviews/ADR-011 与 ADR-007 状态同步；Win7 结论标 `deferred: release gate`；1080p/60s 与 20 轮 `-race` 未验证如实记录。

### 回滚策略

M6 全部能力走新增 `CapabilitiesM6` 与可选 Page 扩展接口；关闭能力位/移除装配声明后行为等价于 M5。失败自动归档仅在声明 `CapabilityTrace` 时启用，未声明引擎的 `Artifacts` JSON/文件保持不变；新增错误码/产物种类仅追加，不改旧错误码与旧产物语义。若 CI 真机发现 CDP 109 行为差异，按票据回修并在 `browser-core-decisions.md` 追加证据，不静默降级。

---

## 4. 排期（8 个工作日）

| 累计工作日 | 工作包 | 产出 |
| ---: | --- | --- |
| 0 – 0.5 | WP0 | SPEC-065 契约、能力位、错误码、产物/路径动作、类型校验 |
| 0.5 – 2.25 | WP1 | SPEC-066 Trace 采集/脱敏/zip/查看器 |
| 2.25 – 3.75 | WP2 | SPEC-067 Screencast 帧序列与可选 WebM |
| 3.75 – 5.25 | WP3 | SPEC-068 视觉回归与审批 |
| 5.25 – 6.25 | WP4 | SPEC-069 失败自动归档 |
| 6.25 – 7.5 | WP5 | SPEC-070 fixture + M6 E2E（CI 真机验证） |
| 7.5 – 8 | WP6 | SPEC-071 收尾与文档/CI 评审 |

---

## 5. 追踪矩阵

| 需求/清单 | 票据 | 测试 | 证据 |
| --- | --- | --- | --- |
| M6-01 Trace 事件模型 | SPEC-065/066 | `core/trace_test.go`、`page/trace_test.go` | 假连接 action/navigation/console/network 时间线与校验 |
| M6-02 每步截图 + DOM/console/网络摘要 | SPEC-066 | `page/trace_test.go` | 步骤文件、摘要计数、失败步骤也有截图 |
| M6-03 Trace zip + HTML 查看器 | SPEC-066 | `page/trace_test.go`、`TestM6E2ETraceAndViewer` | `archive/zip` 校验 + viewer 关键内容、相对图片引用 |
| M6-04 Trace 脱敏 | SPEC-066 | `page/trace_test.go` 零明文断言 + E2E | zip 内全部文本条目无密码/Cookie/Authorization/token |
| M6-05 Screencast 帧捕获 | SPEC-067 | `page/screencast_test.go`、`TestM6E2EScreencastAndVideo` | 帧 base64 解码、ack sessionId、元数据/序号 |
| M6-06 帧序列 + 可选 WebM | SPEC-067 | `page/screencast_test.go`（注入编码器）、E2E | index.json/viewer.html/PNG 帧、WebM 参数与失败码 |
| M6-07 locator clip 截图 | SPEC-068 | `page/visual_test.go`、E2E | clip 参数/PNG 尺寸、locator 严格模式 |
| M6-08 baseline/diff/阈值/差分图 | SPEC-068 | `core/visual_test.go`、`page/visual_test.go`、E2E | 1px 改动、阈值边界、尺寸不一致、diff PNG |
| M6-09 baseline 更新/审批 | SPEC-068 | `page/visual_test.go`、E2E | Approver 校验、原子替换/PreviousSHA256、compare 不改 baseline、审计 |
| M6-10 失败自动归档 | SPEC-069 | `page/artifacts_test.go`/`page/m6_failure_test.go`、E2E | screenshot+trace+har+（活动录屏）video、最小回退、live HAR 快照 |
| M6-11 测试 | SPEC-070/071 | `m6_e2e_test.go`、ST86/ST87 | CI 真机日志 + selftest 输出 |
| NFR-4 双架构 | SPEC-071 | `go build ./...` amd64/386 | CI build 矩阵 |
| NFR-5 旧工具 | SPEC-071 | `internal/tools -run TestBrowser` | 回归通过（工具总数仍 9） |
| NFR-6 安全 | SPEC-066/067/068/069 | 脱敏/最小 HAR/审计零明文断言 | trace/HAR/viewer/错误消息无凭据值 |
| NFR-7 路径 | SPEC-066/067/068/069 | `LocalPathPolicy` 白名单/逃逸/覆盖/只读/审计测试 | `trace`/`video`/`visual_baseline`/`visual_diff` 动作 |
| NFR-8 结构化日志 | SPEC-065..071 | `PwError` 稳定码 + 审计固定字段 | `trace_failed` 等错误码、审计动作名受控 |

---

## 6. 风险与回滚

| 风险 | 触发信号 | 处置 |
| --- | --- | --- |
| headless Chromium 109 的 `Page.startScreencast` 不产帧或仅产少量帧 | `TestM6E2EScreencastAndVideo` 帧数为 0/超时 | fixture 用 `requestAnimationFrame` 持续动画并等待帧事件；E2E 设置合理超时（如 10s）与 `MaxFrames` 下限；若真机 109 行为异常，按实测调整 fixture/参数并在 decisions 记录证据，不伪造帧 |
| `Page.screencastFrame` 需及时 ack 否则停止出帧 | 只收到 1-2 帧后不再有帧 | 事件回调中立即解码/入队并异步 `screencastFrameAck`（短超时、忽略失败/脱敏日志） |
| 截图/步骤内存膨胀（Win7 4GB） | 长时间 Trace/Screencast 内存高 | 默认有界 `MaxSteps/MaxFrames/MaxBytes` + 超限丢新计数；步骤截图/帧只存内存直到导出，导出后可按调用方释放/停止；不声称 4GB 达标 |
| 破坏 M2–M5 既有测试/行为 | `page`/`browser` 既有测试失败 | M6 新能力位独立；失败自动归档仅在 `CapabilityTrace` 声明时启用；旧 `Artifacts` 字段只增不改；每次改动跑全量单测与双构建 |
| 非停止 HAR 快照与消费 goroutine 竞争/丢事件 | `-race` 失败或 snapshot 数据不一致 | `liveSnapshot` 通过队列 marker 在消费 goroutine 内生成副本、不修改 `slot.done`/不改状态；补单测与 CI Linux race 档 |
| 视觉 diff 大图/畸形 PNG 内存或耗时放大 | OOM/测试超时 | core 限制最大像素数与字节数（如 ≤4096×4096、≤32MiB 文件），超限返回 `invalid_visual`/`visual_failed`；解码失败稳定错误 |
| baseline 覆盖写破坏白名单/防覆盖语义 | 路径逃逸/只读写穿/误覆盖既有文件 | 仅 `ApproveBaseline` 显式原子替换（临时文件同目录 + rename），仍先走 `localPathDecision` 白名单/只读/失败目录保留校验并审计；compare/diff 仍用 `SaveUserArtifact` O_EXCL；补齐单测 |
| 脱敏遗漏（console/DOM/URL/错误） | NFR-6 样例扫描/测试命中明文 | 所有字符串入口统一 `redact.URL/Text/DOMExcerpt`；测试断言 zip 所有文本条目、viewer、日志与 `Artifacts` 字段无固定敏感秘密串 |
| fixture 动画/滚动截图产生 1px 抖动导致视觉回归 E2E 不稳定 | 比对意外 mismatch 或 diff 像素不稳定 | `visual.html` 使用固定整数像素布局、无动画/无滚动条、禁用字体渲染变化；先 `CaptureLocator` 验证尺寸再比较；CI 首跑观察后按需固定视口 |
| selftest 版本文件硬编码冲突 | `cases_v133_test` 精确数量断言失败 | 开工先核对 `cases_v133_test.go`，新增 ST86/ST87 后改为下限兼容并用 `cases_v134_test.go` 锁定 87 |
| CI 真机耗时/超时 | `e2e-browser` 超时或跳过 | 3 个 M6 E2E 控制等待/动画时长（<1.5s/个）与内存上限；沿用零 Skip 门禁；如超时按票据减少重复启动/动画时长 |

回滚策略：M6 能力位未声明或移除新增文件即回到 M5 行为；`chromium109` 可一键回退 `coreEngineOptions` 中的 `CapabilitiesM6` 声明。失败自动归档扩展是可选字段，旧调用方读取旧字段不受影响。

---

## 7. 验证命令

单包（每完成一步就跑）：

```powershell
go test ./internal/browser/core/... ./internal/browser/page/... -race -count=1
go test ./internal/tools -run TestBrowser -count=1
go test ./cmd/browsersite -count=1
```

M6 验收：

```powershell
go test ./internal/browser -run 'TestM6' -count=1
go test ./internal/browser -run 'TestM6' -race -count=1
go test ./... -count=1 -timeout 15m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
python scripts/check.py
```

说明：本地 Windows 开发机通常无 Chromium 109 运行时/CGO；真实 Chromium 109 E2E 由 GitHub Actions `e2e-browser`（含 Chromium 109 缓存）执行并由日志回填；本地保证内存 PNG/假 transport 单测、契约/格式测试、双架构构建与 skip 路径；CI Ubuntu `-race` 档覆盖 core/page。

---

## 8. 收尾要动的文档

| 文件 | 改动 |
| --- | --- |
| `docs/specs/SPEC-065..071-*.md` | 新增 7 张 M6 票据，实现记录与 AC 勾选按实际证据填写 |
| `docs/specs/browser-core-index.md` | 状态行、M6 票据表、需求覆盖表、就绪表、变更记录 |
| `docs/browser-core-requirements.md` | §4.3 下追加 M6 计划注记（不改 FR 原文）；§6.1 注记 M6 保留策略口径（如需，不覆盖原文） |
| `docs/browser-core-decisions.md` | 追加 ADR-011 M6 口径与 M6 实测补充证据；ADR-007 状态更新为 Accepted（注明落地口径见 ADR-011） |
| `docs/known-limitations.md` | M6 能力边界（WebView2 缺口、Win7 未验证、截图像素不脱敏、WebM 需外部 ffmpeg、无内置 ffmpeg、1080p/60s 未测、HAR 最小回退、20 轮 `-race` 未执行） |
| `GUIDE.md` / `CHANGELOG.md` | M6 API 示例与限制、自检 85→87 |
| `docs/win7-validation.md`、`internal/webchat/*`、`README.md` | 自检总数 87 同步 |
| `docs/ci-reviews.md` | `CI-20261221-04`（M6 E2E 纳入 `e2e-browser` 与真机补跑） |
| `.github/workflows/ci.yml` | 经 CI 评审记录后将 `TestM6E2E*` 纳入 `e2e-browser` 的 `-run`/`$required`（与 M4/M5 同口径） |

---

## 9. 待确认问题

- 无阻断问题。口径默认：M6 不新增模型工具；WebM 仅显式外部 ffmpeg 可选；baseline 为单 PNG 文件 + 显式审批调用（不持久化审批人字段，返回结果与审计记录流程）；截图像素不做敏感内容打码。若后续需要调整可追加新行/新票，不影响既有文件读取与旧行为。

---

## 10. 执行结果（2026-12-21 回填）

- 范围交付：SPEC-065..071 全部 `done`（`CapabilitiesM6`、六个 M6 错误码、Trace 采集/脱敏/zip/离线查看器、Screencast 帧序列与可选外部 ffmpeg WebM、视觉回归 locator clip/纯 Go 像素 diff/baseline 原子审批、失败自动归档 screenshot+trace+HAR+活动录屏帧、fixtures `trace.html`/`visual.html`/`screencast.html`、三组 `TestM6E2E*`、ST86/ST87 自检总 87）；未新增面向模型的 `browser_*` 工具（仍为 9 个，预算 9/11）。
- 真机 CI（`CI-20261221-04`）：`.github/workflows/ci.yml` 在 `d0664ef` 以最小增量纳入 `TestM6E2E`；最终 run `50729138433`（run_number 444，head `13b66f1`，Chromium 109.0.5414.0 revision 1070054）8/8 job success，`E2E 通过：168 个用例，0 skip`，三组 M6 E2E PASS（2.84s/3.27s/4.87s），staged Chromium selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`（唯一 skip 为 ST16，ST86/ST87 真机通过），无 Chromium `selftest (windows)` `PASS=76 FAIL=0 SKIP=11 TOTAL=87`，`browser_smoke=pass version=109.0.5414.0`。
- 首轮修复（`13b66f1`）：StartTrace 标题超时 ctx cancel 路径（vet）；M6 page 测试临时根统一 `normalizeExistingPathTree` 与 screencast ack 集合断言；E2E 视觉 baseline/diff 改用白名单内绝对路径（首轮 `50728137399` 中 Trace/Screencast E2E 与 ST86/ST87 已真机通过）。
- 文档：SPEC-065..071、索引、ADR-007 Accepted/ADR-011/M6 实测补充证据、GUIDE/CHANGELOG/known-limitations/requirements/README/win7-validation/webchat 计数 87 均已同步。
- 未验证：`TestM6E2E -race -count=20` 20 轮稳定性压测与 ADR-007 的 1080p/60s 帧率/磁盘占用在 M6 收尾时未执行/未测；**后续补测（2026-12-21，CI-20261221-06 / run `50756251492`）**：`TestM6E2E -race -count=20` 20/20 通过（0 skip/0 fail/无 race，230,419 ms），1080p/60s 默认上限 300 帧/约 5fps/zip 13.04MiB/Go 堆 14.15MiB、最大上限 2000 帧/约 33.33fps/zip 86.92MiB/Go 堆 67.19MiB（合成 fixture，详见 `docs/browser-core-perf.md` §5）；Win7 SP1 真机仍归 `SPEC-019` release gate（`deferred: release gate`），不宣称 Win7 达标。
