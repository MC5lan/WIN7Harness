---
id: SPEC-064
title: 完成 M5 收尾：能力声明、selftest 与文档一致
status: done
priority: P2
depends-on: [SPEC-063]
source:
  - docs/browser-core-m5-plan.md
  - docs/browser-core-requirements.md
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-064: 完成 M5 收尾：能力声明、selftest 与文档一致

## 背景

M2/M3/M4 收尾要求能力声明、自检入口、限制说明与用户文档同步，避免未实现能力被误报为支持。M5 按同口径收口，并汇总 dev gate（storageState 复用 + 仿真 + 权限 + 双构建）。

## 范围

- 包含：
  - 能力位：`chromium109` 声明 `CapabilitiesM5`（Storage/Emulation），WebView2 零能力 fail closed 复核。
  - selftest：新增 ST84（浏览器核心 M5 存储态复用冒烟）与 ST85（浏览器核心 M5 设备仿真/权限冒烟），归入新 `internal/selftest/cases_v133.go`；无 Chromium 109 时 `StatusSkip` 并打印原因；总数 83→85；同步 `cases_v132_test.go` 兼容性、新的 `cases_v133_test.go` 精确断言 85、suite_test 注释及 webchat/README/GUIDE/win7-validation 数字。
  - 文档同步：`docs/browser-core-m5-plan.md` 口径已落盘；`SPEC-058..064` 状态/AC/实现记录；`browser-core-index.md` 状态行/票据表/覆盖表/就绪表/变更记录；`docs/browser-core-requirements.md` §4.3 追加 M5 计划注记（不改 FR 原文）；`docs/browser-core-decisions.md` 追加 ADR-010 与 M5 实测补充证据；`known-limitations.md`（Win7 未验证、WebView2 M5 缺口、DPAPI/格式/仿真限制）；`GUIDE.md`/`CHANGELOG.md`（M5 API 示例与限制、自检 85）；`docs/win7-validation.md` 自检数。
  - CI：将 `TestM5E2E*` 纳入 `e2e-browser` 的 `-run`/`$required` 零 Skip 门禁，在 `docs/ci-reviews.md` 记录 CI 评审（`CI-20261221-03`），在真实 Chromium 109.0.5414.0 上补跑通过并回填证据；记录 workflow 哈希与提交。
- 不包含：
  - 任何新能力实现（回原票修）。
  - M6/M7 内容。
  - Win7 真机验证（release gate，ADR-006）；20 轮 `-race` 稳定性压测不冒充已执行。

## 验收标准

- [x] AC-1：能力位声明与实测一致：`chromium109` 下 M5 能力可用；WebView2/未声明引擎对全部 M5 接口与 `ContextOptions` 新字段返回 `unsupported_capability`，无静默降级。（`internal/browser/core_adapter_capabilities_test.go` 断言 `chromium109` 声明 `CapabilitiesM5`；`page/emulation_test.go::TestEmulationValidationCapabilityAndClosed`、`storage_cookies_test.go`/`storage_state_test.go`/`permissions_test.go` 覆盖缺能力零调用 fail closed；`TestM5ContextOptionCapabilityGate` 覆盖 `ContextOptions` 新字段门禁）
- [x] AC-2：selftest 新增 2 个 case（ST84/ST85），无 Chromium 时 skip 而非 fail；总数 85 与文档/前端文案一致；在 staged Chromium 109 环境下自检通过（CI 日志回填）。（`cases_v133_test.go` 精确断言 85；CI `selftest (windows)` 无 Chromium：`PASS=76 FAIL=0 SKIP=9 TOTAL=85`，ST84/ST85 `[跳过]`；CI run `50719940810` 的 e2e job Win7 脚本步骤 staged Chromium 109：`selftest: ran=True exit=0 PASS=84 FAIL=0 SKIP=1 TOTAL=85`（唯一 skip 为未配置模型的 ST16，ST84/ST85 真机通过）且 `browser_smoke=pass version=109.0.5414.0`（PNG 1280x800，29087 字节））
- [x] AC-3：文档四处（known-limitations / GUIDE / CHANGELOG / index）与实际能力一致；需求文档 §4.3 注记已加且 FR 原文未改；decisions 追加 M5 证据。（`docs/known-limitations.md` 追加 M5 4 行边界；`GUIDE.md` 自检 85 与 §14.5 第 10 条 M5 API/安全/限制（含 Locale 推导与运行时语义）；`CHANGELOG.md` 追加 M5 三条；`docs/specs/browser-core-index.md` 状态/票据表/覆盖表/就绪表/变更记录；`docs/browser-core-requirements.md` §4.3 仅追加注记；`docs/browser-core-decisions.md` ADR-010 + M5 实测补充证据）
- [x] AC-4：dev gate 汇总达成：Cookie/StorageState 跨 Context 复用、仿真截图/时区/地理位置/权限、双架构构建、`TestM5E2E*` 真实 Chromium 109 全 PASS、`TestBrowser` 旧工具回归、`scripts/check.py` 通过（CI build job 或本地）。（CI run `50719940810` 8/8 job success：Chromium 109.0.5414.0（revision 1070054）下 `E2E 通过：162 个用例，0 skip`，`TestM5E2EStorageStateReuse` PASS 3.10s、`TestM5E2EDeviceAndLocaleEmulation` PASS 2.86s、`TestM5E2EDevicePresetsAndIsolation` PASS 2.93s，M4 五组 E2E 与 `TestBrowser` 旧工具回归同时 PASS；`build (amd64)`/`build (386)`（含 `scripts/check.py`）success；`test (windows-2022)`/`test (ubuntu-22.04)`（含 core/page `-race` 档）success；本地 `go build ./...`/`GOARCH=386 go build ./...` 通过）
- [x] AC-5：CI 评审记录落盘 `docs/ci-reviews.md`，workflow 仅按最小增量纳入 M5 E2E 并保留零 Skip 门禁；真实 CI run 全绿证据回填。（`docs/ci-reviews.md` `CI-20261221-03`；`.github/workflows/ci.yml` 在 `0ea7cc7` 仅追加 `|TestM5E2E` 与 3 个 `$required` 用例名，未改 job/触发器/权限/超时；workflow LF blob SHA256 `7700b2b5b0e61bc75c1737f62ff22c8951b31bceadaea4f01a16224399cd5cb1`，git blob `c5b29ea70f7d97bf7a4915012afaf6fd3c22de09`；最终 run `50719940810` / run_number 441 全绿）
- [x] AC-6：Win7 相关结论标记 `deferred: release gate`（ADR-006），不声称 Win7 达标；20 轮 `-race` 未执行如实记录。（known-limitations、ADR-010、SPEC-063/064 均标注 deferred；`TestM5E2E -race -count=20` 未执行）

## 技术说明

- `cases_v132_test.go` 当前精确断言 83；新增 ST84/ST85 后调整为 `< 83` 或 83 兼容，新增 `cases_v133_test.go` 精确断言 85。
- CI 评审按 M4 CI-20261221-02 先例做最小增量（`-run` 正则追加 `|TestM5E2E`，`$required` 追加三个顶层用例名），不新增 job、不改 job name/触发器/权限/超时。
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
  - 能力位：`internal/browser/core_adapter.go` 中 `chromium109` 声明 `CapabilitiesM2|CapabilitiesM3|CapabilitiesM4|CapabilitiesM5`；`core_adapter_capabilities_test.go` 更新期望；WebView2 保持零 M5 能力。
  - selftest：`internal/selftest/cases_v133.go` 新增 `caseBrowserM5StorageReuse`（ST84）与 `caseBrowserM5EmulationPermissions`（ST85），`cases.go` 注册 ST84/ST85；`cases_v132_test.go` 调整为下限断言，新增 `cases_v133_test.go` 精确断言 85 与 ST84/ST85 名称/运行函数；`suite_test.go` 注释同步。
  - 文档与前端：`README.md`、`GUIDE.md`（§13.4 自检 83→85、§14.5 第 10 条 M5 API/安全/限制/Locale 语义）、`docs/win7-validation.md`（默认 85 项 ST78–ST85）、`internal/webchat/diagnostics.go`（85-case 注释）、`internal/webchat/web/app.js`（诊断页“运行 85 项自检”）、`CHANGELOG.md`（M5 三条）、`docs/known-limitations.md`（M5 4 行边界）、`docs/browser-core-requirements.md` §4.3 M5 注记、`docs/browser-core-m5-plan.md`（§0 决策 ④⑤ 更新、风险表首跑结论、回填执行结果）、`docs/specs/SPEC-058..064`（状态/AC/实现记录）、`docs/specs/browser-core-index.md`（状态行/票据表/§2.7/§4/§5/§6）、`docs/browser-core-decisions.md`（ADR-010 + M5 实测补充证据）、`docs/ci-reviews.md`（`CI-20261221-03`）。
  - CI：`.github/workflows/ci.yml` 在 `0ea7cc7` 的最小增量——`e2e-browser` 的 `-run` 追加 `|TestM5E2E`，`$required` 追加 `TestM5E2EStorageStateReuse`/`TestM5E2EDeviceAndLocaleEmulation`/`TestM5E2EDevicePresetsAndIsolation`；未修改 job 名称/触发器/权限/超时与零 Skip 门禁。修改前 workflow LF blob SHA256 `8cfcf5b8e4e0a3159586ce69a13981cf074417f59e0cc482e75317c31e2cdde7`（M4 基线），修改后 `7700b2b5b0e61bc75c1737f62ff22c8951b31bceadaea4f01a16224399cd5cb1`，git blob `c5b29ea70f7d97bf7a4915012afaf6fd3c22de09`。
- GitHub Actions 真机迭代（Chromium 109.0.5414.0，revision 1070054，缓存恢复）：
  1. 首轮 run `50715689260`（head `0ea7cc7`）失败：`TestM5E2EStorageStateReuse`/ST84 因 `DOMStorage.clear` 在 about:blank 页面会话报 `Security origin cannot access local storage`；`TestM5E2EDeviceAndLocaleEmulation`/`TestM5E2EDevicePresetsAndIsolation` 因 `emulation.html` 长行在移动仿真下触发 shrink-to-fit 导致 `innerWidth/innerHeight` 放大 4 倍；ST85 因 `time.LoadLocation("Asia/Shanghai")` 在 CI 独立二进制缺 zoneinfo 失败。修复提交 `a809620`（localStorage 改为 `Page.addScriptToEvaluateOnNewDocument` 初始化脚本 + 匹配页直接 JS 写入；`emulation.html` CSS 宽度/换行约束；`core/emulation.go` 内嵌 `time/tzdata`）。
  2. 第二轮 run `50717795687`（head `a809620`）e2e job 仍失败：`TestM5E2EStorageStateReuse` PASS 3.25s、`TestM5E2EDevicePresetsAndIsolation` PASS 3.11s，`TestM5E2EDeviceAndLocaleEmulation` FAIL 2.54s（运行时 `SetLocale` 后已加载文档 `navigator.language` 缓存 `zh-CN`）；staged selftest `PASS=83 FAIL=1 SKIP=1 TOTAL=85`，ST85 因 `navigator.language="en-US"` 期望 `zh-CN` 失败。根因：Chromium 109 的 `Emulation.setLocaleOverride` 只改 ICU 默认 locale，`navigator.language` 由 `Accept-Language` 覆盖在文档创建时读取并缓存。修复提交 `37f5941`：`AcceptLanguage` 为空时由 `Locale` 推导 `acceptLanguage`（显式 `AcceptLanguage` 优先），运行时 `SetLocale` 同步下发 `setUserAgentOverride` + `setLocaleOverride` 并在清空时复位覆盖；E2E 按真实语义校验（`Intl.DateTimeFormat().resolvedOptions().locale` 即时 `en-US`，重载后 `navigator.language`/UA/viewport/timezone 继承，`/m5/echo` 请求头即时更新），新增 `TestEmulationLocaleDerivesAcceptLanguage` 单测。
  3. 第三轮 run `50719940810`（run_number 441，head `37f5941`）**8/8 job success**（`meta`/`vet`/`build (amd64)`/`build (386)`/`test (windows-2022)`/`test (ubuntu-22.04)`/`selftest (windows)`/`e2e (chromium109, windows)`）。e2e job（03:16:04Z–03:20:13Z）日志：`Chromium 109.0.5414.0 @ ...\third_party\chromium109\runtime\1070054\x64\chrome.exe`、`E2E 通过：162 个用例，0 skip`；`TestM5E2EStorageStateReuse` PASS 3.10s、`TestM5E2EDeviceAndLocaleEmulation` PASS 2.86s、`TestM5E2EDevicePresetsAndIsolation` PASS 2.93s；M4 五组 E2E 同时 PASS（HAR 3.09s、Route 3.10s、Auth 5.23s、SW 5.81s、只读 2.71s）；e2e job 的 Win7 脚本步骤 staged Chromium selftest `PASS=84 FAIL=0 SKIP=1 TOTAL=85`、`browser_smoke=pass version=109.0.5414.0 (file_version)`、`smoke_ok=True`（PNG 1280x800，29087 字节）；无 Chromium 的 `selftest (windows)` job：ST84/ST85 `[跳过]`、`PASS=76 FAIL=0 SKIP=9 TOTAL=85`。
- 本地验证（Windows 开发机，Chromium 109 真机回归后）：
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser ./internal/selftest -count=1` → 全部通过（core 3.96s / page 22.26s / browser 3.96s / selftest 92.68s，无 Chromium 按门控 skip）
  - `go test ./cmd/browsersite -count=1` → ok（1.87s）；`go test ./internal/tools -run '^TestBrowser' -count=1` → ok（5.98s）；`go vet -unsafeptr=false ./internal/browser/... ./internal/selftest ./internal/tools ./cmd/browsersite` → 无输出
  - `go build ./...`、`GOARCH=386 go build ./...` → 通过；`gofmt -l cmd internal` → 无输出
  - `go test ./... -count=1 -timeout 15m` → 仅 `internal/tools::TestSandboxLowIntegrityToken` 失败（本机 Git Bash/MSYS `whoami.exe` 在低完整性沙箱内 `NtCreateDirectoryObject ... 0xC0000022` 的环境限制，与 M5 改动无关），其余全部包 ok；CI `test (windows-2022)` 该用例通过。
- 未验证项：`go test ./internal/browser -run '^TestM5' -race -count=20` 20 轮稳定性压测未执行（CI 为单轮 `-count=1` 无 `-race`；CI Ubuntu `test (ubuntu-22.04)` 已跑 core/page `-race` 单测）；Win7 SP1 真机未验证（`deferred: release gate`，ADR-006/SPEC-019，不宣称 Win7 或 4GB 内存达标）；本地无 Python 解释器未直接执行 `python scripts/check.py`（由 CI `build (amd64)`/`build (386)` job 执行通过）。
