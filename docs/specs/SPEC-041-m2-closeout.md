---
id: SPEC-041
title: 完成 M2 收尾：能力声明、CI 与文档一致性
status: done
priority: P2
depends-on: [SPEC-040]
source:
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-m2-plan.md#WP7-收尾0075d
  - docs/browser-core-m2-plan.md#2-3-implementation-path-的三处不一致M2-按本表执行
owner: unassigned
---

# SPEC-041: 完成 M2 收尾：能力声明、CI 与文档一致性

## 背景

M2 的四块能力在 Chromium 109 上成立，不等于在 WebView2 上也成立（ADR-008：x86 Win7 走 WebView2）。如果不显式声明能力缺口，调用方会以为"上下文隔离在 Win7 x86 上也能用"，然后在真机上拿到难以定位的失败。

同时，`docs/browser-core-implementation-path.md` 有三处把规划当成既成事实（`:55`、`:267`、`:268`），M2 收尾是修正它们的最佳时点。

## 范围

- 包含：
  - WebView2 侧对 Context / OOPIF / closed shadow 返回 `unsupported_capability`
  - CI：`e2e-browser` job 覆盖 M2 用例，skip 逻辑被断言
  - selftest 新增至少 2 个浏览器核心冒烟 case
  - 文档修正：implementation-path 三处 + `cmd/cdp_probe/matrix.go` 文案
  - ADR 追加实测证据、`known-limitations.md`、`GUIDE.md`、`CHANGELOG.md`
- 不包含：M3–M7 能力、SPEC-028 AC-2/AC-3 的重测

## 验收标准

- [x] AC-1：WebView2 环境下调用 Context 隔离 / OOPIF / closed shadow 返回 `unsupported_capability`，消息说明"该能力需要 chromium109"，不静默降级
- [x] AC-2：CI `e2e-browser` job 覆盖 SPEC-040 的 7 组用例；任一关键用例 skip 时 job 判红
- [x] AC-3：selftest 新增 ≥2 个 case；无 Chromium 时返回 `skip` 而非 `fail`，`selftest_run` 总数增加
- [x] AC-4：`docs/browser-core-implementation-path.md` 的 `:55`、`:267`、`:268` 按实测现状改写（`cdp/conn.go` 已建、`webview2/` 不属 M2、`page/manager.go`/`page/events.go` 的落点描述对齐）
- [x] AC-5：`cmd/cdp_probe/matrix.go` 的文案更新为"M2 已由 `internal/browser/cdp` 接管"，并重新生成两份矩阵文档；不得只改 md
- [x] AC-6：`docs/browser-core-decisions.md` 追加 ADR-004 的补充证据；`known-limitations.md` 记录 Win7 真机未验证项与 WebView2 能力缺口
- [x] AC-7：`go build ./...`、`GOARCH=386 go build ./...`、`python scripts/check.py` 通过
- [x] AC-8：SPEC-028 仍保持 `draft`，本票不得代为勾选其 AC

## 技术说明

- selftest 版本文件按发布计划命名（当前最新 `cases_v129.go`，新文件疑似 `cases_v130.go`，以实际版本号为准）。
- 能力声明落在 core 契约层（引擎选择处），不新建 `internal/browser/webview2` 包。
- 文档修正只改描述，不改里程碑划分与工期。

## 依赖与风险

- 依赖：SPEC-040 全部通过
- 风险：矩阵文档由生成器产出，手改会被覆盖——必须改生成器再重新生成
- 风险：selftest 在无 Chromium 的 Linux CI 上若写成 fail，会打断现有流水线——必须 skip

## 验证方式

```powershell
go test ./... -count=1 -timeout 15m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
python scripts/check.py
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html
```

## 未决问题

- [x] selftest 新文件的版本号——已确认使用 `internal/selftest/cases_v130.go`（当前最新 `cases_v129.go` 的下一版本）
- [x] CI 阻断（AC-2）：已由 `stage-ci` 通过 `docs/ci-reviews.md` 的 `CI-20261215-01` 解除（`e2e-browser` 已覆盖 `TestM2RegressionSuite` 及 7 个子测试 required；本地复核通过，未在 GitHub 实跑），已恢复本票复验并结票。

## 实现记录（2026-12-15）

- 状态：AC-1–AC-8 已完成并验证；CI 阻断由 `stage-ci` 的 `CI-20261215-01` 解除后完成复验并结票，关联提交/PR：无（未 commit）。
- 主要改动：
  - `internal/browser/core/engine.go`：在 core 契约层新增 `Capability` 位集、`CapabilityContextIsolation` / `CapabilityOOPIF` / `CapabilityClosedShadow` / `CapabilitiesM2` 与 `EngineOptions.Capabilities`；零值 fail closed。`internal/browser/core/errors.go` 新增 `NewUnsupportedChromium109`，消息说明“该能力需要 chromium109”。
  - `internal/browser/core_adapter.go`：`coreEngineOptions` 仅对规范化后的 `engine=chromium109` 声明 `CapabilitiesM2`；`CoreEngine` 复用键加入 `Name` 与 `Capabilities`，避免切换引擎后复用旧能力配置。WebView2、auto、chrome、edge、cdp_url 均不声明 M2 能力。
  - `internal/browser/page/engine.go`、`frame.go`、`handle.go`、`closed_shadow.go`：Context 隔离在 `createBrowserContext` 前、OOPIF 在确认 frame owner 存在且跨域后路由前、closed shadow 在显式 `closed=` 选择器入口做统一能力门禁；返回 `unsupported_capability` 并包含“该能力需要 chromium109”，不发送相关 CDP、不注册 Context、不回退主文档或宿主元素。普通选择器在非 Chromium109 上零命中时保持原有 Count/Wait/轮询语义，不误报能力缺失；Chromium109 上保留普通选择器零命中后的 closed 回退。
  - `internal/selftest/cases_v130.go` + `cases.go`：新增 ST78（Chromium 109 启动/版本/关闭）与 ST79（经 core 引擎在本地 httptest 页面定位并点击按钮）；Windows 非 amd64 或缺少 Chromium 109 时返回 `StatusSkip`；`cases_v130_test.go` 锁定 skip 判定。
  - `cmd/cdp_probe/matrix.go`：生成文案改为“M2 已由 `internal/browser/cdp` 接管（sessionId 路由）”；`matrix_test.go` 锁定该文案；重新生成 `docs/cdp-capability-matrix.json/.md` 与 `docs/cdp-capability-matrix-webview2.json/.md`（JSON 与 Markdown 均更新）。
  - 审查修复（#2–#6）：显式 `closed=` 在非 Chromium109 走统一能力门禁且普通选择器零命中不误报；缺失 iframe 不再误判 OOPIF；Scope 能力错误文案统一指出 chromium109；ST78 检查 `Close()` 错误；Manager 关闭/重建时停止旧 idle watcher。
  - 文档：`docs/browser-core-implementation-path.md` 修正 `:55`、`:214`、`:215`、`:267`、`:268`；`docs/browser-core-decisions.md` 只追加 ADR-004 补充证据；`docs/known-limitations.md` 追加 WebView2 M2 能力缺口与 Win7 真机未验证项；`GUIDE.md`、`CHANGELOG.md` 补充能力边界/限制与 79 项自检说明。
- 验收标准证据：
  - AC-1：`go test ./internal/browser/core -count=1`、`go test ./internal/browser -run TestCoreEngineOptionsCapabilities -count=1`、`go test ./internal/browser/page -run 'Test(ContextIsolation|FrameOOPIF|ClosedShadow).*' -count=1 -v` 均通过；真实 WebView2 宿主测试 `TestRealWebView2CapabilityBoundary` 通过（普通按钮 `Count=1`；普通缺失选择器 `Count=0`；隔离 Context、跨域 OOPIF、显式 `closed=#closed` 均返回 `unsupported_capability` 且消息包含“该能力需要 chromium109”）。真实测试使用本机 Evergreen WebView2 `Edg/158.0.4370.61`，未将其冒充 Fixed 109。
  - AC-2：已勾选。`stage-ci` 通过 `docs/ci-reviews.md` 的 `CI-20261215-01` 将 `.github/workflows/ci.yml` 的 `e2e-browser` `-run` 正则加入 `TestM2`，并在 `$required` 加入 `TestM2RegressionSuite` 及 7 个完整子测试事件名（`TestM2RegressionSuite/ContextIsolation`、`TestM2RegressionSuite/CrossOriginIframe`、`TestM2RegressionSuite/OpenShadow`、`TestM2RegressionSuite/ClosedShadow`、`TestM2RegressionSuite/HandleRetry`、`TestM2RegressionSuite/AutoAttachDisabled`、`TestM2RegressionSuite/Parallel`）；既有 `$skipped` 检查保留，任一测试 skip 判红。复验：`go test ./internal/browser -run 'TestM2' -count=1 -json -timeout 5m` 退出码 0（父套件 + 7 子测试全部 pass，skip=0）；修改后的 CI e2e 命令本地复跑退出码 0，required 34 项全部 pass、missing=0、测试 skip=0（详见 `docs/ci-reviews.md`；未在 GitHub 实跑）。
  - AC-3：`go test ./internal/selftest -run TestRunSuite -count=1 -v`：79 项，通过 78、失败 0、跳过 1（ST16）；ST78/ST79 均通过（18.70s）。仓库外空目录运行 `selftest_run.exe`（无 Chromium）：`PASS=76 FAIL=0 SKIP=3 TOTAL=79`，ST78/ST79 为 `[跳过]`，退出码 0。
  - AC-4：implementation-path 的 `:55` 改为规划位且说明 WebView2 宿主在 `host_windows.go`；`:267` 改为 SPEC-034 已在 `cdp/conn.go` 落地 browser 级 sessionId 路由；`:268` 对齐 `cdp/{conn,session,target}.go`、`page/{engine,frame,frame_events,handle,closed_shadow}.go`、`locator/{parse,closed_shadow,inject}`；`:214`/`:215` 同步改为实际 `page/engine.go`、`page/page.go`、`page/frame_events.go`。
  - AC-5：生成器与新文案单测 `go test ./cmd/cdp_probe -count=1` 通过；实际连接端点先确认 `reachable=true` 后生成两份矩阵：Chromium 109 `HeadlessChrome/109.0.5414.0`（31/32 probes），WebView2 `Edg/158.0.4370.61`（31/32 probes）；两份 `.md` 均包含“M2 已由 `internal/browser/cdp` 接管”，对应 `.json` 同步重写。
  - AC-6：ADR-004 追加 M2 实测证据（协议 flatten 前提、sessionId 路由、单测与 E2E、Win7 4GB 未验证边界）；known-limitations 记录 WebView2 M2 能力缺口与 Win7 真机未验证。
  - AC-7：`go build ./...` 退出码 0；`GOARCH=386 go build ./...` 退出码 0；`python scripts/check.py` 退出码 0（`forbidden 检查通过`；仅 42 处既有 review 非阻断提示）。另 `go vet -unsafeptr=false ./internal/browser/... ./internal/selftest ./cmd/cdp_probe` 通过，变更 Go 文件 `gofmt -l` 无输出，`git diff --check` 通过。
  - AC-8：`docs/specs/SPEC-028-fixture-suite-perf-baseline.md` 未修改，仍为 `status: draft`，AC-2/AC-3 保持未勾选。
- 其他验证：
  - `go test ./internal/browser/page -count=1`（在受控提权环境运行真实 Chromium 109）：通过（`ok win7harness/internal/browser/page 18.907s`）。
  - `go test ./internal/browser -run '^(TestM2RegressionSuite|TestCoreE2EClosedShadow)$' -count=1 -v -timeout 5m`：通过（`ok win7harness/internal/browser 12.342s`；M2 7/7，套件 8.01s；ClosedShadow 2/2，3.79s）。
  - `TestRealWebView2CapabilityBoundary`（真实 WebView2 宿主 + `WIN7H_WEBVIEW2_RUNTIME`）：通过（1.80s）。
  - 恢复复验（2026-12-15）：`go test ./internal/browser -run 'TestM2' -count=1 -json -timeout 5m` 退出码 0（8 个 pass 事件、skip=0）；`go test ./internal/selftest -run '^TestRunSuite$' -count=1 -v -timeout 5m` 79 项通过 78、失败 0、跳过 1（ST78/ST79 通过，17.76s）；`go build ./...`、`GOARCH=386 go build ./...`、`python scripts/check.py`、`gofmt -l`、`git diff --check` 通过。
  - `go test ./... -count=1 -timeout 15m`：本票相关包（`internal/browser/...`、`internal/selftest`、`internal/tools`、`cmd/cdp_probe` 等）均通过；完整命令两次运行均因无关包 `internal/webchat` 的 `TestProbeEndpointWithMockServer` 偶发 `EOF` 失败（首次还伴随 `internal/llm` 空响应文案偶发失败，单项与复跑均通过）。在未含本票改动的干净 HEAD 副本中重复相关 webchat 用例 10 轮也复现同一 EOF，判定为既有测试顺序/连接复用偶发问题；未越界修改。**因此不声称 `go test ./...` 全绿。**
- CI 影响：阻断（待 stage-ci 处理）
  - 变更事实：新增 `internal/selftest/cases_v130.go`（ST78/ST79）并增加浏览器能力门禁测试；未修改 `.github/workflows/`。
  - 命令与出处：`go test ./internal/browser -run '^TestM2RegressionSuite$' -count=1 -v -timeout 5m`（SPEC-040/SPEC-041 验证方式）；`go test ./internal/selftest -run TestRunSuite -count=1 -v`（AC-3）；`go run ./cmd/cdp_probe ... -out docs -probe=all ...`（AC-5）。
  - 本地结果：M2 7/7 PASS、selftest 79 项通过、矩阵生成 reachable=true；上述完整 `go test ./...` 的失败均为无关既有 flake，已单独复验通过并在“其他验证”中披露。
  - 影响范围与待处理：`.github/workflows/ci.yml` 的 `e2e-browser` 需在 `:236` `-run` 正则加入 `TestM2`，并在 `$required`（`:248-262`）逐项加入 `TestM2RegressionSuite` 及 7 个子测试 `ContextIsolation` / `CrossOriginIframe` / `OpenShadow` / `ClosedShadow` / `HandleRetry` / `AutoAttachDisabled` / `Parallel`；现有 `:240-245` 已对任意 skip 判红。`stage-ci` 更新并复核后，按规则在 `docs/ci-reviews.md` 写入对应记录及 `解除结论：已解除` 与证据，再恢复本票复验、勾选 AC-2 并结票。
- CI 阻断已解除，见 `docs/ci-reviews.md` 的 `CI-20261215-01`：`e2e-browser` 已覆盖 `TestM2RegressionSuite` 及 7 个完整子测试 required，本地复跑退出码 0、required 34 项全通过、测试 skip=0（未在 GitHub 实跑）。
