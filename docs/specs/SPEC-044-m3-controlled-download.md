---
id: SPEC-044
title: 实现受控下载、完成等待与文件校验
status: done
priority: P1
depends-on: [SPEC-042]
source:
  - docs/browser-core-requirements.md#FR-3.2
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-044: 实现受控下载、完成等待与文件校验

## 背景

现有浏览器只配置了旧的 `Page.setDownloadBehavior` 并靠扫描目录推断新文件，无法把下载进度、目标 Context、完成时刻与可靠校验值关联起来。M3 需要受控目录、可等待的完成语义，以及可供调用方和 `SPEC-039` 使用的下载记录。

## 范围

- 包含：
  - 扩展 `core` 的下载接口/事件/结果；实现放 `internal/browser/page/download.go`。
  - 优先使用 `Browser.setDownloadBehavior`，不可用时回退 `Page.setDownloadBehavior`，失败要可诊断。
  - 规范化 `willBegin`、`progress`、`completed` 阶段事件，并携带目标、页面与下载标识。
  - 按文件名、大小与超时等待下载完成；完成后校验真实文件并给出绝对路径、字节数和 SHA256。
  - 每个 Context 使用白名单根内的隔离目录；同名冲突采用不覆盖的新文件名。
  - 通过 core Page 提供已完成下载记录查询，作为解除 `SPEC-039` 数据源阻塞的上游能力；不修改 `SPEC-039` 自身状态。
  - 失败/拒绝审计、白名单校验和只读守卫接入 `SPEC-042`。
- 不包含：
  - 将 `browser_downloads` 工具迁移到 core 的实现（仍由 `SPEC-039` 完成）。
  - M4 网络保真、认证下载、限速或 HAR。
  - 覆盖浏览器自然下载的文件内容或修改下载文件。
  - M7 面向模型的 `browser_download` 工具及额外确认交互。
  - Win7 真机结论（仍归 `SPEC-019` release gate）。

## 验收标准

- [x] AC-1：下载前优先调用当前引擎可用的 `Browser.setDownloadBehavior`；模拟不支持时回退 `Page.setDownloadBehavior`；两者均不可用则返回结构化能力错误，不挂起、不写目录。
- [x] AC-2：下载事件按 `willBegin` → `progress` → `completed` 提供单调阶段与下载标识；事件归属正确关联 target/page，慢消费者或页面关闭不阻塞下载主流程。
- [x] AC-3：等待接口可按文件名、大小与超时筛选目标；仅当事件完成且最终文件已落稳时成功返回，超时、取消、字节数不符或仅有临时文件时不得误报成功。
- [x] AC-4：返回的统一产物记录包含最终文件绝对路径、实际字节数与对最终内容计算的 SHA256；测试用独立读取结果比对三者一致。
- [x] AC-5：每个 Context 的下载落在白名单根下的独立目录；同名下载不覆盖既有文件并返回实际保存路径；白名单外路径在配置下载行为前被拒绝。
- [x] AC-6：只读模式拒绝发起下载；允许、拒绝、超时和校验失败均写结构化审计，包含动作、耗时、错误码、target/page/frame，敏感 URL 不输出明文凭据。
- [x] AC-7：已完成下载可通过 core Page 查询到 path/size/SHA256 等记录，`SPEC-039` 可据此恢复迁移而无需扫描临时文件；现有 `browser_downloads(list)` 在外壳和字段上不退化。
- [x] AC-8：真实 Chromium 109 上完成至少一个多事件下载并等待到结束，未完成临时文件不会被当作完成记录；`-race` 单测及 amd64/386 构建通过。

## 技术说明

- 能力矩阵已在 Chromium 109 实测接受 `Browser.setDownloadBehavior` 与旧 `Page.setDownloadBehavior`；实现仍保留能力探测/回退分支并用 fake 覆盖。
- 下载标识来自浏览器事件，不能只靠扫描目录；目录扫描仅可作为兼容适配或辅助校验，不能单独证明下载完成。
- 最终产物只写目标目录且不得被失败产物保留策略清理；临时文件需在失败/取消后按明确规则清理，不能覆盖用户已有文件。
- `SPEC-039` 当前只差 core 下载记录数据源；本票只交付该上游能力，不替它勾选或重开状态。

## 依赖与风险

- 依赖：`SPEC-042` 的统一产物记录、路径白名单、只读策略与审计契约。
- 风险：Chromium 109 的 Completed 可能在最后一个 progress 之后到达，等待逻辑不能只看文件大小或事件文本。
- 风险：大文件下载期间文件名可能临时变化，冲突命名与最终完成事件的映射必须使用下载标识而非脆弱的时间排序。
- 风险：多个 Context/Page 并发下载时目录与事件可能串号，测试需覆盖同名文件和并发归属。

## 验证方式

```powershell
go test ./internal/browser/page ./internal/browser/core -run 'TestDownload' -race -count=1
go test ./internal/browser -run 'TestM3E2EDownload' -count=1 -v
go test ./internal/tools -run TestBrowser -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

fixture 提供流式大文件响应并产生多次进度事件；测试分别断言完成、超时、大小不符、同名冲突、白名单拒绝与只读拒绝，并用独立 `os.ReadFile`/SHA256 结果校验返回记录。

## 未决问题

- 无阻断问题。默认白名单根为 `DownloadsDir()` 并支持配置追加；用户请求的下载产物不参与失败产物自动清理。

## 实现记录

- 日期：2026-12-16
- 状态：**done**。SPEC-044 AC-1–AC-8 已实现并验证；`.github/workflows/ci.yml` 已把真实 Chromium 下载 E2E 加入 `e2e-browser` 门禁；未修改 `SPEC-039` 状态，未迁移 `browser_downloads` 工具。
- 代码变更：
  - `internal/browser/core/download.go`（新增）：定义 `DownloadPhase`（`willBegin` / `progress` / `completed`）、`DownloadEvent` / `DownloadEventHandler`、`DownloadOptions`、`DownloadWaitOptions`、带 `Validate()` 的统一 `DownloadRecord`（直接字段及 `ArtifactRecord` 同时给绝对路径、实际字节数、SHA256），并以可选扩展接口 `DownloadPage` 暴露 `ConfigureDownload` / `WaitForDownload` / `Downloads` / `OnDownload`，不改变既有 `core.Page` 签名。
  - `internal/browser/core/errors.go`：新增 `CodeDownloadFailed = download_failed`、`CodeValidationFailed = validation_failed` 及 `NewDownloadFailed` / `NewValidationFailed`。
  - `internal/browser/page/download.go`（新增）：`ConfigureDownload` 先做只读与白名单/保留目录校验，再优先调用 `Browser.setDownloadBehavior`（`allowAndName` + `eventsEnabled=true`，隔离 Context 透传 `browserContextId`）；失败时在上下文未取消的前提下回退 `Page.setDownloadBehavior`，两者均失败返回带双方法诊断的 `unsupported_capability`，能力确认前不创建目录。默认目录位于白名单主根 `contexts/<scope>`；Isolated Context 各自独立，默认持久 profile 的多个包装共享同一实际浏览器上下文与下载作用域。Browser 路径使用浏览器原生 GUID 文件名避免同名覆盖；Page 回退为每次下载分配全新的空子目录并轮换，预置同名文件不被覆盖。事件状态机按 GUID 去重 Browser/Page 双域同值事件，阶段严格单调并携带 target/page/frame/下载标识；订阅者使用独立 goroutine 与有界队列，慢消费者不阻塞事件处理。`WaitForDownload` 按文件名/大小/超时筛选，要求收到 `completed` 事件、最终文件两次 stat 稳定、无 `.crdownload/.tmp/.download` 临时文件（含冲突后缀）、读取后再次 stat 稳定，再计算 SHA256 并返回记录；超时、取消、大小不符、取消状态、仅临时文件均不登记成功；`Downloads()` 返回已完成校验记录。允许/拒绝/超时/校验失败均写 SPEC-042 固定字段审计，下载事件/记录 URL 去除 userinfo、fragment 并脱敏敏感 query。
  - `internal/browser/page/download.go`（补充安全门禁）：只读页面在启动及动态 `SetGuardPolicy` 切到只读时下发不带目录的 `deny` 守卫；只读状态下即使未调用 `ConfigureDownload` 也会取消实际 `willBegin` 下载并写 `read_only` 拒绝审计。
  - `internal/browser/page/engine.go`、`internal/browser/page/page.go`：Context/Page 接线下载作用域、Page 创建继承回退配置、事件分发入口与只读守卫；页面关闭不影响下载状态机与其他页面。
  - `cmd/browsersite/main.go`：下载 fixture 每个 64KB 分块后 `Flush`，保证真实浏览器可观察多次进度事件。
- 验收标准对应证据：
  - AC-1：`TestDownloadConfigurePrefersBrowserBehavior`、`TestDownloadConfigureFallbackAndUnsupported` 覆盖优先 `Browser.setDownloadBehavior`、回退旧 API、双方法不可用时 `unsupported_capability` 且不建目录/不挂起；还验证回退调用期间发生的上下文取消返回 `canceled` 而非能力不支持。
  - AC-2：`TestDownloadEventsMonotonicSlowConsumerAndPageClose` 断言阶段严格递增、GUID 与 target/page/frame 归属、Browser/Page 同值事件去重、慢消费者阻塞时下载主流程与页面关闭不阻塞、同 Context 新页可继续下载。
  - AC-3：`TestDownloadWaitValidationAndRecord`、`TestDownloadWaitTimeoutTempOnlyAndDelayedStability`、`TestDownloadSizeFilterAndEventFileValidation`、`TestDownloadConcurrentWaitersWakeIndependently`、`TestDownloadWaitCancelRaceMismatchRetryAndConflictTemp` 覆盖文件名/大小筛选、并发等待广播、入口取消、完成/取消/超时竞态、字节数不符、取消态、仅临时文件/延迟落稳、冲突后缀临时文件及错误大小失败后的正确大小重试。
  - AC-4：以上用例及 `TestM3E2EDownload` 对返回 `Path/Size/SHA256` 与统一 `Artifact` 做独立 `os.ReadFile` + SHA256 比对；`TestDownloadPhaseRankAndRecordValidation` 校验记录结构与一致性。
  - AC-5：`TestDownloadSameNameNoOverwriteAndPolicy`、`TestDownloadFallbackSameNameUsesNextDirectory`、`TestDownloadContextDirectoriesIsolated`、`TestDownloadDefaultContextSharesBrowserScope` 与 `TestM3E2EDownload` 覆盖独立 Context 目录、默认 profile 共享作用域、预备同名用户文件不覆盖、连续/并发同名下载路径唯一且旧文件不变、白名单外目录在 CDP 前拒绝。对真实 Page 回退和 `eventsEnabled` 行为另用 Chromium 109 探针确认接受不存在的下载目录并产生 `Page.downloadWillBegin/Progress`。
  - AC-6：`TestDownloadSameNameNoOverwriteAndPolicy`、`TestDownloadReadOnlyGuardBlocksUnconfiguredDownload`、`TestDownloadWaitValidationAndRecord`、`TestDownloadWaitTimeoutTempOnlyAndDelayedStability` 覆盖只读配置拒绝、未配置/动态只读拦截、路径拒绝、允许/拒绝/超时/校验失败审计字段及 URL 凭据脱敏；`TestM3E2EDownloadReadOnly` 在真实 Chromium 109 验证未调用 ConfigureDownload 的自然下载不落盘、不产生记录。
  - AC-7：`Downloads()` 查询与独立读取在单测和真实 E2E 中断言；`go test ./internal/tools -run TestBrowser -count=1` 验证旧 `browser_downloads(list)` 外壳/字段兼容；未改 `SPEC-039` 状态。
  - AC-8：`TestM3E2EDownload` 在真实 Chromium 109 完成 4MB 多事件下载、1MB 同名第二次下载与同 Context 第二页面 512KB 下载，验证最终绝对路径、实际字节数、独立 SHA256、至少两次 progress 且同名文件互不覆盖；`-race` 单测、amd64/386 构建通过。
- 验证记录（2026-12-16，Windows amd64，Go 1.20.14，工作目录 `C:\Users\zarak\Desktop\harness`，GOCACHE 指向工作区 `.gocache`；真实 Chromium 用例在非沙箱宿主环境运行，沙箱内 Chromium 进程会提前退出）：
  - `go test ./internal/browser/page ./internal/browser/core -run 'TestDownload' -race -count=1`：退出码 0（page 2.900s / core 1.351s）。
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1`：退出码 0（core 2.219s / page 52.575s）。
  - `go test ./internal/browser -run 'TestM3E2EDownload' -count=1 -v`：退出码 0；`TestM3E2EDownload`（2.99s）与 `TestM3E2EDownloadReadOnly`（1.79s）均 PASS。
  - `go test ./internal/tools -run TestBrowser -count=1`：退出码 0（6.269s）。
  - `go test ./internal/browser/... -count=1`：退出码 0（browser 75.300s；core 1.244s；page 51.506s；cdp/chromium/locator/cdpwire 均 PASS）。
  - `go test ./cmd/browsersite -count=1`：退出码 0（0.582s）。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go vet ./internal/browser/core ./internal/browser/page ./internal/browser ./cmd/browsersite`、`gofmt -l`（相关文件无输出）、`git diff --check`：退出码 0。
  - 依赖准入：未修改 `go.mod` / `go.sum`，未新增依赖；`go run ./cmd/depguard` 因本机访问 `proxy.golang.org` 拉取既有间接模块元数据 TLS 握手超时未能完成（`go list -m -json all` 同样超时），未将该项写成通过。
- CI 影响：已接入。
  - 变更：新增 `internal/browser/core/download_test.go`、`internal/browser/page/download_test.go` 与 `internal/browser/m3_download_e2e_windows_test.go`；无新依赖、无新构建脚本/运行时/服务依赖；`cmd/browsersite` 仅增加响应分块 Flush。
  - 门禁：`.github/workflows/ci.yml` 的 `e2e-browser` 已将 `TestM3E2EDownload` 加入 `-run` 正则，并将 `TestM3E2EDownload`、`TestM3E2EDownloadReadOnly` 加入 required 清单；Linux `-race` 命令包含 `internal/browser/core/...` 与 `internal/browser/page`。
  - 本地结果：定向下载 `-race`、页面包可运行单测、core/browsersite、双架构编译、vet 与 diff 检查通过；真实 Chromium 109 下载 E2E 及完整 `e2e-browser` 筛选集合已在非沙箱宿主环境通过，GitHub Actions 尚未实跑。
- 第二轮独立复核修复（2026-12-16）：
  - 策略同步：新增 Engine 级 `downloadPolicyMu` 串行化 `SetGuardPolicy`、`ConfigureDownload`、启动继承与回调轮换；切回交互模式恢复已提交的 Browser/Page 下载配置；CDP allow 后复查只读并回滚；页面注册前固定 `downloadScope`。
  - 等待状态机：分离临时 `claimed` 与终态 `consumed`，校验失败记录不再永久阻塞后续等待；释放 claim 时广播唤醒并发等待者；历史异大小记录不再打断进行中的匹配下载；finalize 超时改为可重试软窗口并遵守调用方 `Timeout`。
  - 文件与路径：`allowAndName` 只接受 GUID 对应最终文件，不再把目录中的同名用户文件误认为下载；Page 回退目录在创建后及 CDP 调用返回后重新解析校验，失败时恢复旧配置或 deny；取消下载先完成失败审计再唤醒等待者。
  - 新增回归：`TestDownloadGuardReconcilesPolicyAndSerializesConfigure`、`TestDownloadAllowAndNameRejectsPreexistingSuggestedFile`、`TestDownloadFinalizeFailureDoesNotBlockLaterWait`、`TestDownloadClaimReleaseWakesPeer`、`TestDownloadMismatchedHistoryDoesNotBlockInProgressDownload`、`TestDownloadPopupInheritsOpenerScope`、`TestDownloadCanceledAuditCompletesBeforeWaiterReturns`、`TestDownloadFinalizeSoftTimeoutRetries`。
  - 本轮验证：`go test ./internal/browser/core ./internal/browser/page -run 'TestDownload' -race -count=1` 通过；`go test ./internal/browser/page -skip 'TestFixtures|TestPerf' -count=1` 通过；`go test ./internal/browser/core ./cmd/browsersite -count=1` 通过；`GOARCH=386 go test -run '^$' ./internal/browser/core ./internal/browser/page ./internal/browser ./cmd/browsersite`、`go build ./...` 与 386 `go build ./...` 通过；`go vet ./internal/browser/core ./internal/browser/page ./cmd/browsersite` 与 `git diff --check` 通过。非沙箱宿主环境设置 `WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`、`W7H_REQUIRE_BROWSER=1` 后，`go test ./internal/browser -run '^TestM3E2EDownload' -count=1 -v` 通过（`TestM3E2EDownload` 3.06s、`TestM3E2EDownloadReadOnly` 1.81s）；完整 `e2e-browser` 筛选命令通过（browser 75.097s、page 45.623s、tools 5.650s，其余匹配包均通过）。以上为本地实跑，GitHub Actions 尚未实跑。
- 残留边界：
  - 默认持久 Context（`browserContextID` 为空）的多个包装按 Chrome 实际语义共享同一 profile 下载作用域/目录；Isolated Context 才拥有各自独立目录。
  - 交互模式未调用 `ConfigureDownload` 的旧 `browser_act` 自然下载仍走既有兼容路径与 `browser_downloads` 目录扫描，待 `SPEC-039` 迁移；本票未修改该工具或其状态。
