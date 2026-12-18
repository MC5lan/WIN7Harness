---
id: SPEC-050
title: 建立网络脱敏引擎（共享契约）
status: draft
priority: P1
depends-on: [SPEC-049]
source:
  - docs/browser-core-requirements.md#NFR-6
  - docs/browser-core-m4-plan.md
  - docs/browser-playwright-core-construction.md#M4-05
owner: unassigned
---

# SPEC-050: 建立网络脱敏引擎（共享契约）

## 背景

需求 §6.3 要求 HAR、请求日志、审计与凭据字段在**生成时**强制脱敏（不是导出时），NFR-6 以"样例 HAR 扫描零命中"为验收。M1 的失败产物已有 `page/artifacts.go` 的 `redactSensitiveText`（SPEC-027），但它是 DOM 摘要专用，未覆盖网络侧的 headers/cookies/JSON body 键。M3 的共享契约先例（SPEC-042）证明"策略先行、能力票复用"的拆法可行，本票是 M4 的同型契约票。

## 范围

- 包含：
  - 新建 `internal/browser/redact` 包，只依赖标准库（遵守 ADR-003 依赖方向）。
  - 从 `page/artifacts.go` 提炼 `redactSensitiveText` 及 HTML/URL 处理为共享函数；既有调用改引共享包，行为不变。
  - 补齐需求 §6.3 网络侧必删清单：`Authorization`、`Cookie`、`Set-Cookie`、`X-Auth-Token`、任意 `*token* / *secret* / *password*` 键（header 名与 JSON body 键，大小写不敏感）、URL query 中 `token / sign / key`。
  - 表驱动单测覆盖全部必删字段 + NFR-6 的 grep 验收（构造含敏感字段的样例事件流，输出后按关键字扫描零命中）。
  - 为 HAR 写入、请求日志输出、审计事件、Auth 凭据四类接入点预留统一入口。
- 不包含：
  - HAR 采集器与 HAR 1.2 格式（SPEC-051）。
  - "保留原文"模式或脱敏白名单——不提供，脱敏不可关闭。
  - SPEC-027 既有脱敏行为的任何语义变化（只允许实现位置迁移）。

## 验收标准

- [ ] AC-1：`internal/browser/redact` 为独立包且 `go list -deps` 不含 `net/http`、`internal/browser/cdp`、`internal/browser/chromium`、`internal/tools`。
- [ ] AC-2：`page/artifacts.go` 改引共享包后，SPEC-027 失败产物既有测试全部不退化。
- [ ] AC-3：表驱动单测覆盖 §6.3 全部字段（含大小写变体、header 名与 JSON body 键、URL query），`-race` 通过。
- [ ] AC-4：样例事件流（含 `Authorization`/`Set-Cookie`/token/secret/password 字段与 query 参数）经引擎处理后，按 NFR-6 关键字 grep 零命中。

## 技术说明

- 脱敏在生成时执行意味着：HAR/日志/审计在写入或输出前调用本包，任何中间结构不得保留明文（需求 §6.3"避免中间文件残留"）。
- HTML 解析沿用 SPEC-027 复审引入的解析器方式，不得回退到正则拼接。

## 依赖与风险

- 依赖：SPEC-049 定稿的错误码清单（本包不新增错误码，仅函数库）。
- 风险：字段清单遗漏导致 NFR-6 扫描命中——以 §6.3 表为唯一清单来源，新增字段须先改需求文档。

## 验证方式

```powershell
go test ./internal/browser/redact/... -race -count=1
go test ./internal/browser/page -run 'TestArtifacts|TestFailure' -race -count=1
```

## 未决问题

- 无阻断问题。`*token*` 等通配的误伤范围（例如业务字段名含 token）按保守脱敏执行，误伤不构成缺陷。
