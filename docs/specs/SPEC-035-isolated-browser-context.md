---
id: SPEC-035
title: 支持隔离 BrowserContext 的创建、列举与销毁
status: in-progress
priority: P1
depends-on: [SPEC-034]
source:
  - docs/browser-core-requirements.md#FR-2.1
  - docs/browser-core-m2-plan.md#WP2-Context-生命周期15d
  - docs/browser-core-m2-plan.md#0-访谈确认记录
  - docs/browser-core-requirements.md#NFR-9
owner: unassigned
---

# SPEC-035: 支持隔离 BrowserContext 的创建、列举与销毁

## 背景

现有实现只有单一持久 profile，多账号（例如两个 OA 身份）同时在线会互相覆盖 Cookie。M2 需要"登录窗口用持久 profile、业务任务用临时隔离 Context"的边界（M2-14）。

`core.Context` / `core.Engine{NewContext, Contexts, Close}` 接口已在 SPEC-020 定义，本票只补实现，不改签名。

## 范围

- 包含：
  - `Target.createBrowserContext` / `disposeBrowserContext` / `getBrowserContexts` 封装
  - `page.Engine` 的 `NewContext` / `Contexts` / `Context.Close` 实现
  - Page 归属：`Target.createTarget{browserContextId}`
  - 并发上限与空闲回收（默认值见下）
  - M5 字段的"已定义未实现"处理
- 不包含：`storageState` 导入导出、权限授予、设备仿真（M5）；Context 隔离的端到端断言（SPEC-040）

## 验收标准

- [ ] AC-1：`NewContext` 调 `Target.createBrowserContext`；`Contexts()` 返回存活 Context；`Context.Close` 调 `disposeBrowserContext`
- [ ] AC-2：无参默认 Context 绑定持久 user-data-dir（供登录窗口使用），与临时 Context 行为可区分
- [ ] AC-3：Page 由所属 Context 创建；Context 关闭后其 Page 一律失效，后续调用返回 `detached`
- [ ] AC-4：`createTarget` 请求携带正确的 `browserContextId`（假 transport 断言请求体，不依赖浏览器）
- [ ] AC-5：默认上限 `MaxContexts=4`、`MaxPagesPerContext=8`；空闲 10 分钟仅回收 `Pages()==0` 的 Context；三项均可配置；超限返回结构化错误，不 panic、不 OOM
- [ ] AC-6：因空闲回收被销毁的 Context，其后调用返回 `detached` 并在消息中说明"已因空闲回收关闭"
- [ ] AC-7：`ContextOptions` 的 `StorageState/Viewport/Permissions/Locale/TimezoneID` 非零时返回 `unsupported_capability`；`Options()` 原样返回调用方传入值
- [ ] AC-8：`go test ./internal/browser/page/... ./internal/browser/core/... -race -count=1` 全绿

## 技术说明

- 隔离口径四项：Cookie、cache、localStorage、默认权限状态。真实隔离在 SPEC-040 用 `context.html` 端到端验证；本票只保证 ContextId 正确传递与生命周期语义。
- 空闲回收的判定必须"时间 + 无 Page"双条件：只按时间会杀掉长流程，只按 Page 数会漏掉空壳 Context。
- 回收计时器不得在持有 Page 锁时触发 dispose，避免与正在执行的动作互锁。
- 若 `createBrowserContext` 在 WebView2 上不可用，返回 `unsupported_capability`，不得静默退化为单 Context。

## 依赖与风险

- 依赖：SPEC-034 的 Session/Target 封装
- 风险：`disposeBrowserContext` 会连带关闭其下 Page，若上层仍持有 Page 引用，需保证失效而非 panic
- 风险：默认 4/8 是针对开发机的经验值；Win7 真机数据在 SPEC-019 release gate 补，不影响本票

## 验证方式

```powershell
go test ./internal/browser/page -run TestContext -race -count=1
go test ./internal/browser/core/... -run TestContract -count=1
```

真实浏览器冒烟：建两个 Context → 各自 `Runtime.evaluate("document.cookie='a=1'")` → 断言互不可见（完整断言在 SPEC-040）。

## 未决问题

- [ ] 无
