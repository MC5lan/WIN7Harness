---
id: SPEC-069
title: 扩展失败自动归档：自动保存 screenshot/trace/video/HAR（M6-10）
status: done
priority: P1
depends-on: [SPEC-066, SPEC-067]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md#FR-6.4
  - docs/browser-playwright-core-construction.md#M6-10
owner: unassigned
---

# SPEC-069: 扩展失败自动归档：自动保存 screenshot/trace/video/HAR（M6-10）

## 背景

SPEC-027 的 `CaptureFailureArtifacts` 已能在动作失败时写入截图、DOM 摘要、console 尾巴与 `artifacts.json` 并按保留期清理。M6-10 要求失败用例一键拿到 screenshot/trace/video/HAR；需要在不破坏旧引擎行为的前提下，为声明 `CapabilityTrace`（M6）的引擎自动归档 Trace 快照（或最小失败 trace）、HAR 快照（或最小合法 HAR 1.2）以及活动录屏帧序列。

## 范围

- 包含：
  - `page/artifacts.go`：`Artifacts` 追加可选字段 `trace`/`trace_error`、`video`/`video_error`、`har`/`har_error`（`omitempty`，旧 JSON 字段语义不变）；`CaptureFailureArtifacts`（及 `withFailureArtifacts` 内部带 op/错误码路径）在 `p.hasCapability(core.CapabilityTrace)` 时，于写入 `artifacts.json` 前 best-effort 生成：
    - `trace.zip`：Trace 录制器处于录制/已停止且有文档时导出当前快照 zip（不停止活动录制，不改变状态）；否则生成单步最小合法失败 trace（动作/错误码/脱敏 selector/URL/DOM/console/截图），经统一 zip 构建器写入失败目录。
    - `har.har`：HAR 录制器活动/已停止时通过非停止快照生成 HAR JSON 并经 `core.ValidateHAR` 校验写入；否则生成最小合法 HAR 1.2（脱敏页面 title/URL、合法空 entries）写入。
    - `video.zip`：Screencast 录制器已有帧（活动或已停止）时构建帧序列 zip 快照（不停止活动录制）；无帧则省略 `video` 字段。
    - 各类单点失败只写 `*_error`（脱敏文本）并继续其余归档；不改变原动作错误；旧引擎（未声明 `CapabilityTrace`）行为与文件集合保持不变。
  - `page/har.go`：新增非停止 `liveSnapshot()`（通过队列 marker 由消费 goroutine 基于当前 slots 生成文档副本，不修改 `slot.done`/状态；停止中等待完成；未启动返回错误）；配套单测断言录制继续且之后正常 `StopHAR` 数据完整。
  - `page/trace_export.go` / `page/screencast_export.go`：导出可复用 helper（从文档+步骤文件构建 zip；从帧快照构建 zip），供显式导出与失败归档共享。
  - 失败目录内的自动归档文件随 `pruneArtifactDirs`/`ArtifactsRetentionDays` 清理；用户显式导出仍走白名单/防覆盖且不参与自动清理。
  - 测试：`page/m6_failure_test.go`（旧 M2 引擎不变；M6 引擎失败自动产出 trace/har；活动 Trace/HAR/Screencast 快照不打断录制；无活动 HAR 最小 HAR 合法；单类写失败只记 `*_error` 不改变原错误；脱敏/无秘密串；保留期清理）；`page/har_test.go`（liveSnapshot 行为）。
- 不包含：
  - 自动启动 Trace/Screencast/HAR 录制（由调用方显式 start；失败只归档已有录制或最小回退）。
  - WebM 编码写入失败目录（失败归档默认存帧序列 zip；WebM 仍由显式导出选择）。
  - 新模型工具（M7）。

## 验收标准

- [x] AC-1：未声明 `CapabilityTrace` 的引擎（M2–M5 假引擎）失败归档文件集合/JSON 与既有 M3 行为一致，不新增 trace/har/video 字段，既有 `artifacts_test.go`/E2E 不回归。（旧测试 + 新增 M6 断言）
- [x] AC-2：声明 `CapabilityTrace` 的引擎失败时自动写入 `screenshot.png`、`dom.html`、`trace.zip`、`har.har`，`artifacts.json` 含对应路径且文件存在；无活动录制时 `trace.zip` 为合法最小失败 trace（含失败动作/错误码/脱敏 DOM/console/截图）、`har.har` 通过 `ValidateHAR`（最小合法 1.2、无明文敏感信息）。（假传输测试）
- [x] AC-3：Trace/HAR/Screencast 录制活动时失败归档包含活动快照（Trace 含此前步骤；HAR 含此前请求；Video 含此前帧），且录制状态不被终止/清空，之后可正常 Stop/Export 完整数据；已停止的录制也可被归档。（假传输测试 + HAR liveSnapshot 单测）
- [x] AC-4：单类归档失败（如 trace zip 构建错误/输出路径占用模拟）只设置 `trace_error`/继续生成其他归档与原错误不变；`artifacts.json` 在结束后写入包含所有字段；所有错误文本脱敏、日志不含页面敏感值；失败目录按保留期清理且不影响用户产物。（测试）
- [x] AC-5：`gofmt` 干净，双架构构建与 `go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` 通过；真实 Chromium 109 的失败一键归档由 SPEC-070/071 E2E 覆盖。

## 技术说明

- 触发条件：`p.hasCapability(core.CapabilityTrace)`（chromium109 声明 M6 后自动启用）；失败归档写 `ArtifactsDir` 内部目录，不经过用户白名单，只读模式仍允许（失败证据）。
- `withFailureArtifacts(op, selector, err)` 传入动作 op 与 `core.Code` 给内部捕获函数；公开 `CaptureFailureArtifacts(selector)` 保持签名，内部 op 为空/errorCode 为空时最小 trace 亦合法。
- 最小 HAR 1.2 使用现有 `core.HAR`/`ValidateHAR` 结构，`log.creator` 固定、`pages` 一条（title/URL 脱敏）、`entries: []`；不伪造请求。
- 自动归档文件命名固定：`trace.zip`、`har.har`、`video.zip`，位于本次失败目录（`os.O_EXCL` 写，不覆盖已有证据）。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestM6Failure|TestFailureArtifacts|TestHARLiveSnapshot|TestTrace|TestScreencast' -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/page/har.go`：新增非停止 `liveSnapshot()`（向消费 goroutine 队列追加 `__snapshot` marker，基于当前 slots 生成文档副本且不修改 `slot.done`/状态；停止中等待完成；未启动错误）与 `snapshotHARForFailure`；`buildDocInternal(mutate bool)` 复用生成逻辑。
  - `internal/browser/page/failure_archive.go`（新增）：`archiveFailureM6` 仅在 `p.hasCapability(CapabilityTrace)` 时执行，best-effort 追加 `trace.zip`（活动/已停止 Trace 快照不打断录制；否则最小合法失败 trace，含 action/ErrorCode/脱敏 selector/URL/DOM/console/截图）、`har.har`（活动 HAR 非停止快照或已停止文档经 `ValidateHAR`；否则最小合法 HAR 1.2 空 entries）、`video.zip`（已有帧时保存帧序列快照不打断活动录制；无帧省略）；单类失败只写脱敏 `*_error`；固定文件名 O_EXCL 写入。
  - `internal/browser/page/artifacts.go`：`Artifacts` 追加 `trace/trace_error/video/video_error/har/har_error`（omitempty）；公开 `CaptureFailureArtifacts(selector)` 保持签名，内部 `captureFailureArtifacts(op, selector, code)` 由 `withFailureArtifacts` 传入动作 op/错误码；自动归档在 manifest 写入前完成；旧引擎（未声明 `CapabilityTrace`）路径完全不变。
  - 测试：`internal/browser/page/m6_failure_test.go`（旧 M2 引擎无 M6 字段/文件；M6 最小归档合法 trace/HAR 与脱敏；活动 Trace/HAR/Screencast 快照后录制仍继续累计并可 Stop/Export；已停止录制归档；单类归档失败只写 `trace_error` 且原错误不变、HAR 仍成功；`TestHARLiveSnapshotKeepsRecording` 覆盖挂起请求、非停止状态与停止后完整条目）。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/page -run 'TestFailureArtifactsM6|TestHARLiveSnapshot|TestFailureArtifacts' -count=1` → 通过；`go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过；`go vet`/双架构构建通过
- 真机 CI 证据：首轮 run `50728137399` 中 ST87（staged Chromium 109.0.5414.0）真机通过，验证活动 Trace/HAR/Screencast 下失败自动产出 screenshot+trace+har+video 并全部校验通过（`PASS=86 FAIL=0 SKIP=1 TOTAL=87`）；E2E `TestM6E2EVisualRegressionAndFailureArchive` 的失败归档段落因前序视觉路径断言测试缺陷未执行，修复 `13b66f1` 后最终全绿 run `50729138433`（head `13b66f1`）见 SPEC-071/CI 评审。
