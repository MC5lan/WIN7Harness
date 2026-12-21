---
id: SPEC-064
title: 完成 M5 收尾：能力声明、selftest 与文档一致
status: draft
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
  - CI：将 `TestM5E2E*` 纳入 `e2e-browser` 的 `-run`/`$required` 零 Skip 门禁，在 `docs/ci-reviews.md` 记录 CI 评审（`CI-20261221-03` 或按实际），在真实 Chromium 109.0.5414.0 上补跑通过并回填证据；记录 workflow 哈希与提交。
- 不包含：
  - 任何新能力实现（回原票修）。
  - M6/M7 内容。
  - Win7 真机验证（release gate，ADR-006）；20 轮 `-race` 稳定性压测不冒充已执行。

## 验收标准

- [ ] AC-1：能力位声明与实测一致：`chromium109` 下 M5 能力可用；WebView2/未声明引擎对全部 M5 接口与 `ContextOptions` 新字段返回 `unsupported_capability`，无静默降级。
- [ ] AC-2：selftest 新增 2 个 case（ST84/ST85），无 Chromium 时 skip 而非 fail；总数 85 与文档/前端文案一致；在 staged Chromium 109 环境下自检通过（CI 日志回填）。
- [ ] AC-3：文档四处（known-limitations / GUIDE / CHANGELOG / index）与实际能力一致；需求文档 §4.3 注记已加且 FR 原文未改；decisions 追加 M5 证据。
- [ ] AC-4：dev gate 汇总达成：Cookie/StorageState 跨 Context 复用、仿真截图/时区/地理位置/权限、双架构构建、`TestM5E2E*` 真实 Chromium 109 全 PASS、`TestBrowser` 旧工具回归、`scripts/check.py` 通过（CI build job 或本地）。
- [ ] AC-5：CI 评审记录落盘 `docs/ci-reviews.md`，workflow 仅按最小增量纳入 M5 E2E 并保留零 Skip 门禁；真实 CI run 全绿证据回填。
- [ ] AC-6：Win7 相关结论标记 `deferred: release gate`（ADR-006），不声称 Win7 达标；20 轮 `-race` 未执行如实记录。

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
