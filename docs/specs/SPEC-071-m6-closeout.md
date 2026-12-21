---
id: SPEC-071
title: 完成 M6 收尾：能力声明、selftest ST86/ST87、文档与 CI 一致
status: draft
priority: P2
depends-on: [SPEC-070]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-071: 完成 M6 收尾：能力声明、selftest ST86/ST87、文档与 CI 一致

## 背景

M2–M5 收尾要求能力声明、自检入口、限制说明与用户文档同步。M6 按同口径收口，汇总 dev gate（trace 可开 + diff 命中 + 失败一键归档）、CI 真机补跑与文档证据。

## 范围

- 包含：
  - 能力位复核：`chromium109` 声明 `CapabilitiesM2..M6`；WebView2/未声明引擎对 M6 扩展接口与失败自动归档扩展保持 fail closed/旧行为（测试复核）。
  - selftest：新增 ST86（浏览器核心 M6 Trace 与视觉回归冒烟）与 ST87（浏览器核心 M6 录屏与失败自动归档冒烟），归入 `internal/selftest/cases_v134.go`；无 Chromium 109 时 `StatusSkip` 并打印原因；总数 85→87；`cases_v133_test.go` 改为下限兼容，新增 `cases_v134_test.go` 精确断言 87；同步 `suite_test.go` 注释与 webchat/README/GUIDE/win7-validation 数字。
  - 文档同步：`docs/browser-core-m6-plan.md` 口径已落盘；`SPEC-065..071` 状态/AC/实现记录；`docs/specs/browser-core-index.md` 状态行/票据表/覆盖表/就绪表/变更记录；`docs/browser-core-requirements.md` §4.3 追加 M6 计划注记（不改 FR 原文，§6.1 保留策略注记如适合）；`docs/browser-core-decisions.md` 追加 ADR-011（M6 口径）+ ADR-007 状态更新备注 + M6 实测补充证据；`known-limitations.md`（WebView2 M6 缺口、Win7 未验证、截图像素不脱敏、WebM 需外部 ffmpeg/未内置、1080p/60s 未测、最小 HAR 回退、20 轮 `-race` 未执行）；`GUIDE.md`/`CHANGELOG.md`（M6 API/限制/自检 87）；`docs/win7-validation.md` 自检数。
  - CI：将 `TestM6E2E*` 纳入 `e2e-browser` 的 `-run`/`$required` 零 Skip 门禁，在 `docs/ci-reviews.md` 记录 `CI-20261221-04`（含 workflow 哈希与最终 run 全绿证据）；真实 Chromium 109.0.5414.0 上补跑通过并回填首跑/修复/复跑证据。
- 不包含：
  - 任何新能力实现（回原票修）。
  - M7 内容。
  - Win7 真机验证（release gate，ADR-006）；20 轮 `-race` 稳定性压测不冒充已执行；1080p/60s 帧率/磁盘基线不冒充已测。

## 验收标准

- [ ] AC-1：能力位声明与实测一致：`chromium109` 下 M6 能力可用；WebView2/未声明引擎对全部 M6 接口返回 `unsupported_capability` 且失败归档旧行为不变，无静默降级。
- [ ] AC-2：selftest 新增 ST86/ST87，无 Chromium 时 skip 而非 fail；总数 87 与文档/前端文案一致；在 staged Chromium 109 环境下自检通过（CI 日志回填）。
- [ ] AC-3：文档四处（known-limitations / GUIDE / CHANGELOG / index）与实际能力一致；需求文档 §4.3 注记已加且 FR 原文未改；decisions 追加 ADR-011/M6 证据且 ADR-007 状态定稿。
- [ ] AC-4：dev gate 汇总达成：Trace 可打开且脱敏、Screencast 帧序列/索引有效且可播放、视觉回归 1px 改动可检出/审批更新、失败自动归档 screenshot+trace+video+HAR、双架构构建、`TestM6E2E*` 真实 Chromium 109 全 PASS、旧 9 工具与 M2–M5 回归、`scripts/check.py` 通过（CI build job 或本地）。
- [ ] AC-5：CI 评审记录落盘 `docs/ci-reviews.md`（`CI-20261221-04`），workflow 仅按最小增量纳入 M6 E2E 并保留零 Skip 门禁；真实 CI run 全绿证据回填。
- [ ] AC-6：Win7 相关结论标记 `deferred: release gate`（ADR-006），不声称 Win7 达标；20 轮 `-race` 与 1080p/60s 未执行/未测如实记录。

## 技术说明

- `cases_v133_test.go` 当前精确断言 85；新增 ST86/ST87 后调整为下限兼容，`cases_v134_test.go` 精确断言 87 与 ST86/ST87 名称/run 非空。
- CI 评审按 M4/M5 先例做最小增量（`-run` 正则追加 `|TestM6E2E`，`$required` 追加三个顶层用例名），不新增 job、不改 job name/触发器/权限/超时。
- 真实 CI 首跑如暴露测试缺陷，按票据修复并在实现记录保留首跑/修复/复跑证据。

## 验证方式

```powershell
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
go test ./... -count=1 -timeout 15m
python scripts/check.py
```
