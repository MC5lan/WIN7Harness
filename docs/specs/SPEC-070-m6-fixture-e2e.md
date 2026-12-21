---
id: SPEC-070
title: 交付 M6 fixture 增量与端到端回归套件（M6-11）
status: draft
priority: P1
depends-on: [SPEC-066, SPEC-067, SPEC-068, SPEC-069]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md#FR-6.1
  - docs/browser-core-requirements.md#FR-6.2
  - docs/browser-core-requirements.md#FR-6.3
  - docs/browser-core-requirements.md#FR-6.4
  - docs/browser-playwright-core-construction.md#M6-11
owner: unassigned
---

# SPEC-070: 交付 M6 fixture 增量与端到端回归套件（M6-11）

## 背景

M6 dev gate 要求「trace 可打开 + diff 命中 + 失败用例一键拿到 trace/截图/HAR」，需在真实 Chromium 109.0.5414.0 上验证 Trace 采集/脱敏/zip/查看器、Screencast 帧序列与索引、视觉回归 1px 检出与审批更新、失败自动归档。fixture 站已有 `screenshot.html`/`animated.html`/`sensitive.html`，M6 新增最小专用页面并复用 `m5FixturePair` 的 `/m5/echo`。

## 范围

- 包含：
  - `testdata/browsersite/trace.html`（新增）：`#trace-action` 按钮点击后更新 `#trace-status`、`console.log('Authorization: Bearer TRACE-CONSOLE-SECRET-M6')` 并发起 `fetch('/m5/echo?token=TRACE-URL-SECRET-M6', {headers:{'Authorization':'Bearer TRACE-HEADER-SECRET-M6'}})`；含 `input#trace-pw[type=password][value=...]` 与 `textarea#trace-ta` 固定秘密值；`window.__traceState`/`window.__traceReady` 供 E2E 等待。
  - `testdata/browsersite/visual.html`（新增）：固定整数像素 `#visual-target`（如 left:40px; top:30px; width:160px; height:100px）与稳定配色（无动画/无滚动条/独立背景）；`window.__visualShift(px)` 将 left 精确加 px（用于 1px 改动检出），`window.__visualShiftNow()` 返回当前偏移。
  - `testdata/browsersite/screencast.html`（新增）：用 `requestAnimationFrame` 持续移动 `#sc-box`（颜色/位置变化，约 1.2s 后停止并置 `window.__scDone=true`，并记录 `window.__scFrames` 计数）；提供 `window.__scReset()` 便于启动后触发动画；静态背景稳定，便于帧数/索引断言。
  - `testdata/browsersite/README.md` 更新三页用途与钩子；`cmd/browsersite/main_test.go` 把这些页面加入静态页清单测试（如需）。
  - `internal/browser/m6_e2e_test.go`（新增，`//go:build windows`，`requireChromium109` 门控，复用 `m5FixturePair`/`m5OpenContextPage`/`m5StartEngine`/`m4WaitJSState`/`e2eManager`/`e2eConfig`）：
    - `TestM6E2ETraceAndViewer`：打开 `trace.html` → `StartTrace` → locator 点击（`StepName`/`Meta`）+ 等待 fetch 完成 → `StopTrace` → `ExportTrace` 到白名单 dir；读 zip 断言 `trace.json` 通过 `ValidateTraceDocument`、steps>=1 且截图 PNG 可解码/DOM 文件存在、网络条目含 `/m5/echo` 且 URL 已脱敏、console 事件存在、viewer.html 含查看器标识/步骤名/相对图片引用；zip 全部文本条目与 viewer 无 `TRACE-*SECRET-M6` 明文；导出记录 SHA256/大小一致；白名单外路径拒绝（可选再测覆盖拒绝）。
    - `TestM6E2EScreencastAndVideo`：打开 `screencast.html`（小视口如 320×240，interactive）→ `StartScreencast`（默认 PNG、`MaxFrames` 足够）→ 等待动画运行（JS `__scDone` 或 ≥300ms/帧事件）→ `StopScreencast` → 断言帧数>0、摘要时长/字节合理 → `ExportScreencast` 到白名单 zip；读 zip 断言 `index.json` 通过校验、`frames/` PNG 可解码且与索引数量/序号/字节一致、`viewer.html` 含播放器标识与索引；可选验证 `WebMPath` 缺 `FFmpegPath` 返回 `invalid_video`（不依赖真实 ffmpeg）。
    - `TestM6E2EVisualRegressionAndFailureArchive`：打开 `visual.html`（白名单含导出一/失败目录）→ `CaptureLocator("#visual-target")` 断言 clip/宽高/PNG 尺寸（如 160×100）；baseline 缺失 compare 返回 `visual_failed` → `ApproveBaseline` 创建 → compare 匹配（DiffPixels=0）→ `__visualShift(1)` 后 compare mismatch 且 DiffPath 存在/PNG 可解码/baseline 未变 → `ApproveBaseline` 更新（Replaced=true）→ compare 再次匹配；失败归档：启动 Trace + Screencast（动画页或流程图内等待帧）+ HAR 后对不存在元素点击失败，断言错误附带 `Artifacts` 且 `Dir` 下 `screenshot.png`、`dom.html`、`trace.zip`、`har.har`、`video.zip` 存在及字段路径指向它们、trace zip/HAR 校验/脱敏通过；另对未启动任何活动的页面失败断言仍自动生成 screenshot+trace.zip+har.har。
  - 测试中所有临时目录用 `t.TempDir()` 且经 `normalizeExistingPathTreeBrowser`（如需）配置 `AllowedLocalPaths`；不写用户目录。
- 不包含：
  - 重建已有 fixture 页面或修改其行为。
  - CI workflow 修改（SPEC-071 收口统一纳入）。
  - M7 Runner/报告。

## 验收标准

- [ ] AC-1：三个新 fixture 页面可由静态站服务且无外网资源（页面清单测试通过）；`README.md` 更新。
- [ ] AC-2：`TestM6E2ETraceAndViewer` 真实 Chromium 109 通过：trace zip 可打开、步骤截图/DOM/网络/console 摘要齐全、viewer 可打开离线使用、全部文本条目无敏感秘密串明文、导出经白名单与审计。
- [ ] AC-3：`TestM6E2EScreencastAndVideo` 真实 Chromium 109 通过：捕获帧数>0、ack/停止正常、zip 含 `index.json`/`viewer.html`/PNG 帧且校验一致、可选 WebM 参数错误返回稳定码。
- [ ] AC-4：`TestM6E2EVisualRegressionAndFailureArchive` 真实 Chromium 109 通过：1px 改动被检出并生成差分图、compare 不改 baseline、审批后更新并可再次匹配；失败自动归档含 screenshot/trace/har，活动录屏时含 video，所有产物有效且脱敏。
- [ ] AC-5：`TestM6E2E*` 无 Chromium 环境自动 skip 而非 fail；在 CI 真实 Chromium 109.0.5414.0 上全部 PASS（证据由 SPEC-071 CI 评审回填）；本地 `gofmt`/双架构构建/`go test ./cmd/browsersite` 通过。

## 技术说明

- E2E 复用 `m5FixturePair`（含 `/m5/echo` 与跨域 alt 站）与 `m5OpenContextPage`；配置 `Mode=interactive`、`AllowedLocalPaths` 含导出目录、`ArtifactsDir` 指向临时目录（避免写用户目录）。
- 时序等待：用 `m4WaitJSState` 等 JS 状态；网络/console 事件在 fetch 完成/JS 状态后留短等待余量（如 100–200ms）避免事件队列竞态；Screencast 以帧数>0为目标设上限等待（如 8–10s）避免固定长耗时。
- 视觉 E2E 使用整数像素固定布局与唯一新导出路径，避免字体/滚动条/重名干扰；`visual.html` 禁用页面滚动条与动画。
- 失败归档 E2E 对失败动作传短超时（如 150–300ms），避免拖慢 CI；测试结束关闭 Context/Manager 并清理临时目录。

## 验证方式

```powershell
go test ./cmd/browsersite -count=1
go test ./internal/browser -run 'TestM6' -count=1 -v
```
