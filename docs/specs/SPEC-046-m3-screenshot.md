---
id: SPEC-046
title: 支持全页/元素截图并校验 DPR 尺寸
status: done
priority: P1
depends-on: [SPEC-042]
source:
  - docs/browser-core-requirements.md#FR-3.3
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-046: 支持全页/元素截图并校验 DPR 尺寸

## 背景

现有 `Page.Screenshot` 只处理格式与质量，仍固定截当前视口，`FullPage`、`Clip` 和缩放语义尚未落实。M3 需要支持全页、元素区域、PNG/JPEG、质量与 scale，并验证设备像素比下的实际图像尺寸，同时保留 `SPEC-027` 失败截图行为。

## 范围

- 包含：
  - 在现有 `ScreenshotOptions`/`Clip` 契约上补齐参数校验与实现；实现放 `internal/browser/page/screenshot.go`，不改变既有 `Screenshot(ctx, opt) ([]byte, error)` 签名。
  - 全页截图覆盖完整滚动区域；元素区域通过元素边界构造 clip 截图。
  - PNG/JPEG 格式、JPEG 质量、scale 的参数校验与 `Page.captureScreenshot` 透传。
  - 截图结果可写入白名单目录并生成统一产物记录（绝对路径、字节数、SHA256）。
  - 图像宽高校验覆盖 viewport、全页 `scrollHeight × DPR`、clip 尺寸与 scale。
  - 截图写盘复用路径白名单、只读策略与审计；用户截图不参与失败产物自动清理。
- 不包含：
  - 图像差异比较、baseline、审批或视觉回归（属于 M6）。
  - 视频/录屏（属于 M6）。
  - 操作系统级窗口截图或跨窗口拼接。
  - 新面向模型的工具及 M5 设备仿真 API；测试可临时通过 CDP 设置 DPR，但不把该测试夹具当作 M5 产品能力。
  - 改变失败产物默认当前视口 PNG 的脱敏与回退行为。

## 验收标准

- [x] AC-1：`Format=png/jpeg` 输出对应真实文件签名；JPEG `Quality` 被校验并透传，PNG 不传无效质量参数；非法格式、质量或非正/非有限 scale 在调用 CDP 前返回结构化错误。
- [x] AC-2：全页截图在 Chromium 109 上覆盖完整滚动内容；固定 fixture 的像素高度等于 `scrollHeight × DPR`，且能从输出 PNG/JPEG 头部读到一致宽高。
- [x] AC-3：按元素边界构造 clip 后，输出图像只包含该区域，宽高与元素边界及 scale 的乘积一致，不被 roll 包装转换为无像素。
- [x] AC-4：scale 同时适用于全页与 clip 路径，并在 fake 协议测试和真实 Chromium E2E 中断言 `Page.captureScreenshot` 的 clip/captureBeyondViewport 等参数。
- [x] AC-5：截图落盘只允许白名单目录；成功产物记录的绝对路径、实际字节数和 SHA256 与磁盘文件一致；只读模式或越界目标不产生文件。
- [x] AC-6：截图写盘产生结构化审计（动作、耗时、错误码、target/page/frame）；用户截图不受失败产物保留策略清理。
- [x] AC-7：默认当前视口失败截图在未声明 M3 增强能力的引擎上仍按 `SPEC-027` 可用；M3 全页/缩放等新能力未声明时 fail closed。`SPEC-027` 回归、`-race` 单测与 amd64/386 构建通过。

## 技术说明

- 当前 `ScreenshotOptions` 已含 `FullPage/Format/Quality/Clip`，`Clip` 含 `X/Y/Width/Height/Scale`；只允许新增字段或扩展方法，不能改变既有签名。若全页也需要独立 scale 字段，以新增字段表达并保持旧调用兼容。
- 真实尺寸测试可在测试辅助中设置固定 viewport 与 DPR（1、2），fixture 高度取可整除值，避免 subpixel 取整歧义；不要伪造或放宽需求。
- `SPEC-042` 统一产物保存用于显式落盘；`Page.Screenshot` 的 bytes 返回语义继续保留给现有失败产物和调用方。
- 能力声明只限制 M3 增强选项，不能一刀切关闭 WebView2 上依赖现有默认截图的失败产物路径。

## 依赖与风险

- 依赖：`SPEC-042` 的产物记录、路径白名单、只读策略与审计契约。
- 风险：页面存在滚动条、DPR 为小数或元素坐标为小数时图像会取整；验收 fixture 使用稳定整数尺寸，生产实现记录并按约定取整。
- 风险：全页截图的 `captureBeyondViewport` 与动画/固定定位元素可能产生差异，测试应禁用动画并验证尺寸与内容区域，不依赖脆弱像素哈希。
- 风险：JPEG 输出并不会按 PNG 失败签名解析；尺寸校验辅助需同时支持两种格式。

## 验证方式

```powershell
go test ./internal/browser/page ./internal/browser/core -run 'TestScreenshot' -race -count=1
go test ./internal/browser -run 'TestM3E2EScreenshot' -count=1 -v
go test ./internal/browser/page -run 'TestFailureArtifacts' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

fixture 提供高于视口、可确定元素边界与固定背景/文字区域的页面；解析 PNG/JPEG 头部比较宽高，并独立读取落盘文件比对大小和 SHA256。

## 未决问题

- 无阻断问题。用户请求截图已确认不参与失败产物自动清理；M5 仿真和 M6 视觉回归不进入本票。

## 实现记录

- 状态：done（2026-12-17）
- 实现摘要：
  - `internal/browser/core/page.go`：`ScreenshotOptions` 新增 `Scale float64`（仅全页缩放，0/1 等价默认 1；保持既有签名与旧调用兼容）；`Clip.Scale` 控制元素裁剪缩放（0 默认 1），`Clip` 非空时忽略顶层 `Scale`；`Clip.X/Y/Width/Height` 明确为页面文档坐标（CSS 像素，`getBoundingClientRect()` 需加 `window.scrollX/scrollY`）。
  - `internal/browser/core/engine.go`：新增 `CapabilityScreenshot`，`CapabilitiesM3` 包含截图增强；默认视口截图不要求该能力，FullPage/Clip/非 1 scale 未声明时 fail closed。
  - `internal/browser/core/errors.go`：新增稳定错误码 `invalid_screenshot`、`screenshot_failed` 及 `NewInvalidScreenshot`/`NewScreenshotFailed`。
  - `internal/browser/page/screenshot.go`：实现从 `page.go` 拆出的 `Page.Screenshot`；校验格式（空/png/jpeg 大小写不敏感）、JPEG Quality 0..100、clip 坐标/宽高/scale 与有限值、FullPage 与 Clip 互斥；非全页且未设置 `Clip` 时非 0/1 `Scale` 在 CDP 前返回 `invalid_screenshot`；PNG 不透传 quality，JPEG 质量透传；全页先调用 `Page.getLayoutMetrics`（优先 `cssContentSize`，回退 `contentSize`，向上取整）再以 `captureBeyondViewport=true` 传 clip；元素 clip 按页面文档坐标直接构造并启用 `captureBeyondViewport=true`；默认视口保持 `captureBeyondViewport=false` 且无 clip；`Page.getLayoutMetrics` 与 `Page.captureScreenshot` 失败分别包装结构化错误并保留实际 method 文案。
  - 截图显式落盘复用 `Page.SaveUserArtifact`（SPEC-042）：白名单/只读/防覆盖策略、统一 `ArtifactRecord`（绝对路径、实际字节数、SHA256）与 `screenshot` 动作审计；用户截图不进入失败产物保留目录，不受保留期清理。
  - `testdata/browsersite/screenshot.html`：新增 1600px 高、固定 400px 宽与固定元素 `#shot-target`（40,120,200×100）/底部标记 `#shot-marker` 的截图 fixture；同步 `testdata/browsersite/README.md`、`cmd/browsersite/main_test.go` 页面清单。
  - 测试：`internal/browser/core/screenshot_test.go`、`internal/browser/page/screenshot_test.go`、`internal/browser/m3_screenshot_e2e_windows_test.go`（含协议参数记录包装，真实 Chromium 验证 DPR1/2、PNG/JPEG、全页/元素/scale、滚动后页面坐标 clip、落盘与只读审计）。
- 验收标准逐条证据：
  - AC-1：`TestScreenshotProtocolParamsAndFormats` 验证 PNG/JPEG 签名与 format/quality 透传（PNG 无 quality）；`TestScreenshotOptionsRejectedBeforeCDP` 覆盖非法格式、质量与负/NaN/Inf scale/clip，断言 `invalid_screenshot` 且零 CDP 调用；`TestM3E2EScreenshot` 真实浏览器验证 PNG/JPEG 与非法参数零捕获调用。
  - AC-2：`TestM3E2EScreenshot` 在 Chromium 109 以 viewport 400×300、DPR=1/2 验证全页 PNG/JPEG 头部与解码尺寸为 `scrollWidth×DPR` × `scrollHeight×DPR`（400/800 × 1600/3200），并采样底部 `#shot-marker` 区域像素确认完整滚动内容入图。
  - AC-3：`TestScreenshotFullPageClipAndScaleProtocol/clip_passes_page_rect_and_scale` 断言 clip 参数与 `captureBeyondViewport=true`；`TestM3E2EScreenshot` 用真实元素边界 (40,120,200×100) 验证 PNG/JPEG 尺寸为元素边界 × DPR × scale，并验证 clip 中心颜色；另在 scrollY=100 时以 `getBoundingClientRect()+scrollX/scrollY` 构造页面坐标 clip，验证滚动后仍只包含目标元素区域。
  - AC-4：fake 协议测试覆盖全页 `Scale=0/2.5`、clip `Scale=1.5`/默认值以及非全页无 Clip 非 1 `Scale` 的 `invalid_screenshot`；真实 E2E 通过记录包装断言 `Page.captureScreenshot` 的 clip/captureBeyondViewport/scale/format/quality，验证全页 scale=2 尺寸与底部内容、clip+scale=1.5+JPEG 尺寸。
  - AC-5：`TestScreenshotSaveArtifactAuditPolicyAndRetention` 断言白名单目录成功产物记录的绝对路径、实际字节数、SHA256 与独立磁盘读取一致，越界与只读拒绝不产生文件；`TestM3E2EScreenshot` 真实浏览器落盘、越界与只读拒绝同样验证。
  - AC-6：上述落盘测试断言审计 `action=screenshot`、结果 allowed/denied、错误码（空/`path_not_allowed`/`read_only`）、target/page/frame、时间戳与耗时；旧日期用户截图在 `pruneArtifactDirs` 后仍存在，失败产物保留策略不清理用户截图。
  - AC-7：`TestScreenshotCapabilityGatePreservesFailureScreenshot` 验证未声明能力引擎的默认视口 PNG 与旧 JPEG/Quality 调用仍成功、协议参数保持 `captureBeyondViewport=false` 且无 clip，FullPage/Clip/全页缩放增强 fail closed 且零 CDP 调用；`TestFailureArtifacts` 回归通过；core/page 全量 `-race` 与 amd64/386 构建通过。
- 验证记录（2026-12-17，Windows amd64，Go 1.20.14，GOCACHE 指向工作区 `.gocache`；真实 Chromium 用例在非沙箱宿主环境运行，设置 `WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`、`W7H_REQUIRE_BROWSER=1`）：
  - `go test ./internal/browser/page ./internal/browser/core -run 'TestScreenshot' -race -count=1`：退出码 0。
  - `go test ./internal/browser -run '^TestM3E2EScreenshot$' -count=1 -v`：退出码 0；DPR1、DPR2 子测试全部 pass。
  - `go test ./internal/browser/page -run 'TestFailureArtifacts' -count=1`：退出码 0。
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1`（非沙箱宿主环境，含 TestFixtures/TestPerf）：退出码 0（core 2.191s / page 56.094s）。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go test ./cmd/browsersite -count=1`、`go vet ./internal/browser`、`gofmt`：通过。
  - 未验证：未在 GitHub Actions 实跑；Win7 真机验证仍归 `SPEC-019` release gate。
- CI 影响：待评估
  - 变更：新增 `CapabilityScreenshot`、截图实现/单测、真实 Chromium `TestM3E2EScreenshot` 与 `testdata/browsersite/screenshot.html`；无新依赖、运行时版本或服务依赖，`go.mod`/`go.sum` 未修改。
  - 命令与出处：票据验证命令 `go test ./internal/browser/page ./internal/browser/core -run 'TestScreenshot' -race -count=1` 与 `go test ./internal/browser -run '^TestM3E2EScreenshot$' -count=1 -v`；`.github/workflows/ci.yml#e2e-browser` 当前 `-run` 正则与 `$required` 未包含 `TestM3E2EScreenshot`，需在 M3 阶段收口时由 `stage-ci` 统一评估接入。
  - 本地结果：定向单测 `-race`、真实 Chromium 109 截图 E2E、SPEC-027 回归、core/page 全量 `-race`、双架构构建与 `cmd/browsersite` 测试均通过；GitHub Actions 尚未实跑。
  - 影响范围：`.github/workflows/ci.yml#e2e-browser`、`internal/browser/**`、`testdata/browsersite/**`、`cmd/browsersite/**`。
- 阶段交接：SPEC-046 完成；M3 仍需处理 SPEC-047/048，阶段尚未收口；`TestM3E2EScreenshot` 的 CI required 接入与阶段核对建议显式调用 `stage-ci`，本技能不自动调用也不修改 workflow。

### 审查修复记录（2026-12-17）

- 修复问题：
  1. 非全页且无 `Clip` 的非 1 `Scale` 原先走 `clip(0,0,clientWidth,clientHeight)` 视口缩放分支，滚动页面会输出空白或错误尺寸；现按 SPEC-046 AC-4 收敛为顶层 `Scale` 仅用于全页截图，非全页且未设置 `Clip` 的非 0/1 `Scale` 在调用 CDP 前返回 `invalid_screenshot`。
  2. 明确 `Clip.X/Y/Width/Height` 为页面文档坐标（CSS 像素）；由 `getBoundingClientRect()` 等视口坐标构造时需加 `window.scrollX/scrollY`，并同步 `core/page.go`、GUIDE、ADR 与 `TestM3E2EScreenshot` 滚动场景（scrollY=100）。
  3. 顶层 `Scale` 与 `Clip.Scale` 语义统一：`Clip` 非空时由 `Clip.Scale` 控制裁剪缩放（0 默认 1），忽略顶层 `Scale`。
  4. `Page.getLayoutMetrics` 失败不再误报为 `Page.captureScreenshot 调用失败`，错误文案按实际 method 生成并补单测。
- 审查修复验证（2026-12-17，Windows amd64，Go 1.20.14；真实 Chromium 用例在非沙箱宿主环境运行，设置 `WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`、`W7H_REQUIRE_BROWSER=1`）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestScreenshot' -count=1 -v`：退出码 0（含 `viewport_scale_without_fullpage_or_clip`、`clip_scale_defaults_to_one_and_ignores_top-level`、`layout_metrics_error_names_actual_method`）。
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestScreenshot|TestFailureArtifacts' -race -count=1`：退出码 0。
  - `go test ./internal/browser -run '^TestM3E2EScreenshot$' -count=1 -v`：退出码 0；DPR1/DPR2 通过（含 scrollY=100 页面坐标 clip 与 `{Scale:2}` 非法参数拒绝）。
  - `go test ./internal/browser -run '^TestM3E2ERegression$' -count=1 -v`：退出码 0。
  - `go vet ./internal/browser ./internal/browser/core ./internal/browser/page ./internal/selftest ./cmd/cdp_probe ./cmd/browsersite`、`go build ./...`、`GOARCH=386 go build ./...`、`python scripts/check.py`、`git diff --check`：退出码 0。
