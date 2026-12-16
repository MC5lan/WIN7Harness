---
id: SPEC-027
title: 动作失败时归档截图与 DOM 摘要
status: done
priority: P2
depends-on: [SPEC-026]
source:
  - docs/browser-core-requirements.md#FR-1.19
  - docs/browser-core-requirements.md#NFR-6
owner: unassigned
---

# SPEC-027: 动作失败时归档截图与 DOM 摘要

## 背景

M1 之后动作失败只返回错误文本，没有可复现证据。M6 的 trace 依赖统一的产物结构，所以先在 M1 把 `Artifacts` 结构定下来，避免 M6 返工。

## 范围

- 包含：
  - `internal/browser/page/artifacts.go`：`Artifacts{ScreenshotPath, URL, Title, DOMExcerpt, ConsoleTail, CapturedAt}`
  - 失败钩子：`Click/Fill/Type/Press/Select/Wait/Goto` 返回错误前抓取产物
  - 落盘目录：`<LocalDataDir>/browser-artifacts/<yyyyMMdd>/<page_id>-<seq>/`
  - DOM 摘要：`document.documentElement.outerHTML` 截断 8KB + 选中元素 outerHTML（≤2KB）
  - 脱敏：移除 `value` 属性（input）、`Set-Cookie`/`Authorization` 相关文本、以及 `type=password` 元素的属性
  - 工具层结果增加 `failure_artifacts` 字段（仅在失败时出现）
- 不包含：trace zip（M6）、视频（M6）、HAR（M4）

## 验收标准

- [x] AC-1：故意超时用例（不存在的 selector）返回结果含 `failure_artifacts`，含截图路径且文件存在、尺寸 > 0
- [x] AC-2：`failure_artifacts.url` 与 `title` 与页面一致；`dom_excerpt` 长度 ≤8KB
- [x] AC-3：密码框的 `value` 不出现在 DOM 摘要与截图文件名中（grep 断言）
- [x] AC-4：每次失败目录不重名（并发两个 page 同时失败不覆盖）
- [x] AC-5：成功动作不产出产物（目录不增长）
- [x] AC-6：截图失败（页面已崩溃）时错误里保留原始错误码，产物部分写 `screenshot: error`，不让整个调用变 panic
- [x] AC-7：产物目录可配置，默认不落在工作区（避免污染 git）

## 实现说明

- `Artifacts` 实际字段：`screenshot`（路径或 `error`）、`screenshot_error`、`url`、`title`、`dom_excerpt`、`target_html`（选中元素，≤2KB）、`console_tail`、`captured_at`、`dir`。
- 失败错误用 `page.ActionError` 包装：`Error/Unwrap` 完全委托原错误，`core.IsCode`/`errors.As` 不变；产物永远不能覆盖原始错误码。
- 落盘目录：`<root>/<yyyyMMdd>/<safe-page-id>-<seq>/`，默认 root 为 `core.LocalDataDir()/browser-artifacts`；目录内写 `screenshot.png`、`artifacts.json`，有 DOM 摘要时另写 `dom.html`。
- 目录命名用进程内原子序号 + `os.Mkdir` 抢占；并发或进程重启遇到同名目录时递增重试，不覆盖已有证据。
- 截图复用 `Page.captureScreenshot`，格式 png、`captureBeyondViewport=false`；截图前静置 200ms，降低抓到导航中间态的概率。
- 脱敏在生成时执行：页面内 JS 克隆 DOM 并清空 value/textarea/password 属性；Go 侧用 HTML 解析器（`x/net/html`）遍历节点，password input 只留 `data-redacted="password"`，普通 input 删除 `value`，textarea 清空内容，文本/属性值/注释再跑纯文本脱敏。纯文本层覆盖 `Authorization`/`Cookie`/`Set-Cookie`/Bearer、`token`/`secret`/`password`/`api_key` 类键、URL userinfo 以及 query/fragment 中的敏感参数；`ScreenshotError` 和 DOM 读取错误日志同样脱敏。
- `ConsoleTail` 每页保留最新 20 条，包含 console 与 pageerror；捕获时复制并再次脱敏。
- 工具层：`browser_act`/`browser_open` 的失败 Result 增加 `failure_artifacts` 字段；只有确实抓到产物时才附加，参数错误、只读拦截与用户拒绝保持原行为。工具回灌使用 `CompactForTool` 裁剪副本（DOM 2KB、target 512B、最新 4 条 console、截图错误 512B），序列化后受 8KB 预算约束；完整 8KB DOM、20 条 console、截图和 manifest 仍以 `dir` 下的磁盘文件为准。
- 错误分类：element 编号失效改为 `detached`（动作失败），`invalid_selector` 视为参数错误；`Wait` 的运行时注入失败和合法 `WaitForURL` 超时/取消会抓产物，非法 selector/pattern、未知状态与跨 frame unsupported 不抓。
- legacy select 由 `perform` 抓取一次；`ActCore` 仅在错误链没有产物时才兜底，避免重复截图与重复目录。

## 技术说明

- 截图复用 `Page.Screenshot`（`Page.captureScreenshot`），格式 png、`captureBeyondViewport=false`。
- 脱敏在生成时执行（requirements §6.3），不做事后清理。
- 目录命名用时间 + 序号，避免依赖 UUID（Win7 无 `crypto/rand` 问题，但保持可排序）。
- 配置项：
  - `browser.artifacts_dir`：空=默认目录；相对路径相对 `LocalDataDir`，不会落到工作区。
  - `browser.artifacts_retention_days`：0=默认 3 天；负数=不自动清理。
- 保留策略只删除 root 下严格匹配 `yyyyMMdd` 的日期目录，不触碰用户自定义目录中的其他文件。

## 依赖与风险

- 依赖：SPEC-026（工具层已切到 core 接口）
- 风险（已缓解）：失败时页面可能正在导航，截图可能抓到中间态 → 截图前等待 200ms，截图失败仍保留 manifest。
- 风险（已决策）：DOM 摘要含用户数据 → 默认写本机 `LocalDataDir`，生成时脱敏，保留 3 天，且目录/保留天数可配置；不写入工作区。

## 验证方式

```powershell
go test ./internal/browser/page -run 'TestFailureArtifacts|TestArtifactsCompactForTool|TestPruneArtifactDirs' -count=1
go test ./internal/browser/page -race -count=1
go test ./internal/browser -run 'TestFailureArtifactsChromium109E2E|TestCoreE2ELegacySelectFailureArtifactsOnce' -count=1 -v
go test ./internal/tools -run 'TestBrowserFailureArtifacts' -count=1
go test ./internal/agent -run 'TestToolErrorAppendsFailureArtifacts' -count=1
# 手工触发一次 selector 超时，检查 <LocalDataDir>\browser-artifacts 下文件
```

## 未决问题

- [x] DOM 摘要是否允许落盘：默认写 `<LocalDataDir>/browser-artifacts`，保留最近 3 个自然日；`browser.artifacts_dir` / `browser.artifacts_retention_days` 可配置；脱敏在生成时执行。
- [x] `ConsoleTail` 保留条数：20 条。
