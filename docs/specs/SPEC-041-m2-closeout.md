---
id: SPEC-041
title: 完成 M2 收尾：能力声明、CI 与文档一致性
status: draft
priority: P2
depends-on: [SPEC-040]
source:
  - docs/browser-core-requirements.md#NFR-4
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-m2-plan.md#WP7-收尾0075d
  - docs/browser-core-m2-plan.md#2-3-implementation-path-的三处不一致M2-按本表执行
owner: unassigned
---

# SPEC-041: 完成 M2 收尾：能力声明、CI 与文档一致性

## 背景

M2 的四块能力在 Chromium 109 上成立，不等于在 WebView2 上也成立（ADR-008：x86 Win7 走 WebView2）。如果不显式声明能力缺口，调用方会以为"上下文隔离在 Win7 x86 上也能用"，然后在真机上拿到难以定位的失败。

同时，`docs/browser-core-implementation-path.md` 有三处把规划当成既成事实（`:55`、`:267`、`:268`），M2 收尾是修正它们的最佳时点。

## 范围

- 包含：
  - WebView2 侧对 Context / OOPIF / closed shadow 返回 `unsupported_capability`
  - CI：`e2e-browser` job 覆盖 M2 用例，skip 逻辑被断言
  - selftest 新增至少 2 个浏览器核心冒烟 case
  - 文档修正：implementation-path 三处 + `cmd/cdp_probe/matrix.go` 文案
  - ADR 追加实测证据、`known-limitations.md`、`GUIDE.md`、`CHANGELOG.md`
- 不包含：M3–M7 能力、SPEC-028 AC-2/AC-3 的重测

## 验收标准

- [ ] AC-1：WebView2 环境下调用 Context 隔离 / OOPIF / closed shadow 返回 `unsupported_capability`，消息说明"该能力需要 chromium109"，不静默降级
- [ ] AC-2：CI `e2e-browser` job 覆盖 SPEC-040 的 7 组用例；任一关键用例 skip 时 job 判红
- [ ] AC-3：selftest 新增 ≥2 个 case；无 Chromium 时返回 `skip` 而非 `fail`，`selftest_run` 总数增加
- [ ] AC-4：`docs/browser-core-implementation-path.md` 的 `:55`、`:267`、`:268` 按实测现状改写（`cdp/conn.go` 已建、`webview2/` 不属 M2、`page/manager.go`/`page/events.go` 的落点描述对齐）
- [ ] AC-5：`cmd/cdp_probe/matrix.go` 的文案更新为"M2 已由 `internal/browser/cdp` 接管"，并重新生成两份矩阵文档；不得只改 md
- [ ] AC-6：`docs/browser-core-decisions.md` 追加 ADR-004 的补充证据；`known-limitations.md` 记录 Win7 真机未验证项与 WebView2 能力缺口
- [ ] AC-7：`go build ./...`、`GOARCH=386 go build ./...`、`python scripts/check.py` 通过
- [ ] AC-8：SPEC-028 仍保持 `draft`，本票不得代为勾选其 AC

## 技术说明

- selftest 版本文件按发布计划命名（当前最新 `cases_v129.go`，新文件疑似 `cases_v130.go`，以实际版本号为准）。
- 能力声明落在 core 契约层（引擎选择处），不新建 `internal/browser/webview2` 包。
- 文档修正只改描述，不改里程碑划分与工期。

## 依赖与风险

- 依赖：SPEC-040 全部通过
- 风险：矩阵文档由生成器产出，手改会被覆盖——必须改生成器再重新生成
- 风险：selftest 在无 Chromium 的 Linux CI 上若写成 fail，会打断现有流水线——必须 skip

## 验证方式

```powershell
go test ./... -count=1 -timeout 15m
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
python scripts/check.py
go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html
```

## 未决问题

- [ ] selftest 新文件的版本号——影响：文件命名；由发布计划确认
