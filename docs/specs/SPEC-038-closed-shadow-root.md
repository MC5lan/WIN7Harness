---
id: SPEC-038
title: 支持 closed shadow root 内元素定位
status: done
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

- [x] AC-1：closed root 定位走 `DOM.getDocument{depth:-1, pierce:true}` → `DOM.performSearch{query, includeUserAgentShadowDOM:true}` → `DOM.getSearchResults` → `DOM.pushNodesByBackendIdsToFrontend` → `DOM.resolveNode{backendNodeId, executionContextId}`
- [x] AC-2：`shadow.html` 的 `#shadow-closed-btn` 可点击，`window.__shadowClosedClicks` 自增为 1
- [x] AC-3：OOPIF 内 closed root 在其所属 frame 的 session/world 内解析，不借用主 frame
- [x] AC-4：解析失败一律 fail closed（`unsupported_capability` 或 `not_visible` 按实际原因），不回退主文档、不点宿主元素
- [x] AC-5：禁止用 `element.shadowRoot` 判定 closed root（该值恒为 null，用它判断必然漏判）
- [x] AC-6：open shadow 路径行为不变，既有 `TestCoreE2E` 用例不回归
- [x] AC-7：`go test ./internal/browser/locator/... ./internal/browser/page/... -race -count=1` 全绿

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

- [x] `performSearch` 对非 css 选择器（text/role）的转换是否覆盖全部九类——影响：覆盖面；由实现者在 `closed_shadow.go` 注释中列明支持范围

## 实现记录（2026-12-15）

- 新增 `internal/browser/locator/closed_shadow.go`：先对目标 frame 执行 `DOM.getDocument{depth:-1,pierce:true}`，目标 frame 无 closed root 时直接返回空结果；否则用 `DOM.performSearch{query,includeUserAgentShadowDOM:true}` 和 `DOM.getSearchResults` 取候选，优先用 `getDocument` 的 nodeId→backendNodeId 索引映射，未知 nodeId 再用 `DOM.describeNode` 兜底，调用 `DOM.pushNodesByBackendIdsToFrontend` 后在同一 frame 的 `executionContextId` 执行 `DOM.resolveNode`（有 closed 候选但缺少该上下文 ID 时 fail closed）。目标 frame 文档通过 `rootFrameID`/`DOM.getFrameOwner` 锁定，OOPIF 使用自己的 session，禁止混入主 frame。
- `closed_shadow.go` 顶部逐项列明 css/text/role/label/placeholder/alt/title/testid/xpath 的 query 提取、精确过滤与未决范围；`DOM.performSearch` 只用于召回候选，最终由注入到目标 isolated world 的 `__w7h_sel.closedCandidate()` 精确校验。closed 判定只使用 `getRootNode()` 的 host 链与 `ShadowRoot.mode === "closed"`，不使用 `element.shadowRoot`。
- `internal/browser/page/closed_shadow.go` 接入 open 路径之后的 fallback：普通 `FindAll` 有匹配时完全不触发 closed CDP；closed 命中复用 SPEC-037 的 backend 句柄生命周期（`HandleSourceBackendNodeID`，`specOK=false`），句柄不能跨 world 重解析。`Resolve`、`Wait`、`Count`、动作阶段一及重解析路径统一使用该 fallback；显式 Scope 无法安全映射时 fail closed。
- `inject.js` 升级到 v7，新增 `closedCandidate` 及 closed root 内 label/accessibleName、text 最深匹配和常见单步 XPath 校验；OOPIF 与同源 iframe E2E 覆盖了子 frame session/world 和目标 frame 隔离。`testdata/browsersite/oopif-child.html` 增加 closed root 按钮用于真实浏览器测试。
- 新增 `internal/browser/locator/closed_shadow_test.go`、`internal/browser/page/closed_shadow_test.go`、`internal/browser/core_e2e_closed_shadow_windows_test.go`：覆盖 AC-1 调用顺序与参数、CDP 能力缺失 fail closed、open 路径不调用 closed CDP、句柄来源与 actionability、严格模式、Scope fail closed、Chromium 109 `shadow.html` 点击、九类选择器 closed 过滤及 OOPIF/同源 iframe 隔离。

### 本地验证

| 命令或检查 | 结果 |
| --- | --- |
| `go test ./internal/browser/locator -run 'TestClosedShadow' -race -count=1` | 通过 |
| `go test ./internal/browser -run 'TestCoreE2EClosedShadow' -count=1` | 通过（fixture 与 OOPIF 子用例全绿） |
| `go test ./internal/browser/locator/... ./internal/browser/page/... -race -count=1` | 通过（`W7H_REQUIRE_BROWSER=1`，含 page fixture） |
| `go test ./internal/browser -run 'TestCoreE2E' -count=1` | 通过（既有 E2E 回归全绿） |
| `node --check internal/browser/locator/inject.js` | 通过 |
| YAML 解析器（`gopkg.in/yaml.v3`）解析 `.github/workflows/ci.yml` | 通过；本机无 actionlint，**未在 GitHub 验证** |
| `git diff --check` | 通过 |

### CI 变更

- 增量更新 `.github/workflows/ci.yml`：保留所有既有 job 名与触发条件，仅在 `e2e-browser` job 的 required 清单加入 `TestCoreE2EClosedShadow`；该 job 已包含 `go test ./internal/browser/...`，命令来源为本票验证命令。
- 本地 YAML 解析通过；GitHub Actions 尚未实际运行。
