---
id: SPEC-043
title: 支持文件选择器拦截与多文件上传
status: done
priority: P1
depends-on: [SPEC-042]
source:
  - docs/browser-core-requirements.md#FR-3.1
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-043: 支持文件选择器拦截与多文件上传

## 背景

M3 要让自动化在真实文件输入控件上选择单个或多个本地文件，包括隐藏 input 与带 `multiple` 的 input。调用方还需要在放行前确认路径位于白名单内、大小/类型符合限制，并拿到可审计的来源快照。

## 范围

- 包含：
  - 扩展 `core` 的上传接口与选项，保持既有接口签名不变；实现放 `internal/browser/page/filechooser.go`。
  - 调用 `Page.setInterceptFileChooserDialog` 拦截文件选择器。
  - 处理 `Page.fileChooserOpened` 并通过 `DOM.setFileInputFiles` 响应。
  - 支持单文件、多文件、隐藏 input 与 `multiple` input。
  - 上传路径白名单、可配置最大文件大小和允许类型/扩展名；`0` 或空列表表示对应限制不启用。
  - 生成上传来源快照并写允许/拒绝审计日志。
- 不包含：
  - 操作系统原生文件对话框的模拟操作。
  - 拖拽上传、剪贴板上传或下载能力。
  - M7 面向模型的 `browser_upload` 工具及交互式确认。
  - M5 浏览器权限授予与 M6 trace。
  - 校验文件自身业务内容（例如病毒扫描、文档解析）。

## 验收标准

- [x] AC-1：Chromium 109 上触发 `<input type=file>` 时调用被拦截，不发生真实文件对话框阻塞；`Page.fileChooserOpened` 与目标 input 正确关联，处理完或取消后不再残留拦截状态。
- [x] AC-2：单文件上传后页面能读取到正确文件名与内容；选择器定位仍遵循既有严格模式和 frame/shadow 作用域能力。
- [x] AC-3：带 `multiple` 的 input 可一次上传至少 2 个文件，页面 FileList 包含全部名称与内容；非 `multiple` input 的多文件请求返回明确结构化错误，不产生部分赋值。
- [x] AC-4：隐藏的 `<input type=file>` 可经正常页面动作触发并成功上传，不要求 input 先可见。
- [x] AC-5：白名单外、经 `..` 或符号链接/目录联接逃逸、超过最大大小、类型/扩展名不允许的文件在调用 `DOM.setFileInputFiles` 前被拒绝；`0`/空限制配置按约定不限制。
- [x] AC-6：每个成功/拒绝请求记录来源快照（来源路径、文件名、大小、类型）；审计包含动作、耗时、错误码、target/page/frame，不包含文件内容。
- [x] AC-7：只读模式或未声明对应 M3 能力的引擎返回结构化错误且不发送上传指令；`testdata/browsersite` 上传 fixture 的 E2E 与 `-race` 单测通过。

## 技术说明

- 在 `core` 中只新增 M3 所需接口/选项，不修改既有已冻结方法签名。
- `Page.setInterceptFileChooserDialog`、`Page.fileChooserOpened`、`DOM.setFileInputFiles` 在现有能力矩阵中仅记录为协议声明，实施时必须由真实 Chromium 109 E2E 给出实测证据。
- 路径校验、快照与审计实现复用 `SPEC-042`，不得另写一套前缀判断。
- 未声明上传能力的引擎应 fail closed；不得在等待真实文件对话框时无限挂起。

## 依赖与风险

- 依赖：`SPEC-042` 的产物快照、路径白名单、只读策略与审计契约。
- 风险：文件选择器事件与 input 可能因 frame 重建或页面导航错过，需绑定目标 frame/session 并在关闭或导航时清理等待状态。
- 风险：隐藏 input 的动作路径可能被现有 actionability 误判为不可操作，应支持面板/DOM 上传入口而不粗暴绕开安全守卫。
- 风险：预览测试不得把用户本地路径或内容写入审计日志。

## 验证方式

```powershell
go test ./internal/browser/page ./internal/browser/core -run 'TestUpload|TestFileChooser' -race -count=1
go test ./internal/browser -run 'TestM3E2EUpload' -count=1 -v
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

真实浏览器用例使用本地 fixture 的单文件、多文件、隐藏及非 `multiple` input，覆盖允许、越界、超限和只读拒绝；缺少 Chromium 时按既有约定 skip 并打印原因。

## 未决问题

- 无阻断问题。已确认：最大大小与允许类型/扩展名可配置，`0`/空配置表示不启用限制；快照记录来源路径、文件名、大小、类型，不复制文件内容。

## 实现记录（2026-12-16）

- 状态：done；AC-1～AC-7 已完成并验证。
- 代码变更：
  - `internal/browser/core/upload.go`：新增 `FileChooserMode`、`UploadOptions`、`UploadResult` 与可选 `FileUploader` 接口；`MaxFileSize=0`、空 `AllowedTypes`、空 `AllowedExtensions` 分别表示不启用对应限制，`FileUploader.Upload` 接收既有 `core.Locator` 作为触发目标，不修改既有 `Page`/`Locator` 方法签名。
  - `internal/browser/core/engine.go`、`errors.go`：新增 `CapabilityFileUpload`、`CapabilitiesM3`，以及 `invalid_upload`、`upload_file_too_large`、`upload_type_not_allowed`、`upload_extension_not_allowed`、`upload_multiple_not_allowed`、`upload_no_file_chooser`、`upload_failed` 稳定错误码与构造器。
  - `internal/browser/core_adapter.go`：`engine=chromium109` 声明 `CapabilitiesM2|CapabilitiesM3`；WebView2、auto、chrome、edge、cdp_url 仍未声明 M3 能力并 fail closed。
  - `internal/browser/page/filechooser.go`：实现 `(*Page).Upload`：在产生浏览器副作用前校验能力、只读与参数，并对全部请求文件复用 SPEC-042 的 `localPathDecision`、真实 stat、二次解析、普通文件校验生成来源快照；任一文件越界、超限、类型/扩展名不允许时直接拒绝且不启用拦截。通过后串行开启 `Page.setInterceptFileChooserDialog`，用既有 `Locator.Click` 触发文件选择器（保留严格模式、frame、open/closed shadow 作用域），捕获根 target 与 OOPIF 子 session 的 `Page.fileChooserOpened`；按事件 `mode` 拒绝非 `multiple` 的多文件请求，在事件所属 session 以 `backendNodeId` 调用 `DOM.setFileInputFiles`。成功、取消、超时、导航、失败等所有退出路径都关闭拦截并清理等待状态。
  - `internal/browser/page/page.go`、`frame_events.go`：增加页面上传互斥、文件选择器等待状态与事件路由；在关闭、导航、frame 分离与上下文清空路径取消等待。
  - `internal/browser/page/localpath.go`：抽出 `inspectUploadSource` 供 `SnapshotUpload` 与上传预校验共用，保持原快照与审计行为；新增 `uploadAuditResult` 将策略/能力拒绝归为 denied、运行失败归为 failed。
  - 测试：新增 `internal/browser/core/upload_test.go`、`internal/browser/page/filechooser_test.go`、`internal/browser/m3_upload_e2e_windows_test.go`；更新 `core_adapter_capabilities_test.go`、`protocol_test.go`、`localpath_test.go` 的夹具以透传/保留 M3 能力位。
- 验收对照：
  - AC-1：`TestUploadSingleInterceptedAndAudited` 断言 `Page.setInterceptFileChooserDialog` 先 true 后 false、事件与 `DOM.setFileInputFiles` 的 `backendNodeId`/session 关联；`TestFileChooserUploadCleanupOnTimeoutCancelNavigationAndFailure` 覆盖处理完成、超时、取消、导航、严格模式与 CDP 失败后的清理；`TestM3E2EUpload` 在真实 Chromium 109 上触发无阻塞且多轮上传可继续。
  - AC-2：`TestM3E2EUpload/single_file_and_zero_limits` 读取 `#one.files[0].name` 与实际内容一致；`strict_mode_and_shadow_scope`、`frame_scope`、`closed_shadow_scope` 验证严格模式及 frame/open/closed shadow 作用域。
  - AC-3：`TestFileChooserUploadMultipleAndSingleReject`、`TestM3E2EUpload/multiple_files` 验证 `#many` 一次上传两个文件并读取全部名称与内容；`non_multiple_rejects_without_partial_assignment` 验证 `selectSingle` 请求两文件返回 `upload_multiple_not_allowed`、未调用 `DOM.setFileInputFiles`、`#one.files.length==0`，且随后单文件上传仍成功。
  - AC-4：`TestM3E2EUpload/hidden_input_via_normal_page_action` 通过可见 `#pick-hidden` 正常点击触发 `display:none` 的 `#hidden-file`，读取到正确文件名与内容；未绕过 actionability。
  - AC-5：`TestUploadRejectsBeforeDOMCommand` 覆盖白名单外、`..` 逃逸、超限、类型/扩展名不允许、只读与能力缺失，均返回稳定错误码且零 `DOM.setFileInputFiles`/拦截调用；`TestFileChooserUploadRejectsSymlinkAndJunctionEscape` 覆盖目录联接/符号链接逃逸；`TestUploadLimitsDisabledAndAllowlists` 覆盖 `0`/空列表不启用限制及类型通配/扩展名允许；`TestM3E2EUpload` 覆盖真实浏览器越界、`..`/联接逃逸与超限拒绝。
  - AC-6：`TestUploadSingleInterceptedAndAudited` 断言成功结果包含来源路径、文件名、大小、类型与上传产物记录，审计含动作、耗时、错误码、target/page/frame，且 JSON 不含路径或文件内容；拒绝/失败子用例断言仍返回已检查到的来源快照并记录 denied/failed 审计。
  - AC-7：`TestUploadRejectsBeforeDOMCommand` 的能力缺失/只读子用例断言 `unsupported_capability`/`read_only` 且无浏览器上传指令；`TestM3E2EUpload` 在 Chromium 109 上 11/11 子场景通过；目标 `-race` 单测与全量浏览器回归通过。
- 验证记录（2026-12-16，工作目录 `C:\Users\zarak\Desktop\harness`，GOCACHE 指向工作区 `.gocache`）：
  - 运行时准备：执行 `powershell -ExecutionPolicy Bypass -File scripts\fetch_chromium109.ps1`，安装并校验 Chromium 109.0.5414.0（revision 1070054，SHA256 `21796533e57b51ed8c6d20918a8735b2c0c794522255a1e34183e2d48ed9e19d`）；运行时位于被 `.gitignore` 忽略的 `third_party/chromium109/runtime/`，未入库。
  - `go test ./internal/browser/page ./internal/browser/core -run 'TestUpload|TestFileChooser' -race -count=1`：退出码 0（page 2.842s / core 1.368s；沙箱内 cgo race 无法初始化，非沙箱复跑通过）。
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1`：退出码 0（core 2.225s / page 52.565s）。
  - `go test ./internal/browser -run 'TestM3E2EUpload' -count=1 -v -timeout 5m`：退出码 0，11/11 子场景 PASS、0 SKIP。
  - `go test ./internal/browser/... -count=1 -timeout 10m`：退出码 0（browser、cdp、chromium、core、cdpwire、locator、page 全部 ok）。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go vet ./internal/browser/core ./internal/browser/page ./internal/browser`、`gofmt -l`（无输出）、`git diff --check`：退出码 0；`go list -deps ./internal/browser/core` 不含 `net/http`、`internal/browser/cdp`、`internal/browser/chromium`、`internal/tools`。
  - `go test ./internal/browser/page -run 'TestFileChooserUploadRejectsSymlinkAndJunctionEscape' -count=1 -v`：junction 子用例 PASS，symlink 子用例因本机无创建符号链接权限按既有约定 SKIP（共享 SPEC-042 路径策略；Linux CI 的 page 测试会执行 symlink 分支）。
- CI 影响：待评估。
  - 变更：新增/修改 `internal/browser/core`、`internal/browser/page`、`internal/browser` 的 Go 源码与测试；无新依赖、配置字段、构建脚本、命令或目录结构变化。
  - 命令与出处：本地 `-race` 命令对应 `.github/workflows/ci.yml#test` 的 Linux job（现有 `go test -race ... ./internal/browser/core/... ./internal/browser/page -count=1` 已覆盖）；构建命令对应现有 build job；新增 `TestM3E2EUpload` 尚未出现在 `.github/workflows/ci.yml#e2e-browser` 的 `-run` 正则与 `$required` 清单中（本技能不修改 workflow；`test (windows)` 的 `go test ./...` 在无 Chromium 时按既有约定 skip），由阶段 `stage-ci` 统一评估是否纳入。
  - 本地结果：上述命令均已本地执行并退出码 0；真实 Chromium 109 E2E 11/11 PASS、0 SKIP；symlink 子用例因本机权限 SKIP（见验证记录）。
  - 影响范围：`internal/browser/core/**`、`internal/browser/page/**`、`internal/browser/m3_upload_e2e_windows_test.go`；未修改 `.github/workflows/`。
- 残留风险与边界：
  - 原生文件对话框模拟、拖拽/剪贴板上传、M7 `browser_upload` 工具与交互式确认不在本票范围；隐藏 input 需经正常页面控件触发，不能绕过 actionability 直接点击不可见元素。
  - `Page.setInterceptFileChooserDialog`、`Page.fileChooserOpened`、`DOM.setFileInputFiles` 已在本地真实 Chromium 109 实测；WebView2 等未声明引擎 fail closed；Win7 真机 release gate 仍由 SPEC-019/048 范围处理。
  - 同页并发上传以 `uploadMu` 串行化；不同 Page 可并行。


## 代码审查修复记录（2026-12-16 复审）

- 状态：done；AC-1～AC-7 保持完成，复审发现的重要/次要问题已修复并复验。
- 修复项：
  - frame 生命周期：`cancelFileChooserWaitForFrame` 与 `cancelFileChooserWaitForDetachedSession` 仅在页面根 frame、目标 frame 或其祖先 frame 导航/脱离，或目标 OOPIF session 脱离时取消等待；无关子 frame 导航不再打断上传。`Page.handleEvent` 的直连路径仅在根 frame 导航时取消。
  - 事件归属：`fileChooserWait` 通过 `fileChooserWaitKey` 仅接收本次 Upload 对应 `Locator.Click` 在点击前绑定的 frame/session；`handleFileChooserOpened` 丢弃未 arm、frame/session 不匹配或早于点击的 `Page.fileChooserOpened`，跨 frame/session 抢跑会被忽略。
  - TOCTOU：收到 chooser 并通过 mode/frame 校验后，在发出 `DOM.setFileInputFiles` 前再次调用 `prepareUploadFiles` 重新校验路径白名单/大小/类型并比对快照；来源变化或再次违规时拒绝且不调用 DOM 命令。
  - 失败副作用：click 已失败时不再设置文件；设置后若 click 报错或上下文取消/超时，尽力用空 `files` 调用 `DOM.setFileInputFiles` 回滚 input，避免“返回失败但页面已赋值”。
  - 动态 OOPIF：`startFrameSession` 就绪时通过 `noteFrameSessionReady` 对当前等待补启用拦截；`Locator.Click` 通过 `prepareFileChooserClick` 在点击前确保目标 session 已开启并绑定 frame/session；新增 OOPIF 真实浏览器 E2E（`TestM3E2EUpload/oopif_session`）。
  - 测试与 CI：修复 `..` 用例被 `filepath.Join` 清理的问题（构造真实含 `..` 的绝对/相对路径用例）；修复 Windows 审计 JSON 转义断言；补齐拒绝/失败快照与完整审计字段断言；新增 wait/frame/session 过滤、frame 取消范围、动态 session、重校验与回滚单测。CI 由 `docs/ci-reviews.md` 的 `CI-20261216-01` 将 `TestM3E2EUpload` 纳入 `e2e-browser` 的 `-run` 与 `$required`。
- 验证记录（2026-12-16，沙箱外复跑真实 Chromium 109；GOCACHE 指向工作区 `.gocache`）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestUpload|TestFileChooser' -count=1`：退出码 0（core 0.388s，page 2.363s）。
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestUpload|TestFileChooser' -race -count=1`：退出码 0（core 1.480s，page 3.499s）。
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1`：退出码 0（core 2.237s，page 54.812s）。
  - `go test ./internal/browser -run 'TestM3E2EUpload' -count=1 -v -timeout 5m`：退出码 0，12/12 子场景 PASS（含 `oopif_session`）、0 SKIP。
  - 修改后的 `e2e-browser` 本地复跑（环境变量 `WIN7H_CHROMIUM109_DIR`、`W7H_REQUIRE_BROWSER=1`）：退出码 0，skip=0，`$required` 36 项全部出现 pass（`MISSING_COUNT=0`，`PASSED_COUNT=118`）。
  - `go test ./internal/browser/... -count=1 -timeout 10m`（设置 `WIN7H_CHROMIUM109_DIR`）：退出码 0（browser 76.199s、page 53.155s，其余子包均 ok）。
  - `go build ./...`、`GOARCH=386 go build ./...`、`GOOS=linux GOARCH=amd64 go build ./internal/browser/page ./internal/browser/core`、`go vet ./internal/browser/core ./internal/browser/page ./internal/browser`、`gofmt -l`、`git diff --check`：退出码 0 / 无输出。
  - `go test ./internal/browser/page -run 'TestFileChooserUploadRejectsSymlinkAndJunctionEscape' -count=1 -v`：junction 子用例 PASS；symlink 子用例因本机无创建符号链接权限 SKIP（Linux CI 覆盖）。
- CI：`CI-20261216-01`（`docs/ci-reviews.md`）将 `TestM3E2EUpload` 加入 `.github/workflows/ci.yml#e2e-browser` 的 `-run` 与 `$required`；未新增 job、未改 job 名称。未在 GitHub Actions 实际运行，待提交/推送后远端确认。
- 已知边界：同一 frame 内页面脚本在点击前后主动触发另一个 file input 的抢跑无法仅凭 `Page.fileChooserOpened` 完全区分（API 支持按钮触发隐藏 input，chooser 的 `backendNodeId` 是隐藏 input 而非按钮）；现已绑定点击前后的 frame/session 归属。彻底消除需要调用方指定目标 input/选择器或改为直接对 input 使用 `setInputFiles`。
