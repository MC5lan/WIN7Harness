---
id: SPEC-042
title: 建立统一产物记录、路径白名单与操作审计
status: draft
priority: P1
depends-on: []
source:
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-042: 建立统一产物记录、路径白名单与操作审计

## 背景

M3 的上传、下载、PDF 与截图都会产生路径、大小、校验值或输入快照，并共享只读守卫、路径白名单和审计要求。现有失败产物已有 `Artifacts` 与脱敏机制，但还没有面向 M3 用户产物的统一记录，也没有本地文件路径守卫。

先把共享契约做稳，可以避免四张能力票各写一套路径校验、日志字段和产物格式，并让 M6 的 trace 直接复用产物记录。

## 范围

- 包含：
  - 在 `internal/browser/core` 定义 M3 共用的产物记录与策略契约；在 `internal/browser/page` 落地通用实现。
  - 统一记录至少能区分上传快照、下载、PDF、截图，并携带产物绝对路径、字节数与 SHA256。
  - 上传来源快照记录来源路径、文件名、大小与类型，不默认复制用户文件内容。
  - 本地路径白名单：默认根为 `DownloadsDir()`，允许通过配置追加其他目录。
  - 规范化并校验上传读取路径与下载/PDF/截图写入路径，拒绝 `..` 越界、前缀伪装及符号链接/目录联接逃逸。
  - 只读模式门禁与结构化拒绝错误；审计日志记录动作、耗时、错误码及 target/page/frame。
  - 明确区分用户请求产物与失败产物：前者不受失败产物保留天数清理影响；后者保持现有默认 3 天策略。
- 不包含：
  - 具体上传、下载、PDF 或截图能力实现（由 SPEC-043..046 承接）。
  - 新增面向模型的 `browser_*` 工具或交互式确认；按需求文档，危险动作确认仍由 M7-10 负责。
  - M5 `ContextOptions.Permissions`、storageState 或浏览器权限授予。
  - M6 trace/录屏打包与新增脱敏范围。
  - 修改现有失败产物 JSON 字段或清理规则。

## 验收标准

- [ ] AC-1：存在可供上传、下载、PDF、截图复用的产物记录契约；文件类产物包含种类、绝对路径、字节数和真实 SHA256；上传快照包含来源路径、文件名、大小、类型，且不复制来源文件内容。
- [ ] AC-2：默认白名单根为 `DownloadsDir()`，追加配置目录后且仅在其规范路径内放行；白名单外的上传读取和下载/PDF/截图写入在产生副作用前被拒绝。
- [ ] AC-3：路径校验覆盖相对路径、`..`、相似前缀目录、绝对路径及符号链接/目录联接逃逸；越界返回带稳定错误码的结构化 `PwError`，不 panic。
- [ ] AC-4：只读模式下受影响的上传、下载、PDF 输出与截图落盘操作被统一策略拒绝，不触发目标副作用，并记录拒绝审计。
- [ ] AC-5：审计日志具有固定字段：动作、耗时、结果/错误码、target、page、frame；允许与拒绝路径均可断言，日志不输出明文凭据。
- [ ] AC-6：用户请求产物不会因 `ArtifactsRetentionDays` 清理而删除；现有失败产物仍按默认 3 天策略清理，`SPEC-027` 相关回归测试通过。
- [ ] AC-7：`go test ./internal/browser/core ./internal/browser/page -race -count=1` 与 amd64/386 构建通过；`core` 仍不依赖 `cdp`、`chromium` 或 `internal/core`。

## 技术说明

- 路径与策略能力放 core 契约层，具体文件系统/上下文实现放 page 层；默认目录由装配层注入，避免 `core` 反向依赖 `internal/core`。
- 复用 `internal/browser/page/artifacts.go` 的既有失败产物与脱敏能力，不改变 `SPEC-027` 的 JSON 键和错误链行为。
- 上传大小/类型限制的 `0` 或空值语义在 SPEC-043 使用；本票只提供可复用的策略接线点。
- M3 范围按需求文档执行：不增加交互式确认；M3-12 的权限落地为路径白名单、只读守卫与审计日志。WebView2/M7 相关能力边界不由本票扩张。

## 依赖与风险

- 依赖：无；基线为已完成的 M2 core/Page 能力及 `SPEC-027` 的失败产物实现。
- 风险：Windows 路径大小写、长路径和 reparse point 行为不同，必须使用真实文件系统用例，不能只做字符串前缀判断。
- 风险：把用户输出与失败产物共用清理器会误删用户文件，必须从存储目录和保留策略上分离。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -race -count=1
go test ./internal/browser/page -run 'TestFailureArtifacts' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

另以临时目录构造白名单内外文件、相似前缀目录、`..` 路径及符号链接/目录联接逃逸用例，逐项断言是否允许、错误码和副作用。

## 未决问题

- 无阻断问题。已确认：默认白名单为 `DownloadsDir()` 并支持配置追加；用户请求产物不参与失败产物自动清理；M3 不新增交互式确认。