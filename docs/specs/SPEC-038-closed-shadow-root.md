---
id: SPEC-038
title: 支持 closed shadow root 内元素定位
status: draft
priority: P1
depends-on: [SPEC-036, SPEC-037]
source:
  - docs/browser-core-requirements.md#FR-2.4
  - docs/browser-core-m2-plan.md#WP4-句柄与-Shadow-DOM15d
owner: unassigned
---

# SPEC-038: 支持 closed shadow root 内元素定位

## 背景

open shadow root 已经可用（`inject.js:150-152` 遍历 `shadowRoot`）。closed root 对页面脚本不可见，`host.shadowRoot` 恒为 null，注入脚本的遍历到此为止。

109 提供了 DOM 域的旁路：`DOM.getDocument{pierce:true}` 能看到 closed root 的节点树，`DOM.performSearch` 能按选择器搜索，再用 `backendNodeId` 解析到 objectId。这是 M2-11 指定的路径。

## 范围

- 包含：
  - 新增 `internal/browser/locator/closed_shadow.go`：pierce + performSearch 解析
  - 与 SPEC-037 句柄模型的对接
  - OOPIF 内 closed root 的处理（用该 frame 自身 session）
- 不包含：open shadow（已完成）、新选择器语法

## 验收标准

- [ ] AC-1：closed root 定位走 `DOM.getDocument{depth:-1, pierce:true}` → `DOM.performSearch{query, includeUserAgentShadowDOM:true}` → `DOM.getSearchResults` → `DOM.pushNodesByBackendIdsToFrontend` → `DOM.resolveNode{backendNodeId, executionContextId}`
- [ ] AC-2：`shadow.html` 的 `#shadow-closed-btn` 可点击，`window.__shadowClosedClicks` 自增为 1
- [ ] AC-3：OOPIF 内 closed root 在其所属 frame 的 session/world 内解析，不借用主 frame
- [ ] AC-4：解析失败一律 fail closed（`unsupported_capability` 或 `not_visible` 按实际原因），不回退主文档、不点宿主元素
- [ ] AC-5：禁止用 `element.shadowRoot` 判定 closed root（该值恒为 null，用它判断必然漏判）
- [ ] AC-6：open shadow 路径行为不变，既有 `TestCoreE2E` 用例不回归
- [ ] AC-7：`go test ./internal/browser/locator/... ./internal/browser/page/... -race -count=1` 全绿

## 技术说明

- `performSearch` 的 query 与选择器语法的映射：css 直接可用；text/role/label 等需先在 closed root 内取候选再过滤，转换规则写在 `closed_shadow.go` 顶部注释里。
- `backendNodeId` 需要 `pushNodesByBackendIdsToFrontend` 才能得到 nodeId；解析到 objectId 时必须指定该 frame 的 `executionContextId`，否则拿到的是主文档上下文。
- `pierce:true` 只穿透同一 target 的 shadow 树；OOPIF 是独立 target，必须分开取文档。

## 依赖与风险

- 依赖：SPEC-036（session/world 归属）、SPEC-037（句柄结构）
- 风险：`performSearch` 在超大页面上有性能开销 → 仅当 open 路径与常规查询都失败时才启用，且限制在目标 frame
- 风险：closed root 内元素可能在动画中不可见 → 仍走 actionability 检查，不因"能解析到"就直点

## 验证方式

```powershell
go test ./internal/browser/locator -run 'TestClosedShadow' -race -count=1
go test ./internal/browser -run 'TestCoreE2EClosedShadow' -count=1
```

手工复核：`browsersite` 打开 `shadow.html`，确认 open 与 closed 两个按钮都能点，且状态文案分别更新。

## 未决问题

- [ ] `performSearch` 对非 css 选择器（text/role）的转换是否覆盖全部九类——影响：覆盖面；由实现者在 `closed_shadow.go` 注释中列明支持范围
