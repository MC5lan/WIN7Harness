---
id: SPEC-057
title: 完成 M4 收尾：能力声明、selftest 与文档一致
status: draft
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

- [ ] AC-1：能力位声明与实测一致：`chromium109` 下 M4 能力可用；WebView2 及未声明引擎对全部 M4 调用返回 `unsupported_capability`，无静默降级。
- [ ] AC-2：selftest 新增 ≥2 个 case；无 Chromium 时返回 `skip` 而非 `fail`；selftest 总数与文档一致。
- [ ] AC-3：文档四处（known-limitations / GUIDE / CHANGELOG / index）与实际能力一致；需求文档 §4.3 注记已加且 FR 原文未改。
- [ ] AC-4：dev gate 汇总达成（m4-plan §6 九条逐条对照）：HAR 校验、Mock、401、双构建、`TestM4 -race -count=20` 零失败、只读决策表全量执行、工具 9/9 回归。
- [ ] AC-5：CI 影响已记入 `docs/ci-reviews.md` 待评估清单，workflow 未被本票修改。
- [ ] AC-6：Win7 相关结论标记 `deferred: release gate`（ADR-006），不声称 Win7 达标。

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

- 无阻断问题。selftest 版本文件名以开工时仓库实际为准。
