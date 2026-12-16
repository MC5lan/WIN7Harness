# CI 阶段核查记录

## CI-20261215-01 · 2026-12-15 · SPEC-041 M2 收尾 · 专项修复

- 记录 ID：CI-20261215-01
- 结论：已更新
- 触发依据：`docs/specs/SPEC-041-m2-closeout.md` 为 `status: blocked`，AC-2 未勾选，记录 `CI 影响：阻断（待 stage-ci 处理）`：`e2e-browser` 未覆盖 SPEC-040 的 `TestM2RegressionSuite` 及 7 组子测试；`docs/specs/SPEC-040-m2-regression-suite.md` 的 `CI 影响：待评估` 指向同一缺口。
- 范围：SPEC-041（AC-2 CI 阻断）；纳入 SPEC-040 的同一 M2 回归套件 CI 影响项。
- 复核基线：
  - git HEAD：`36a788c84d9e8db9093e06b0f0be8a42da95db13`（工作区 dirty，未提交）
  - 相关输入文件 SHA256（修改前基线）：
    - `.github/workflows/ci.yml`：`0b22a0359a0168efc2730ba9a1743f36b1a252dcb0e0e95a2cb775230f3a1171`
    - `docs/specs/SPEC-040-m2-regression-suite.md`：`26cdbb6ca75d4aee5e11502899c2dcc1f4809ee38dceb8afea6671b5a1e23eb3`
    - `docs/specs/SPEC-041-m2-closeout.md`：`55883831594cd732713859af7d90e6b67ea376c0ace35c882e98440db7e43761`
    - `internal/browser/m2_e2e_test.go`：`4f43f81de5597157903818b7f9cf81128dc7ba8509db180a77a4607bfd6fd9cf`
    - `internal/browser/m2_capability_windows_test.go`：`02323679db664c7fd9f8b17b73dc16f758522f5b948f4b25956cad68b6e26837`
    - `internal/browser/manager_idle_test.go`：`b1c5e26cab66d09a0a50ab8a195c05c55488683a0a0a2b0053b415bef139816e`
    - `testdata/browsersite/context.html`：`04f139d7afdf572a8fac87b11e36a0df346cc8523d074bb87598daf62c86a83f`
    - `cmd/browsersite/main.go`：`8c403030f65c5ea3657ef9aca59df31a8bd59f918bc0e62865856c1ea712172b`
    - `scripts/fetch_chromium109.ps1`：`5c4439bc396847991a58ce320149e6861dbbfe5472596c68b3e66a5c50724e7e`
    - `scripts/stage_chromium109.ps1`：`1405d28b2b00cc4b01db5b2e3dff84e5ed30c71bd54f797986a760e252c2044b`
    - `scripts/win7_validation.ps1`：`483fef7cc101f6033e956bd99d92b91809a0a72c5249e9f90dee87c6a28a81a3`
    - `go.mod`：`78676b5726678ac184fe4116a354d2cb6bea4efe1a801d818f97f8c05ff17b07`
    - `go.sum`：`7bbf7d8dc9ef41d189ec71a329f7afbec0468b12bbac2b0faa499e4e20dd0af0`
- 已核对票据与覆盖映射：
  - SPEC-040｜CI 影响：待评估｜结论：已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`｜命令：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestM2'`｜paths：`internal/browser/**`、`internal/tools`、`testdata/browsersite/**`、`cmd/browsersite/**`；`$required` 已加入 `TestM2RegressionSuite` 及 7 个完整子测试事件名 `TestM2RegressionSuite/<Subtest>`。
  - SPEC-041｜CI 影响：阻断（待 stage-ci 处理）｜结论：已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`｜命令：同上｜paths：`internal/browser/**`、`internal/tools`、`testdata/browsersite/**`、`cmd/browsersite/**`、`.github/workflows/ci.yml`；现有 `$skipped` 检查保留，任一测试 skip 判红。
- 阻断处理：SPEC-041｜解除结论：已解除｜关联 workflow 变更：`.github/workflows/ci.yml#e2e-browser` 的 `-run` 追加 `|TestM2`，`$required` 新增 `TestM2RegressionSuite` 及 7 个完整子测试路径｜复核证据：修改后的本地 e2e 命令退出码 0，`required=34`、`passed_unique=104`、`missing=0`、测试 skip=0；`TestM2RegressionSuite` 及 7 个子测试均出现在 pass 事件中。注：未在 GitHub 实际运行，CI 通过结论待 GitHub 运行确认。
- 变更文件：`.github/workflows/ci.yml`、`docs/ci-reviews.md`
- 决策：
  - SPEC-040：调整（由同一最小变更纳入现有 `e2e-browser`，不新增 job）
  - SPEC-041：调整（解除 AC-2 CI 阻断的 workflow 缺口；票据状态与 AC 勾选由 `implement-spec` 恢复复验时处理）
  - 已覆盖（无需修改）：`selftest` job 已运行 `selftest_run`（ST78/ST79 在无 Chromium 时按 AC-3 设计 skip）；`test (windows)` 已运行 `go test ./...` 覆盖新增能力门禁单测。
  - 暂不纳入：`TestRealWebView2CapabilityBoundary`（需要外部 `WIN7H_BROWSER_HOST_EXE` 与 WebView2 运行时，当前 CI runner 无稳定宿主）；`TestM2 -race -count=20`（沿用现有 PR CI 无 race 的 Windows 运行方式，稳定性证据保留在 SPEC-040 本地记录）。
- 验证：
  - 修改后的 e2e 命令：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestM2'`：退出码 0；测试 skip=0；`$required` 34 项全部 pass（missing=0）。
  - `go test ./internal/browser -run 'TestM2' -count=1 -json -timeout 5m`：退出码 0；`TestM2RegressionSuite` 与 7 个子测试全部 pass。
  - YAML 解析：使用本地 `gopkg.in/yaml.v3` 解析 `.github/workflows/ci.yml` 通过；6 个 job 名称与修改前一致，`e2e-browser` 的 `name` 保持 `e2e (chromium109, windows)`、`timeout-minutes: 30`；无 Tab，无 `pull_request_target`，`permissions.contents: read`；8 个 M2 required 项各出现一次。
  - `git diff --check`：通过。
- 未验证：未在 GitHub Actions 上运行，无法确认远端 required checks/branch protection 配置；本机 `gh` 未登录，`actionlint` 未安装，因此使用 yaml.v3 与结构断言代替。
- 待处理：由 `implement-spec` 恢复 SPEC-041 复验并更新票据 AC-2/status；提交/推送后由 GitHub 实际运行确认 `e2e (chromium109, windows)` 绿灯。


## CI-20261216-01 · 2026-12-16 · SPEC-043 M3 文件上传 · 专项修复

- 记录 ID：CI-20261216-01
- 结论：已更新
- 触发依据：`docs/specs/SPEC-043-m3-file-upload.md` 记录 `CI 影响：待评估`：新增的 `TestM3E2EUpload` 未进入 `.github/workflows/ci.yml` 的 `e2e-browser` `-run` 正则与 `$required` 清单；该 job 的 `$skipped` 门禁无法发现关键用例因未匹配正则而从未运行（缺必需检查/假绿风险）。
- 范围：SPEC-043（M3 文件选择器拦截与多文件上传）的 CI 覆盖缺口。
- 复核基线：
  - git HEAD：`36a9cdc3f75adc3b000cd6ad054e84d85c113907`（工作区 dirty，未提交）
  - 相关输入文件 SHA256（修改前基线）：
    - `.github/workflows/ci.yml`：`019c12d983a9e66cc39770793406bbc4cb9cdde7a221de654fafd798a040cd75`
    - `docs/specs/SPEC-043-m3-file-upload.md`：`e446e500a391774ffe2ad546cd56cc9d721f3b0b0eb9c717e2d98a2951ec307a`
    - `internal/browser/page/filechooser.go`：`041c3a4386d9b10e126bef4bed50a89f09f09479706b5a22b0d723050d98dcdc`
    - `internal/browser/page/filechooser_test.go`：`620d5fa9955d4096f0ba93cd928bff4431f48c53c4eb8f8cbc33cc896f5d80eb`
    - `internal/browser/m3_upload_e2e_windows_test.go`：`95a2345b1841a11c358208f80f5305bda27b12ca1bac1575fd032d4f1c4da905`
    - `go.mod`：`78676b5726678ac184fe4116a354d2cb6bea4efe1a801d818f97f8c05ff17b07`
- 已核对票据与覆盖映射：
  - SPEC-043｜CI 影响：待评估｜结论：已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`｜命令：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestPerf|TestM2|TestM3E2EUpload'`｜paths：`internal/browser/**`、`internal/tools`、`testdata/browsersite/**`、`cmd/browsersite/**`（job 无 paths 过滤）；`$required` 已加入 `TestM3E2EUpload`，`$skipped` 门禁保留。
- 阻断处理：无
- 变更文件：`.github/workflows/ci.yml`、`docs/ci-reviews.md`、`docs/specs/SPEC-043-m3-file-upload.md`
- 决策：调整（最小增量：在既有 `e2e-browser` 的 `-run` 正则追加 `|TestM3E2EUpload`，在 `$required` 追加 `'TestM3E2EUpload'`；未新增 job，未改 job 名称、并发、权限或触发器）
- 验证：
  - 修改后的 `e2e-browser` 本地复跑（设置 `WIN7H_CHROMIUM109_DIR` 与 `W7H_REQUIRE_BROWSER=1`）：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestPerf|TestM2|TestM3E2EUpload'`：退出码 0；测试 skip=0；`$required` 36 项全部出现 pass（`MISSING_COUNT=0`，`PASSED_COUNT=118`）；`TestM3E2EUpload` 及 12 个子场景全部 pass。
  - YAML 解析：本机 Go 1.20.14 使用 `gopkg.in/yaml.v3` 解析 `.github/workflows/ci.yml` 通过（`YAML_OK jobs=6`），`permissions` 存在；既有 6 个 job 未被重命名。
  - `git diff --check`：退出码 0。
- 未验证：未在 GitHub Actions 实际运行（本地未安装 `actionlint`，使用 YAML 解析与结构/关键字断言替代）。
- 待处理：提交/推送后由 GitHub 实际运行确认 `e2e (chromium109, windows)` 绿灯；默认分支已有 workflow 时生效，既有 required check 名称不变。
