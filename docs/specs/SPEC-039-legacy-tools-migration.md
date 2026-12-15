---
id: SPEC-039
title: 将 tabs/close/export_table/downloads 迁移到 core 接口
status: done
priority: P1
depends-on: [SPEC-035]
source:
  - docs/browser-core-requirements.md#NFR-5
  - docs/browser-core-m2-plan.md#WP5-旧工具迁移0075d
  - docs/browser-core-implementation-path.md#WP4-工具层迁移
owner: unassigned
---

# SPEC-039: 将 tabs/close/export_table/downloads 迁移到 core 接口

## 背景

M1 已把 `browser_open/observe/act` 切到 core（SPEC-026），剩下四个工具仍走旧 `Manager`。双轨期拖得越久，Context 与 Page 语义在两套代码里越容易分叉。M2 的 Context 落地后，这四个工具必须跟着切。

## 范围

- 包含：
  - `browser_tabs` → `Context.Pages()`
  - `browser_close` → `Context.Close()`
  - `browser_export_table` / `browser_downloads` → 数据源换成 core Page
  - 适配层改动：`internal/browser/core_adapter.go`
- 不包含：
  - 工具名、参数、JSON 外壳的任何变化
  - 新工具、新能力
  - 旧 `Manager` 加功能（ADR-003 冻结）

## 验收标准

- [x] AC-1：四个工具的名称、参数 schema、返回 JSON 外壳与迁移前逐字段一致（含 `code`/`error` 结构）
- [x] AC-2：`browser_tabs` 的列出与切换走 core Page 列表，与 `Context.Pages()` 结果一致
- [x] AC-3：`browser_close` 走 `Context.Close()`，重复关闭返回幂等结果而非报错
- [x] AC-4：`browser_export_table` / `browser_downloads` 的输出与迁移前一致（列名、行数、文件元信息字段）
- [x] AC-5：`browser_open/observe/act` 行为不退化（SPEC-026 用例全绿）
- [x] AC-6：旧 `Manager` 未被新增方法或字段；仅保留为兼容适配
- [x] AC-7：`go test ./internal/tools -run TestBrowser -count=1` 全绿

## 技术说明

- 迁移顺序建议：`tabs` → `close` → `export_table` → `downloads`，每步跑一次 `TestBrowser`，便于定位退化点。
- 若 core 侧暂缺某个字段（例如下载进度事件），**在适配层做转换，不扩 core 接口**；确需扩接口则另开票。
- 只读模式与 URL 白名单的守卫必须继续生效（C-01），迁移不得绕过。

## 依赖与风险

- 依赖：SPEC-035 的 Context 生命周期
- 风险：`downloads` 依赖 M3 的下载能力尚未实现，本票只迁移"列出已有下载记录"的读路径，写路径保持现状
- 风险：工具输出字段顺序变化会让下游断言误报——测试用结构化比较，不用字符串比对

## 验证方式

```powershell
go test ./internal/tools -run TestBrowser -count=1
go test ./internal/tools -count=1
```

手工：用旧会话与新实现分别调四个工具，diff 返回 JSON（忽略时间戳类字段）。

## 未决问题

- [x] `browser_downloads` 的读路径在 M3 之前能提供多少字段——影响：迁移后可保留字段数；不影响本票验收口径（与迁移前一致）

## 实现记录（2026-12-15）

- 状态：已完成（AC-1～AC-7）。
- 说明：SPEC-039 原状态为 `draft`，本轮按用户明确指令实施；依赖 SPEC-035 已为 `done`。
- 代码变更：
  - `internal/browser/core_adapter.go`：新增 `CoreTools`/`NewCoreTools`/`CoreBrowserTools` 兼容适配器，不向旧 `Manager` 增加方法或字段。适配器按 `page.Engine` 实例缓存一个默认持久 `core.Context`，把 Engine 已纳管页面幂等纳入 `Context.Pages()`：
    - `Tabs` 的 list/switch/close 统一以 `Context.Pages()` 为页面来源；list/switch 序号与页面切片一致；switch 前读取实时 `location.href` 做白名单检查，并同步 `Engine.activeTarget` 与旧 `Manager` 的守卫连接，避免 `browser_act` 守卫与动作落在不同页；close 通过 `Engine.ClosePage` 关闭任意页面 target。
    - `Close` 先调用 `Context.Close()`，再调用现有 `Manager.CloseAutomation()` 释放后台进程；无浏览器时不创建 Engine，重复调用幂等成功；清理适配缓存。
    - `ExportTablesCSV` 通过现有 `ObserveCore`（core Page 快照）取表格，表格选择、表头补齐、trim、BOM、append 与 CSV 写入保持旧行为。
    - `ListDownloads`/`CopyDownloadTo` 沿用受控下载目录的兼容读/复制路径（M3 下载 API 尚未实现），保留 `Name`/`Size`/`ModTime` 字段、临时文件过滤与路径校验；未扩 core 接口。
  - `internal/browser/page/engine.go`：新增窄适配 helper `Context.AdoptPage`（只增加 `Pages()` 视图、不改变页面 owned 归属，关闭后自动过滤）与 `Engine.ClosePage`（关闭页面 target 并从注册表摘除），不改 `internal/browser/core` 接口。
  - `internal/tools/browser.go`：仅将四个工具处理器路由到 `browser.CoreBrowserTools()`；工具名、描述、Schema、`Result` 外壳及错误文本未动。
  - 测试：新增 `internal/browser/core_adapter_legacy_tools_test.go`、`internal/browser/core_adapter_legacy_tools_windows_test.go`，扩充 `internal/browser/page/context_test.go`、`internal/tools/browser_test.go`、`internal/tools/browser_regression_test.go`；覆盖 schema 哈希、tabs 与 `Context.Pages()` 一致、按 ID/序号切换、切换后守卫与动作同页、关闭幂等、CSV 字节级输出、下载输出/元信息与旧 Manager 对比、非 owned 页面关闭、AdoptPage 过滤等。
- 验收标准证据：
  - AC-1：`TestBrowserLegacyToolSchemasUnchanged` 对 7 个 browser 工具 schema 做 SHA-256 锁定；`TestBrowserToolMetadataAndRegistration`、`TestBrowserDownloadsRejectsUnknownAction` 与回归用例的精确 `Output`/`Display`/`Title`/错误断言覆盖工具外壳；`internal/tools/browser.go` 注册块未修改。
  - AC-2：`TestCoreE2ELegacyToolsAdapter` 校验初建与新增页面均出现在 `Context.Pages()`、list 输出与 `Context.Pages()` 一致、ID 与序号切换后 `Manager.CorePage` 指向目标页；`TestBrowserTabsCoreContext` 覆盖真实工具链的 list/switch/close 与切换后 `browser_act`。
  - AC-3：`CoreTools.Close` 调用 `Context.Close()`；`TestCoreE2ELegacyToolsAdapter` 连续 Close 两次无错并校验 `Status.Running=false`、`Engine.Contexts()` 为空；`TestCoreToolsCloseWithoutBrowserIsIdempotent` 校验无浏览器时不创建 Engine 且重复关闭成功。
  - AC-4：`TestBrowserToolsRegression/browser_export_table` 逐字节断言 UTF-8 BOM CSV 与 5 行、4 列表头及完整输出；`browser_downloads` 断言精确列表/复制输出、13 B 大小与时间；`TestCoreToolsDownloadsCompat` 断言 `Name`/`Size`/`ModTime` 与旧 `Manager.ListDownloads` 一致。
  - AC-5：既有 `TestBrowserAct*`、`TestBrowserFailureArtifacts*`、`TestCoreE2EToolsAct` 与完整 `internal/tools`、`internal/browser/...` 测试通过。
  - AC-6：旧 `Manager` 的字段及方法集未新增（复查仅将 `ExportTablesCSV`/`ListDownloads`/`CopyDownloadTo` 的重复实现收敛为共用 helper，签名与字段不变）；旧方法仍保留作兼容 API；工具处理器不再直接调用旧 `Tabs`/`CloseAutomation`/`ExportTablesCSV`/`ListDownloads`/`CopyDownloadTo`。
  - AC-7：`go test ./internal/tools -run TestBrowser -count=1` 通过。
- 验证命令与结果（本机 Windows/amd64，Chromium 109）：
  - `go test ./internal/tools -run TestBrowser -count=1`：ok。
  - `go test ./internal/tools -count=1`：ok（21.444s）。
  - `$env:W7H_REQUIRE_BROWSER='1'; go test ./internal/browser/... -count=1 -timeout 15m`：全部包 ok（browser 52.660s、page 18.193s）；`W7H_REQUIRE_BROWSER=1` 强制 Chromium 用例不跳过。
  - `go test -race ./internal/browser/page -run 'TestContext|TestEngineClosePageNonOwnedTarget' -count=1`：ok。
  - `go vet -unsafeptr=false ./internal/tools ./internal/browser/...`：ok。
  - `go build ./...` 与 `GOARCH=386` 下 `go build ./...`：均 ok。
  - `python scripts/check.py`：退出码 0，forbidden 检查通过（输出 41 条既有非阻断 review 项）。
- CI 变更：无。现有 `.github/workflows/ci.yml` 的 `e2e-browser` 已按 `-run '...TestCoreE2E|...|TestBrowser'` 执行新增 `TestBrowserTabsCoreContext` 与 `TestCoreE2ELegacyToolsAdapter`，并保留 `TestBrowserToolsRegression` 必跑校验；未在 GitHub Actions 实际运行，仅本地校验通过。
- 已知限制：`browser_downloads` 在 M3 前继续读取受控下载目录的兼容路径，保留三个元信息字段；WebView2 侧未在本票复测。未提交、未推送。

## 审查修订（2026-12-15）

- 状态：已完成；修复 1 个阻断项、1 个安全校验缺口，并收敛重复/死代码。
- 阻断修复：`browser_tabs{action:"close"}` 关闭当前活动标签页后，同步把 `Manager.activeTarget`、旧守卫 CDP 连接与 `Engine.activeTarget` 切换到剩余首个符合白名单的标签页；无可用页面时清空活动状态并断开旧连接，避免下一次 `CoreEngine`/`CorePage` 引用已关闭 target 或误重启浏览器（`internal/browser/core_adapter.go` 的 `switchAfterActiveClose`）。
- 安全修复：`switch` 在 `DiscoverTargets` 返回的新鲜 target URL 上再次做白名单校验（`validateTabURL` + `switchLegacyGuard`），避免实时 `location.href` 读取失败时回落到旧缓存 URL 绕过 C-01。
- 死代码/重复实现改善：`Manager` 与 `CoreTools` 共用 `selectExportTable`/`writeTableCSV` 与 `listDownloads`/`copyDownloadTo`；未新增 `Manager` 方法或字段。
- 回归补强：`TestBrowserTabsCoreContext` 与 `TestCoreE2ELegacyToolsAdapter` 增加“关闭活动标签后剩余页仍存在、标记正确、`CorePage` 指向剩余页”的断言；新增 `TestValidateTabURL`。
- 验证（Windows/amd64，Chromium 109，沙箱外运行以启动浏览器）：
  - `go test ./internal/tools -run TestBrowser -count=1`：ok（4.501s）。
  - `go test ./internal/tools -count=1`：ok（16.327s）。
  - `$env:W7H_REQUIRE_BROWSER='1'; go test ./internal/browser/... -count=1 -timeout 15m`：全部包 ok（browser 52.683s、page 18.175s）。
  - `go test -race ./internal/browser/page -run 'TestContext|TestEngineClosePage' -count=1`：ok（1.704s）。
  - `go test -race ./internal/browser -run 'TestCoreE2ELegacyToolsAdapter|TestCoreTools|TestValidateTabURL' -count=1`：ok（2.976s）。
  - `go vet -unsafeptr=false ./...`：ok。
  - `go build ./...` 与 `GOARCH=386 go build ./...`：均 ok。
  - `python scripts/check.py`：退出码 0，forbidden 检查通过（41 条既有非阻断 review 项）。
- 未验证项：GitHub Actions 未实际运行；WebView2 侧未复测。
