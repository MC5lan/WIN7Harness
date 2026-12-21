---
id: SPEC-067
title: 实现 Screencast 帧捕获与可选 WebM 编码（M6-05..M6-06）
status: done
priority: P1
depends-on: [SPEC-065]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md#FR-6.2
  - docs/browser-playwright-core-construction.md#M6-05..M6-06
  - docs/browser-core-decisions.md#ADR-007
owner: unassigned
---

# SPEC-067: 实现 Screencast 帧捕获与可选 WebM 编码（M6-05..M6-06）

## 背景

M6-05/M6-06 要求使用 `Page.startScreencast` 捕获帧并保存帧序列，WebM 编码作为可选增强。ADR-007 草案为「默认 PNG 帧序列 + index.json；WebM 可选增强包，不默认依赖」；M6 经 ADR-011 定稿：不内置 ffmpeg，WebM 仅在调用方显式提供 `FFmpegPath`+`WebMPath` 时由外部 ffmpeg 编码。

## 范围

- 包含：
  - `page/screencast.go`：Page 持有 `screencast *screencastRecorder`；`StartScreencast/StopScreencast/ExportScreencast`（`CapabilityVideo`、closed/canceled、`invalid_video`/`video_failed`）；`Page.startScreencast` 参数映射（format/quality/maxWidth/maxHeight/everyNthFrame）；root session `Page.screencastFrame` 事件处理（base64 解码、元数据/时间戳、序号、`MaxFrames/MaxBytes` 有界丢帧计数、逐帧异步 `Page.screencastFrameAck {sessionId}` 短超时忽略失败）；`Page.stopScreencast`；页面关闭收尾；已停止/已关闭页可导出。
  - `page/screencast_export.go`：帧序列 zip（`frames/%06d.<ext>`、`index.json` 含原因/序号/时间戳/offset_ms/文件名/MIME/字节数/帧元数据/摘要、`viewer.html` 离线帧序列播放器）；导出经 `SaveUserArtifact(core.ArtifactVideo, ...)` 白名单/防覆盖/只读拒绝/`video` 审计并校验结果；可选 `WebMPath`：要求显式 `FFmpegPath`，将帧写到临时目录后调用外部 ffmpeg（`-framerate <fps> -i frame-%06d.png -c:v libvpx-vp9 -pix_fmt yuv420p -b:v 0 -crf 30 <tmp.webm>`；编码函数可注入便于单测），编码失败/空输出返回 `video_failed`，成功经 `SaveUserArtifact` 写 WebM 并在结果中返回 `WebM` 子结果。
  - 测试：`page/screencast_test.go`（选项校验、能力 fail closed、closed/canceled、start 参数、帧事件解码/ack/元数据/时间戳、MaxFrames/MaxBytes 丢帧、停止参数、zip/index/viewer 验证、已关闭页导出、白名单/防覆盖/只读/审计、WebM 缺参/注入编码器成功与失败、日志/错误不含帧数据）。
- 不包含：
  - 内置或下载 ffmpeg（明确不做）、音频录制、编码质量自适应。
  - 失败自动归档挂接（SPEC-069，只提供可复用的 screencast 快照/zip 构建 helper）。
  - 新模型工具（M7）。

## 验收标准

- [x] AC-1：`StartScreencast` 正确调用 `Page.startScreencast`（默认 `format="png"`、可选 jpeg 校验 quality 0..100、maxWidth/maxHeight/everyNthFrame 校验）；未 start 即 stop、重复 start、非法选项、缺能力/关闭/取消返回对应稳定错误且无多余 CDP。（假传输测试）
- [x] AC-2：`Page.screencastFrame` 事件被解码为帧字节并保存序号/时间戳/偏移/元数据；每帧发送 `Page.screencastFrameAck` 且 `sessionId` 正确；超出 `MaxFrames`/`MaxBytes` 丢帧并计数、不阻塞事件处理；`StopScreencast` 调用 `Page.stopScreencast` 并返回摘要。（假传输测试）
- [x] AC-3：默认导出 zip 可打开且含 `index.json`、`viewer.html`、`frames/` PNG；索引与帧字节/序号/时间戳一致且通过校验；`viewer.html` 离线可播放（无外链、内嵌转义索引）；导出走白名单/防覆盖/只读拒绝/`video` 审计，已关闭/已停止页可导出。
- [x] AC-4：WebM 可选路径：`WebMPath` 无 `FFmpegPath` 返回 `invalid_video`；注入编码器成功时生成 WebM 文件并记入结果/校验，编码失败或空输出返回 `video_failed` 且不覆盖已有文件；无调用方 ffmpeg 时默认帧序列导出不受影响。
- [x] AC-5：`gofmt` 干净，双架构构建与 `go test ./internal/browser/core ./internal/browser/page -count=1` 通过；真实 Chromium 109 的帧捕获由 SPEC-070/071 E2E 覆盖。

## 技术说明

- 帧默认 PNG（`format="png"`）；`ScreencastFrameMetadata.timestamp` 缺失时用接收时刻，`OffsetMS` 相对录制开始；`FPS` 在摘要中按帧数/时长计算（时长 0 时记 0，不伪造）。
- 帧存储为有界内存切片（含元数据与字节），导出后保留最近一次结果供重复导出（新 start 重置）；停止/关闭不自动写盘。
- 临时目录编码 WebM 后清理；输出路径仍先走白名单/防覆盖策略；外部命令使用 `exec.CommandContext` 并有超时（默认 60s）。
- 日志/错误只记录帧数、字节、毫秒与脱敏错误文本，不记录帧数据或用户页面内容。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestScreencast' -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/screencast.go`（新增）：选项/帧元数据/帧索引/摘要/导出选项/WebM 结果/`ScreencastResult` 校验与 `ScreencastRecorder` 接口；默认 `format=png`、`MaxFrames=300`、`MaxBytes=64MiB`、`EveryNthFrame=1`；WebM 需 `WebMPath` + 显式 `FFmpegPath`。
  - `internal/browser/page/screencast.go`（新增）：`screencastRecorder` 状态机；`StartScreencast` 参数映射与 `Page.startScreencast`；root `Page.screencastFrame` 解码/有界入队（超限丢帧计数）/元数据/时间戳/offset_ms/逐帧异步 `Page.screencastFrameAck` 短超时；`StopScreencast` 调用 `Page.stopScreencast` 并幂等返回摘要；`stopOnClose`/`snapshotScreencastForFailure`。
  - `internal/browser/page/screencast_export.go`（新增）：帧序列 zip（`frames/%06d.<ext>` + `index.json` + 离线 `viewer.html` 播放器）；`ExportScreencast` 要求已停止且帧数>0，经 `SaveUserArtifact(ArtifactVideo)` 落盘；可选外部 ffmpeg 编码（临时目录写帧 → `-framerate <fps> -i frame-%06d.<ext> -c:v libvpx-vp9 -pix_fmt yuv420p -b:v 0 -crf 30`；`screencastRunFFmpeg` 可注入单测），失败/空输出 `video_failed`，缺参 `invalid_video`，不内置/不下载 ffmpeg。
  - `internal/browser/page/page.go`：新页初始化、`markClosed` 冻结与 `Page.screencastFrame` 事件分发。
  - 测试：`internal/browser/page/screencast_test.go`（生命周期/能力/取消/关闭/只读/白名单/覆盖/审计；默认与 JPEG 参数；ack 集合断言；MaxFrames/MaxBytes/非法 base64 丢帧；start/stop CDP 失败恢复；帧序列 zip/index/viewer/PNG；注入编码器 WebM 成功/失败脱敏/目标已存在防覆盖；零帧导出）。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/page -run TestScreencast -count=1` → 通过；`go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过；`go vet -unsafeptr=false ./...` 与双架构构建通过
- 真机 CI 证据：GitHub Actions run `50728137399`（Chromium 109.0.5414.0）`TestM6E2EScreencastAndVideo` PASS 3.27s（`Page.startScreencast` PNG 真实产帧、zip 含 `index.json`/`viewer.html`/可解码 PNG 帧、索引与摘要一致、WebM 缺参 `invalid_video`）；ST87 录屏/帧序列快照真机通过（staged selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`）。ADR-007 1080p/60s 帧率与磁盘占用未测。
