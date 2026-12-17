---
id: SPEC-047
title: 交付 M3 端到端场景与双架构回归验证
status: done
priority: P1
depends-on: [SPEC-043, SPEC-044, SPEC-045, SPEC-046]
source:
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-5
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-047: 交付 M3 端到端场景与双架构回归验证

## 背景

单个能力通过单测不代表上传、下载、PDF 与截图能在真实 Chromium 109 上共同工作，也不代表既有七个浏览器工具和安全策略没有退化。M3 完成前需要一套可重复的端到端回归网，并把新增用例纳入 CI 的必跑门禁。

## 范围

- 包含：
  - 在 `testdata/browsersite` 复用或补齐上传、流式下载、多页 PDF、长页面截图与敏感日志 fixture。
  - 新增 `internal/browser/m3_e2e_test.go`（名称可按现有测试约定落位），覆盖单/多文件上传、隐藏与 `multiple` input、下载完成与事件、PDF 选项/页数、全页/元素截图及 DPR。
  - 覆盖白名单越界、只读拒绝、审计字段、用户产物不自动清理，以及缺少 Chromium 时整包 skip 且打印原因。
  - 运行现有 `internal/browser` 回归、七个 `browser_*` 工具回归与 amd64/386 构建。
  - 将新增 M3 关键用例加入 `.github/workflows/ci.yml` 的 `e2e-browser` required 列表；关键用例 skip 仍判红。
- 不包含：
  - 生产能力修复之外的新功能；验收发现缺陷时回到对应 SPEC-042..046 修复并记录。
  - M4–M7 测试场景、Win7 真机执行或发布门禁。
  - 新的模型工具或对外 CLI。
  - 重新定义 `SPEC-028` 的 P95/flake 目标；本票不替代其延后重测。

## 验收标准

- [x] AC-1：本地 Chromium 109 E2E 完成单文件、多文件、隐藏 input 与不满足 `multiple` 的错误路径；成功时页面能读取正确文件名与内容，拒绝时不产生部分上传。
- [x] AC-2：流式大文件下载产生多个进度事件；等待完成后返回绝对路径、实际大小和 SHA256，并与独立读取结果一致；超时/临时文件不得误报完成。
- [x] AC-3：PDF E2E 生成有效 `%PDF-` 文件，页数、页码范围与纸张尺寸符合 fixture；页眉页脚/背景选项有可重复断言。
- [x] AC-4：全页 PNG/JPEG 高度等于 `scrollHeight × DPR`；元素 clip 与 scale 尺寸正确；格式、质量、DPR 校验在真实浏览器中通过。
- [x] AC-5：上传/下载/PDF/截图的白名单拒绝、只读拒绝与审计字段均有 E2E 或协议级断言；用户产物在失败产物清理后仍存在。
- [x] AC-6：现有 `go test ./internal/tools -run TestBrowser -count=1` 的七个工具回归全部通过；`SPEC-039` 依赖的下载记录可被读取，未替 `SPEC-039` 勾选完成。
- [x] AC-7：`go test ./... -count=1 -timeout 15m`、相关 `-race` 回归、`go build ./...` 与 `GOARCH=386 go build ./...` 全部通过。
- [x] AC-8：CI `e2e-browser` 纳入全部 M3 关键用例并保留“任意 skip 判红”；本地按 workflow 同款命令验证 required 用例出现通过事件。无 Chromium 环境可按约定 skip，但 CI 目标 job 不得因此通过。

## 技术说明

- 本地 fixture 现有上传/下载/PDF 页面由 M0 建立，本票优先复用；仅在当前断言不足时补充确定尺寸、分页或事件延迟，避免依赖外网和睡眠时长。
- 真实尺寸使用固定 viewport/DPR 与可整除的 fixture 高度；下载使用本地流式响应制造多事件，不提交大二进制测试文件。
- CI 记录与本地验证必须区分；未在 GitHub 实际运行时只报告本地同款命令结果。
- Win7 x86/x64 真机验证仍由 `SPEC-019` release gate 负责，本票仅证明开发机 Chromium 109 与双架构构建。

## 依赖与风险

- 依赖：`SPEC-043` 上传、`SPEC-044` 下载、`SPEC-045` PDF、`SPEC-046` 截图均完成实现与单测。
- 风险：PDF 页眉页脚可能因字体环境不同产生稳定文本差异，断言应选用 fixture 可识别标记而不是整文件哈希。
- 风险：截图取整与滚动条宽度会引入 1px 差异，fixture 应固定视口、禁用动画并使用匹配 DPR 的整数尺寸。
- 风险：下载完成事件偶发先后变化或临时文件滞后，测试不能靠固定 sleep，需用确定性等待与超时断言。
- 风险：CI 时长增长；M3 用例集中在 Chromium 109 job，避免在无浏览器 job 误跑或把 skip 当成功。

## 验证方式

```powershell
go test ./internal/browser/... ./internal/tools -count=1 -timeout 15m
go test ./internal/browser -run 'TestM3E2E' -race -count=1 -v
go test ./internal/browser/page -run 'TestFixtures' -count=1
go test ./internal/tools -run TestBrowser -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

另按 `.github/workflows/ci.yml` 的 `e2e-browser` 同款测试正则与 required 清单复核 JSON 事件；无 Chromium 环境检查整包 skip 原因。

## 未决问题

- 无阻断问题。Win7 真机结果不在本票验收范围内。

## 实现记录

- 状态：blocked（2026-12-17）——仅剩 AC-8 的 CI workflow/required 接入，需显式调用 `stage-ci`。
- 实现摘要：
  - 新增 `testdata/browsersite/sensitive.html`（password/input/textarea 秘密值、`Authorization: Bearer` console 日志与 URL token 测试入口），同步 `testdata/browsersite/README.md` 与 `cmd/browsersite/main_test.go`。
  - 新增 `internal/browser/m3_e2e_windows_test.go` 的 `TestM3E2ERegression`：在单个真实 Chromium 109 会话中串行验证上传、流式下载（多进度事件、落稳、SHA256、白名单拒绝、`Downloads()` 记录可读）、PDF（`%PDF-`、页数、产物一致）、截图（全页尺寸与落盘一致）、四类允许/拒绝结构化审计、敏感日志/DOM/URL/manifest 脱敏、旧失败产物清理及下载/PDF/截图/上传来源均保留。
  - 复用并实际执行既有的 `TestM3E2EUpload`（12 子场景）、`TestM3E2EDownload`/`TestM3E2EDownloadReadOnly`、`TestM3E2EPDF`、`TestM3E2EScreenshot`（DPR1/2）；协议级白名单/只读/审计/保留用例位于 `internal/browser/page` 的 `TestScreenshot*`、`TestPage*`、`TestUserArtifacts*`、`TestUpload*`、`TestDownload*`、`TestPDF*`。
  - `SPEC-039` 未修改状态；其依赖的 core 下载记录已由 `Page.Downloads()` 在 `TestM3E2EDownload` 与 `TestM3E2ERegression` 中读取验证。
- 验收标准逐条证据：
  - AC-1：`TestM3E2EUpload` 单文件、多文件、隐藏 input 经正常页面动作、非 multiple 多文件拒绝且无部分赋值均通过；`TestM3E2ERegression/upload_and_audit` 额外验证页面可读正确文件名、内容及审计。
  - AC-2：`TestM3E2EDownload` 与 `TestM3E2ERegression/download_events_hash_whitelist_and_record` 在真实 Chromium 验证流式下载产生 begin + 多次 progress + completed，完成记录绝对路径/大小/SHA256 与独立读取一致；页面/协议级下载单测覆盖超时/临时文件不得误报完成。
  - AC-3：`TestM3E2EPDF` 验证有效 `%PDF-`、4 页 A4/2 页范围、Letter 纸张盒、页眉页脚/背景开关；`TestM3E2ERegression/pdf_and_audit` 验证 `%PDF-`、PageRanges=1 页数与产物一致。
  - AC-4：`TestM3E2EScreenshot` 在 Chromium 109 覆盖全页 PNG/JPEG 的 `scrollWidth/scrollHeight × DPR`、元素 clip × DPR × scale、全页 scale=2、格式/质量透传及非法参数在 CDP 前拒绝；协议包装断言 clip/captureBeyondViewport/scale/quality。
  - AC-5：`TestM3E2ERegression` 覆盖上传越界/拒绝快照、下载白名单外目录、四类审计字段与敏感值不落日志；上传/PDF/截图只读拒绝与下载只读 E2E（`TestM3E2EDownloadReadOnly`）均有断言；失败产物清理后下载/PDF/截图/上传来源仍存在。其余协议级断言见 page 层 `TestPageSaveUserArtifactKindsAndAudit`、`TestUserArtifactsSurviveFailureArtifactRetention`、`TestPageLocalPathReadOnlyBlocksAllM3ActionsAndAudits`、`TestDownload*`、`TestUpload*`、`TestPDF*`、`TestScreenshot*`。
  - AC-6：`go test ./internal/tools -run TestBrowser -count=1`（非沙箱环境、`WIN7H_CHROMIUM109_DIR`）通过；`TestM3E2EDownload` 与 `TestM3E2ERegression` 从 `Page.Downloads()` 读取 core 下载记录；`SPEC-039` 仍为 blocked，未替其勾选完成或修改其数据源迁移范围。
  - AC-7：全量 `go test ./... -count=1 -timeout 15m`（设置 `WIN7H_CHROMIUM109_DIR`、`W7H_REQUIRE_BROWSER=1`）通过；M3 E2E `-race` 通过；amd64/386 `go build ./...` 通过。本地 `TestM3E2EPDF/.../symlink` 因 Windows 账户无创建符号链接权限按既有约定 skip，目录联接逃逸子用例通过。
  - AC-8：**未完成（阻塞）**。本地 `TestM3E2E*` 已通过，但 `.github/workflows/ci.yml#e2e-browser` 的 `-run` 与 `$required` 尚未包含 `TestM3E2EScreenshot` 与 `TestM3E2ERegression`；按技能边界不修改 workflow，等待 `stage-ci` 接入并保留任意 skip 判红。`TestM3E2EUpload/Download/DownloadReadOnly/PDF` 已在现有 required 列表。
- 验证记录（2026-12-17，Windows amd64，Go 1.20.14，GOCACHE 指向 `.gocache`；真实浏览器测试在非沙箱宿主环境、设置 `WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64` 与 `W7H_REQUIRE_BROWSER=1`）：
  - `go test ./internal/browser -run '^TestM3E2E' -count=1 -v`：退出码 0；上传、下载、只读下载、PDF、截图、汇合回归全部通过（PDF symlink 子用例本地因权限 skip，junction 通过）。
  - `go test ./internal/browser -run '^TestM3E2E' -race -count=1 -v`：退出码 0；同上。
  - `go test ./... -count=1 -timeout 15m`：退出码 0（所有包 ok；browser 93.588s / page 58.758s / selftest 31.498s）。
  - `go test ./internal/tools -run TestBrowser -count=1`：退出码 0（5.323s）。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go vet ./internal/browser ./cmd/browsersite`、`go test ./cmd/browsersite -count=1`、`git diff --check`：通过。
  - 未在 GitHub Actions 实跑，未验证远端 required checks/branch protection；无 Chromium 的 skip 判定由既有 `requireChromium109`/`TestChromiumRequirementSkipDecision` 覆盖，未在本机移除运行时模拟。
- CI 影响：阻断（待 stage-ci 处理）
  - 变更：新增 `TestM3E2EScreenshot`（SPEC-046）与 `TestM3E2ERegression`（SPEC-047）及 `testdata/browsersite/sensitive.html`；无新依赖、运行时版本或服务依赖，`go.mod`/`go.sum` 未修改。
  - 命令与出处：`.github/workflows/ci.yml#e2e-browser` 当前 `-run` 已包含 `TestM3E2EUpload|TestM3E2EDownload|TestM3E2EPDF`，`$required` 含 `TestM3E2EUpload/TestM3E2EDownload/TestM3E2EDownloadReadOnly/TestM3E2EPDF`；尚未包含 `TestM3E2EScreenshot` 与 `TestM3E2ERegression`，因此两条新增关键用例不会在该 job 执行。本地同款核心用例命令 `go test ./internal/browser -run '^TestM3E2E' -count=1 -v` 通过。
  - 本地结果：M3 E2E（普通与 `-race`）、全量 `go test ./...`、七个工具回归、双架构构建均通过；GitHub Actions 未实跑。
  - 影响范围：`.github/workflows/ci.yml#e2e-browser`、`internal/browser/**`、`testdata/browsersite/**`、`cmd/browsersite/**`。
- 阻塞点与解除条件：仅剩 AC-8。请用户显式调用 `stage-ci`，由其在 `.github/workflows/ci.yml#e2e-browser` 的 `-run` 与 `$required` 纳入 `TestM3E2EScreenshot`、`TestM3E2ERegression`（保留 `$skipped` 判红），并在 `docs/ci-reviews.md` 最新记录写入 SPEC-047 `解除结论：已解除` 与复核证据；之后由 `implement-spec` 恢复为 `in-progress`、复跑同款 JSON 事件校验并结票。
- 交接：SPEC-047 代码与本地验证已完成，但状态保持 `blocked`；SPEC-048 依赖 SPEC-047 完成，尚未开始。本技能不自动调用 `stage-ci`，未修改 `.github/workflows/`。

## 续作复验与结票（CI 阻断解除后）

- CI 阻断已解除，见 `docs/ci-reviews.md` 的 `CI-20261217-01`；原 `CI 影响：阻断` 历史保留不改写。
- 按用户前提不执行 commit/push；改由用户在 VSCode GitHub Actions 扩展中运行 workflow。本地已按修改后的 workflow 同款命令复验：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestPerf|TestM2|TestM3E2EUpload|TestM3E2EDownload|TestM3E2EPDF|TestM3E2EScreenshot|TestM3E2ERegression'` 退出码 0；`required=41`、`missing=0`、`passed_unique=138`，`TestM3E2EScreenshot` 与 `TestM3E2ERegression` 各出现 1 次 pass 事件。
- 本机既有 `TestM3E2EPDF/.../symlink` 子用例因当前 Windows 账户无符号链接权限按测试约定 skip（`SKIPPED_COUNT=1`），已在 CI 记录中注明，未写成 GitHub 实跑或 0 skip。
- AC-8 已满足：`.github/workflows/ci.yml#e2e-browser` 的 `-run` 与 `$required` 已纳入 `TestM3E2EScreenshot`、`TestM3E2ERegression`，并保留任意 skip 判红；工作流可通过 VSCode GitHub Actions 扩展运行，无托管 GitHub 实跑结论。
- 最终状态：done（2026-12-17）。SPEC-048 依赖已解除，可进入 M3 收尾。
