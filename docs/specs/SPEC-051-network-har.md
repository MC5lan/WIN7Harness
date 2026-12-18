---
id: SPEC-051
title: 支持网络采集与 HAR 1.2 生成导出
status: draft
priority: P1
depends-on: [SPEC-049, SPEC-050]
source:
  - docs/browser-core-requirements.md#FR-4.1
  - docs/browser-playwright-core-construction.md#M4-01
  - docs/browser-playwright-core-construction.md#M4-02
  - docs/browser-playwright-core-construction.md#M4-03
  - docs/browser-playwright-core-construction.md#M4-04
  - docs/browser-core-m4-plan.md
owner: unassigned
---

# SPEC-051: 支持网络采集与 HAR 1.2 生成导出

## 背景

运维/CI 场景要求失败可复现（需求 §2），安全/合规要求 HAR 无明文凭据。现有 `Network` 域从未启用，采集、聚合、HAR 1.2 生成与导出全部从零建。访谈 ③ 已定：显式开启、作用域单 page、响应体默认采集、单条 1 MiB 上限。

## 范围

- 包含：
  - 新建 `internal/browser/page/har.go`（采集器 + 事件聚合）与 `internal/browser/core/har.go`（`HAROptions/HARResult/HARRecorder` 类型与能力位）；复用 `cdp.Session`（SPEC-034）与 `frame_events.go` 分发模式。
  - 显式 start/stop：按该 page 的 root session 与全部 OOPIF session 启用 `Network` 域；entries 标注 frameId；stop 或 page 关闭时结束录制。
  - 事件聚合：`requestWillBeSent / responseReceived / loadingFailed / loadingFinished` 与重定向链；事件队列有界（SPEC-044 慢消费者隔离模式）；单次录制 entries 上限（默认 5000，可配置，超限丢最旧并计数告警）。
  - 响应体：`Network.getResponseBody`，单条 1 MiB 上限，超限截断并记 `_w7hTruncated` 元数据；文本直存、二进制 base64。
  - HAR 1.2 生成：`log{version, creator, pages, entries}`、timings、`_resourceType`；写入前过 SPEC-050 脱敏引擎。
  - 导出：路径必须通过 SPEC-042 `AuthorizeLocalPath` 白名单，经 `SaveUserArtifact` 落盘并写审计；沿用既有防覆盖语义。
- 不包含：
  - `browser_har` 工具（SPEC-055）。
  - HAR 保留期清理（归 M6，需求 Q5）。
  - 请求拦截/Mock（SPEC-052）。
  - WebView2（ADR-009：`unsupported_capability`）。

## 验收标准

- [ ] AC-1：显式 start/stop 语义成立；未 start 即 stop、重复 start 返回结构化错误；停止/关闭后采集终止且事件订阅清理干净。
- [ ] AC-2：事件聚合覆盖成功、失败、重定向链三类条目，timings 与 `frameId` 齐全；事件队列有界、entries 达上限后丢最旧并计数告警，不阻塞 reader。
- [ ] AC-3：响应体默认采集，超 1 MiB 截断并带 `_w7hTruncated`；文本与二进制（base64）两种形态都正确落盘。
- [ ] AC-4：生成的 HAR 通过自研 HAR 1.2 校验器（必填字段、数值类型、条目数与采集记录一致）；写入前脱敏，样例流经 NFR-6 grep 零命中。
- [ ] AC-5：导出路径越界（白名单外、`..`、符号链接/联接逃逸）被拒绝并写审计；合法导出记录产物与审计。
- [ ] AC-6：只读模式允许采集与导出（被动能力）；未声明 M4 能力位的引擎 fail closed 返回 `unsupported_capability`。

## 技术说明

- 先写失败测试：假 transport 回放事件流，断言 entries/timings/重定向链、body 截断、entries 上限、未 start 报错。
- `Fetch` 域同时启用时对 `Network` 事件时序的影响在 SPEC-052 处理（无规则不启用 Fetch），本票不假设二者并存。
- 端到端真实浏览器用例归 SPEC-056；本票验收以假 transport 单测 + 最小真机冒烟为准。

## 依赖与风险

- 依赖：SPEC-049（矩阵结论：`Network.enable/getResponseBody`）、SPEC-050（脱敏）、SPEC-042（路径白名单/审计，已 done）。
- 风险：网络事件量远超既有域——有界队列与 entries 上限是硬约束；`getResponseBody` 在导航后可能不可得，失败条目记 `_w7hBodyError` 而非中断导出。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestHAR|TestHar' -race -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 未决问题

- 无阻断问题。entries 上限默认 5000 与队列容量沿 SPEC-044 量级，SPEC-049 矩阵结论如显示更保守的 `maxResourceBufferSize` 约束则按实测调整。
