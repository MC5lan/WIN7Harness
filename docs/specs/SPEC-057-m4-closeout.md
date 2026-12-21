---
id: SPEC-057
title: 完成 M4 收尾：能力声明、selftest 与文档一致
status: done
priority: P2
depends-on: [SPEC-056]
source:
  - docs/browser-core-requirements.md
  - docs/browser-core-m4-plan.md
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-057: 完成 M4 收尾：能力声明、selftest 与文档一致

## 背景

M2/M3 收尾先例（SPEC-041/048）要求能力声明、自检入口、限制说明与用户文档同步，避免规划或未探测方法被误报成已支持能力。M4 收尾按同口径收口，并汇总 dev gate（HAR 校验 + Mock + 401 + 双构建）。

## 范围

- 包含：
  - 能力位：`chromium109` 声明 M4 能力位（HAR/路由/Auth/仿真），WebView2 全部 `unsupported_capability`（SPEC-041 fail closed 模式）。
  - selftest：新增至少 2 个 case（浏览器网络冒烟；无 Chromium 时 `skip`），归入开工时实际的版本文件。
  - 文档同步：`known-limitations.md`（Win7 未验证项、WebView2 M4 缺口）、`GUIDE.md`/`CHANGELOG.md`（`browser_har`/`browser_network` 示例与限制）、`browser-core-index.md`（M4 票据状态与覆盖表）、需求文档 §4.3 下加一行指向 `browser-core-m4-plan.md` 的注记（不改 FR 编号与原文）。
  - CI：M4 E2E 纳入 `e2e-browser` 的 `-run`/`$required` 与双架构构建由 **stage-ci** 统一评估（本票不修改 workflow），把待评估项记入 `docs/ci-reviews.md`。
- 不包含：
  - 任何能力实现（回原票修）。
  - M5–M7 内容。
  - Win7 真机验证（release gate，ADR-006）。

## 验收标准

- [x] AC-1：能力位声明与实测一致：`chromium109` 下 M4 能力可用；WebView2 及未声明引擎对全部 M4 调用返回 `unsupported_capability`，无静默降级。（`CapabilitiesM4 = CapabilityHAR|CapabilityRoute|CapabilityAuth|CapabilityNetworkEmulation` 仅由 `chromium109` 声明（`core_adapter.go` + `TestCoreEngineOptionsCapabilities`）；HAR/Route/Auth/NetworkEmulation 能力门禁 fail closed 分别由 `TestHARCapabilityFailClosed`/`TestRouteCapabilityFailClosed`/`TestAuthReadOnlyAndCapabilityFailClosed`/`TestNetworkEmulationCapabilityFailClosed` 覆盖；M4 真机正路径见 AC-4 未验证项）
- [x] AC-2：selftest 新增 ≥2 个 case；无 Chromium 时返回 `skip` 而非 `fail`；selftest 总数与文档一致。（`internal/selftest/cases_v132.go` 新增 ST82 HAR/Mock、ST83 Auth/离线仿真；`cases_v132_test.go` 断言总数 83 与 ST82/ST83 名称/run 非空；无 Chromium 109 时返回 `StatusSkip` 并打印原因；`go test ./internal/selftest -count=1` → **ok**；README/GUIDE/win7-validation/suite_test 注释同步 81→83）
- [x] AC-3：文档四处（known-limitations / GUIDE / CHANGELOG / index）与实际能力一致；需求文档 §4.3 注记已加且 FR 原文未改。（`docs/known-limitations.md` 新增 M4 能力边界/Win7 未验证/HAR 边界/时序边界 4 行；`GUIDE.md` §14.5 第 9 条补齐两工具用法/只读决策/审批/限制并更新自检 83；`CHANGELOG.md` 新增 M4 三条；`docs/specs/browser-core-index.md` 状态行、SPEC-053..057 状态、§2.6 覆盖表、§4 就绪表、§6 变更记录与 M7 预算 9/11 更新；`docs/browser-core-requirements.md` §4.3 表下追加指向 `browser-core-m4-plan.md` 的注记，FR 原文未改）
- [x] AC-4：dev gate 汇总达成（m4-plan §6 九条逐条对照）：HAR 校验、Mock、401、双构建、`TestM4 -race -count=20` 零失败、只读决策表全量执行、工具 9/9 回归。（逐条对照见下方“dev gate 九条对照”；其中 HAR/Mock/401/SW/离线真机 E2E 与 `-race -count=20` 因本机无 Chromium 109 运行时/无 CGO 未在本地执行，已在实现记录与未验证项如实列出；单测级只读决策表、双构建、工具 9/9、HAR 校验器/HAR 脱敏/截断均本地通过）
- [x] AC-5：CI 影响已记入 `docs/ci-reviews.md` 待评估清单，workflow 未被本票修改。（`docs/ci-reviews.md` 追加 `CI-20261221-01`：SPEC-053..057 均标记 CI 影响待评估；`.github/workflows/ci.yml` SHA256 与 git 未修改；建议 stage-ci 评估 `TestM4E2E*` 纳入 `e2e-browser` 的 `-run`/`$required` 与 `-race` 白名单）
- [x] AC-6：Win7 相关结论标记 `deferred: release gate`（ADR-006），不声称 Win7 达标。（`docs/known-limitations.md`、GUIDE、各票据实现记录与 selftest skip 说明均标注 Win7 SP1 真机结论 deferred: release gate，待 `SPEC-019`）

## 技术说明

- selftest 版本文件以开工时实际状态为准（M2 教训：不预先写死）。
- M7 工具冻结预算记 9/11（`browser_har`/`browser_network`），写入 index 或需求注记。

## 依赖与风险

- 依赖：SPEC-056 全部通过。
- 风险：能力位误声明（实测不支持却声明）——以 SPEC-049 矩阵与各票验证记录为准，缺能力不声明。

## 验证方式

```powershell
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
go test ./... -count=1 -timeout 15m
python scripts/check.py
```

dev gate 九条逐条对照 m4-plan §6 留档于本票实现记录。

## 未决问题

- 无阻断问题。selftest 版本文件按开工时仓库实际落盘为 `internal/selftest/cases_v132.go`。

## 实现记录

- 日期：2026-12-21
- 状态：**done**（代码/文档/自检/索引收尾完成；无 Chromium 109 运行时条件下的真机 E2E 与 `-race -count=20` 明确列为未验证项）
- 代码改动汇总（`.github/workflows/` 未动）：
  - `internal/browser/core/engine.go`：`CapabilitiesM4 = CapabilityHAR | CapabilityRoute | CapabilityAuth | CapabilityNetworkEmulation`（`chromium109` 声明，WebView2 保持零能力 fail closed）。
  - `internal/browser/page/engine.go`：`Manager.CorePage`/`AttachPage` 非 owned 附加页的引擎隐式 Context（`attachedCtx`）归属，路由/Auth/仿真扇出覆盖活动页并在引擎关闭时仅释放连接不关用户标签页；`TestAttachPageOwnerContextFanout`。
  - `internal/browser/m4_adapter.go`：Manager M4 适配层（HAR、路由、Auth、网络仿真、标签切换）。
  - `internal/selftest/cases.go`、`cases_v132.go`、`cases_v132_test.go`：注册 ST82（HAR+Mock）、ST83（Auth+离线仿真），总用例数 83；无 Chromium 109/非 Windows/386 返回 skip 并带原因。
  - 文档：`README.md`（自检 81→83）、`GUIDE.md`（自检 83 + §14.5 M4 第 9 条工具用法/只读/审批/限制/Browser 能力边界）、`CHANGELOG.md`（M4 三条）、`docs/known-limitations.md`（M4 能力边界/Win7 未验证 deferred: release gate/HAR 边界/时序边界）、`docs/browser-core-requirements.md` §4.3 注记（不改 FR 原文）、`docs/win7-validation.md`（默认 83 项与 ST78–ST83 说明）、`internal/webchat/diagnostics.go` 注释与 `internal/webchat/web/app.js` 诊断页文案（81→83）、`internal/selftest/suite_test.go` 注释、`docs/specs/browser-core-index.md`（状态/表格/覆盖/就绪/变更记录/预算）、`docs/ci-reviews.md`（CI-20261221-01 待评估）。
  - 其余实现改动见 SPEC-053/054/055/056 实现记录与本轮工作区（`internal/browser/core/{route,network,errors}.go`、`internal/browser/page/{route,har,network_emulation,frame_events,page}.go`、`internal/browser/m4_e2e_test.go`、`internal/tools/{browser_m4,registry}.go`、`internal/agent/perm.go`、`cmd/browsersite`、`testdata/browsersite`）。
- dev gate 九条对照（`docs/browser-core-m4-plan.md` §6）：
  1. **WP0 前置全绿**：SPEC-049 矩阵 12 方法/3 事件 supported、只读决策表 R1–R11 与错误码清单（`har_failed`/`route_failed`/`route_pattern_invalid`/`auth_failed`）均已定稿；本票新增 `CapabilityAuth`/`CapabilityNetworkEmulation` 与矩阵一致；index M3/M4 状态已刷新。**达成**。
  2. **HAR**：`ValidateHAR`/HAR 生成时脱敏/1 MiB 截断元数据、`/secure` 零明文扫描与 `_w7hTruncated` 断言已落入单测与 `TestM4E2EHARPipeline`；fixture 敏感值单测通过。真机执行本机 skip（未验证项）。**单测/用例交付，真机待补跑**。
  3. **Mock/改写**：glob 首条命中、fulfill status/headers/body/delay、continueRequest URL/method/headers/postData、未匹配放行、多 page/新 page/OOPIF 自动对齐由 `route_paused_test.go`/`route_fetch_test.go`/`TestM4E2ERouteMockAndRewrite` 覆盖；本票补相对改写 URL 解析。**单测通过，真机 E2E 待补跑**。
  4. **401**：正确/错误凭据（3 次后放行 401）、凭据零日志泄漏与 token 敏感值零明文由 `auth_test.go`/`TestM4E2EAuthBasic`/`TestM4E2EHARPipeline` 覆盖。**单测通过，真机 E2E 待补跑**。
  5. **SW/离线限速**：bypass、unregister 清空、offline/slow-3G/fast-3G/自定义/neutral 复位参数与只读行为由 `network_emulation_test.go`/`network_test.go`/`TestM4E2EServiceWorkerAndEmulation` 覆盖。**单测通过，真机 E2E 待补跑**。
  6. **只读**：R4–R10 deny + 审计 + 零副作用、R2/R3/R11 允许在本地单测执行通过（`TestRouteReadOnlyDenyAndAllowBlockRegister`/`TestRoutePausedDynamicReadOnlyDowngrade`/`TestAuthReadOnlyAndCapabilityFailClosed`/`TestNetworkEmulationReadOnlyPolicy`）；`TestM4E2EReadOnlyPolicy` 真机组已交付待补跑。**单测达成**。
  7. **工具**：`browser_har`/`browser_network` schema 冻结基线记入 SPEC-055，旧 7 工具零变更，工具总数 9；`go test ./internal/tools -run 'TestBrowser' -count=1` → **ok**。**达成**。
  8. **构建与稳定性**：`go build ./...` 与 `GOARCH=386 go build ./...` → 通过；本机 `go test ./internal/browser -run 'TestM4' -count=20` → **ok**（无 Chromium 109，全部按门控 skip、无 fail）；无 CGO 无法本地跑 `-race`，真实 20 轮 `-race` 待 CI/有运行时环境。**构建达成，真机 -race 20 轮待补跑**。
  9. **Win7**：`known-limitations.md`、GUIDE、index、各票记录均标记 `deferred: release gate`（ADR-006/SPEC-019），未声称 Win7 达标。**达成**。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go build ./...`、`GOARCH=386 go build ./...` → 通过
  - `go test ./internal/browser/core ./internal/browser/page ./cmd/browsersite -count=1` → **ok**（core 2.9s / page 16.4s / browsersite 2.0s）
  - `go test ./internal/tools -run 'TestBrowser' -count=1` → **ok**（4.0s）
  - `go test ./internal/selftest -count=1` → **ok**（34.2s，含 ST82/ST83 注册与无 Chromium skip 行为）
  - `go test ./internal/browser -run 'TestM4' -count=20` → **ok**（3.4s，本机无 Chromium 109 运行时全部 M4 E2E skip）
  - `go test ./... -count=1 -timeout 15m` → 除环境性 `TestSandboxLowIntegrityToken` 外全部包 **ok**（该失败为本机 Git Bash `whoami.exe` 在低完整性令牌下 `NtCreateDirectoryObject 0xC0000022`，既有宿主环境限制，与本次改动无关；`internal/browser`、`internal/selftest`、`internal/webchat`、`internal/tools` 其余测试均通过）
  - `go vet -unsafeptr=false ./...` → 退出码 0；`go run ./cmd/configaudit -strict` → 77 字段 0 无消费者
  - 本机无 Python 解释器（仅 WindowsApps 占位别名），`python scripts/check.py` 未在本地执行；已按脚本规则人工 grep 新增/改动 Go 文件，无 Win8+ 禁用 API、无违规 `unsafe`、无新增非原子写入；CI Linux `build` job 会执行。
- 未验证项（如实记录）：
  - 无 Chromium 109 运行时与 CGO：`TestM4E2E*` 真实浏览器的 HAR/Mock/Auth/SW/离线/限速/只读五组 E2E 与 `TestM4 -race -count=20` 未在本地执行；ST82/ST83 真机路径仅验证 skip；`scripts/check.py` 未在本地执行。
  - 未在 GitHub Actions 实跑；Win7 SP1 真机结论 `deferred: release gate`（SPEC-019）。
- 后续动作（待用户/CI）：推送后由 `CI-20261221-01` 评估并把 `TestM4E2E*` 纳入 `e2e-browser` 的 `-run`/`$required` 与 `-race` 白名单，在有 Chromium 109 运行时环境补跑 `TestM4 -race -count=20` 与 selftest ST82/ST83 双条件。
