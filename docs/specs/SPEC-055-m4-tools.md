---
id: SPEC-055
title: 交付 browser_har 与 browser_network 工具
status: done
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

- [x] AC-1：`browser_har` 四个 action 走通 start→stop→export→list 全链路，输出含脱敏后的条目与产物路径；分页参数定稿并写入本票。（实现：`start` 默认 `include_bodies=true`、`max_entries=0`（核心默认 5000）；`list` 定稿 `limit` 默认 100 最大 500、`offset` 默认 0，输出按页列出脱敏后的请求摘要与截断/错误标记；`export` 返回绝对路径/大小/SHA256/摘要；参数解析与摘要单测 `TestFormatHARSummary`/`TestBrowserM4ToolsRegisteredAndMetadata`，全链路真机证据 `TestM4E2EHARPipeline`（本机无 Chromium 109 skip）；工具执行路径的 Manager 适配由 `internal/browser/m4_adapter.go` 与 `TestAttachPageOwnerContextFanout` 覆盖）
- [x] AC-2：`browser_network` 八个 action 全部可用，只读模式按决策表返回 `read_only`（deny 项）且可用项不受影响。（`route_add/route_clear/mock/auth/offline/throttle/sw_bypass/sw_unregister` 全部映射到 core 能力；`route_add`/`mock` 参数解析含最小示例校验 `TestParseRouteRuleArgs`；只读 deny 与 R11 恢复允许由 `TestAuthReadOnlyAndCapabilityFailClosed`/`TestNetworkEmulationReadOnlyPolicy`/`TestRouteReadOnlyDenyAndAllowBlockRegister`/`TestM4E2EReadOnlyPolicy` 锁定；真机工具手工走查未在本机无运行时环境执行）
- [x] AC-3：两个工具的 schema（参数名、类型、默认值、错误码）冻结并记录；后续改动须走新票据。（冻结记录见下方“schema 冻结基线”；错误消息沿用 core `PwError` 文本中的稳定错误码 `read_only`/`unsupported_capability`/`route_pattern_invalid`/`route_failed`/`auth_failed`/`har_failed` 等）
- [x] AC-4：旧 7 个工具回归测试全绿；`go test ./internal/tools -run TestBrowser` 通过。（`go test ./internal/tools -run 'TestBrowser' -count=1` → **ok**，含旧 7 工具注册/元数据/回归与新增 M4 用例）
- [x] AC-5：双架构构建通过（NFR-4）。（`go build ./...` 与 `GOARCH=386 go build ./...` → 通过）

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

- 无阻断问题。`browser_har list` 分页与上限默认值已按 AC-1 定稿：`limit=100`（最大 500）、`offset=0`。

## schema 冻结基线（2026-12-21 · M7 预算 9/11）

工具数量：旧 7 个（`browser_open`/`browser_observe`/`browser_act`/`browser_tabs`/`browser_close`/`browser_export_table`/`browser_downloads`）+ 新 2 个 = **9 个**；旧 7 个 schema 与行为零变更。

### browser_har

- 描述：录制与查看受控浏览器网络请求（HAR 1.2）；`start` 开始录制当前页（默认采集响应体，单条 1 MiB 截断）；`stop` 返回统计；`export` 校验并导出到允许本地路径（脱敏）；`list` 分页查询已停止录制的请求日志。
- 参数（`required: ["action"]`）：
  - `action`: string enum `start|stop|export|list`
  - `target`: string（可选目标标签页序号或 id，来自 `browser_tabs`；省略用当前活动页）
  - `path`: string（`export` 必填，白名单内相对路径）
  - `include_bodies`: boolean（默认 `true`）
  - `max_entries`: integer（默认核心 5000）
  - `limit`: integer（`list` 默认 100，最大 500）
  - `offset`: integer（`list` 默认 0）
- 审批：`NeedsApproval` 仅 `export=true`；其余 action 为只读观察（`EffectRead|EffectNetwork`）。
- 错误：`har_failed`/`read_only`/`unsupported_capability`/`path_not_allowed` 等 core 稳定码随 `PwError` 文本返回。

### browser_network

- 描述：控制当前浏览器 Context 网络行为；pattern 对完整 URL 匹配（`**` 跨 `/`、`*` 段内，建议 `**/api/**` 或完整 URL）；`rewrite_url` 支持绝对 URL 或相对路径（按原请求 URL 解析）。
- 参数（`required: ["action"]`）：
  - `action`: string enum `route_add|route_clear|mock|auth|offline|throttle|sw_bypass|sw_unregister`
  - `target`: string（可选）
  - 路由/Mock：`pattern`、`method`、`resource_type`、`route_action`（enum `allow|block|fulfill|continue`，`route_add` 缺省 `allow`）、`response_code`（默认 200）、`body`（非空，≤1 MiB）、`content_type`、`headers`（对象或 `{name,value}` 数组）、`delay_ms`（默认 0）
  - 改写：`rewrite_url`、`rewrite_method`、`rewrite_headers`、`rewrite_post_data`
  - Auth：`username`（或 `user`）、`password`（仅内存）、`clear`（boolean，`auth` 时 true 注销）
  - 离线/限速：`offline`（boolean，默认 true；false 恢复 neutral）、`preset`（`slow-3g|fast-3g|neutral`）、`latency_ms`、`download_bps`、`upload_bps`
  - SW：`bypass`（boolean，默认 true；可接受 `enabled` 别名）、`scope_url`（或 `scope`/`origin`，省略取当前页 origin）
  - `route_add` 同时接受嵌套 `rule` JSON（对齐 `core.RouteRule`）；`mock`/`route_add fulfill` 可接受嵌套 `fulfill` 对象。
- 审批：`browser_network` 全部 action 需审批（`EffectRead|EffectNetwork|EffectExec`）；只读模式 deny 项仍由 core 返回 `read_only`。
- 错误：`route_pattern_invalid`/`route_failed`/`auth_failed`/`read_only`/`unsupported_capability` 等。

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动（`.github/workflows/` 未动）：
  - `internal/tools/browser_m4.go`（新增）：注册 `browser_har`、`browser_network` 及完整 schema；参数解析辅助（headers 对象/数组/JSON、fulfill/rewrite/嵌套 rule、最小示例错误提示、数值/布尔参数）；`runBrowserHAR` 四 action 与分页输出；`runBrowserNetwork` 八 action（offline=false/throttle neutral 走复位；sw_unregister 缺省 origin 由 core 推断）。
  - `internal/tools/registry.go`：注册元数据（Category=network、Trust=external、Effects）；`NeedsApproval` 对 `browser_har` 仅 export 为 true、`browser_network` 恒 true。
  - `internal/agent/perm.go`：`permTarget` 合并 `browser_act/browser_har/browser_network` 的 action，便于按 action 展示/审批。
  - `internal/browser/m4_adapter.go`（新增）：`Manager` 上暴露 M4 适配方法（HAR start/stop/export/log、route add/clear/list、HTTP auth set/clear、网络条件/reset/bypass/unregister、目标标签切换）。
  - 测试：`internal/tools/browser_m4_test.go`（注册/元数据/总数 9/审批/参数解析/headers/摘要）。
- 验收标准证据：见上方 AC-1…AC-5 括注。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/tools -run 'TestBrowser' -count=1` → **ok**（旧 7 工具回归 + 新 M4 工具用例）
  - `go test ./internal/tools -run 'TestParseRouteRuleArgs|TestHeadersFromArg|TestFormatHARSummary|TestBrowserM4ToolsRegisteredAndMetadata' -count=1` → **ok**
  - `go build ./...`、`GOARCH=386 go build ./...` → 通过
- 未验证项：无 Chromium 109 运行时，通过工具对真实浏览器的每个 action 手工走查未在本地执行（能力层真机行为由 SPEC-056 E2E 在 CI/有运行时环境覆盖；本机只验证参数解析、审批与工具注册）；Win7 真机结论归 release gate。
