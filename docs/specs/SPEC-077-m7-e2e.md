---
id: SPEC-077
title: M7 20 个 E2E 场景与真机回归：串/并行 Runner、失败报告证据、CLI 与 Agent 工具流程
status: done
priority: P1
depends-on: [SPEC-074, SPEC-075, SPEC-076]
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#FR-7.1
  - docs/browser-core-requirements.md#FR-7.2
  - docs/browser-core-requirements.md#FR-7.3
  - docs/browser-core-requirements.md#FR-7.4
  - docs/browser-playwright-core-construction.md#M7-12
owner: unassigned
---

# SPEC-077: M7 20 个 E2E 场景与真机回归：串/并行 Runner、失败报告证据、CLI 与 Agent 工具流程

## 背景

M7 验收要求 20 个端到端场景串行/并行都通过、HTML/JUnit 报告可用、失败有 trace/screenshot/HAR、Agent 通过高层工具完成登录/填表/下载/导出 PDF。沿用 M4–M6 做法，真实 Chromium 109.0.5414.0 只在 GitHub Actions `e2e-browser` 上运行；本地无运行时自动 skip，CI 设置 `W7H_REQUIRE_BROWSER=1` 零 Skip。

## 范围

- 包含：
  - `testdata/runner/` 20 个 YAML 场景文件 + `README.md`（变量：`base_url`/`report_dir`/`upload_file`；均使用稳定 fixture 与本地 `127.0.0.1`）：
    1. `01_navigate_expect.yaml`（form：goto + url/visible/text）
    2. `02_fill_value.yaml`（fill + value/attribute 断言）
    3. `03_click_effect.yaml`（click 后动态文本/可见性）
    4. `04_select_option.yaml`（select by value/label + value 断言）
    5. `05_check_uncheck.yaml`（check/uncheck + 受控/禁用错误）
    6. `06_press_key.yaml`（press/type/focus + 事件日志）
    7. `07_hover_scroll.yaml`（hover 菜单 visible + scroll）
    8. `08_shadow_open.yaml`（open shadow 选择器）
    9. `09_oopif_cross_origin.yaml`（跨域 iframe 文本/输入/闭合 shadow）
    10. `10_upload.yaml`（multipart：单/多文件 upload + fetch 回显）
    11. `11_download.yaml`（download：点击触发下载 + WaitForDownload）
    12. `12_pdf.yaml`（PDF 导出到 report_dir）
    13. `13_mock_route.yaml`（mock 拦截导航/资源并断言）
    14. `14_storage_local.yaml`（localStorage 设置/断言/移除）
    15. `15_storage_session.yaml`（sessionStorage 设置/断言）
    16. `16_wait_soft_expect.yaml`（wait_ms/locator wait + 软断言通过 + setup/teardown）
    17. `17_dialog_blocked.yaml`（dialog 自动处理 + blocked overlay 移除/点击）
    18. `18_context_options.yaml`（locale/timezone/viewport 仿真断言）
    19. `19_tags_vars_fixture.yaml`（fixture/vars 优先级/模板变量）
    20. `20_visual_trace_flow.yaml`（visual 比较? 若 runner 未内置视觉断言则用 trace 场景/截图? 设计为完整业务流程：登录表单+导航+下载/PDF? 最终在实现记录列出 20 个文件名与覆盖点）
    —— 最终 20 个文件以实际落盘为准，保证覆盖 M7-01 全部步骤类型与 FR-7.2 全部断言类型。
  - `internal/browser/m7_e2e_test.go`（`//go:build windows`，`requireChromium109`）：`TestM7E2E20ScenariosSerialAndParallel`（workers=1 与 workers=4 均全部通过，加载 `testdata/runner/*.yaml`，vars 注入 fixture URL/临时上传文件/report_dir，配置白名单）；`TestM7E2EFailureReportArtifacts`（含失败与软断言的场景：验证聚合错误、`report.html` 链接/内容、JUnit 解析、`report.json` 无秘密值、`artifacts/<scenario>/{screenshot.png,trace.zip,har.har}` 存在且 trace/HAR 可校验/脱敏；可选启用 video 断言 `video.zip`）；`TestM7E2ECLIRun`（若 CLI E2E 放在 cmd/browser_run 包则此处仅通过 runner 验证同路径或移入对应包）。
  - `cmd/browser_run/m7_cli_e2e_windows_test.go`：真机 `TestM7CLIEndToEnd`：启动本地 fixture httptest、写最小场景 YAML、调用 CLI `run()`（或构建二进制）`--engine chromium109 --mode interactive --workers 2 --report out`，断言退出码 0、报告文件存在、输出含场景通过；`--workers 2` 至少 2 个场景。
  - `internal/tools/browser_m7_e2e_windows_test.go`：`TestBrowserM7E2E`：通过高层工具完成（a）登录/填表流程（browser_context create → browser_find → browser_act 填表/点击 → browser_expect value/text）；（b）下载（browser_download → 文件存在/大小）；（c）PDF（browser_pdf → 白名单路径/PDF 头）；（d）上传（browser_upload）；（e）storage/emulate/trace/visual 至少各一；（f）browser_run inline/文件场景。覆盖验收清单。
- 不包含：
  - CI workflow 修改与文档收尾（SPEC-078）；Win7 真机验证（release gate）。

## 验收标准

- [x] AC-1：20 个场景文件均为合法 YAML、每个可独立通过 `runner.LoadFile/Validate`，覆盖步骤类型 goto/action(click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait)/wait_ms/expect(visible/hidden/text/url/count/value/attribute)/upload/download/pdf/mock/storage/expect_storage。
- [x] AC-2：`TestM7E2E20ScenariosSerialAndParallel` 在真实 Chromium 109 上 workers=1 与 workers=4 均通过（20/20，0 skip），无死锁/残留进程；fixture 上传/下载/PDF 写临时白名单目录。
- [x] AC-3：`TestM7E2EFailureReportArtifacts` 通过：失败场景 HTML 含步骤/软错误/截图预览及 trace/HAR（可选 video）链接，JUnit 可解析且 failures 正确，trace.zip/HAR 有效且脱敏，错误消息/报告无固定秘密值；`report.json` 可解析且无 secrets。
- [x] AC-4：`TestM7CLIEndToEnd` 真机通过：`browser-run ... --workers 2 --report out` 退出 0，out 下三报告存在且合格。
- [x] AC-5：`TestBrowserM7E2E` 真机通过 Agent 高层工具登录/填表/下载/PDF 流程，`go build ./...` 双架构通过；本地无 Chromium 时全部自动 skip。

## 验证方式

```powershell
go test ./internal/runner ./cmd/browser_run ./internal/tools -run 'TestBrowserM7' -count=1
go test ./internal/browser -run 'TestM7' -count=1
go test ./... -count=1 -timeout 20m
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 交付的 20 个场景（`testdata/runner/`，清单与用法见该目录 `README.md`）：`01_navigate_expect`、`02_fill_value`、`03_click_effect`、`04_select_option`、`05_check_uncheck`、`06_press_key`、`07_hover_scroll`、`08_shadow_open_closed`、`09_oopif_frame`、`10_upload`、`11_download`、`12_pdf`、`13_mock_route`、`14_storage_local`、`15_storage_session`、`16_wait_soft_expect`、`17_dialog_and_blocked`、`18_context_options`、`19_tags_vars_fixture`、`20_trace_flow`；覆盖全部步骤类型与 visible/hidden/attached/detached/text/url/count/value/attribute 断言，`testdata_test.go` 做加载与覆盖度断言。
- 测试：`internal/browser/m7_e2e_test.go`（`m7FixturePair` 在 `m4FixtureHandler` 基础上补 `/m5/echo` 与 `/upload`；`TestM7E2E20ScenariosSerialAndParallel`、`TestM7E2EFailureReportArtifacts`）、`internal/tools/browser_m7_e2e_windows_test.go`（`TestBrowserM7E2E` 高层工具登录/填表/上传/下载/PDF/storage/emulate/visual/trace/browser_run 与旧工具协同）、`cmd/browser_run/m7_cli_e2e_windows_test.go`（`TestM7CLIEndToEnd`、`TestM7CLIFailureArtifacts`）。
- CI 真机证据（CI-20261221-05）：首轮 run `50742757941`（head `2e3554a`）暴露 3 处测试/守卫集成问题（旧 browser_act 守卫 legacy 连接、`html` 根元素 scroll 句柄、下载文件名场景预期），修复提交 `93db637` 后最终 run `50744187310`（run_number 447，head `93db637`）8/8 job success：`E2E 通过：179 个用例，0 skip`；`TestM7E2E20ScenariosSerialAndParallel` PASS 30.55s（workers=1 串行 20.33s 20/20；workers=4 并行 8.05s 20/20）、`TestM7E2EFailureReportArtifacts` PASS 3.44s、`TestBrowserM7E2E` PASS 5.96s、`TestM7CLIEndToEnd` PASS 1.81s、`TestM7CLIFailureArtifacts` PASS 1.63s。
- 未验证：`TestM7E2E -race -count=20` 20 轮稳定性压测未执行；Win7 真机 `deferred: release gate`。
