---
id: SPEC-071
title: 完成 M6 收尾：能力声明、selftest ST86/ST87、文档与 CI 一致
status: done
priority: P2
depends-on: [SPEC-070]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-071: 完成 M6 收尾：能力声明、selftest ST86/ST87、文档与 CI 一致

## 背景

M2–M5 收尾要求能力声明、自检入口、限制说明与用户文档同步。M6 按同口径收口，汇总 dev gate（trace 可开 + diff 命中 + 失败一键归档）、CI 真机补跑与文档证据。

## 范围

- 包含：
  - 能力位复核：`chromium109` 声明 `CapabilitiesM2..M6`；WebView2/未声明引擎对 M6 扩展接口与失败自动归档扩展保持 fail closed/旧行为（测试复核）。
  - selftest：新增 ST86（浏览器核心 M6 Trace 与视觉回归冒烟）与 ST87（浏览器核心 M6 录屏与失败自动归档冒烟），归入 `internal/selftest/cases_v134.go`；无 Chromium 109 时 `StatusSkip` 并打印原因；总数 85→87；`cases_v133_test.go` 改为下限兼容，新增 `cases_v134_test.go` 精确断言 87；同步 `suite_test.go` 注释与 webchat/README/GUIDE/win7-validation 数字。
  - 文档同步：`docs/browser-core-m6-plan.md` 口径已落盘；`SPEC-065..071` 状态/AC/实现记录；`docs/specs/browser-core-index.md` 状态行/票据表/覆盖表/就绪表/变更记录；`docs/browser-core-requirements.md` §4.3 追加 M6 计划注记（不改 FR 原文，§6.1 保留策略注记如适合）；`docs/browser-core-decisions.md` 追加 ADR-011（M6 口径）+ ADR-007 状态更新备注 + M6 实测补充证据；`known-limitations.md`（WebView2 M6 缺口、Win7 未验证、截图像素不脱敏、WebM 需外部 ffmpeg/未内置、1080p/60s 未测、最小 HAR 回退、20 轮 `-race` 未执行）；`GUIDE.md`/`CHANGELOG.md`（M6 API/限制/自检 87）；`docs/win7-validation.md` 自检数。
  - CI：将 `TestM6E2E*` 纳入 `e2e-browser` 的 `-run`/`$required` 零 Skip 门禁，在 `docs/ci-reviews.md` 记录 `CI-20261221-04`（含 workflow 哈希与最终 run 全绿证据）；真实 Chromium 109.0.5414.0 上补跑通过并回填首跑/修复/复跑证据。
- 不包含：
  - 任何新能力实现（回原票修）。
  - M7 内容。
  - Win7 真机验证（release gate，ADR-006）；20 轮 `-race` 稳定性压测不冒充已执行；1080p/60s 帧率/磁盘基线不冒充已测。

## 验收标准

- [x] AC-1：能力位声明与实测一致：`chromium109` 下 M6 能力可用；WebView2/未声明引擎对全部 M6 接口返回 `unsupported_capability` 且失败归档旧行为不变，无静默降级。
- [x] AC-2：selftest 新增 ST86/ST87，无 Chromium 时 skip 而非 fail；总数 87 与文档/前端文案一致；在 staged Chromium 109 环境下自检通过（CI 日志回填）。
- [x] AC-3：文档四处（known-limitations / GUIDE / CHANGELOG / index）与实际能力一致；需求文档 §4.3 注记已加且 FR 原文未改；decisions 追加 ADR-011/M6 证据且 ADR-007 状态定稿。
- [x] AC-4：dev gate 汇总达成：Trace 可打开且脱敏、Screencast 帧序列/索引有效且可播放、视觉回归 1px 改动可检出/审批更新、失败自动归档 screenshot+trace+video+HAR、双架构构建、`TestM6E2E*` 真实 Chromium 109 全 PASS、旧 9 工具与 M2–M5 回归、`scripts/check.py` 通过（CI build job 或本地）。
- [x] AC-5：CI 评审记录落盘 `docs/ci-reviews.md`（`CI-20261221-04`），workflow 仅按最小增量纳入 M6 E2E 并保留零 Skip 门禁；真实 CI run 全绿证据回填。
- [x] AC-6：Win7 相关结论标记 `deferred: release gate`（ADR-006），不声称 Win7 达标；20 轮 `-race` 与 1080p/60s 未执行/未测如实记录。

## 技术说明

- `cases_v133_test.go` 当前精确断言 85；新增 ST86/ST87 后调整为下限兼容，`cases_v134_test.go` 精确断言 87 与 ST86/ST87 名称/run 非空。
- CI 评审按 M4/M5 先例做最小增量（`-run` 正则追加 `|TestM6E2E`，`$required` 追加三个顶层用例名），不新增 job、不改 job name/触发器/权限/超时。
- 真实 CI 首跑如暴露测试缺陷，按票据修复并在实现记录保留首跑/修复/复跑证据。

## 验证方式

```powershell
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
go test ./... -count=1 -timeout 15m
python scripts/check.py
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码与文档改动：
  - 能力位复核：`chromium109` 声明 `CapabilitiesM2..M6`；`core_adapter_capabilities_test.go` 覆盖 WebView2/auto/chrome/edge/cdp_url 仍为 0；M6 接口/失败归档缺能力 fail closed 与旧引擎行为不变由 SPEC-065..069 单测覆盖。
  - selftest：新增 `internal/selftest/cases_v134.go`（`caseBrowserM6TraceAndVisual` ST86、`caseBrowserM6ScreencastAndFailureArchive` ST87）并注册到 `cases.go`；`cases_v133_test.go` 改为 ≥85 下限断言，新增 `cases_v134_test.go` 精确断言 87 与 ST86/ST87 名称/run 非空；`suite_test.go` 注释同步；无 Chromium 109/非 Windows/386 返回 `StatusSkip` 并打印原因。
  - 文档与前端：`README.md`/`GUIDE.md`（自检 87；§14.5 第 11 条 M6 API/安全/限制）、`docs/win7-validation.md`（默认 87 项 ST78–ST87）、`internal/webchat/diagnostics.go` 注释与 `internal/webchat/web/app.js`（“运行 87 项自检”）、`CHANGELOG.md`（M6 三条）、`docs/known-limitations.md`（M6 3 行边界）、`docs/browser-core-requirements.md` §4.3 M6 注记与保留策略口径、`docs/browser-core-m6-plan.md`（§0 决策/执行结果）、`docs/specs/SPEC-065..071`（状态/AC/实现记录）、`docs/specs/browser-core-index.md`（状态行/票据表/§2.8/§2.9/就绪表/§5/§6）、`docs/browser-core-decisions.md`（ADR-007 Accepted + ADR-011 + M6 实测补充证据）、`docs/ci-reviews.md`（`CI-20261221-04`）。
  - CI：`.github/workflows/ci.yml` 在 `d0664ef` 的最小增量——`e2e-browser` 的 `-run` 追加 `|TestM6E2E`，`$required` 追加 `TestM6E2ETraceAndViewer`/`TestM6E2EScreencastAndVideo`/`TestM6E2EVisualRegressionAndFailureArchive`；未改 job 名称/触发器/权限/超时与零 Skip 门禁。修改前（M5 基线 `da39af6`）workflow LF blob SHA256 `7700b2b5b0e61bc75c1737f62ff22c8951b31bceadaea4f01a16224399cd5cb1`，修改后 `b713da3b8ac969db508629ac953c24366df3c559fb53fa1f40eab5a8f3bc69b9`，git blob `1f4f4fb0dd56bffb05f232373d3db8679ab1629b`。
- GitHub Actions 真机迭代（Chromium 109.0.5414.0，revision 1070054，缓存恢复）：
  1. 首轮 run `50728137399`（run_number 443，head `d0664ef`）总体失败：`vet` 因 `page/trace.go:196` StartTrace 标题超时 `cancel` 路径告警失败；`test (windows-2022)` 的 `internal/browser/page` 4 个 M6 单测失败（3 个为 Windows CI 临时根规范路径与直接 `t.TempDir()` 预期不一致，1 个为 screencast ack 异步顺序断言）；`e2e (chromium109, windows)` 中 `TestM6E2ETraceAndViewer` PASS 2.87s、`TestM6E2EScreencastAndVideo` PASS 3.27s，`TestM6E2EVisualRegressionAndFailureArchive` FAIL 2.50s（`m6_e2e_test.go:338` 首次审批路径断言——相对 baseline 路径按主根落在 `DownloadsDir`，产品行为正确）；同轮 e2e job 的 staged Chromium selftest `PASS=86 FAIL=0 SKIP=1 TOTAL=87`（ST86/ST87 真机通过，唯一 skip 为 ST16）。修复提交 `13b66f1`（trace.go ctx cancel；M6 page 测试临时根统一 `normalizeExistingPathTree`；screencast ack 集合断言；E2E visual baseline/diff 改用白名单内绝对路径）。
  2. 第二轮 run `50729138433`（run_number 444，head `13b66f1`）**8/8 job success**（`meta`/`vet`/`build (amd64)`/`build (386)`/`test (windows-2022)`/`test (ubuntu-22.04)`/`selftest (windows)`/`e2e (chromium109, windows)`）。`e2e (chromium109, windows)`（04:35:23Z–04:39:48Z）日志：`Chromium 109.0.5414.0 @ ...\third_party\chromium109\runtime\1070054\x64\chrome.exe`、`E2E 通过：168 个用例，0 skip`；`TestM6E2ETraceAndViewer` PASS 2.84s、`TestM6E2EScreencastAndVideo` PASS 3.27s、`TestM6E2EVisualRegressionAndFailureArchive` PASS 4.87s；M2–M5 既有 E2E 与 `TestBrowser` 旧工具回归同时 PASS；staged Chromium selftest `ran=True exit=0 PASS=86 FAIL=0 SKIP=1 TOTAL=87`（唯一 skip 为未配置模型的 ST16，ST86/ST87 真机通过），`browser_smoke=pass version=109.0.5414.0 (file_version)`、`smoke_ok=True`；无 Chromium 的 `selftest (windows)` job 解析：ST86/ST87 `[跳过]`、`PASS=76 FAIL=0 SKIP=11 TOTAL=87`。
- 本地验证（Windows 开发机，修复提交后）：
  - `gofmt -l cmd internal` → 无输出；`go vet -unsafeptr=false ./...` → 无输出；`go build ./...`、`GOARCH=386 go build ./...` → 通过
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser ./cmd/browsersite ./internal/selftest -count=1` → 全部 ok（core 1.9s / page 18.9s / browser 4.3s / browsersite 1.7s / selftest 49s；无 Chromium 按门控 skip）
  - `go test ./... -count=1 -timeout 15m` → 仅 `internal/tools::TestSandboxLowIntegrityToken` 失败（本机 Git Bash/MSYS `whoami.exe` 在低完整性沙箱内 `NtCreateDirectoryObject ... 0xC0000022` 环境限制，非 M6 回归；CI `test (windows-2022)` 通过），其余全部包 ok；本地无 Python 解释器未直接运行 `python scripts/check.py`（CI build job 执行通过）。
- 未验证项：`TestM6E2E -race -count=20` 20 轮稳定性压测与 ADR-007 1080p/60s 在 M6 收尾时未执行/未测（CI 当时为单轮 `-count=1` 无 `-race`；CI Ubuntu `test (ubuntu-22.04)` 已跑 core/page `-race` 单测）；**后续补测（2026-12-21，CI-20261221-06 / run `50756251492`）**：`TestM6E2E -race -count=20` 20/20 通过（230,419 ms，0 skip/0 fail/无 race），1080p/60s 两档指标见 `docs/browser-core-perf.md` §5（默认上限 300 帧/约 5fps/zip 13.04MiB，最大上限 2000 帧/约 33.33fps/zip 86.92MiB，合成 fixture/非 Win7）；Win7 SP1 真机未验证（`deferred: release gate`，ADR-006/SPEC-019）；ADR-007 的 1080p/60s 帧率与磁盘占用未测。
