---
id: SPEC-042
title: 建立统一产物记录、路径白名单与操作审计
status: done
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

- [x] AC-1：存在可供上传、下载、PDF、截图复用的产物记录契约；文件类产物包含种类、绝对路径、字节数和真实 SHA256；上传快照包含来源路径、文件名、大小、类型，且不复制来源文件内容。
- [x] AC-2：默认白名单根为 `DownloadsDir()`，追加配置目录后且仅在其规范路径内放行；白名单外的上传读取和下载/PDF/截图写入在产生副作用前被拒绝。
- [x] AC-3：路径校验覆盖相对路径、`..`、相似前缀目录、绝对路径及符号链接/目录联接逃逸；越界返回带稳定错误码的结构化 `PwError`，不 panic。
- [x] AC-4：只读模式下受影响的上传、下载、PDF 输出与截图落盘操作被统一策略拒绝，不触发目标副作用，并记录拒绝审计。
- [x] AC-5：审计日志具有固定字段：动作、耗时、结果/错误码、target、page、frame；允许与拒绝路径均可断言，日志不输出明文凭据。
- [x] AC-6：用户请求产物不会因 `ArtifactsRetentionDays` 清理而删除；现有失败产物仍按默认 3 天策略清理，`SPEC-027` 相关回归测试通过。
- [x] AC-7：`go test ./internal/browser/core ./internal/browser/page -race -count=1` 与 amd64/386 构建通过；`core` 仍不依赖 `cdp`、`chromium` 或 `internal/core`。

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

## 实现记录（2026-12-16）

- 状态：done；AC-1～AC-7 已完成并验证。
- 代码变更：
  - `internal/browser/core/artifacts.go`：新增 `ArtifactKind`（upload_snapshot/download/pdf/screenshot）、`UploadSnapshot`、`ArtifactRecord`、`LocalFileAction`、`LocalFileAccess` 与构造/校验方法；文件产物校验规范绝对路径、非负字节数和 64 位 SHA256，上传快照校验来源路径/文件名/大小/类型且不携带文件内容。
  - `internal/browser/core/errors.go`、`obs.go`、`engine.go`：新增 `CodePathNotAllowed="path_not_allowed"`、`CodeReadOnly="read_only"` 及 `NewPathNotAllowed`/`NewReadOnly`；新增固定字段 `AuditEvent`（timestamp/action/duration/result/error_code/target/page/frame）、`AuditSink` 与并发安全的 `Recorder.OnAudit`/`Audits`；`EngineOptions` 增加装配层注入的 `AllowedLocalPaths`。
  - `internal/browser/page/localpath.go`：实现 `LocalPathPolicy`：默认/追加根规范化、相对路径锚定首个根、`..`/相似前缀/跨卷越界拒绝、逐段跟随符号链接与目录联接（含缺失尾段的最近存在祖先解析）、Win32 尾随空格/点/非法字符/保留设备名（NUL、CON、PRN、AUX、COM1..9、LPT1..9 等）与 NTFS 备用数据流（ADS）冒号拒绝；策略按引擎生命周期缓存（`Engine.localPathOnce`），避免每次授权重复解析根目录；提供统一 `AuthorizeLocalPath` 门禁、`SnapshotUpload`（只读元数据不复制内容）和 `SaveUserArtifact`（规范路径落盘、打开后校验普通文件、真实字节数与 SHA256、二次解析、`O_EXCL` 防覆盖）。读写方向、只读模式、白名单与失败产物保留目录约束统一在 `localPathDecision` 执行（`Page`/`Engine` 的 `AuthorizeLocalPath` 与直接落盘接口一致）；只读检查在任何目标 CDP 副作用前执行；非法产物种类不再回退为 download 审计动作。审计仅输出受控动作名与安全归因 ID（仅接受 8~64 位十六进制 CDP 形态，JWT/API Key/带空格凭据统一 `[invalid]`），不含路径/内容/凭据。
  - 配置与装配：`BrowserConfig.AllowedLocalPaths`（JSON `allowed_local_paths`、Clone 深拷贝、Normalize 清理去重）；`coreEngineOptions` 始终将 `DownloadsDir()` 作为首项并解析追加的绝对/相对（相对 `LocalDataDir()`）目录；`CoreEngine` 在路径配置变化时重建；`Manager.Status` 与 WebChat 设置表单/页面透传该配置。
  - 未修改既有 `SPEC-027` 失败产物 JSON 结构、错误链与 `pruneArtifactDirs` 清理规则；未修改 `.github/workflows/`。
- 验收对照：
  - AC-1：`internal/browser/core/artifacts_test.go` 覆盖四类 kind、上传快照字段隔离与文件产物真实/格式校验；`TestPageUploadSnapshotMetadataAndNoCopy`、`TestPageSaveUserArtifactKindsAndAudit` 覆盖快照不复制、绝对路径/字节数/实际 SHA256。
  - AC-2：`TestCoreEngineOptionsAllowedLocalPathsDefaultRoot|AppendOrder` 验证默认根与追加目录注入；`TestLocalPathPolicyWhitelistTraversalAndPrefix`、`TestPageLocalPathRejectsOutsideAndPrefixBeforeSideEffects` 验证白名单内外与副作用前拒绝。
  - AC-3：相对路径、`..` 越界/界内、相似前缀、绝对路径、Windows 大小写与尾随空格/点、真实 Windows 目录联接逃逸、Windows 保留设备名与 NTFS ADS 拒绝（`TestLocalPathPolicyRejectsWindowsDevicesAndADS`）均在 `internal/browser/page/localpath_test.go` 覆盖；越界统一返回 `*core.PwError`（`path_not_allowed`）且无 panic。符号链接子用例在本机因无创建权限按用例说明 skip，目录联接用例实跑通过，两种 reparse point 共用同一 Link/Readlink 路径解析实现。
  - AC-4：`TestPageLocalPathReadOnlyBlocksAllM3ActionsAndAudits` 覆盖 upload/download/pdf/screenshot 四种动作与直接/产物接口均拒绝、无文件/CDP 副作用并写拒绝审计；`TestPageLocalPathUsesLiveGuardMode` 覆盖动态只读切换。
  - AC-5：`TestAuditEventFixedJSONFields`、`TestPageLocalPathReadOnlyBlocksAllM3ActionsAndAudits`、`TestPageLocalPathAuditSanitizesAttributionIDs` 验证允许/拒绝审计固定字段、归因字段与无路径/秘密泄漏（归因 ID 仅接受 8~64 位十六进制协议形态，带空格、JWT、API Key 样本均断言为 `[invalid]`）；`TestRecorderAuditsConcurrentCopyAndReset` 验证并发安全。
  - AC-6：`TestUserArtifactsSurviveFailureArtifactRetention` 验证启动清理丢弃旧失败产物而用户产物保留；`TestUserArtifactOutputReservedFailureDirectory` 验证即使用户根与失败产物根重叠，输出也被结构化拒绝；`TestAuthorizeLocalPathRejectsFailureArtifactDirectory` 验证 Page/Engine 的 `AuthorizeLocalPath` 同样拒绝保留目录；`TestFailureArtifacts*`、`TestArtifactsCompactForTool`、`TestPruneArtifactDirs` 回归通过。
  - AC-7：`go test ./internal/browser/core ./internal/browser/page -race -count=1` 通过（本次复验 core 2.199s / page 5.879s，在获准的非沙箱环境执行）；`go build ./...` 与 `GOARCH=386 go build ./...` 通过；`go list -f '{{join .Deps "\n"}}' ./internal/browser/core` 不含 `internal/browser/cdp`、`internal/browser/chromium`、`internal/core`。
- 验证记录（2026-12-16，工作目录 `C:\Users\zarak\Desktop\harness`，GOCACHE 指向工作区 `.gocache`）：
  - `go test ./internal/browser/core ./internal/browser/page -count=1`：退出码 0（core 1.268s / page 5.053s）。
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1`：退出码 0（core 2.199s / page 5.879s；本机沙箱内 cgo 初始化失败，最终验证在获准的非沙箱执行环境中完成）。
  - `go test ./internal/browser/page -run 'TestFailureArtifacts|TestArtifactsCompactForTool|TestPruneArtifactDirs' -count=1`：退出码 0（page 1.112s）。
  - `go test ./internal/browser/... -count=1`、`go test ./internal/core -run '^TestBrowser' -count=1`、`go test ./internal/webchat -run '^TestBrowser' -count=1`：退出码 0。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go vet ./internal/browser/core ./internal/browser/page ./internal/browser ./internal/core ./internal/webchat`、`gofmt -l`（相关目录无输出）、`node --check internal/webchat/web/app.js`、`git diff --check`：退出码 0。
  - 上一会话记录的范围外探针：`go test ./internal/core -run '^TestEscapesWorkDirResolvesJunction$' -count=1` 命中既有失败（junction 指向工作区外仍判工作区内）；不属于本票范围，本轮未修改相关实现，也未重复该范围外探针。
  - 审查修复复验（2026-12-16）：已包含 Windows 保留设备名/ADS 路径放行、共享门禁缺少保留目录检查、归因 ID 清洗、策略重复构建与非法产物种类审计误归因修复；本次复跑 core/page 常规与 `-race`、失败产物回归、browser/core/webchat 相关单测、`go vet`、`gofmt -l`、`node --check internal/webchat/web/app.js`、`git diff --check`、amd64/386 构建均退出码 0；专项 `TestLocalPathPolicySymlinkAndJunctionEscape` 的 junction 子用例 PASS，symlink 子用例因无权限按预期 SKIP。
- CI 影响：待评估。
  - 变更：新增/扩充 `internal/browser/core`、`internal/browser/page`、`internal/core`、`internal/browser`、`internal/webchat` 的自动化测试；新增配置字段与 UI 透传；无新依赖、无新构建脚本/命令、无目录打包变化。
  - 命令与出处：`go test ./internal/browser/core ./internal/browser/page -race -count=1` 对应 `docs/specs/SPEC-042` 验证方式与 `.github/workflows/ci.yml#test`（Linux `-race` 命令包含 core/page）；`go build ./...` 对应现有 build 双架构任务；WebChat/浏览器单测对应现有 `ci.yml` 的 Windows test 任务。
  - 本地结果：本轮实际执行的上述验证均退出码 0；范围外探针未在本轮复跑，不作为本票通过依据。
  - 影响范围：`internal/browser/core/**`、`internal/browser/page/**`、`internal/core/**`、`internal/browser/**`、`internal/webchat/**`。现有 CI 路径已覆盖这些测试与构建，未发现必须修改 workflow 的新输入；按本技能边界不修改 `.github/workflows/`，由阶段 `stage-ci` 复核确认。
- 残留风险与边界：
  - 路径校验返回规范绝对路径，调用方必须使用返回值；M3 具体能力（SPEC-043..046）仍未实现。通用 `SaveUserArtifact` 已做二次解析与 `O_EXCL` 防覆盖，但“校验后父目录被并发替换为外部链接”的 OS 级 TOCTOU 无法仅靠 Go 1.20 路径字符串完全消除，后续文件系统能力应尽量使用句柄/权限边界加固。
  - 本机 Windows 账户无 SeCreateSymbolicLinkPrivilege，符号链接子用例 skip；目录联接子用例真实执行通过，Linux/有权限环境会执行符号链接子用例。
