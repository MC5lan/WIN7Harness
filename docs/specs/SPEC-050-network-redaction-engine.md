---
id: SPEC-050
title: 建立网络脱敏引擎（共享契约）
status: done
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

- [x] AC-1：`internal/browser/redact` 为独立包且 `go list -deps` 不含 `net/http`、`internal/browser/cdp`、`internal/browser/chromium`、`internal/tools`。
- [x] AC-2：`page/artifacts.go` 改引共享包后，SPEC-027 失败产物既有测试全部不退化。
- [x] AC-3：表驱动单测覆盖 §6.3 全部字段（含大小写变体、header 名与 JSON body 键、URL query），`-race` 通过。
- [x] AC-4：样例事件流（含 `Authorization`/`Set-Cookie`/token/secret/password 字段与 query 参数）经引擎处理后，按 NFR-6 关键字 grep 零命中。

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

## 实现记录

- 日期：2026-12-18
- 状态：**done**（开票时 front matter 为 `draft` 与索引「待开工」不一致；用户显式指定本票并确认继续，依赖 SPEC-049 已 done、无阻断未决问题，据此按正常流程推进，索引已同步）
- 代码改动（`.github/workflows/` 未动）：
  - `internal/browser/redact/redact.go`（新增）：共享脱敏包——`Text`（原 `page.redactSensitiveText` 原样迁移，SPEC-027 语义不变）、`URL`（Text 基础上补齐 query 中任意 `*token*/*secret*/*password*` 键，幂等）、`Header`/`Headers`（§6.3 必删 header 名，大小写不敏感，副本返回）、`JSON`（敏感键值整体替换、非敏感字符串仍过 Text、`json.Number` 保留、解析失败退化 Text、`SetEscapeHTML(false)` 保持 URL 可读）、`DOMExcerpt`（原 `redactDOMExcerpt`+`redactDOMNode` 迁移，沿用 `golang.org/x/net/html` 解析器，不回退正则）、`IsSensitiveKey`/`IsSensitiveQueryKey`（精确 4 字段 + token/secret/password 子串；query 额外 sign/key 子串）。包文档写明 HAR/请求日志/审计/Auth 四类接入点的统一入口。
  - `internal/browser/page/artifacts.go`：删除 5 条正则与 `redactSensitiveText`/`redactDOMExcerpt`/`redactDOMNode`/`htmlAttr`/`removeHTMLAttr`，全部调用改引 `redact.Text`/`redact.DOMExcerpt`（约 -130 行）。
  - `internal/browser/page/download.go`：2 处调用改引 `redact.Text`。
  - `internal/browser/redact/redact_test.go`（新增）：表驱动覆盖 §6.3 全部字段与大小写变体、`TestNFR6SampleEventStreamZeroHits`（样例事件流植入 14 个敏感值，输出零命中 + `bearer|basic\s+token` 形态扫描零命中 + 非敏感保留标记防假通过）、`TestConcurrentRedaction`（-race）、`TestPackageDeps`（AC-1 依赖断言）。
- 验证命令与结果（Windows 开发机，全部实际执行）：
  - `go test ./internal/browser/redact/... -race -count=1` → **ok**（AC-3/AC-4，含依赖断言与样例扫描）
  - `go test ./internal/browser/page -run 'TestArtifacts|TestFailure' -race -count=1` → **ok**（AC-2，SPEC-027 失败产物测试全部不退化）
  - `go test ./internal/browser/page/ -count=1`（page 包全量） → **ok**
  - `go build ./...` → 通过；`go vet ./internal/browser/page/ ./internal/browser/redact/` → 无告警（`go vet ./...` 仅报 `internal/win32` 既有 unsafe.Pointer 提示，与本票无关且 CI 使用 `-unsafeptr=false`）
  - `go list -deps ./internal/browser/redact` → 违禁包计数 **0**，依赖闭包中唯一仓库包为 redact 自身（AC-1）
- 设计说明：本包依赖闭包含 `golang.org/x/net/html`（非标准库）——技术说明明确要求 HTML 解析沿用 SPEC-027 解析器、不得回退正则拼接，且 AC-1 的硬性清单只排除 `net/http` 与仓库包；该依赖为 go.mod 既有直接依赖（`golang.org/x/net v0.35.0`），未新增模块依赖。
- CI 影响：**待评估**。
  - 变更：新增 `internal/browser/redact` 包及其测试（新目录、新测试面）。
  - 命令与出处：票据验证命令 `go test ./internal/browser/redact/... -race -count=1` 本地全绿；CI 现行命令（`.github/workflows/ci.yml`）——`go test ./... -count=1 -timeout 15m`（ci.yml:184）已自动覆盖新包；带 `-race` 的白名单命令（ci.yml:176）未列 `./internal/browser/redact/...`，新包目前只在无 `-race` 的全量档运行。
  - 本地结果：见上，全部退出码 0。
  - 影响范围：若阶段收口希望新包纳入 race 白名单，由 `stage-ci` 评估是否把 `./internal/browser/redact/...` 加入 ci.yml:176 的命令；本技能不改 workflow。
- 未覆盖项：真实 Chromium E2E 的 `/secure` 样例扫描归 SPEC-056（M4-13）；HAR/日志/审计/Auth 四类接入点的实际接线分别归 SPEC-051/052/053/055。
