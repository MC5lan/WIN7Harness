---
id: SPEC-076
title: M7 Agent 工具与权限：10 个高层 browser_* 工具、稳定 schema、审批与只读矩阵
status: done
priority: P1
depends-on: [SPEC-072, SPEC-074]
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#FR-7.4
  - docs/browser-core-requirements.md#FR-7.5
  - docs/browser-playwright-core-construction.md#M7-08
  - docs/browser-playwright-core-construction.md#M7-09
  - docs/browser-playwright-core-construction.md#M7-10
owner: unassigned
---

# SPEC-076: M7 Agent 工具与权限：10 个高层 browser_* 工具、稳定 schema、审批与只读矩阵

## 背景

FR-7.4/M7-08 要求模型可通过高层工具完成 context 管理、查找/断言、上传/下载/PDF、存储/仿真/Trace 与场景运行；M7-09 要求稳定 schema（元素引用、context/page ID、超时、错误码）；M7-10 要求只读/白名单/上传下载路径/危险动作确认。现有 `browser_act`/`browser_network` 复用不改 schema；新增 10 个工具后浏览器工具总数 9→19（ADR-012 更新旧 9/11 预估口径）。

## 范围

- 包含：
  - `internal/browser/m7_adapter.go`：Manager M7 适配：命名隔离 Context 管理、活动页同步、`M7Find`（可选 core `ElementFinder` 或 Manager/core 查询，返回 context_id/page_id/count/matches + ref/nth）、`M7Upload`/`M7Download`/`M7PDF`、存储/仿真/权限/Trace/录制/视觉/监控调用、`M7Run`（调用 runner，将 report_dir 临时加入 cfg 白名单或使用独立引擎配置）。
  - `core`：可选 `ElementFinder` 接口（若浏览器 `browser_find` 需要）及 page 实现；`core/fake` 可选用。若采用 Manager 侧查询，保持接口最小。
  - `internal/tools/browser_m7.go`（可拆多文件）：注册 `browser_context`、`browser_find`、`browser_expect`、`browser_upload`、`browser_download`、`browser_pdf`、`browser_storage`、`browser_emulate`、`browser_trace`、`browser_run`；稳定参数名（`locator`/`nth`/`context_id`/`timeout_ms` 等），输出包含 `context_id`/`page_id`（如适用）与结构化结果；错误使用稳定 core 错误码。
  - `internal/tools/registry.go`：`defaultToolMeta` 增加 10 个工具分类/影响面/Trust；`NeedsApproval` 按 action 细分（上传、下载、PDF、storage 写、trace/visual 写文件、run、context close? 等）；旧工具审批不变。
  - `internal/agent/toolset.go`：core profile 在浏览器启用时额外放行 `browser_find`/`browser_expect`（连同旧 5 个）；full profile 展示全部；`tool_search`/`tool_load` 可加载其余新工具。
  - `internal/agent/perm.go`：`permTarget`/`permDetail` 覆盖新工具（action/locator/path/context_id 等，不泄漏 password/文件内容）；审批走 `authorizeToolCall`，`PreApproved` 防重复弹窗；工具内部写动作在只读模式返回 `read_only`/中文只读错误。
  - 测试：`internal/tools/browser_m7_test.go`（注册/schema/JSON/审批矩阵/只读拒绝/参数校验/错误码/旧工具 schema 不变/计数 19）、`internal/agent` 工具集/权限映射测试、`internal/tools/browser_m4_test.go` 计数 9→19；真机工具 E2E 由 SPEC-077 覆盖。
- 不包含：
  - 真机 20 场景（SPEC-077）；selftest/文档收尾（SPEC-078）。

## 验收标准

- [x] AC-1：10 个新工具全部注册、Category=network、非 planSafe、Schema 为合法 JSON object、描述非空；旧 9 工具 schema/审批行为测试保持通过；`builtinNames` 中 `browser_*` 计数 19。
- [x] AC-2：`browser_context` create/use/list/close 可用；create 支持 viewport/locale/timezone/UA/accept-language/platform/color-scheme/reduced-motion/permissions/geolocation/cpu-throttling/storage_state；输出 context_id/page_id；切换活动页后旧 `browser_open/observe/act/tabs` 与新工具共享页面。
- [x] AC-3：`browser_find` 返回 count/matches（ref/nth/tag/text/value/visible/enabled/checked 等，限制 50 条）；`browser_expect` 覆盖 7 类断言 + match 模式 + nth，复用 `runner.EvaluateExpectation` 语义。
- [x] AC-4：`browser_upload`（FileUploader）、`browser_download`（DownloadPage，支持 download/list/configure）、`browser_pdf`（PDFPrinter）遵守路径白名单/只读/确认；`browser_storage`（cookie/localStorage/sessionStorage/storageState 导入导出文件）；`browser_emulate`（viewport/UA/geo/timezone/locale/media/cpu/permissions/device preset/reset）；`browser_trace`（trace start/stop/export、video start/stop/export、visual capture/compare/approve、har? 复用 browser_har）；`browser_run`（run/validate/list，支持 inline 场景与工作区内文件，报告目录落盘）。
- [x] AC-5：权限矩阵测试覆盖各写/读 action 的 `NeedsApproval`；只读模式拒绝 upload/download/PDF/storage 写/trace 导出/visual 审批/run，允许 find/expect/trace start/stop/context list 等；确认通道缺失时拒绝；`permTarget`/`permDetail` 对每个新工具输出合理内容且不含密码/敏感值。
- [x] AC-6：core profile 默认工具定义包含 `browser_find`/`browser_expect` 且仅在浏览器启用时；full profile 含全部 19 个 browser 工具；`tool_load` 可加载非 core 新工具。
- [x] AC-7：`gofmt` 干净，`go test ./internal/tools ./internal/agent ./internal/browser -run 'TestBrowserM7|TestBrowser|TestAgent|TestCore'` 通过；双架构构建通过。

## 技术说明

- 参数别名兼容：`browser_find` 接受 `locator`（别名 `selector`）；`browser_expect` 接受 `assertion`（别名 `expect`/`type`）与 `expected`（别名 `value`）；`nth` 0 基（负数从末尾）；超时 `timeout_ms` 默认 5000（工具级上限 120000）。
- 写动作统一前置 `m7WriteGate(ctx,bcfg,desc)`：`Mode != interactive` 返回中文只读拒绝（错误含 `read_only` 该怎么说？—保持 core `read_only` 码或明确错误串；测试断言包含“只读”与稳定码）；若 `ctx.PreApproved` 跳过内部 Confirm；否则要求 `ctx.Confirm != nil` 并确认（防止无策略路径绕过）。但对于 policy 已确认的 PreApproved 不再二次弹窗。
- `browser_download` 默认 action=download：先 ConfigureDownload（directory 可选，走白名单），locator 非空时 Click，再 WaitForDownload（file_name/size/timeout）；`list` 只读；`configure` 仅配置。
- `browser_emulate` 支持 `device` 预设（iphone-13/pixel-5/win7-small）与单项设置；`permissions` 支持 grant（permissions/origin）与 reset；空值 reset/clear 语义。
- `browser_storage` 动作：`get_cookies`/`set_cookies`/`delete_cookies`/`clear_cookies`、`get_local`/`set_local`/`remove_local`/`clear_local`、`get_session`/`set_session`/`remove_session`/`clear_session`、`export_state`/`import_state`/`save_state`/`load_state`（文件路径经白名单，encrypt/format 可选）；输出不打印 Cookie/Storage 值（只计数/键名摘要）以防敏感凭据进入模型上下文？说明：get_cookies 返回 cookie 值将进入模型上下文，需求允许读取但需谨慎；工具文档提示敏感；测试可只断言结构。为避免泄漏，get_cookies 默认包含值？模型需要登录态调试；按需求允许，但错误/日志不输出值。`save_state` 明文文件警示写入工具输出。
- `browser_trace` 动作：`trace_start`/`trace_stop`/`trace_export`、`video_start`/`video_stop`/`video_export`、`visual_capture`/`visual_compare`/`visual_approve`、`status`；导出/审批走白名单、只读拒绝、NeedsApproval。HAR 仍用 `browser_har`/`browser_network`。
- `browser_run`：`scenario`（inline YAML/JSON 字符串）或 `path`（相对 WorkDir，拒绝逃逸工作区）；`report_dir`（相对 WorkDir，不得逃逸）；`workers/retries/timeout_ms/fail_fast/tags`；返回场景汇总与报告路径；内部调用 `runner` 与 `browser.Manager.M7Run`，引擎配置拷贝时把 report_dir 加入 AllowedLocalPaths 但不破坏已有活动页（实现方式：在 runner 中使用既有 engine；若 report_dir 不在白名单，导出证据会失败并记录 artifact error，或使用 `browser.DownloadsDir()` 默认白名单？最终实现记录说明）。测试覆盖 validate/list 不启动浏览器、工作区逃逸拒绝、只读拒绝。

## 验证方式

```powershell
go test ./internal/tools ./internal/agent -run 'TestBrowser|TestTool|TestPerm|TestPrompt' -count=1
go test ./internal/tools -run 'TestBrowserM7' -count=1
go build ./...
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 代码改动：`internal/tools/browser_m7_common.go`（写门禁/禁用检查、活动页与 Context、ContextOptions 解析、超时/nth/列表/映射辅助、错误包装）；`browser_m7.go`（注册 `browser_context`/`browser_find`/`browser_expect`/`browser_upload`/`browser_download`/`browser_pdf`）；`browser_m7_ops.go`（注册 `browser_storage`/`browser_emulate`/`browser_trace`/`browser_run`、Cookie 解析、工作区路径守卫、独立 profile 运行与临时目录清理）；`registry.go` 增加元数据与 action 级 `NeedsApproval`（含 `browserStorageNeedsApproval`）；`agent/toolset.go` core profile 浏览器启用时追加 `browser_find`/`browser_expect`；`agent/perm.go` 新工具 `permTarget`/`permDetail`（不显示 Cookie/内联场景正文）。
- 测试：`internal/tools/browser_m7_test.go`（注册/schema/元数据/总数 19/审批矩阵/写门禁/只读前置拒绝/ContextOptions/nth/Cookie 解析/工作区守卫/错误包装）、`internal/agent/browser_m7_test.go`（core profile 默认 7 个、tool_load、full 19、permTarget/permDetail 脱敏）、`internal/tools/browser_m4_test.go` 计数 9→19；CI 真机 `TestBrowserM7E2E` PASS 5.96s（run `50744187310`）覆盖高层工具完整流程与权限/只读执行路径。
