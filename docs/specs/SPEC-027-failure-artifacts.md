---
id: SPEC-027
title: 动作失败时归档截图与 DOM 摘要
status: draft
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

- [ ] AC-1：故意超时用例（不存在的 selector）返回结果含 `failure_artifacts`，含截图路径且文件存在、尺寸 > 0
- [ ] AC-2：`failure_artifacts.url` 与 `title` 与页面一致；`dom_excerpt` 长度 ≤8KB
- [ ] AC-3：密码框的 `value` 不出现在 DOM 摘要与截图文件名中（grep 断言）
- [ ] AC-4：每次失败目录不重名（并发两个 page 同时失败不覆盖）
- [ ] AC-5：成功动作不产出产物（目录不增长）
- [ ] AC-6：截图失败（页面已崩溃）时错误里保留原始错误码，产物部分写 `screenshot: error`，不让整个调用变 panic
- [ ] AC-7：产物目录可配置，默认不落在工作区（避免污染 git）

## 技术说明

- 截图复用 `CDPConn.Screenshot`（`Page.captureScreenshot`），格式 png、`captureBeyondViewport=false`。
- 脱敏在生成时执行（requirements §6.3），不做事后清理。
- 目录命名用时间 + 序号，避免依赖 UUID（Win7 无 `crypto/rand` 问题，但保持可排序）。

## 依赖与风险

- 依赖：SPEC-026（工具层已切到 core 接口）
- 风险：失败时页面可能正在导航，截图可能抓到中间态 → 截图前等待 200ms 或跳过并记录
- 风险：DOM 摘要含用户数据，需与 C-01 安全策略一致（是否允许落盘需在文档写明）

## 验证方式

```powershell
go test ./internal/browser/page -run TestFailureArtifacts -count=1
# 手工触发一次 selector 超时，检查 <LocalDataDir>\browser-artifacts 下文件
```

## 未决问题

- [ ] DOM 摘要是否允许落盘（含内网数据）或改为仅返回内存不写文件 — 建议默认写文件 + 保留 3 天
- [ ] `ConsoleTail` 保留条数（建议 20 条）
