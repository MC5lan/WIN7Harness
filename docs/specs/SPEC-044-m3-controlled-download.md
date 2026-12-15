---
id: SPEC-044
title: 实现受控下载、完成等待与文件校验
status: draft
priority: P1
depends-on: [SPEC-042]
source:
  - docs/browser-core-requirements.md#FR-3.2
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-044: 实现受控下载、完成等待与文件校验

## 背景

现有浏览器只配置了旧的 `Page.setDownloadBehavior` 并靠扫描目录推断新文件，无法把下载进度、目标 Context、完成时刻与可靠校验值关联起来。M3 需要受控目录、可等待的完成语义，以及可供调用方和 `SPEC-039` 使用的下载记录。

## 范围

- 包含：
  - 扩展 `core` 的下载接口/事件/结果；实现放 `internal/browser/page/download.go`。
  - 优先使用 `Browser.setDownloadBehavior`，不可用时回退 `Page.setDownloadBehavior`，失败要可诊断。
  - 规范化 `willBegin`、`progress`、`completed` 阶段事件，并携带目标、页面与下载标识。
  - 按文件名、大小与超时等待下载完成；完成后校验真实文件并给出绝对路径、字节数和 SHA256。
  - 每个 Context 使用白名单根内的隔离目录；同名冲突采用不覆盖的新文件名。
  - 通过 core Page 提供已完成下载记录查询，作为解除 `SPEC-039` 数据源阻塞的上游能力；不修改 `SPEC-039` 自身状态。
  - 失败/拒绝审计、白名单校验和只读守卫接入 `SPEC-042`。
- 不包含：
  - 将 `browser_downloads` 工具迁移到 core 的实现（仍由 `SPEC-039` 完成）。
  - M4 网络保真、认证下载、限速或 HAR。
  - 覆盖浏览器自然下载的文件内容或修改下载文件。
  - M7 面向模型的 `browser_download` 工具及额外确认交互。
  - Win7 真机结论（仍归 `SPEC-019` release gate）。

## 验收标准

- [ ] AC-1：下载前优先调用当前引擎可用的 `Browser.setDownloadBehavior`；模拟不支持时回退 `Page.setDownloadBehavior`；两者均不可用则返回结构化能力错误，不挂起、不写目录。
- [ ] AC-2：下载事件按 `willBegin` → `progress` → `completed` 提供单调阶段与下载标识；事件归属正确关联 target/page，慢消费者或页面关闭不阻塞下载主流程。
- [ ] AC-3：等待接口可按文件名、大小与超时筛选目标；仅当事件完成且最终文件已落稳时成功返回，超时、取消、字节数不符或仅有临时文件时不得误报成功。
- [ ] AC-4：返回的统一产物记录包含最终文件绝对路径、实际字节数与对最终内容计算的 SHA256；测试用独立读取结果比对三者一致。
- [ ] AC-5：每个 Context 的下载落在白名单根下的独立目录；同名下载不覆盖既有文件并返回实际保存路径；白名单外路径在配置下载行为前被拒绝。
- [ ] AC-6：只读模式拒绝发起下载；允许、拒绝、超时和校验失败均写结构化审计，包含动作、耗时、错误码、target/page/frame，敏感 URL 不输出明文凭据。
- [ ] AC-7：已完成下载可通过 core Page 查询到 path/size/SHA256 等记录，`SPEC-039` 可据此恢复迁移而无需扫描临时文件；现有 `browser_downloads(list)` 在外壳和字段上不退化。
- [ ] AC-8：真实 Chromium 109 上完成至少一个多事件下载并等待到结束，未完成临时文件不会被当作完成记录；`-race` 单测及 amd64/386 构建通过。

## 技术说明

- 能力矩阵已在 Chromium 109 实测接受 `Browser.setDownloadBehavior` 与旧 `Page.setDownloadBehavior`；实现仍保留能力探测/回退分支并用 fake 覆盖。
- 下载标识来自浏览器事件，不能只靠扫描目录；目录扫描仅可作为兼容适配或辅助校验，不能单独证明下载完成。
- 最终产物只写目标目录且不得被失败产物保留策略清理；临时文件需在失败/取消后按明确规则清理，不能覆盖用户已有文件。
- `SPEC-039` 当前只差 core 下载记录数据源；本票只交付该上游能力，不替它勾选或重开状态。

## 依赖与风险

- 依赖：`SPEC-042` 的统一产物记录、路径白名单、只读策略与审计契约。
- 风险：Chromium 109 的 Completed 可能在最后一个 progress 之后到达，等待逻辑不能只看文件大小或事件文本。
- 风险：大文件下载期间文件名可能临时变化，冲突命名与最终完成事件的映射必须使用下载标识而非脆弱的时间排序。
- 风险：多个 Context/Page 并发下载时目录与事件可能串号，测试需覆盖同名文件和并发归属。

## 验证方式

```powershell
go test ./internal/browser/page ./internal/browser/core -run 'TestDownload' -race -count=1
go test ./internal/browser -run 'TestM3E2EDownload' -count=1 -v
go test ./internal/tools -run TestBrowser -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

fixture 提供流式大文件响应并产生多次进度事件；测试分别断言完成、超时、大小不符、同名冲突、白名单拒绝与只读拒绝，并用独立 `os.ReadFile`/SHA256 结果校验返回记录。

## 未决问题

- 无阻断问题。默认白名单根为 `DownloadsDir()` 并支持配置追加；用户请求的下载产物不参与失败产物自动清理。