---
id: SPEC-072
title: M7 契约地基：ValueReader、M7 错误码与 Manager 隔离上下文适配
status: done
priority: P1
depends-on: []
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#FR-7.4
  - docs/browser-core-requirements.md#FR-7.5
owner: unassigned
---

# SPEC-072: M7 契约地基：ValueReader、M7 错误码与 Manager 隔离上下文适配

## 背景

M7 的 value 断言与工具需要读取表单控件的当前值，但冻结的 `core.Locator` 方法集只有 Count/Text/Attribute。按 M3–M6 先例，新增可选 Locator 扩展接口与稳定错误码，并在 Manager 装配层增加隔离 Context/Page 管理能力，供 M7 工具切换活动页、让旧 `browser_*` 工具与新工具共享同一页面。

## 范围

- 包含：
  - `core`：新增 `ValueReader` 可选接口（`Value(ctx context.Context) (string, error)`）；新增稳定错误码 `invalid_scenario`、`scenario_failed`、`expectation_failed`、`runner_failed` 与构造器，保持旧错误码有效且消息不回显敏感参数。
  - `page`：`*Locator` 实现 `Value(ctx)`（要求 attached，返回匹配元素的 `Match.Value`，遵循严格模式/句柄重试/错误码与 trace 观测）；不修改 `core.Locator` 接口方法集。
  - `core/fake`：fake Locator 实现 `Value(ctx)`；`fake.Page`/`Context` 保持既有 M5 拒绝语义。
  - `browser`：新增 `m7_adapter.go`，Manager 维护命名隔离 Context 列表（创建/使用/列表/关闭/清理），创建隔离 Context+Page 时同步 `m.activeTarget` 与 `eng.SetActiveTarget`，关闭时清理活动目标；`CoreClose`/`CloseAll` 清理映射；旧 `CorePage`/`OpenCore`/`ObserveCore`/`ActCore`/`CoreTabs` 行为不变。
  - 测试：`core` 错误码/ValueReader fake 测试、`page` Locator.Value 假传输测试、`m7_adapter` 单测或真机 E2E 覆盖。
- 不包含：
  - Runner/场景解析（SPEC-073/074）、报告/CLI（SPEC-075）、工具注册（SPEC-076）。

## 验收标准

- [x] AC-1：`core.ValueReader` 接口定义稳定；`page.Locator` 与 `fake.Locator` 均满足；读取普通输入/受控输入/空值/不可编辑元素行为正确，错误沿用 strict/not_visible/detached/timeout。
- [x] AC-2：4 个 M7 错误码可被 `core.AsPwError`/`core.IsCode` 识别，旧错误码与现有错误测试不回归。
- [x] AC-3：Manager M7 适配能创建/列出/切换/关闭隔离 Context；切换后 `CorePage` 返回新活动页，旧工具可操作同一页面；关闭活动 Context 后能重新创建；`CoreClose` 清理状态且幂等。
- [x] AC-4：`gofmt` 干净，`go test ./internal/browser/core ./internal/browser/page ./internal/browser` 编译/单测通过，旧 9 工具测试不回归。

## 技术说明

- `ValueReader` 放在 `core/locator.go` 或独立 `core/values.go`；page 实现复用 `Locator.perform`（`AttachedOnly: true`、`SkipScroll: true`），fn 内直接读取 `m.Value`，无需额外 CDP 调用。
- M7 错误码使用 `Code` 字符串常量并追加到 `core/errors.go` 既有常量区；`NewInvalidScenario(op, reason)` 等构造器保持固定 Hint。
- Manager M7 上下文条目记录 `id`、`core.Context`、`core.Page`、`core.ContextOptions` 摘要、创建时间；ID 校验 `[A-Za-z0-9_-]{1,32}`，自动生成 `ctx-1..`；`use` 时检查页面仍存活（`Page.Title`/`URL` 轻量探测或错误检查），失效条目返回 `detached`。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 代码改动：`internal/browser/core/values.go` 新增 `ValueReader`/`ElementFinder`/`ElementMatch`；`core/errors.go` 新增 4 个 M7 错误码与构造器；`page/locator_actions.go` 实现 `Locator.Value` 与 `Page.FindAll`；`core/fake/fake.go` 实现 fake `locator.Value`；`internal/browser/m7_adapter.go` 实现命名隔离 Context `M7ContextCreate/Use/Close/List/Entry/Find/ActivePage` 及活动目标同步；`internal/browser/manager.go` 增加 M7 字段、`NewIsolatedManager` 与关闭清理；首轮真机修复 `InspectTarget`/`inspectSelector` 改用 Manager 活动 `core.Page`（`evalAdapter`），使旧 `browser_act` 守卫与命名 Context 共享同一页面。
- 验证：`go test ./internal/browser/core -run TestM7 -count=1`、`go test ./internal/browser/page ./internal/browser -count=1`（本地无 Chromium 按门控 skip）、双架构构建通过；真实 Chromium 109 由 CI `TestBrowserM7E2E`（run `50744187310`）覆盖 create/list/use/close 与旧/新工具共享活动页。
