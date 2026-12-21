---
id: SPEC-074
title: M7 Runner 执行器与断言：worker 池、重试/超时、步骤执行、软断言聚合
status: done
priority: P1
depends-on: [SPEC-073]
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#FR-7.1
  - docs/browser-core-requirements.md#FR-7.2
  - docs/browser-playwright-core-construction.md#M7-02
  - docs/browser-playwright-core-construction.md#M7-04
  - docs/browser-playwright-core-construction.md#M7-05
owner: unassigned
---

# SPEC-074: M7 Runner 执行器与断言：worker 池、重试/超时、步骤执行、软断言聚合

## 背景

FR-7.1/7.2 要求 Runner 支持 worker 池、并行、重试、超时、失败停止/继续与 7 类断言、软断言聚合。Runner 只依赖 `core` 接口，必须先以 fake engine 驱动单测，再由真实 Chromium 109 E2E 验证。

## 范围

- 包含：
  - `internal/runner/runner.go`：`Run(ctx, engine, scenarios, Options) (*RunResult, error)`；Options 规范化；worker 池（结果按输入索引保序、上限 16）；每场景每次 attempt 创建隔离 Context + Page（应用 ContextSpec → `core.ContextOptions`，storage_state 文件/内联解析）；重试整个场景并记录 `Attempts`；场景/步骤超时；fail-fast 后剩余场景标 skipped；setup/teardown 必跑（失败时 teardown 仍执行并合并错误）；场景过滤/分片。
  - `internal/runner/steps.go`：步骤执行器：goto（WaitUntil）、action（click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait）、wait_ms、expect、upload（FileUploader）、download（DownloadPage Configure+click+Wait）、pdf（PDFPrinter）、mock/mock_clear（Router）、storage（WebStoragePage）、expect_storage；变量展开；步骤结果记录名称/动作/耗时/状态/错误/错误码/输出；ActionOptions 携带 StepName/Meta 供 Trace。
  - `internal/runner/expect.go`：断言求值 `EvaluateExpectation`（导出给工具层复用）：visible/hidden/attached/detached（Locator.Wait 轮询）、text/url/count/value/attribute（截止时间轮询）；match exact/contains/regex；text trim 比较；count 整数精确；value 经 `core.ValueReader`；软断言错误聚合到 `Result.SoftErrors`/`Errors` 且不中断后续步骤；硬失败停止主步骤。敏感值断言错误不输出实际/期望明文（value 只报长度/选择器）。
  - 失败自动证据（runner 层）：Options 未禁用时，场景开始前按 page 能力类型断言启动 Trace/HAR（以及 `CaptureVideo` 时 Screencast）；失败后独立短上下文 best-effort 导出 `trace.zip`/`har.har`/`screenshot.png`/`video.zip` 到 `<ReportDir>/artifacts/<safe scenario>/`，记录路径/导出错误；成功场景停止并丢弃证据；不覆盖原始失败错误。
  - 测试：`runner/steps_test.go`、`expect_test.go`、`runner_test.go`（fake engine 或内存 stub 覆盖全部可选接口/可变延迟/并发保序/重试/超时/fail-fast/软断言/变量/shard/teardown）。
- 不包含：
  - HTML/JUnit 报告渲染、CLI（SPEC-075）；Agent 工具（SPEC-076）。

## 验收标准

- [x] AC-1：workers=1/4 结果保序、每场景独立 Context/Page、Context 均被关闭；重试记录 attempts 且最终结果正确；场景/步骤超时返回 `timeout`；fail-fast 后剩余场景 skipped；setup/teardown 按语义执行且 teardown 失败计入失败。
- [x] AC-2：全部步骤类型在 fake/stub 上可测，参数校验/变量展开/错误码正确；upload/download/pdf/mock/storage 走对应可选接口并返回稳定摘要；能力缺失返回 `unsupported_capability`。
- [x] AC-3：7 类断言 + 3 种 match + 超时轮询 + 软断言聚合全部有正反测试；`EvaluateExpectation` 可被工具层独立调用；断言失败错误码 `expectation_failed`。
- [x] AC-4：失败场景生成 screenshot/trace/HAR（有帧时 video）并可读，导出失败只记 artifact error；禁用选项时不产生文件。
- [x] AC-5：`gofmt` 干净，`go test ./internal/runner -count=1 -race`（CI/Linux 或本地无 CGO 时普通）通过；旧包测试不回归。

## 技术说明

- 每场景 attempt 的 `ScenarioTimeout` 通过 `context.WithTimeout` 包住 setup+steps+teardown；单步 `context.WithTimeout` 取 `min(step.Timeout, scenario deadline)`；步骤默认超时 `Options.StepTimeout`（默认 15s）。
- 断言轮询间隔 50ms；对不可重试错误（strict_mode_violation/invalid_selector/unsupported_capability）立即失败；timeout/not_visible/detached 继续轮询至 deadline，最终返回 `expectation_failed`（cause 保留底层错误）。
- Runner 错误码：解析/变量/校验 `invalid_scenario`；步骤断言 `expectation_failed`；其余步骤/context/engine 错误保留底层 `PwError` 码；场景汇总 `ErrorCode` 取首个失败步骤码，无底层码时 `scenario_failed`，内部 runner 故障 `runner_failed`。
- 失败证据文件名固定相对路径，报告链接使用相对路径；scenario 名称生成安全目录段（防止路径穿越/保留名）。

## 验证方式

```powershell
go test ./internal/runner -count=1
go test ./internal/runner -run 'TestRunner|TestExpect|TestSteps' -count=1 -race
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 代码改动：`internal/runner/runner.go`（Options 规范化、worker 池并发与结果保序、独立隔离 Context/Page 生命周期、整场景重试/超时/fail-fast、setup/teardown 必跑、ContextOptions/storageState 构建、步骤与断言结果/错误码记录）、`steps.go`（goto/action/wait_ms/expect/upload/download/pdf/mock/mock_clear/storage/expect_storage 与 `frame`/`nth`）、`expect.go`（visible/hidden/attached/detached/text/url/count/value/attribute、exact/contains/regex 轮询、软断言与敏感值脱敏错误）、`artifacts.go`（失败 screenshot/trace/har/video 可选 best-effort 导出与安全目录段）。
- 测试：`internal/runner/runner_test.go` + `stub_test.go` 覆盖富步骤、并行保序与 Context 全关闭、重试 attempts、场景/步骤超时、fail-fast、软断言聚合、失败证据内容、ContextOptions/storageState 与解析错误、全断言类型/轮询/敏感值脱敏；真实 Chromium 109 由 20 场景串/并行与失败报告 E2E（run `50744187310`）验证。
