# CI 阶段复核记录

本文件记录阶段边界统一核查 GitHub Actions CI 的结论，按唯一记录 ID 追加；不删除、不重写历史记录。

## CI-20261215-01 · 2026-12-15 · 浏览器核心 M1 收口（SPEC-028 / 当前可执行批次） · 阶段收口

- 记录 ID：CI-20261215-01
- 结论：已更新
- 触发依据：`docs/requirements.md` 的 M1–M5 里程碑均已标记完成；`docs/specs/index.md` 已无 `ready` / `in-progress` 票据（SPEC-031 为 draft）；`docs/specs/browser-core-index.md` 无 `ready` 票据（SPEC-039 blocked、SPEC-040/041 draft），SPEC-028 于 2026-12-15 完成并标注 `CI 影响：待评估`。仓库此前无 `docs/ci-reviews.md` 阶段记录。
- 范围：阶段收口；重点处理 SPEC-028 的唯一 `CI 影响：待评估`，并登记当前阶段相关已完成票据的 CI 覆盖映射。
- 复核基线：git HEAD `b80a9c7c91a9c96fb65f10b43c9b73fd900e9ca9`（当前分支 `SPEC028`，dirty 工作区，包含 SPEC-028 未提交改动）。
  - 修改前 `.github/workflows/ci.yml` SHA256：`0b22a0359a0168efc2730ba9a1743f36b1a252dcb0e0e95a2cb775230f3a1171`
  - 修改后 `.github/workflows/ci.yml` SHA256：`18d5147fffcb71ad389bb4709e7ee4f5ad693fc172f9c46f81dc4d15464f8bd9`
  - 相关票据、CI 输入文件与脚本 SHA256（本次未修改）：
    - `docs/specs/SPEC-028-fixture-suite-perf-baseline.md`：`6d7c4c617ec4f2c1f572f4d129e3abe3849facc309053cd9c8a09fff00496740`
    - `docs/specs/browser-core-index.md`：`768e572bdda4ffdc0589d57f81905e881782109bdf18d68f5288634f74a18cd6`
    - `docs/browser-core-perf.md`：`9ac5ec8ed86a1d340aea557bf6fa926bd77828b69183a84e06006959073c894d`
    - `internal/browser/page/fixtures_test.go`：`8c01386e756093938dad8f91448c0efef71bd796328df35a61287403fb830ee4`
    - `internal/browser/page/perf_test.go`：`d2bce68171d4ed295342885f5a3339991b69313be137dc1b7f59a2cd9c5a5277`
    - `internal/browser/page/chromium_requirement_test.go`：`d58e5a074ed4e957e2049e039fcaa2e08a39665ff02020df99ffdbe3216c0702`
    - `internal/selftest/cases.go`：`228f4f9114eb8774008dbc47f46a1c43a52329c00e7c165b99194182da029693`
    - `internal/selftest/suite_test.go`：`d5877c6938d67b18715533c5413d1916f9727dbbc0d5b32a10c2258f59b29928`
    - `internal/selftest/cases_v130.go`：`349a185f16b7985a49cf2bc596d3eba59b83121ac8ad96c284f222ca773e51a2`
    - `internal/selftest/cases_v130_test.go`：`f03bd8ed1b12f2e61a053169d9e7862fe9920626050cd654bb4845f759dcd91e`
    - `scripts/win7_validation.ps1`：`483fef7cc101f6033e956bd99d92b91809a0a72c5249e9f90dee87c6a28a81a3`
    - `scripts/stage_chromium109.ps1`：`1405d28b2b00cc4b01db5b2e3dff84e5ed30c71bd54f797986a760e252c2044b`
    - `scripts/fetch_chromium109.ps1`：`5c4439bc396847991a58ce320149e6861dbbfe5472596c68b3e66a5c50724e7e`
    - `go.mod`：`78676b5726678ac184fe4116a354d2cb6bea4efe1a801d818f97f8c05ff17b07`
    - `go.sum`：`7bbf7d8dc9ef41d189ec71a329f7afbec0468b12bbac2b0faa499e4e20dd0af0`

- 已核对票据与覆盖映射：
  - SPEC-028｜CI 影响：待评估｜结论：已覆盖并调整（`TestPerf` 纳入 `e2e-browser`）
    - `TestFixtures`（AC-1/AC-2）→ `.github/workflows/ci.yml#e2e-browser`｜命令：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestPerf'`｜paths：`internal/browser/page/**`、`internal/tools/**`、`testdata/browsersite/**`、`scripts/fetch_chromium109.ps1`、`.github/workflows/ci.yml`
    - `TestPerf`（AC-3）→ `.github/workflows/ci.yml#e2e-browser`（本次在 `-run` 与 `$required` 新增 `TestPerf`）｜命令：同上｜paths：`internal/browser/page/perf_test.go`、`internal/browser/page/fixtures_test.go`、`testdata/browsersite/form.html`、`.github/workflows/ci.yml`
    - `TestBrowserToolsRegression`（AC-4）→ `.github/workflows/ci.yml#e2e-browser`（`-run` 含 `TestBrowser`，`$required` 含 `TestBrowserToolsRegression`）｜paths：`internal/tools/**`
    - `TestChromiumRequirementSkipDecision`（AC-7）→ `.github/workflows/ci.yml#test`（ubuntu-22.04，`CGO_ENABLED=1`）｜命令：`go test -race ./internal/core/... ./internal/llm/... ./internal/eval/... ./internal/coreutil/... ./internal/browser/core/... ./internal/browser/cdp/... ./internal/browser/locator ./internal/browser/page -count=1`｜paths：`internal/browser/page/chromium_requirement_test.go`、`internal/browser/page/fixtures_test.go`
    - selftest ST78/ST79（AC-5）→ `.github/workflows/ci.yml#selftest`（windows-2022，无 Chromium 时 skip）与 `#e2e-browser` 的 Win7 验证脚本步骤（`scripts/stage_chromium109.ps1` 投放运行时到 `dist/chromium109/x64` 后执行 `scripts/win7_validation.ps1 -AllowNonWin7 -BrowserSmoke -Selftest ...`）｜paths：`internal/selftest/**`、`cmd/selftest_run/**`、`scripts/win7_validation.ps1`、`scripts/stage_chromium109.ps1`
    - `TestBrowserSmokeSkipDecision` 与 selftest 套件单测 → `.github/workflows/ci.yml#test`（windows-2022 全量 `go test ./...` 与 386 关键包 `go test ./internal/selftest/...`）｜paths：`internal/selftest/**`
    - amd64 / 386 构建（AC-6）→ `.github/workflows/ci.yml#build`（ubuntu-22.04，matrix `[amd64, 386]`，`GOOS=windows go build ./...`）｜paths：`go.mod`、`go.sum`、`cmd/**`、`internal/**`
  - SPEC-019｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`（Win7 验证脚本浏览器冒烟步骤）｜命令：`./scripts/win7_validation.ps1 -AllowNonWin7 -BrowserSmoke -Selftest ...`｜paths：`scripts/win7_validation.ps1`、`scripts/stage_chromium109.ps1`、`internal/selftest/**`
  - SPEC-020｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#vet`（浏览器核心依赖方向检查）｜命令：`go list -deps ./internal/browser/core | grep -E 'net/http|browser/cdp|browser/chromium|internal/tools'`｜paths：`internal/browser/core/**`
  - SPEC-033｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`｜命令：上述 E2E 命令；`$required` 含 `TestFixtures`、`TestBrowserToolsRegression`｜paths：`internal/browser/page/**`、`internal/tools/**`、`testdata/browsersite/**`
  - SPEC-034｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#test`（Linux 含 `./internal/browser/cdp/...`）、`#vet`（禁止旧 CDP session 隧道）、`#e2e-browser`（`$required` 含 `TestCoreE2ECDPSessionRouting`）｜paths：`internal/browser/cdp/**`、`internal/browser/**`
  - SPEC-035｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#test`（Linux `go test -race ... ./internal/browser/core/... ./internal/browser/page -count=1`）｜paths：`internal/browser/core/**`、`internal/browser/page/**`
  - SPEC-036｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`（`$required` 含 `TestCoreE2EOOPIF` 等）｜paths：`internal/browser/page/**`
  - SPEC-037｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`（`$required` 含 `TestCoreE2EDetached`）与 `#test`（Linux `-race` 覆盖 page 包）｜paths：`internal/browser/page/**`
  - SPEC-038｜既有 CI 说明｜已覆盖｜映射：`.github/workflows/ci.yml#e2e-browser`（`$required` 含 `TestCoreE2EClosedShadow`）｜paths：`internal/browser/page/**`、`internal/browser/locator/**`
  - SPEC-039｜既有 CI 说明（票据 blocked，CI required 保留现状）｜已覆盖（保留，不改动）｜映射：`.github/workflows/ci.yml#e2e-browser`（`$required` 含 `TestBrowserMigrationE2E`）｜paths：`internal/tools/**`、`internal/browser/**`
  - 插件市场线已完成票据 SPEC-001…014、029、030｜无 `CI 影响：待评估` / `阻断` 字段｜已覆盖（既有基线）｜映射：`.github/workflows/ci.yml#build`（`depguard`、`plugincheck`、UI 审计、`scripts/check.py`、双架构 `go build ./...`、PE 校验）、`#vet`、`#test`、`#selftest`｜paths：仓库根（`go.mod`、`internal/**`、`cmd/**`、`scripts/**`、`.github/workflows/ci.yml`）

- 阻断处理：无
- 变更文件：
  - `.github/workflows/ci.yml`：`e2e-browser` 的 `go test -run` 正则追加 `|TestPerf`；`$required` 追加 `'TestPerf'`。全部既有 job `name`、触发器、权限、job 结构与其他命令保持不变。
  - `docs/ci-reviews.md`：新增本阶段 CI 复核记录。
- 决策：
  - 已覆盖：除 SPEC-028 `TestPerf` 外的所有 SPEC-028 产出及当前阶段既有 CI 项。
  - 调整：SPEC-028 `TestPerf` 按方案 A 纳入 `.github/workflows/ci.yml#e2e-browser`。
  - 暂不纳入：在 `e2e-browser` 的 Win7 验证脚本步骤中显式断言 ST78/ST79 为 `pass` 且不计入 skip（现有步骤已具备有 Chromium 时执行的真实路径，但报告只校验 `selftest_ok`/`smoke_ok`；建议另开 CI 加固项，不在本次扩大范围）。
- 验证：
  - 更新后的同款 E2E 命令（本机非受限环境，Chromium 109，`WIN7H_CHROMIUM109_DIR=...\third_party\chromium109\runtime\1070054\x64`，`W7H_REQUIRE_BROWSER=1`）：`go test ./internal/browser/... ./internal/tools -count=1 -timeout 20m -v -json -run 'TestCoreE2E|TestFailureArtifacts|TestRealChromium109Open|TestLaunch|TestFormatSnapshot|TestSnapshot|TestFixtures|TestBrowser|TestPerf'` → 退出码 0，97 个 pass 事件（含子测试）、0 skip，required 27 项均出现 pass，`TestPerf` pass（click n=210 P50=63.55ms P95=75.97ms P99=76.75ms；fill n=210 P50=62.05ms P95=65.76ms P99=73.93ms）。
  - 其他本地验证：`W7H_REQUIRE_BROWSER=1 go test ./internal/browser/page -run '^TestFixtures$' -count=1` → 通过（14.53s，30/30）；`go test ./internal/browser/page -run TestChromiumRequirementSkipDecision -count=1 -v` → PASS；`go test ./internal/selftest -run TestBrowserSmokeSkipDecision -count=1 -v` → PASS；`go build ./...`（amd64）与 `GOARCH=386 go build ./...` → 退出码 0；`go vet ./internal/browser/page ./internal/selftest` → 退出码 0；`gofmt -l` 无输出；`git diff --check` → 退出码 0。
  - YAML/结构校验：本机无 `actionlint`，也无 PyYAML/pip；使用本地 Go 模块缓存中的 `gopkg.in/yaml.v3`（临时目录，已清理）解析 `.github/workflows/ci.yml` → `yaml_parse=ok`，jobs=`build,vet,meta,selftest,test,e2e-browser`，6 个 job 的 `name` 与修改前一致；`e2e-browser` 步骤文本解析后包含新的 `-run` 正则（含 `|TestPerf`）和 `$required` 项 `TestPerf`。
  - 未在 GitHub Actions 实际运行：`gh` 未认证，未能读取或触发真实运行；以上均为本地校验结果。
- 未验证：GitHub Actions 实跑结果；`windows-2022` 共享 runner 上 `TestPerf` 的实际 P95 波动；Win7 真机 release gate。
- 待处理：
  - Push / PR 后在 GitHub 观察 `e2e-browser` job 首次包含 `TestPerf` 的运行结果与耗时；如果共享 runner 上 P95 门禁抖动，应调整门禁口径（例如单独稳定性能 job 或按环境设置阈值），不要直接删测试。
  - ST78/ST79 的“非 skip”显式断言暂未加入 CI，建议另开 CI 加固项。
  - GitHub 侧无需调整 job `name` 或 branch protection / ruleset。