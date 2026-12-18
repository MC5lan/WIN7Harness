---
id: SPEC-055
title: 交付 browser_har 与 browser_network 工具
status: draft
priority: P1
depends-on: [SPEC-051, SPEC-052, SPEC-053, SPEC-054]
source:
  - docs/browser-playwright-core-construction.md#M4-12
  - docs/browser-core-m4-plan.md
  - docs/browser-core-requirements.md#NFR-5
  - docs/browser-core-requirements.md#NFR-8
owner: unassigned
---

# SPEC-055: 交付 browser_har 与 browser_network 工具

## 背景

访谈 ⑥ 已定 M4 工具面：新增两个工具、总数 7→9、记入 M7 工具冻结预算。工具是 core 能力（SPEC-051..054）对模型 Agent 的唯一暴露面，schema 需在本票冻结要点。

## 范围

- 包含：
  - `browser_har`：`{action: start/stop/export/list, target?, path?, include_bodies?}`；`list` 为请求日志查询（分页与上限参数本票定稿）。
  - `browser_network`：`{action: route_add/route_clear/mock/auth/offline/throttle/sw_bypass/sw_unregister, target?, ...}`；每个 action 的只读行为按 SPEC-049 决策表。
  - 落点 `internal/tools/browser.go`；错误输出沿用 `code + target/page/frame` 结构化字段（NFR-8）。
  - schema 冻结记录写入本票（M7 工具预算记 9/11）。
- 不包含：
  - 旧 7 个工具的任何参数或行为变化（NFR-5）。
  - core 层能力实现（归 SPEC-051..054，本票只做路由与参数映射）。
  - M7 的 11 个 Agent 工具 schema 终稿。

## 验收标准

- [ ] AC-1：`browser_har` 四个 action 走通 start→stop→export→list 全链路，输出含脱敏后的条目与产物路径；分页参数定稿并写入本票。
- [ ] AC-2：`browser_network` 八个 action 全部可用，只读模式按决策表返回 `read_only`（deny 项）且可用项不受影响。
- [ ] AC-3：两个工具的 schema（参数名、类型、默认值、错误码）冻结并记录；后续改动须走新票据。
- [ ] AC-4：旧 7 个工具回归测试全绿；`go test ./internal/tools -run TestBrowser` 通过。
- [ ] AC-5：双架构构建通过（NFR-4）。

## 技术说明

- schema 可在能力票完成前先行起草，但实现收口依赖 SPEC-051..054 全部 done。
- 工具层先检查引擎能力位，WebView2 下统一 `unsupported_capability`（fail closed，不进 core）。
- `list` 的分页默认值建议 `{limit: 100, offset: 0}`，定稿时复核。

## 依赖与风险

- 依赖：SPEC-051..054（能力）、SPEC-049（决策表）、`internal/tools` 既有注册模式。
- 风险：schema 后续变动破坏 M7 冻结——本票 AC-3 的记录即冻结基线。
- 风险：`route_add` 参数结构（fulfill/rewrite 嵌套）过肥导致模型误用——参数校验错误消息需给出最小可用示例。

## 验证方式

```powershell
go test ./internal/tools -run 'TestBrowser' -count=1
go test ./internal/tools -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

真实浏览器手工/半自动走查两个工具的每个 action（完整 E2E 归 SPEC-056）。

## 未决问题

- 无阻断问题。`browser_har list` 分页与上限默认值在实现时按 AC-1 定稿。
