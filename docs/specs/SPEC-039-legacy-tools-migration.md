---
id: SPEC-039
title: 将 tabs/close/export_table/downloads 迁移到 core 接口
status: draft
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

- [ ] AC-1：四个工具的名称、参数 schema、返回 JSON 外壳与迁移前逐字段一致（含 `code`/`error` 结构）
- [ ] AC-2：`browser_tabs` 的列出与切换走 core Page 列表，与 `Context.Pages()` 结果一致
- [ ] AC-3：`browser_close` 走 `Context.Close()`，重复关闭返回幂等结果而非报错
- [ ] AC-4：`browser_export_table` / `browser_downloads` 的输出与迁移前一致（列名、行数、文件元信息字段）
- [ ] AC-5：`browser_open/observe/act` 行为不退化（SPEC-026 用例全绿）
- [ ] AC-6：旧 `Manager` 未被新增方法或字段；仅保留为兼容适配
- [ ] AC-7：`go test ./internal/tools -run TestBrowser -count=1` 全绿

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

- [ ] `browser_downloads` 的读路径在 M3 之前能提供多少字段——影响：迁移后可保留字段数；不影响本票验收口径（与迁移前一致）
