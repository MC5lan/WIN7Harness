---
id: SPEC-078
title: M7 收尾：selftest ST88/ST89、文档/索引/ADR-012、CI 真机门禁与证据回填
status: done
priority: P2
depends-on: [SPEC-077]
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-078: M7 收尾：selftest ST88/ST89、文档/索引/ADR-012、CI 真机门禁与证据回填

## 背景

M2–M6 收尾要求能力/自检/限制/用户文档/CI 证据同步。M7 按同口径收口：新增 selftest 浏览器 M7 Runner 与 Agent 工具冒烟，更新 87→89，更新文档与 ADR-012，把 M7 E2E 纳入 CI 零 Skip 门禁并回填真机证据。

## 范围

- 包含：
  - selftest：`internal/selftest/cases_v135.go` 新增 ST88（浏览器核心 M7 Runner 冒烟：用真实 Chromium 109 + runner 跑 2 个场景串/并行，检查报告/JUnit/失败证据）与 ST89（浏览器核心 M7 工具冒烟：`browser_context`/`browser_find`/`browser_expect`/`browser_pdf` 等高层工具流程）；无 Chromium 109 时 `StatusSkip` 并给原因；`cases.go` 注册；`cases_v134_test.go` 改为下限兼容，`cases_v135_test.go` 精确断言 89；同步 `suite_test.go` 注释、`internal/webchat/diagnostics.go`、`web/app.js`、README/GUIDE/win7-validation 自检数 87→89。
  - CI：`.github/workflows/ci.yml` 在 `e2e-browser` 最小增量追加 `|TestM7E2E|TestM7CLI|TestBrowserM7` 与 `$required` 列表测试名（不新增 job/权限/触发器/超时）；Linux race 档如已有 core/page 测试则纳入新 runner/tools 包（按现有 workflow 口径最小改动）。
  - 文档：`docs/browser-core-m7-plan.md` 状态/收尾实现记录；SPEC-072..078 状态/AC/实现记录/CI 证据；`docs/specs/browser-core-index.md`（状态行、票据表、覆盖表、就绪表、变更记录、工具数 19/预算说明）；`docs/browser-core-decisions.md` 追加 ADR-012（M7 口径：工具预算 19、core/full 按需加载、YAML 子集、Runner/失败证据、权限矩阵）与 M7 实测补充证据；`docs/browser-core-requirements.md` §4.3 追加 M7 计划注记（不改 FR 原文）；`known-limitations.md`（M7 边界：WebView2 未实现、YAML 子集不支持锚点/别名/多文档、Win7 deferred、20 轮 -race 未执行、失败证据白名单、视频可选、报告为静态文件等）；`GUIDE.md`（Runner/CLI/工具参考/示例/限制/自检 89）、`CHANGELOG.md`、`testdata/runner/README.md`。
  - `docs/ci-reviews.md` 新增 `CI-20261221-05`（基线/变更 workflow 哈希、首跑/修复/最终全绿 run 证据、job 列表、真机用例列表、未验证项）。
  - 清理临时文件/后台任务，最终工作区干净。
- 不包含：
  - 任何新功能实现（回原票修）；Win7 真机 release gate；20 轮 `-race` 压测不冒充已执行。

## 验收标准

- [x] AC-1：selftest 新增 ST88/ST89 并注册，总数 89 与文档/前端文案一致；无 Chromium 时 skip 不 fail；CI staged Chromium 109 自检通过证据回填。
- [x] AC-2：`docs/browser-core-decisions.md` ADR-012 与 M7 实测证据完整；旧 ADR 原文未改；`docs/specs/browser-core-index.md` 状态/覆盖/就绪/变更记录同步；requirements §4.3 仅追加注记。
- [x] AC-3：`known-limitations.md`/`GUIDE.md`/`CHANGELOG.md`/`testdata/runner/README.md`/README 自检数一致（89）；工具参考含 19 个浏览器工具及 M7 新工具参数/权限/示例。
- [x] AC-4：CI workflow 最小增量纳入 M7 门禁并记录哈希；GitHub Actions `e2e-browser` 最终全绿且 `TestM7E2E*`/`TestM7CLI*`/`TestBrowserM7E2E` 全部 PASS、0 skip；`docs/ci-reviews.md` 回填 run 证据。
- [x] AC-5：`go test ./... -count=1 -timeout 20m` 本地除已知环境限制 `internal/tools::TestSandboxLowIntegrityToken` 外通过；`gofmt -l cmd internal` 无输出；`go vet -unsafeptr=false ./...` 无输出；amd64/386 `go build ./...` 通过；工作区干净无临时文件。

## 技术说明

- selftest 复用 `browserSmokeExecutable`、`m5SmokeConfig`、`m5SmokeCoreEngine`（在 `cases_v133.go`）与 `clipStr`；临时目录用 `os.MkdirTemp` + defer 清理；报告/场景写临时目录，不碰真实用户目录。
- ST88/ST89 只做少量场景（2-3 个）避免 CI 超时；详细 20 场景由 e2e-browser job 覆盖。
- 真机结论不覆盖 Win7；`20 轮 -race 压测未执行` 必须如实写入 limitations/证据。

## 验证方式

```powershell
go test ./internal/selftest -count=1
go test ./... -count=1 -timeout 20m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 代码/文档改动：`internal/selftest/cases_v135.go`（ST88 Runner/报告/失败证据 + ST89 高层工具流程，无 Chromium 时 skip）、`cases.go` 注册、`cases_v134_test.go` 改为下限、新增 `cases_v135_test.go` 精确 89、`suite_test.go` 注释/数量、`internal/webchat/diagnostics.go` 与 `web/app.js`、`README.md`、`GUIDE.md`（新增 §14.5.1 Runner/CLI/10 新工具参考/迁移/限制 + 89 项自检）、`docs/win7-validation.md`、`CHANGELOG.md`、`docs/known-limitations.md`（M7 6 行边界）、`docs/browser-core-requirements.md` §4.3 M7 注记、`docs/browser-core-m7-plan.md` 状态与 §9、`docs/specs/SPEC-072..078`、`docs/specs/browser-core-index.md`、`docs/browser-core-decisions.md`（ADR-012 + M7 实测补充证据）、`docs/ci-reviews.md`（CI-20261221-05）、`.github/workflows/ci.yml`（e2e-browser 最小增量：`./cmd/browser_run` 包 + `-run` 追加 M7 正则 + 5 个 `$required`；修改后 LF blob SHA256 `f6edc9550e800b3cac9ce50949ca78bcb0d6198c95dc7e689e2ff5ae377ee643` / git blob `4f6b739a7d560efcfa227a0345b8594dcf7b4ba0`）。
- 真机证据：run `50744187310`（run_number 447，head `93db637`）8/8 job success；`e2e (chromium109, windows)` 06:35:50Z–06:40:43Z，`E2E 通过：179 个用例，0 skip`，五个 M7 顶层用例全 PASS；staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`（ST88/ST89 真机通过，唯一 skip ST16）、`browser_smoke=pass version=109.0.5414.0 (file_version)`、`smoke_ok=True`；无 Chromium `selftest (windows)` job `PASS=76 FAIL=0 SKIP=13 TOTAL=89`。
- 本地验证：`gofmt -l cmd internal` 无输出、`go vet -unsafeptr=false ./...` 无输出、`go build ./...`/`GOARCH=386 go build ./...` 通过；`go test ./... -count=1 -timeout 20m` 仅 `internal/tools::TestSandboxLowIntegrityToken` 失败（本机 MSYS/Git Bash 低完整性沙箱环境限制，CI 通过）。
- 未验证：`TestM7E2E -race -count=20` 在 M7 收尾时未执行；**后续补测（2026-12-21，CI-20261221-06 / run `50756251492`）**：`TestM7`/`TestM7CLI`/`TestBrowserM7E2E` 均 20/20 通过（0 skip/0 fail/无 race），1080p/60s 基线见 `docs/browser-core-perf.md` §5；Win7 SP1 x64/x86 真机 `deferred: release gate`；本地无 Chromium 109 运行时。
