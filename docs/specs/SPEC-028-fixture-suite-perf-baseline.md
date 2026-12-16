---
id: SPEC-028
title: 交付 30 个 fixture 场景与性能基线
status: done
priority: P1
depends-on: [SPEC-021, SPEC-022, SPEC-023, SPEC-024, SPEC-025, SPEC-026, SPEC-027]
source:
  - docs/browser-core-requirements.md#FR-1.20
  - docs/browser-core-requirements.md#NFR-1
  - docs/browser-core-requirements.md#NFR-2
  - docs/browser-core-requirements.md#NFR-5
owner: unassigned
---

# SPEC-028: 交付 30 个 fixture 场景与性能基线

## 背景

M1 的完成定义是"30/30 通过 + P95 < 150ms + flake < 1% + 旧工具不退化"。这些是 M0–M1 的验收闸门，必须在一个票里集中交付，否则无法判定 M1 是否完成。

## 范围

- 包含：
  - `internal/browser/page/fixtures_test.go`：30 个场景表驱动（页面、动作、断言）
  - 场景清单按实施路径 §4 WP5 的 30 行（含 shadow、遮挡、动画、慢加载、popup、dialog、多 page、表格导出回归）
  - 性能采集：`bench` 子命令或 `-run TestPerf` 采集 ≥200 次 click/fill 样本，输出 P50/P95/P99 到 `docs/browser-core-perf.md`
  - flake 统计：`-count=20` 脚本与结果记录
  - `internal/selftest` 新增 ≥2 个 `ST..` case（浏览器核心冒烟：109 启动 + 一次 click），归入新 `cases_v1xx.go`
  - CI 接入：`ci.yml` 增加 `internal/browser` 测试（仅在有 Chromium 的 job 上跑，其它 skip）
- 不包含：M2 以后场景、视觉回归、HAR

## 拆分决议（2026-12-13）

**状态仍为 `draft`。本决议只调整交付顺序；AC-1/AC-4 的勾选依据 SPEC-033 的实测证据（2026-12-13），AC-2/AC-3 仍待传输层定稿后重测。**

| AC | 归属 | 原因 |
| --- | --- | --- |
| AC-1（30 fixture）、AC-4（7 个工具回归） | **M2 前置（WP-1）**，约 2 天 | 行为回归网在 M2 改传输层/定位后依然有效，先补才能兜住退化 |
| AC-2（flake 0%）、AC-3（P95 < 150ms） | **M2 传输层定稿后重测** | 这两条测的是 page 级直连的性能。M2 WP1 会把传输层换成 browser 级 sessionId 路由，现在测的数据在切换后作废 |
| AC-5、AC-6、AC-7 | 保持原位（随 M2 收尾一起验） | 与传输层无关 |

约束：

- AC-2/AC-3 的**原数据不得用于判定 M2 完成**，M2 自身的 `-count=20` 稳定性压测是独立门槛（见 `docs/browser-core-m2-plan.md` §6）。
- 重测时必须在新传输层上重新采集 ≥200 次 click/fill 样本，硬件信息一并记录；不得把旧数据改个日期复用。
- 本票在 AC-1/AC-2/AC-3/AC-4 全部勾选前保持 `draft`。

## 验收标准

- [x] AC-1：`go test ./internal/browser/page -run TestFixtures -count=1` 30/30 通过（无 Chromium 时整包 `t.Skip` 并打印原因）→ **M2 前置**（由 SPEC-033 交付，2026-12-13 本机 30/30 复核通过）
- [x] AC-2：连续 20 轮 `-count=1` 重跑，失败轮数 ≤0（flake 0%），且报告中给出统计 → **传输层定稿后重测**（2026-12-15 新传输层 20/20 轮通过，flake 0%，见实现记录与 `docs/browser-core-perf.md`）
- [x] AC-3：`docs/browser-core-perf.md` 含 P50/P95/P99 与样本数、硬件信息；P95 < 150ms → **传输层定稿后重测**（2026-12-15 新传输层各 210 样本：click P95 68.30ms / fill P95 73.73ms）
- [x] AC-4：`internal.tools` 的 7 个浏览器工具回归用例全通过（NFR-5）→ **M2 前置**（由 SPEC-033 交付，2026-12-13 `TestBrowserToolsRegression` 7/7 复核通过）
- [x] AC-5：`selftest_run` 总数增加且新 case 在无 Chromium 环境返回 `skip` 而非 `fail`（2026-12-15 新增 ST78/ST79，总数 77→79；有运行时 pass、无运行时 skip）
- [x] AC-6：`go build ./...` 与 `GOARCH=386 go build ./...` 通过（2026-12-15 本机均退出码 0）
- [x] AC-7：CI 在 ubuntu 上不因缺 Chromium 失败（skip 逻辑被断言）（2026-12-15 新增 `TestChromiumRequirementSkipDecision`，由现有 Linux 单测命令执行；未修改 workflow）

## 技术说明

- 场景表结构：`{name, page, setup, action, expect, timeout}`，每个场景自建 page 并在结束后关闭，避免相互污染。
- 性能采集排除首次导航预热（前 5 次丢弃）。
- selftest case 需幂等、可重复跑、不依赖网络。
- 若 Chromium 缺失：包级 `TestMain` 检测 `chromium109` 路径，缺失则设置 `t.Skip` 原因字符串（selftest 与 `go test` 都能看到）。

## 依赖与风险

- 依赖：SPEC-021…027 全部完成
- 风险：30 个场景在 Win7 x86 上可能因内存不足变慢 → 场景串行执行，不并行
- 风险：P95 目标在开发机上达标但在 Win7 上不达标 → 文档区分"开发机基线"与"Win7 待验证"，不伪造 Win7 数据

## 验证方式

```powershell
go test ./internal/browser/page -run TestFixtures -count=1 -v
for ($i=1; $i -le 20; $i++) { go test ./internal/browser/page -run TestFixtures -count=1 }
go test ./internal/browser/page -run TestPerf -count=1 -v
go build -trimpath -o dist\selftest_run.exe .\cmd\selftest_run
dist\selftest_run.exe
$env:GOARCH="386"; go build ./...
```

## 未决问题

- [x] CI 是否引入 Chromium 109 缓存（ubuntu job 下载成本 ~150MB/次）— 建议先用 self-hosted 或跳过（决定：不改 workflow；现有 Windows `e2e-browser` job 已用 `actions/cache@v4` 缓存 Chromium 109，Ubuntu job 不下载运行时，只运行纯逻辑 skip 判定单测）
- [x] P95 是否按"含 actionability 等待"统计（本票按不含显式 wait、含 actionability 计算）（决定：按此口径采集；`TestPerf` 与 `docs/browser-core-perf.md` 已注明）

## 实现记录

- 日期：2026-12-15
- 状态：已完成。依赖 SPEC-021…027 均为 `done`；SPEC-034…038 传输层已定稿，满足 2026-12-13 拆分决议的重测条件。
- 代码变更：
  - 新增 `internal/browser/page/perf_test.go`：`TestPerf` 经 `Manager.CoreEngine` 的新传输层（SPEC-034 browser 级 CDP + `sessionId` 路由）在本地 `form.html` 交替执行 click/fill；导航后每个动作各丢弃前 5 次预热，各采集 210 个有效样本；用 nearest-rank 法计算 P50/P95/P99 并断言 P95 < 150ms；同时校验点击事件计数和最终 fill 值，避免空测。
  - 新增 `internal/browser/page/chromium_requirement_test.go`，并将 `fixtures_test.go` 的 `requireChromium109` 改为调用纯函数 `chromiumRequirement`：缺运行时默认 skip、`W7H_REQUIRE_BROWSER=1` 时 fail、386 架构 skip；Linux CI 无 Chromium 也能断言该 skip 判定逻辑。
  - 新增 `internal/selftest/cases_v130.go` / `cases_v130_test.go`，注册 ST78（Chromium 109 启动）与 ST79（本地 loopback 页面经 core 引擎点击）；无 Chromium 或 386 返回 `StatusSkip`，不返回 `StatusFail`；同步更新 `internal/selftest/suite_test.go` 注释为 79 项。
  - 新增 `docs/browser-core-perf.md`：记录开发机硬件（AMD Ryzen 9 8940HX 16C/32T、31.2GB、Win11 10.0.26300、go1.20.14）、Chromium 109 revision 1070054、新传输层口径、性能结果与 20 轮 flake 统计；Win7 明确标注待验证。
  - 未修改产品生产代码、未新增依赖、未修改 `.github/workflows/`。
- 验证命令与结果：
  - `go test ./internal/browser/page -run TestFixtures -count=1`：30/30 通过；随后按 AC-2 连续 20 轮 `-count=1`（`W7H_REQUIRE_BROWSER=1`）：20/20 轮退出码 0，失败轮数 0，失败场景 0/600，flake 0%；单轮 15.78–16.92s，平均 16.21s，总耗时 324.27s。
  - `go test ./internal/browser/page -run TestPerf -count=1 -v`：PASS（28.85s）；click n=210，P50=63.30ms / P95=68.30ms / P99=76.36ms；fill n=210，P50=62.27ms / P95=73.73ms / P99=75.28ms；两项 P95 均 < 150ms。
  - `go test ./internal/tools -run TestBrowserToolsRegression -count=1 -v`：7/7 旧浏览器工具子用例通过（1.71s）；`go test ./internal/tools -run TestBrowser -count=1 -v` 亦全绿。
  - `go test ./internal/browser/page -run TestChromiumRequirementSkipDecision -count=1 -v`：PASS；`go test ./internal/selftest -run 'TestBrowserSmokeSkipDecision|TestReportWrite|TestExitCode' -count=1`：PASS。
  - `go build ./...`：退出码 0；`$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go vet -unsafeptr=false ./internal/browser/page ./internal/selftest`：退出码 0；`gofmt -l` 无输出；`git diff --check` 退出码 0；`GOOS=linux go test -c ./internal/browser/page` 编译通过。
  - 缺 Chromium 的 `TestFixtures` 实测（在仓库外临时目录运行已编译的 `page.test.exe`）：默认输出 `--- SKIP: TestFixtures` 且退出码 0，并打印运行时缺失原因；设置 `W7H_REQUIRE_BROWSER=1` 时输出 `--- FAIL: TestFixtures` 且退出码 1。
  - `selftest_run` 实测：`go build -trimpath -o dist\selftest_run.exe .\cmd\selftest_run` 后运行，`TOTAL=79`（原 77 + ST78/ST79）；有 Chromium 时 ST78/ST79 均 `pass`（719ms、1373ms），输出 `PASS=77 FAIL=1 SKIP=1 TOTAL=79`；在仓库外临时目录且无 `WIN7H_CHROMIUM109_DIR` 时 ST78/ST79 均 `skip`、未 `fail`，输出 `PASS=75 FAIL=1 SKIP=3 TOTAL=79`。两次运行的 `FAIL=1` 均为既有 ST64 环境问题：本机主机名“卡门卡斯特”含非 ASCII，`remote.CertHosts()` 将其放入证书 DNS 名后 `x509` 报 `cannot be encoded as an IA5String`；与 SPEC-028 改动无关，未顺手修改。
- 验收标准结果：
  - AC-1：`TestFixtures` 30/30，经 SPEC-033 交付，并在本次 20 轮重测中 600/600 场景通过。
  - AC-2：20 轮 `-count=1` 零失败，flake 0%，统计写入 `docs/browser-core-perf.md`。
  - AC-3：`docs/browser-core-perf.md` 含 P50/P95/P99、样本数 210、硬件信息；click P95 68.30ms、fill P95 73.73ms 均 < 150ms。
  - AC-4：`TestBrowserToolsRegression` 7/7 通过。
  - AC-5：selftest 项数 77→79，新增 ST78/ST79；无 Chromium 临时目录实测为 `skip` 而非 `fail`。
  - AC-6：amd64 与 386 的 `go build ./...` 均通过。
  - AC-7：Ubuntu CI 既有测试命令包含 `internal/browser/page`，新增 `TestChromiumRequirementSkipDecision` 断言缺 Chromium 的 skip 逻辑；未修改 workflow。
- CI 影响：待评估
  - 变更：新增 Windows-only `TestPerf`、跨平台 skip 判定单测 `TestChromiumRequirementSkipDecision`、selftest ST78/ST79 与 `TestBrowserSmokeSkipDecision`。
  - 命令与出处：`.github/workflows/ci.yml#test` 的 Linux 单测命令包含 `./internal/browser/page`，会运行 `TestChromiumRequirementSkipDecision`（不需要 Chromium）；Windows 全量 `go test ./...` 会运行 `TestPerf` 但缺 Chromium 时自动 skip；`.github/workflows/ci.yml#selftest` 的 `selftest_run` 自动包含 ST78/ST79，在无 Chromium 时 skip，在 `e2e-browser` 的 Win7 冒烟步骤（已 stage Chromium 109 到 `dist/chromium109`）会真实执行；`e2e-browser` 当前 `-run` 正则未包含 `TestPerf`。
  - 本地结果：以上本地命令均通过；未修改任何 workflow，未在 GitHub Actions 实际运行。
  - 影响范围：`internal/browser/page`、`internal/selftest`、`docs/browser-core-perf.md`；是否把 `TestPerf` 纳入 `e2e-browser` required 列表由阶段 `stage-ci` 统一评估。
