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

- [x] 2026-12-17 依赖状态更新：M3 的 `SPEC-044` 已交付 `core.DownloadPage` / `Page.Downloads()` 下载记录，`TestM3E2EDownload` 与 `TestM3E2ERegression` 已验证可读取。
- [x] 2026-12-21 迁移完成：`CoreListDownloads` 聚合 `Manager.CoreEnginePages()` 上各 `core.DownloadPage.Downloads()` 完成记录（含 Context 隔离目录/自定义下载目录），并保留旧 `DownloadsDir` 顶层文件兼容扫描、路径去重与稳定排序；新增单测与工具真机 E2E 断言，本票解除 blocked 并结票。

## 实现记录

- 日期：2026-12-15（首次实现）；2026-12-21（downloads list 迁移完成）
- 状态：**done**。`browser_tabs` / `browser_close` / `browser_export_table` 于 2026-12-15 迁移并验证；`browser_downloads(list)` 于 2026-12-21 接入 `core.DownloadPage.Downloads()` 完成记录（旧顶层目录扫描仅作为 M1/M2 遗留文件兼容），四个工具名称/参数 schema/输出外壳保持不变。
- 代码变更：
  - `internal/browser/core_adapter.go`：
    - `browser_tabs` 的 list 直接使用完整实时 `/json/list` 目标快照，不再批量 `AttachPage`，避免 `page.Engine` 的 3 连接上限导致漏页、序号漂移或驱逐正在使用的页面；list 直接使用目标标题/URL，不再对每个页面执行 `document.title` RPC。
    - `switch`/关闭回落统一经 `activateTabTarget`：先校验实时 URL 白名单、按需附加目标 core Page、建立带 guard 的兼容连接，全部成功后才提交 `m.conn`/`activeTarget`/`Engine.activeTarget`。关闭活动标签回落时跳过非白名单候选；回落失败会清理活动状态并返回错误，不再吞错；无合法候选时清空活动目标。
    - `CoreClose` 先逐个调用真实 `core.Context.Close`，再关闭 `page.Engine` 与旧兼容连接/后台进程，重复调用幂等；不再由伪造的 `corePagesContext.Close` 越权关闭整个引擎。
    - `corePagesContext` 的 `Close` 只关闭自身 delegate Context；`Pages` 过滤隔离 Context 页面；`NewPage` 在 delegate 被空闲回收后可重建一次。
    - `ObserveCore` 在提取快照前读取实时 `location.href` 并校验白名单，提取后再次校验 `snap.URL`；`ActCore` 与 `InspectTarget` 在动作前补实时 URL 白名单检查，保证 `browser_export_table` 迁移后不回退 C-01 守卫。
    - `CoreListDownloads`（2026-12-21）：新增 `downloadItemsFromPages(dir, []downloadRecordSource)` 汇聚 `Manager.CoreEnginePages()` 上各 Page 的 `DownloadPage.Downloads()` 完成记录（`FileName/Path/Size/CompletedAt`，按现有文件 stat 校验存在性、跳过缺失/临时文件），并兼容扫描旧 `DownloadsDir` 顶层文件；按规范化路径去重（Windows 忽略大小写）、按文件名+时间稳定排序，输出 `DownloadItem` 与原外壳不变；无 core 引擎/记录时与旧 `ListDownloads` 逐字段一致。
  - `internal/browser/manager.go`：未新增方法或字段；仅在既有 `InspectTarget` 中增加动作前实时 URL 白名单校验。
  - `internal/tools/browser.go`：四个工具的迁移路由与 schema/输出外壳保持不变。
  - 测试（2026-12-21 增量）：`internal/browser/core_adapter_migration_test.go` 新增 `TestCoreListDownloadsMergesCoreRecordsAndLegacy`（core 记录与旧目录合并、同路径去重、缺失文件过滤、旧 `ListDownloads` 一致性）；`internal/tools/browser_m7_e2e_windows_test.go` 的 `TestBrowserM7E2E` 在 `browser_download` 写入自定义 `dl-out` 目录后调用旧 `browser_downloads(list)`，断言 `small.bin` 来自 core 下载记录而非顶层目录扫描。
  - CI：`.github/workflows/ci.yml` 的 `e2e-browser` required 列表保留 `TestBrowserMigrationE2E` 与 `TestBrowserM7E2E`（本次未改 workflow）。
- 本地验证（2026-12-15，Windows amd64，Go 1.20.14）：
  - `go test ./internal/browser -run 'TestCorePagesContext|TestCoreClose|TestCoreTabs|TestCoreListDownloads|TestWriteSnapshot|TestCoreTabTarget' -count=1 -v`：PASS。
  - `go test ./internal/tools -run TestBrowser -count=1 -v`：PASS；`TestBrowserMigrationE2E`、`TestBrowserToolsRegression` 因本机缺 Chromium 109 运行时 SKIP。
  - `go test ./internal/browser/core ./internal/browser/page ./internal/browser/cdp -count=1`：PASS。
  - `go vet -unsafeptr=false ./internal/browser ./internal/tools`：退出码 0；`gofmt -l`（本次改动 Go 文件）：无输出。
- 本地验证（2026-12-21 增量）：`go test ./internal/browser -run 'TestCoreListDownloads|TestCoreTab|TestCoreClose|TestWriteSnapshot' -count=1` PASS；`go test ./internal/tools -run 'TestBrowserDownloads|TestBrowserM7' -count=1` PASS；`go test ./internal/browser -run TestCoreListDownloads -count=1 -v` PASS；`go build ./...` 与 `GOARCH=386 go build ./...` 通过；`gofmt -l` 干净。
- 真机验证：首轮 run `50750556510`（run_number 449，head `7678182`）7/8 job success，e2e 仅 `TestBrowserM7E2E` 视觉回归段因导航后首帧绘制时序抖动失败（baseline 截到未绘制背景，与本次迁移无关）；修复提交 `e706dd1` 在 visual.html 导航后增加 `#visual-target` 可见断言与 200ms 绘制等待，最终 run `50751862680`（run_number 450，head `e706dd1`）8/8 job success：`E2E 通过：179 个用例，0 skip`，`TestBrowserM7E2E` PASS 6.84s（含旧 `browser_downloads(list)` 读取 core 记录断言）、`TestBrowserMigrationE2E` PASS 3.06s、`TestBrowserToolsRegression`（含 browser_downloads 子测试）PASS 1.66s，staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`。
- 遗留：`browser_downloads(copy)` 仍按旧行为从 `DownloadsDir()` 顶层复制文件（未在 M7 路径中要求扩展 core 记录复制）；旧 M1/M2 顶层下载目录兼容扫描保留；Win7 真机结论仍由 SPEC-019 release gate 负责。