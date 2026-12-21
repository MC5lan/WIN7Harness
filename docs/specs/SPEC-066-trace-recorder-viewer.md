---
id: SPEC-066
title: 实现 Trace 采集、脱敏、zip 打包与 HTML 查看器（M6-01..M6-04）
status: draft
priority: P1
depends-on: [SPEC-065]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md#FR-6.1
  - docs/browser-playwright-core-construction.md#M6-01..M6-04
owner: unassigned
---

# SPEC-066: 实现 Trace 采集、脱敏、zip 打包与 HTML 查看器（M6-01..M6-04）

## 背景

M6-01..M6-04 要求 trace 事件模型（action/locator/URL/时间/结果）、每步截图 + DOM 摘要 + console/网络摘要、zip 打包与简单 HTML 查看器，并在生成时强制脱敏（密码、Cookie、Authorization 等）。现有 `ActionOptions.StepName/Meta`、`ActionEvent`、`Page.emit` 与 root/OOPIF 网络事件路径已为此预留。

## 范围

- 包含：
  - `page/trace.go`：Page 持有 `trace *traceRecorder`；`StartTrace`/`StopTrace`/`ExportTrace`（能力 `CapabilityTrace`、closed/canceled、错误包装）；采集：
    - 时间线事件：`action.start/action.end/navigation/load/domcontentloaded/console/pageerror/dialog`（含 Action/Step/Selector/URL/Target/Page/Frame/DurationMS/ErrorCode/Meta/Message）；
    - 每个 locator 动作步骤（结束态，成功与失败均含）：PNG 截图 + 脱敏 DOM 摘要 + console 尾部 + 网络计数/摘要，使用独立短超时，失败不改变原动作结果；
    - 网络条目旁路采集（root + OOPIF；不存请求头/响应体）：requestId/method/脱敏 URL/resourceType/status/MIME/失败与脱敏错误/开始时间/耗时/encodedDataLength；
    - `MaxEvents/MaxSteps/MaxNetworkEntries` 有界丢新并计数；页面关闭时收尾状态（不阻塞）。
  - `page/trace_export.go`：zip 构建（`trace.json`、`viewer.html`、步骤 PNG/HTML；Deflate 文本）；脱敏在采集/生成时完成（`redact.URL/Text/DOMExcerpt`），不可关闭；`ExportTrace` 仅对已停止 trace 导出，经 `SaveUserArtifact(core.ArtifactTrace, ...)` 落盘并返回 `TraceResult` 校验；支持已关闭页导出。
  - `page/trace_viewer.go`：离线静态 HTML 查看器（内嵌 `<` 转义 JSON、步骤截图相对引用、时间线/步骤/console 摘要/网络表格，无外部资源；对用户数据用 `textContent` 渲染防 XSS）。
  - 挂接点：`page/locator_actions.go`（Action start/end → trace 步骤）、`page/page.go`（`emit` 事件旁路 + legacy 网络旁路 + 关闭收尾）、`page/frame_events.go`（root/OOPIF 网络旁路）；不改变 Observer 语义与性能（未录制为快速空操作）。
  - 测试：`page/trace_test.go`（选项/能力/closed/canceled、事件与步骤采集、失败步骤截图、网络摘要、超限丢新、zip/viewer/脱敏零明文、导出白名单/防覆盖/只读/审计、已关闭页导出、并发/race 安全）。
- 不包含：
  - Screencast/WebM（SPEC-067）、视觉回归（SPEC-068）、失败自动归档挂接（SPEC-069，仅提供可复用的 trace 快照/zip 构建 helper）。
  - 新模型工具（M7）。

## 验收标准

- [ ] AC-1：`StartTrace`/`StopTrace` 状态机与能力/关闭/取消错误正确；未 start 即 stop、重复 start、录制中导出返回 `trace_failed`；缺 `CapabilityTrace` 返回 `unsupported_capability` 且零 CDP。（`page/trace_test.go`）
- [ ] AC-2：locator 动作（含 `StepName/Meta`、失败动作）产生 step 与 `action.start/end` 事件，含 PNG 截图、DOM 摘要、console 尾、网络计数/摘要；页面 navigation/load/console/pageerror/dialog 进入时间线；网络摘要含方法/状态/耗时/失败并来自 OOPIF 子 session。（假传输测试）
- [ ] AC-3：zip 可被 `archive/zip` 打开，含合法 `trace.json`（通过 `ValidateTraceDocument`）、`viewer.html` 与步骤文件；PNG 可解码；viewer 含离线资源引用与转义 JSON、无外链；`ExportTrace` 结果与产物记录一致并走白名单/防覆盖/只读拒绝/`trace` 审计。（假传输测试）
- [ ] AC-4：脱敏零明文：含 Authorization/Cookie/token/password 的 URL、console、DOM input/textarea/password、Meta/Selector/Title 经 `redact.*` 处理，zip 全部文本条目、viewer、错误与日志不出现固定敏感秘密串；超限计数正确且不无限增长。（测试断言）
- [ ] AC-5：`gofmt` 干净，双架构构建与 `go test ./internal/browser/core ./internal/browser/page -count=1` 通过；真实 Chromium 109 的端到端效果由 SPEC-070/071 覆盖。

## 技术说明

- 动作步骤开始/结束通过 `Locator.perform` 挂接；内部视觉/录屏自身调用若产生 action 事件可忽略（`op` 前缀过滤或内部标志），避免把实现细节混入用户步骤。
- 截图在 action.end 后以独立短超时捕获（不继承已取消的动作 ctx），当前页面已关闭/连接失败时记录脱敏错误并继续。
- DOM 摘要复用现有 artifact JS 或等价脚本，Go 侧 `redact.DOMExcerpt` 后再截断（≤8KiB 写入 trace/步骤文件）。
- `viewer.html` 内嵌 JSON 将 `<` 替换为 `<`，防止 DOM 文本闭合 `</script>`；所有动态 DOM 使用 `createElement`/`textContent`。
- 导出 zip 用 `zip.Writer`（文本 Deflate、PNG Store/Deflate 均可），文件名固定且安全（步骤序号 + 清洗后的 action 段）。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestTrace' -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```
