---
id: SPEC-048
title: 完成 M3 收尾：能力矩阵、selftest 与文档一致性
status: done
priority: P2
depends-on: [SPEC-047]
source:
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-048: 完成 M3 收尾：能力矩阵、selftest 与文档一致性

## 背景

M3 功能与端到端回归通过后，还需要把实测能力、自检入口、限制说明与用户文档同步。能力矩阵、发布说明和票据状态若停留在 M2，会把规划或未探测方法误报成已支持能力。

## 范围

- 包含：
  - 更新 `cmd/cdp_probe` 的 M3 探测项并重新生成 `docs/cdp-capability-matrix.json/.md`，覆盖上传、下载、PDF、截图所需方法与实际证据。
  - 在 `internal/selftest` 新增至少 2 个浏览器核心 M3 冒烟 case，归入届时 release 计划对应版本的 `cases_v1xx.go`。
  - 更新 `GUIDE.md` 的浏览器章节与 `CHANGELOG.md`，写明 M3 用法、配置、白名单、限制和产物保留口径。
  - 在 `docs/browser-core-decisions.md` 追加 M3 实测结论；在 `docs/known-limitations.md` 记录未支持引擎/未验证项。
  - 更新 `docs/specs/browser-core-index.md`、各 M3 票据勾选项与实现记录；`SPEC-039` 仅标注其 M3 数据源依赖已解除，不替它改完成状态。
  - 完成双架构构建、全量测试与静态检查，并记录实际命令和结果。
- 不包含：
  - 新增业务能力、扩大 M3 范围或改写旧 ADR 原文。
  - 声称 Win7 真机通过；release gate 仍由用户侧按 `SPEC-019` 执行并归档。
  - M4–M7 的 HAR、trace、Runner、Agent 工具或交互式确认。
  - 手动伪造矩阵输出或把“协议声明”写成“实测支持”。

## 验收标准

- [x] AC-1：`cmd/cdp_probe` 能探测并输出 M3 关键 CDP 方法/事件相关能力；两份矩阵由生成器重新产出，旧证据不被覆盖，新增结论明确区分 supported/declared/不支持及实测条件。
- [x] AC-2：selftest 新增至少 2 个 `ST..` 浏览器核心 M3 case；有 Chromium 109 时执行通过，无运行时返回 `skip` 并打印原因，不使 `selftest_run` 总数减少或 panic。
- [x] AC-3：`GUIDE.md` 给出上传、下载等待、PDF、截图的可用示例与限制；`CHANGELOG.md` 汇总 M3 变更；文档中的路径默认值、配置项与代码行为一致。
- [x] AC-4：`docs/browser-core-decisions.md` 追加 ADR 补充证据，至少记录 Chromium 109 实测结果与选择依据；`known-limitations.md` 明确 M3 新能力的能力声明边界及 Win7 未验证状态。
- [x] AC-5：M3 票据状态、验收证据与索引覆盖表一致；`SPEC-039` 仍由原票据负责，只解除其 M3 downloads 数据源依赖说明，不越权标 done。
- [x] AC-6：`go build ./...`、`GOARCH=386 go build ./...`、`go test ./... -count=1 -timeout 15m`、`python scripts/check.py` 与 M3 关键 E2E 通过；结果以本次实际执行输出为准。
- [x] AC-7：收尾报告明确区分开发机已验证项、无 Chromium 的 skip、未在 GitHub 实跑项与 Win7 真机待验证项，不把发布门禁写成已通过。

## 技术说明

- 当前最新 selftest 版本文件以开工时实际状态为准（M2 收尾已新增到 `cases_v130.go`，下一文件按 release 计划命名，不预先写死）。
- 矩阵只改生成器和重新生成，不手改生成文档；如新增关键方法只能在特定引擎实测，保留引擎与运行条件字段。
- `GUIDE.md` 只描述已交付 API/配置，不宣传 M7 工具；配置说明沿用 `DownloadsDir()` 默认根、追加白名单、上传限制 `0`/空值语义和用户产物不自动清理规则。
- Win7 release gate 与无 Chromium CI 的 skip 规则保持一致，不伪造截图、日志或真机结论。

## 依赖与风险

- 依赖：`SPEC-047` 的 M3 端到端回归通过，且 `SPEC-043..046` 已完成。
- 风险：能力矩阵可能把协议声明误写为实测；必须查看生成器探测结果和运行日志。
- 风险：selftest case 若依赖网络、固定端口或大文件会拖慢或污染环境，应复用本地 fixture、临时目录和唯一端口并在结束时清理。
- 风险：文档与实现漂移，收尾时以代码、配置校验和命令输出重新核对。

## 验证方式

```powershell
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
go test ./... -count=1 -timeout 15m
go test ./internal/browser -run 'TestM3E2E|TestM2' -count=1 -v
python scripts/check.py
```

selftest 另在有/无 Chromium 两种条件下各执行一次，抽查总数增加、通过/skip 原因和退出码；Win7 真机验证不改写为本地通过。

## 未决问题

- 无阻断问题。Win7 SP1 x86/x64 真机执行与报告归档按发布计划由用户侧触发，不属于本票完成条件。

## 实现记录

- 状态：done（2026-12-17）
- 实现摘要：
  - `cmd/cdp_probe/protocol.go`、`matrix.go`、`probes.go`：扩展 `/json/protocol` 事件解析与矩阵 `events` 字段；关键能力表新增 M3 上传（`Page.setInterceptFileChooserDialog`、`DOM.setFileInputFiles`、`Page.fileChooserOpened`）、下载（`Browser.setDownloadBehavior`、`Page.setDownloadBehavior`、`Browser.downloadWillBegin`、`Browser.downloadProgress`）、PDF（`Page.printToPDF`）与截图（`Page.getLayoutMetrics`、`Page.captureScreenshot`）条目。新增真实探测：上传拦截开关与临时文件写入；下载 `allowAndName`/`allow` + 临时目录 + `eventsEnabled` 后恢复默认；截图读取布局指标、当前视口 PNG 与 16×16 clip + `captureBeyondViewport=true`。事件按协议声明标记 `declared`，证据写明“事件，未触发”，不冒充实测支持。
  - `cmd/cdp_probe/matrix_test.go`：新增 `TestM3ProtocolEventsAndKeyCapabilities` 锁定协议事件解析、M3 关键能力表与事件声明文案。
  - `docs/cdp-capability-matrix.json`、`docs/cdp-capability-matrix.md`：由修改后的生成器在真实 Chromium 109.0.5414.0 + browsersite 环境实际运行重生成（未手改）；保留既有 M2/基线探测结论并刷新证据，M3 关键方法 `supported`、事件 `declared` 明确区分。
  - `internal/selftest/cases_v131.go`、`cases_v131_test.go`、`cases.go`、`suite_test.go`：新增 ST80（真实 Chromium 109 全页 PNG 截图落盘 + 单页 PDF + 产物记录校验）与 ST81（真实文件上传回读 + 受控 128KiB 流式下载/SHA256），总自检用例由 79 增至 81；有 Chromium 时执行，无运行时/非 Windows/386 返回 `StatusSkip` 并保留原因；注册单测锁定总数与名称。
  - `GUIDE.md`、`CHANGELOG.md`：补充 M3 上传/下载/PDF/截图 Go core API 示例、默认 `DownloadsDir()` 白名单根、`browser.allowed_local_paths` 追加、`browser.mode=interactive`、上传 `MaxFileSize=0`/空类型/扩展名语义、`browser.artifacts_dir`/`browser.artifacts_retention_days`（默认 3 天，0 等价 3，负数不清理）与用户产物不自动清理规则、能力边界与示例限制；CHANGELOG 汇总 M3 能力与回归。
  - `docs/browser-core-decisions.md`：不改写旧 ADR，追加“M3 实测补充证据（2026-12-17，Chromium 109）”，记录 cdp_probe 实测、E2E、选择依据（下载双路径、PDF ReturnAsStream、截图 CSS 尺寸/ceil/captureBeyondViewport 与 DPR 语义、能力位 fail closed、产物保留口径）及未覆盖项。
  - `docs/known-limitations.md`：新增 M3 引擎能力声明边界、Win7 真机未验证、截图/PDF 环境边界（小数 DPR/滚动条/固定定位、无视觉回归/录屏/系统窗口截图）。
  - `docs/specs/browser-core-index.md`、`docs/specs/index.md`、`docs/specs/SPEC-039-legacy-tools-migration.md`：全部 M3 票据 marked done，索引覆盖表/就绪条件/历史记录一致；`SPEC-039` 仅追加 M3 下载数据源依赖已解除说明，仍保持 `status: blocked`、未勾选未完成项。
- 验收标准逐条证据：
  - AC-1：真实运行 `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html`（Chrome 109 带 `--site-per-process`，browsersite 18080/18081）退出码 0，实际输出 `probes=35/36`、`domains=46`、`methods=541`、`supported=25`、`declared_only=0`、`unsupported=0`、`not_probed=0`；唯一失败为既有预期项 `Target.setAutoAttach(flatten=false)@browser`（109 只支持 flatten=true）。M3 方法均 `supported`（`Page.setInterceptFileChooserDialog`、`DOM.setFileInputFiles` files.length=1、`Browser.setDownloadBehavior` allowAndName+eventsEnabled、`Page.setDownloadBehavior` allow、`Page.printToPDF` 默认与 ReturnAsStream、`Page.getLayoutMetrics`、`Page.captureScreenshot` viewport PNG+clip）；`Page.fileChooserOpened`、`Browser.downloadWillBegin`、`Browser.downloadProgress` 在 JSON `events` 与关键表为 `declared`（注明未触发）。`TestM3ProtocolEventsAndKeyCapabilities` 锁定事件/关键表；旧 M2/基线结论保留并由同次生成器刷新。
  - AC-2：`go run ./cmd/selftest_run -out <tmp> <tmp>`（有 Chromium 109）退出码 0，`PASS=80 FAIL=0 SKIP=1 TOTAL=81`，ST80 pass（1547ms）、ST81 pass（1780ms）；SKIP=1 为既有模型连通性 ST16。无 Chromium 条件下从无仓库布局临时目录运行构建出的 `selftest_run.exe` 退出码 0，`PASS=76 FAIL=0 SKIP=5 TOTAL=81`，ST78–ST81 均 `StatusSkip` 并打印 `Chromium 109 运行时不可用…` 原因，无 panic、总数未减少。
  - AC-3：`GUIDE.md` 14.5 新增 M3 Go API 示例（上传、下载订阅/等待/相关记录、PrintToPDF、Screenshot + SaveUserArtifact）与配置/路径/限制/产物保留口径；`CHANGELOG.md` 浏览器核心新增 M3 汇总；示例行为经 `internal/browser/page` 单测与真实 E2E 验证，配置项与 `internal/core/config_types.go`/`config_defaults.go`、`internal/browser/manager.go#DownloadsDir` 一致。
  - AC-4：`docs/browser-core-decisions.md` 追加 M3 实测补充证据（不覆盖旧 ADR）；`docs/known-limitations.md` 增加 M3 能力声明边界、Win7 未验证与截图/PDF 边界三行。
  - AC-5：`SPEC-043`（AC 7/7）、`SPEC-044`（8/8）、`SPEC-045`（7/7）、`SPEC-046`（7/7）、`SPEC-047`（8/8）、`SPEC-048`（7/7）均 `done`；索引 042…048 全部 done 且 M3 功能/非功能覆盖表同步；`SPEC-039` 仍 `blocked` 仅标注 M3 downloads 数据源依赖已解除，不越权标 done。
  - AC-6：`go build ./...` 与 `$env:GOARCH="386"; go build ./...` 退出码 0；`go test ./... -count=1 -timeout 15m`（非沙箱宿主环境、`WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`、`W7H_REQUIRE_BROWSER=1`）退出码 0；`python scripts/check.py` 退出码 0（forbidden 检查通过，44 处既有非阻断 review 提示）；`go test ./internal/browser -run 'TestM3E2E|TestM2' -count=1 -v` 退出码 0（M2RegressionSuite、M3 Upload/Download/DownloadReadOnly/PDF/Screenshot/Regression 顶层全部 PASS；PDF 的本地 symlink 子用例因账户权限按既有约定 skip，junction 通过）。
  - AC-7：下方验证记录与阶段汇报明确区分开发机已验证项、无 Chromium 的 skip、未在 GitHub 实跑项与 Win7 真机待验证项；未把发布门禁写成已通过。
- 验证记录（2026-12-17，Windows amd64 开发机，Go 1.20.14，GOCACHE 指向 `.gocache`；真实浏览器/探测/selftest 在非沙箱宿主环境按需设置 `WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`）：
  - `go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html`：退出码 0；`engine=chromium109 version=HeadlessChrome/109.0.5414.0 reachable=true probes=35/36`；`docs/cdp-capability-matrix.json/.md` 已重生成。
  - `go test ./cmd/cdp_probe -count=1`：退出码 0（含新增事件/关键能力测试）。
  - 有 Chromium 的 `go run ./cmd/selftest_run -out <tmp> <tmp>`：退出码 0，`PASS=80 FAIL=0 SKIP=1 TOTAL=81`（ST80/ST81 通过；ST16 因未配置模型连通性 skip）。
  - 无 Chromium 的 `selftest_run.exe`（临时目录无 go.mod/无运行时）：退出码 0，`PASS=76 FAIL=0 SKIP=5 TOTAL=81`；ST78–ST81 skip 并打印原因。
  - `go test ./internal/browser -run 'TestM3E2E|TestM2' -count=1 -v`：退出码 0；6 个 M3 E2E/回归顶层用例与 M2RegressionSuite 全部 PASS。
  - `go test ./... -count=1 -timeout 15m`：退出码 0（所有包 ok；browser 96.860s / page 62.881s / selftest 40.454s）。首次与另一验证并发运行时 `internal/webchat TestProbeEndpointWithMockServer` 出现一次瞬时 EOF，隔离重跑该用例通过，随后独立全量重跑全部通过。
  - `python scripts/check.py`：退出码 0（forbidden 检查通过，44 处既有非阻断 review 提示）。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0；`git diff --check`：退出码 0。
  - 未在 GitHub Actions 实际运行（用户侧使用 VSCode GitHub Actions 扩展运行 workflow；无托管运行日志可引用）；Win7 SP1 x64/x86 真机未执行，仍由 `SPEC-019` release gate 用户侧执行并归档；本地 `TestM3E2EPDF/.../symlink` 子用例因账户无符号链接权限 skip，目录联接逃逸覆盖通过。
- CI 影响：待评估
  - 变更：新增 `cmd/cdp_probe` M3 探测/事件解析与测试；新增 selftest ST80/ST81（总 81）；重生成能力矩阵；文档/index 更新；无新依赖、运行时版本、服务或密钥，`go.mod`/`go.sum` 未修改。
  - 命令与出处：existing `.github/workflows/ci.yml` 的 `test (windows)` 执行 `go test ./... -count=1 -timeout 15m`（覆盖 `cmd/cdp_probe` 与 selftest 单测），`selftest` job 构建并运行 `selftest_run`（GitHub checkout 无 Chromium 109 时 ST80/ST81 按 skip 处理且总数保持 81；无零 skip 门禁）；本地实际执行命令如上。
  - 本地结果：真实 cdp_probe、双条件 selftest、全量 `go test ./...`、M3/M2 E2E、`scripts/check.py`、amd64/386 构建与 `git diff --check` 均通过（无 Chromium/符号链接 skip 已注明）；未在 GitHub Actions 或 VSCode 扩展实际执行。
  - 影响范围：`.github/workflows/ci.yml`（现有 job 自动覆盖，未修改 workflow）、`cmd/cdp_probe/**`、`internal/selftest/**`、`docs/**`。
- 阶段交接：M3 里程碑 SPEC-042…048 已全部 done；建议显式调用 `stage-ci` 对本票新增 selftest/cdp_probe 的 CI 影响做阶段收口核查（本技能不自动调用），或在 VSCode GitHub Actions 扩展运行现有 workflow 复核；Win7 真机仍按 `SPEC-019` release gate 执行。
