---
id: SPEC-065
title: M6 契约地基：能力位、错误码、产物种类与 trace/video/visual 类型校验
status: done
priority: P1
depends-on: []
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md#FR-6.1
  - docs/browser-core-requirements.md#FR-6.2
  - docs/browser-core-requirements.md#FR-6.3
  - docs/browser-core-requirements.md#FR-6.4
owner: unassigned
---

# SPEC-065: M6 契约地基：能力位、错误码、产物种类与 trace/video/visual 类型校验

## 背景

M6 需要在不改冻结 `Context`/`Page` 方法签名的前提下新增 Trace、录屏与视觉回归能力，并让失败自动归档可区分 M6 引擎与旧引擎。按 M4/M5 先例，新增 `CapabilitiesM6` 能力位（fail closed）、一次性稳定错误码、统一产物/本地文件动作，以及 `core/trace.go`、`core/screencast.go`（或 `video.go`）、`core/visual.go` 中的纯标准库契约与校验函数。

## 范围

- 包含：
  - `core/engine.go`：新增 `CapabilityTrace`、`CapabilityVideo`、`CapabilityVisual`、`CapabilitiesM6 = CapabilityTrace | CapabilityVideo | CapabilityVisual`；`core_adapter.go` 仅在 `chromium109` 声明 `CapabilitiesM6`；更新能力测试。
  - `core/errors.go`：新增 `trace_failed`、`invalid_trace`、`video_failed`、`invalid_video`、`visual_failed`、`invalid_visual` 及构造器。
  - `core/artifacts.go`：`ArtifactKind` 新增 `trace`、`video`、`baseline`、`diff`；`LocalFileAction` 新增 `trace`（写）、`video`（写）、`visual_baseline`（读+写）、`visual_diff`（写）；校验与 `NewFileArtifact` 兼容旧种类。
  - `page/localpath.go`：`validLocalActionAccess`、`artifactKindAction` 映射新动作；显式 M6 文件动作在只读模式拒绝（`read_only`），用户产物不得写入失败产物保留目录。
  - `core/trace.go`：Trace 选项/事件类型/步骤/网络条目/摘要/文档/导出结果与 `Normalize/Validate/ValidateTraceDocument/SummaryFromTraceDocument`；`TraceRecorder` 可选 Page 接口。
  - `core/screencast.go`：Screencast 选项/帧索引/摘要/导出选项/结果/校验；`ScreencastRecorder` 可选 Page 接口。
  - `core/visual.go`：`VisualThreshold`（默认全 0，`PixelThreshold` 0..255、`MaxDiffPixels ≥0`、`MaxDiffRatio` 0..1）、`VisualCompareOptions`/`VisualApproveOptions`/`LocatorCapture`/`VisualResult`/`BaselineResult`、纯 Go PNG 解码/像素 diff/差分图生成（限制最大像素数与字节数）、`VisualRegression` 可选 Page 接口。
  - 测试：`core/m6_contract_test.go`、`core/trace_test.go`、`core/screencast_test.go`、`core/visual_test.go`、`page/localpath_test.go` 新动作断言、`core_adapter_capabilities_test.go`。
- 不包含：
  - Trace/Screencast/Visual 的 page 侧业务实现与 CDP 调用（SPEC-066..069）。
  - fixture/E2E（SPEC-070）、selftest/文档收尾（SPEC-071）。
  - 新模型工具（M7）与 WebView2 实现（保持 fail closed）。

## 验收标准

- [x] AC-1：`CapabilitiesM6` 仅由 `chromium109` 声明，位集与 M2–M5 互不重叠；WebView2/未声明引擎保持 0。（`core/m6_contract_test.go` + `core_adapter_capabilities_test.go`）
- [x] AC-2：六个 M6 稳定错误码可被 `core.IsCode` 识别且错误消息不回显参数；旧错误码测试不回归。（`core/m6_contract_test.go`）
- [x] AC-3：`ArtifactKind`/`LocalFileAction` 扩展兼容旧值；新动作读写方向正确，只读模式拒绝显式 M6 本地写/读动作，失败产物保留目录仍被拦截，审计 `Action` 白名单接受新动作名。（`core/artifacts_test.go`/`page/localpath_test.go` 新增断言；`page/localpath_m6_test.go` 覆盖映射/只读/白名单外/失败目录）
- [x] AC-4：Trace 选项默认值/范围校验、事件类型常量、`ValidateTraceDocument`（序号递增、摘要与切片计数一致、步骤索引连续、文件路径相对安全）与导出结果校验通过表驱动测试。（`core/trace_test.go`）
- [x] AC-5：Screencast 选项/导出相对路径/索引校验、Visual 阈值/PNG 像素 diff/差分图在大图上限、尺寸不一致、1px 改动、阈值边界与畸形 PNG 上行为正确。（`core/screencast_test.go`、`core/visual_test.go`）
- [x] AC-6：`gofmt` 干净，双架构 `go build ./...` 与相关 `go test` 通过。

## 技术说明

- `core` 只依赖标准库（`archive/zip` 在 page 使用；PNG 编解码在 `image/png`，供 `core/visual.go` 纯函数测试）。
- Trace 默认 `MaxEvents=2000`、`MaxSteps=200`、`MaxNetworkEntries=500`；范围上限 10000/2000/5000；负数或超过上限返回校验错误。
- Screencast 默认 `Format="png"`、`MaxFrames=300`、`MaxBytes=64MiB`、`EveryNthFrame=1`；范围上限 2000/256MiB/60。
- Visual 像素差异定义：对 RGBA 四通道，任一通道绝对差 `> PixelThreshold` 即该像素差异；`Matched = !DimensionMismatch && (DiffPixels <= MaxDiffPixels || DiffRatio <= MaxDiffRatio)`（两个容忍上限任一满足即匹配，默认全 0 时要求零差异像素）；差分图在 mismatch 时生成（匹配像素灰度、差异像素红色，尺寸不一致按最大画布绘制）。
- `TraceRecorder`：`StartTrace(ctx, TraceOptions) error` / `StopTrace(ctx) (TraceSummary, error)` / `ExportTrace(ctx, TraceExportOptions) (TraceResult, error)`。
- `ScreencastRecorder`：`StartScreencast(ctx, ScreencastOptions) error` / `StopScreencast(ctx) (ScreencastSummary, error)` / `ExportScreencast(ctx, ScreencastExportOptions) (ScreencastResult, error)`。
- `VisualRegression`：`CaptureLocator(ctx, selector string) (LocatorCapture, error)` / `CompareVisual(ctx, VisualCompareOptions) (VisualResult, error)` / `ApproveBaseline(ctx, VisualApproveOptions) (BaselineResult, error)`。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestM6|TestCapability|TestArtifact|TestLocalAction|TestTrace|TestScreencast|TestVisual' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/engine.go`：新增 `CapabilityTrace`/`CapabilityVideo`/`CapabilityVisual` 与 `CapabilitiesM6`；`internal/browser/core_adapter.go` 仅 `chromium109` 追加 `CapabilitiesM6`；`core_adapter_capabilities_test.go` 同步期望（WebView2/auto/chrome/edge/cdp_url 仍为 0）。
  - `internal/browser/core/errors.go`：新增 `trace_failed`/`invalid_trace`/`video_failed`/`invalid_video`/`visual_failed`/`invalid_visual` 与 `NewTraceFailed`/`NewInvalidTrace`/`NewVideoFailed`/`NewInvalidVideo`/`NewVisualFailed`/`NewInvalidVisual`。
  - `internal/browser/core/artifacts.go`：`ArtifactKind` 新增 `trace`/`video`/`baseline`/`diff`；`LocalFileAction` 新增 `trace`/`video`/`visual_baseline`/`visual_diff`；旧值保持有效。
  - `internal/browser/page/localpath.go`：`validLocalActionAccess` 与 `artifactKindAction` 映射新动作（`visual_baseline` 可读+写，其余 M6 动作仅写）；只读模式对全部显式 M6 文件动作拒绝（`read_only`），失败产物保留目录继续拦截。
  - `internal/browser/core/trace.go`：Trace 选项/事件/步骤/网络摘要/文档/导出结果类型与 `Normalize`/`Validate`/`ValidateTraceDocument`/`SummaryOf`；`TraceRecorder` 接口；zip 内路径安全校验。
  - `internal/browser/core/screencast.go`：Screencast 选项/帧元数据/帧索引/摘要/导出选项/结果校验与 `ScreencastRecorder` 接口；默认 `format=png`、`MaxFrames=300`、`MaxBytes=64MiB`、`EveryNthFrame=1`。
  - `internal/browser/core/visual.go`：`VisualThreshold`（默认全 0，`Matched = !DimensionMismatch && (DiffPixels<=MaxDiffPixels || DiffRatio<=MaxDiffRatio)`）、比较/审批选项、`LocatorCapture`/`VisualResult`/`BaselineResult` 校验、`VisualRegression` 接口；纯 Go `VisualPNGSize`/`CompareVisualPNG`（RGBA 通道差、尺寸不一致最大画布差分图、4096 维度/32MiB/像素上限）。
  - 测试：`core/m6_contract_test.go`、`core/trace_test.go`、`core/screencast_test.go`、`core/visual_test.go`、`page/localpath_m6_test.go`。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `gofmt -l cmd internal` → 无输出；`go build ./...`、`GOARCH=386 go build ./...` → 通过；`go vet -unsafeptr=false ./...` → 无输出
  - `go test ./internal/browser/core ./internal/browser/page -count=1` → 通过（含 M6 契约/视觉/路径动作测试）
- 未验证项：真实 Chromium 109 的 page 侧行为由 SPEC-066..070 与 CI 真机回归覆盖；详见 SPEC-071/CI 评审。
