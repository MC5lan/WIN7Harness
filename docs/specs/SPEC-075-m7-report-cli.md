---
id: SPEC-075
title: M7 报告与 CLI：HTML/JUnit/JSON 报告、失败证据链接与 browser-run
status: done
priority: P1
depends-on: [SPEC-074]
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#FR-7.3
  - docs/browser-core-requirements.md#FR-7.6
  - docs/browser-playwright-core-construction.md#M7-06
  - docs/browser-playwright-core-construction.md#M7-07
  - docs/browser-playwright-core-construction.md#M7-11
owner: unassigned
---

# SPEC-075: M7 报告与 CLI：HTML/JUnit/JSON 报告、失败证据链接与 browser-run

## 背景

FR-7.3/M7-06/07 要求 HTML 报告（步骤、截图、trace、video、HAR、耗时）与 JUnit XML；FR-7.6/M7-11 要求 CLI `browser-run scenario.yaml --workers N --report out`。报告必须离线可用、转义安全且不泄漏场景变量/凭据。

## 范围

- 包含：
  - `internal/runner/report_html.go`：`html/template` 生成 `report.html`，自包含 CSS、无外部资源；汇总（总数/通过/失败/跳过/耗时/过滤条件）、每场景状态/耗时/tags/attempts/错误/软错误、步骤表（名称/动作/状态/耗时/错误码/错误/输出）、产物链接（screenshot 预览 + trace.zip/video.zip/har.har 相对链接）；所有字段经模板转义。
  - `internal/runner/report_junit.go`：`WriteJUnit` 生成 `junit.xml`（testsuite tests/failures/errors/skipped/time；每场景一个 testcase；失败含全部 attempt/soft 错误；skipped 对应 fail-fast/过滤；正确 XML 转义）。
  - `internal/runner/report_json.go`：`report.json`（运行元数据 + 场景/步骤/错误/产物；不含 Vars/Context.StorageState 内容/凭据）。
  - `WriteReports(dir, result, opts)` 统一落盘（`report.html`/`junit.xml`/`report.json`），目录创建与错误返回 `runner_failed`。
  - `cmd/browser_run/main.go`：CLI 参数解析与装配：场景文件（一个或多个）、`--workers`、`--report`、`--retries`、`--timeout`、`--step-timeout`、`--fail-fast`、`--tag`、`--exclude-tag`、`--shard i/n`、`--var k=v`、`--engine`、`--mode`、`--allow-host`、`--allow-path`、`--artifact-dir`、`--video`、`--no-artifacts`、`--list`、`--validate`；读取配置（`core.Load`）、覆盖字段、将 report 绝对路径加入 `AllowedLocalPaths`；`--list`/`--validate` 不启动浏览器；退出码 0/1/2；可测试的 `run(args, stdout, stderr)` 入口。
  - 测试：`runner/report_test.go`（HTML 转义/无外链/产物链接/耗时、JUnit XML 解析、JSON 无秘密值）、`cmd/browser_run/main_test.go`（`--list/--validate`/参数错误/退出码/报告落盘 stub 或 fake engine 注入）。
- 不包含：
  - 真实 Chromium CLI E2E（SPEC-077）；工具层 `browser_run`（SPEC-076）。

## 验收标准

- [x] AC-1：HTML 报告包含汇总、场景/步骤/耗时/软错误、screenshot `<img>`/trace/video/HAR 链接；含 `<script>`/`<img onerror>`/`&` 的场景名或错误被正确转义；报告不含外部 CSS/JS/URL 依赖。
- [x] AC-2：`junit.xml` 可被 `encoding/xml` 解析；通过/失败/跳过数量、time、failure 文本正确；失败含软错误与尝试信息。
- [x] AC-3：`report.json` 不含 vars 值、storageState/Cookie/Authorization/password 样例明文；固定秘密串扫描零命中。
- [x] AC-4：CLI `--list`/`--validate` 输出稳定、退出码 0；坏 YAML/缺参数退出码 2；有失败场景时退出码 1 且报告落盘；`--var` 覆盖与 `--shard`/`--tag` 参数解析正确。
- [x] AC-5：`gofmt` 干净，`go test ./internal/runner ./cmd/browser_run -count=1` 通过；双架构构建通过。

## 技术说明

- 报告结构体不直接序列化 RunOptions.Vars；`report.json` 用独立 DTO（只含非敏感配置摘要）。错误文本来自 runner 脱敏后（value 断言不输出明文）。
- JUnit `classname="browser-run.<first tag or scenario>"`，`name=scenario.Name`；time 以秒保留 3 位小数；使用 `encoding/xml` 或安全转义生成，禁止手拼未转义属性。
- CLI 二进制名约定 `browser-run`（`go build -o browser-run ./cmd/browser_run`）；`--shard` 支持 `i/n`，校验 `1<=i<=n`。
- CLI 默认 `--mode` 使用配置文件值；`--report` 为空时仅打印摘要不写文件；指定 `--report` 时总是写 `report.html`/`junit.xml`/`report.json`（即使有场景失败）。退出码：0 全部通过或 list/validate 成功；1 有场景失败；2 参数/加载/配置/引擎启动错误。

## 验证方式

```powershell
go test ./internal/runner ./cmd/browser_run -count=1
go build ./cmd/browser_run
$env:GOARCH="386"; go build ./cmd/browser_run; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 代码改动：`internal/runner/report.go`（离线自包含 `report.html` 模板与转义、`junit.xml`、`report.json`、`WriteReports`）；`cmd/browser_run/main.go`（`browser-run` 手动参数解析支持场景文件前后混排：`--workers/--retries/--timeout/--step-timeout/--fail-fast/--tag/--exclude-tag/--shard/--var/--report/--engine/--mode/--allow-host/--allow-path/--artifact-dir/--video/--no-artifacts/--list/--validate`，退出码 0/1/2，报告目录自动加入本次 `AllowedLocalPaths`，`cliNewEngine` 可注入用于单测）。
- 测试：`internal/runner/report_test.go`（HTML 转义/无外链/产物链接/软错误、JUnit XML 解析与计数、JSON 有效性、失败 Run 无秘密、video 链接）；`cmd/browser_run/main_test.go`（参数解析/错误退出码、validate/list 不启动引擎、假引擎通过/失败报告与截图证据/JUnit/分片/no-artifacts/引擎失败）；CI 真机 `TestM7CLIEndToEnd` PASS 1.81s、`TestM7CLIFailureArtifacts` PASS 1.63s（run `50744187310`）。
