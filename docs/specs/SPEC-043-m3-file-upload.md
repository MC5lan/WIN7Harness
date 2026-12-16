---
id: SPEC-043
title: 支持文件选择器拦截与多文件上传
status: draft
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

- [ ] AC-1：Chromium 109 上触发 `<input type=file>` 时调用被拦截，不发生真实文件对话框阻塞；`Page.fileChooserOpened` 与目标 input 正确关联，处理完或取消后不再残留拦截状态。
- [ ] AC-2：单文件上传后页面能读取到正确文件名与内容；选择器定位仍遵循既有严格模式和 frame/shadow 作用域能力。
- [ ] AC-3：带 `multiple` 的 input 可一次上传至少 2 个文件，页面 FileList 包含全部名称与内容；非 `multiple` input 的多文件请求返回明确结构化错误，不产生部分赋值。
- [ ] AC-4：隐藏的 `<input type=file>` 可经正常页面动作触发并成功上传，不要求 input 先可见。
- [ ] AC-5：白名单外、经 `..` 或符号链接/目录联接逃逸、超过最大大小、类型/扩展名不允许的文件在调用 `DOM.setFileInputFiles` 前被拒绝；`0`/空限制配置按约定不限制。
- [ ] AC-6：每个成功/拒绝请求记录来源快照（来源路径、文件名、大小、类型）；审计包含动作、耗时、错误码、target/page/frame，不包含文件内容。
- [ ] AC-7：只读模式或未声明对应 M3 能力的引擎返回结构化错误且不发送上传指令；`testdata/browsersite` 上传 fixture 的 E2E 与 `-race` 单测通过。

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