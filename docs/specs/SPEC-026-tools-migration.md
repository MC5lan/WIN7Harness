---
id: SPEC-026
title: 将 browser_observe/act 迁移到 Locator 且保持参数兼容
status: ready
priority: P1
depends-on: [SPEC-023, SPEC-025]
source:
  - docs/browser-core-requirements.md#FR-1.17
  - docs/browser-core-requirements.md#FR-1.18
  - docs/browser-core-requirements.md#NFR-5
owner: unassigned
---

# SPEC-026: 将 browser_observe/act 迁移到 Locator 且保持参数兼容

## 背景

Agent 现在依赖"编号元素 + `element` 参数"工作流。新引擎上线不能破坏这条路径，同时要让模型能用 role/name/testid 定位。这是 M1 唯一触碰 `internal/tools` 的票，必须一次切干净。

## 范围

- 包含：
  - `internal/browser/snapshot.go`：元素行追加 `role=`、`name=`、`testid=`（保留 `[n]` 编号与现有字段）
  - `internal/tools/browser.go`：`browser_act` 参数优先级 `selector` > `element` > `x/y`；`selector` 走新语法解析
  - 编号 → 元素句柄的映射改为"编号 → 稳定选择器"（生成 `testid` 优先，其次 `#id`，再次 `nth-of-type` 路径），避免页面重排后点错
  - 失败时返回结构化错误（错误码 + hint），不改变工具 JSON 外壳
  - `browser_open/observe/act` 从 `Manager` 切到 `core` 接口
- 不包含：`browser_tabs/downloads/export_table/close` 迁移（M2 再做），以及任何新工具

## 验收标准

- [ ] AC-1：`browser_observe` 输出仍含 `[1] ...` 编号行，且新增 `role=button name=登录 testid=login-btn` 形式的属性段
- [ ] AC-2：`browser_act{element:3}` 与 `browser_act{selector:"role=button[name=\"登录\"]"}` 点击同一元素（fixture 断言只触发一次点击）
- [ ] AC-3：`browser_observe` 输出里新增字段不改变 `FormatSnapshot` 的既有 Markdown 结构（表格/正文段落位置不变）
- [ ] AC-4：页面重排（插入一个元素导致序号偏移）后，旧编号不再静默点错：编号映射基于稳定选择器，偏移后返回 `ErrDetached` + hint"重新 observe"
- [ ] AC-5：`internal/tools/browser_test.go` 与 `internal/browser/snapshot_test.go` 全通过；新增至少 3 个断言
- [ ] AC-6：只读模式（`Mode=readonly`）下 `browser_act` 的写操作仍被拦截，错误文案不退化
- [ ] AC-7：`browser_open/observe/act` 在 `engine=chromium109` 与 `engine=webview2` 下行为一致（同一 fixture 断言）

## 技术说明

- 稳定选择器生成规则：`data-testid` > `id`（非自动生成）> `name` 属性 > `aria-label` > 结构路径 `div:nth-of-type(2) > button`。路径长度上限 4 段，超出则退化为"编号 + 结构校验"。
- 结构校验：点击前校验元素标签与文本摘要，不一致时返回 `ErrDetached` 而不是点错。
- 工具参数 `selector` 与旧 `selector`（裸 CSS）兼容：无前缀时按 SPEC-021 规则当 CSS 处理。

## 依赖与风险

- 依赖：SPEC-023（动作）、SPEC-025（导航，`browser_open` 用 goto）
- 风险：`observe` 输出变长可能触发模型上下文预算（`internal/tools` 有 max_chars 限制）→ 属性段只在有值时输出
- 风险：双轨期 `Manager` 仍持有连接，切轨时可能出现两个浏览器实例 → 切换必须复用 `Manager` 已启动的进程与连接，不另起一个

## 验证方式

```powershell
go test ./internal/tools -run TestBrowser -count=1
go test ./internal/browser -run TestSnapshot -count=1
# 手工：browser_open + browser_observe + browser_act（编号与 selector 各一次）
```

## 未决问题

- [ ] 编号映射是否持久化到 session（跨工具调用）还是每轮 observe 重建 — 建议每轮重建 + 结构校验
