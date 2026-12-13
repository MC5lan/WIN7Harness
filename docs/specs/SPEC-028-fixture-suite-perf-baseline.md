---
id: SPEC-028
title: 交付 30 个 fixture 场景与性能基线
status: draft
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
- [ ] AC-2：连续 20 轮 `-count=1` 重跑，失败轮数 ≤0（flake 0%），且报告中给出统计 → **传输层定稿后重测**
- [ ] AC-3：`docs/browser-core-perf.md` 含 P50/P95/P99 与样本数、硬件信息；P95 < 150ms → **传输层定稿后重测**
- [x] AC-4：`internal.tools` 的 7 个浏览器工具回归用例全通过（NFR-5）→ **M2 前置**（由 SPEC-033 交付，2026-12-13 `TestBrowserToolsRegression` 7/7 复核通过）
- [ ] AC-5：`selftest_run` 总数增加且新 case 在无 Chromium 环境返回 `skip` 而非 `fail`
- [ ] AC-6：`go build ./...` 与 `GOARCH=386 go build ./...` 通过
- [ ] AC-7：CI 在 ubuntu 上不因缺 Chromium 失败（skip 逻辑被断言）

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

- [ ] CI 是否引入 Chromium 109 缓存（ubuntu job 下载成本 ~150MB/次）— 建议先用 self-hosted 或跳过
- [ ] P95 是否按"含 actionability 等待"统计（本票按不含显式 wait、含 actionability 计算）
