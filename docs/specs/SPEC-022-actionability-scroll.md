---
id: SPEC-022
title: 实现 actionability 检查与自动滚动
status: done
priority: P1
depends-on: [SPEC-021]
source:
  - docs/browser-core-requirements.md#FR-1.6
  - docs/browser-core-requirements.md#FR-1.7
  - docs/browser-core-requirements.md#FR-1.8
owner: unassigned
---

# SPEC-022: 实现 actionability 检查与自动滚动

## 背景

现有 `resolveElementCenter` 直接取 `getBoundingClientRect` 中点点击，慢加载、动画、被遮挡元素会静默点空。需要 Playwright 式六条件检查与滚动。

## 范围

- 包含：
  - `internal/browser/locator/actionability.go`：attached / visible / stable / enabled / editable / receives events
  - 轮询策略：间隔 50ms 起、指数退避、上限 500ms、总时长受 `ActionTimeout` 约束
  - 遮挡检测：`document.elementFromPoint` + 祖先链 `contains`；`pointer-events:none` 不算遮挡
  - 自动滚动：优先 `DOM.scrollIntoViewIfNeeded`（需 `DOM.getDocument` 取 nodeId），失败回退 `scrollIntoView({block:'center'})`
  - 失败时产出 `PwError{Code: ErrNotVisible|ErrBlocked|ErrDetached}` 并附最后判定原因
- 不包含：点击/输入本身（SPEC-023）、视觉稳定性以外的布局断言

## 验收标准

- [x] AC-1：`blocked.html` 上点击被遮罩元素返回 `ErrBlocked`，错误含遮挡元素的选择器/文本；移除遮罩后同一操作自动通过（不需重试）
- [x] AC-2：`slow.html`（1500ms 后才出现按钮）在 `LocatorTimeout` 内命中，命中前不会误点
- [x] AC-3：`animated.html` 位移元素在动画期间返回"not stable"内部状态，动画结束（≤800ms）后动作成功
- [x] AC-4：`display:none`/`visibility:hidden`/`opacity:0` 的判定与浏览器一致（opacity:0 视为不可见）
- [x] AC-5：视口外元素（需滚动 2 屏）会自动滚动并点击成功；滚动后坐标与 `getBoundingClientRect` 一致（误差 ≤1px）
- [x] AC-6：元素在等待期间被移除时返回 `ErrDetached` 而不是超时
- [x] AC-7：六个条件各有独立单测（用 fake DOM 或 fixture 页），失败原因可区分

## 技术说明

- "receives events" 判定：`elementFromPoint(cx,cy)` 结果必须是被测元素本身或其后代；否则再查是否被 `pointer-events:none` 的祖先覆盖。
- `DOM.scrollIntoViewIfNeeded` 需要 `DOM.enable` + `DOM.getDocument`；若 nodeId 失效（页面跳转）走 `ErrDetached` 重解析。
- 稳定性判定：连续两次 `getBoundingClientRect`（间隔 ≥2 帧）一致，且无 `transition` 进行中（可用 `getAnimations()` 存在 running 动画判否，109 支持）。

## 依赖与风险

- 依赖：SPEC-021（元素定位）
- 风险：`getAnimations()` 在某些页面返回空但 CSS 动画在跑（合成层动画），可能误判稳定 → 用两次 rect 比对兜底
- 风险：滚动容器是嵌套 iframe 时坐标换算错误（M2 处理，本票先只支持主 frame）

## 验证方式

```powershell
go test ./internal/browser/locator -run TestActionability -count=1
go test ./internal/browser/locator -run TestScrollIntoView -count=1
# 集成：需 cmd/browsersite + chromium109
```

## 未决问题

- [x] `force: true` 跳过 visible、stable、receives-events，保留 attached/enabled/editable

## 实现记录（2026-12-12）

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/locator/actionability.go` | 六条件 `State`/`Check`、`PollInterval`（50ms 起指数退避、500ms 上限）、`SameRect` 容差比较 |
| `internal/browser/locator/inject.js` | 采集 visible/enabled/editable/rect/blocker；`elementFromPoint` 支持 shadow root 与 pointer-events 豁免 |
| `internal/browser/page/locator_actions.go` | 两段等待：先等选择器出现（LocatorTimeout），再轮询 actionability（ActionTimeout）；每轮重新解析，避免 objectId 失效 |
| `internal/browser/page/page.go` | `ScrollIntoView` 后重新取 rect 再点击；消失元素返回 Detached |

### 决策

- `Force` 跳过 visible、stable、receives-events，保留 attached/enabled/editable（关闭原未决问题）。
- 稳定性用连续两次 rect 比对（容差 1px）兜底，不单独依赖 `getAnimations()`。
- 遮挡物描述包含标签/id/文本；shadow root 内用 `getRootNode().elementFromPoint`，避免把宿主误判为遮挡。
- 阶段二预算耗尽返回最后一次具体原因（NotVisible/Blocked），不包装成 Timeout。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/browser/locator -run 'TestActionability|TestPollInterval|TestSameRect' -count=1` | ok |
| `go test ./internal/browser -run TestCoreE2EActionability -count=1 -v` | PASS（blocked/slow/animated/opacity/自动滚动/移除后 Detached） |
| `go test ./internal/browser/core -run TestDetachedWhenRemovedDuringAction -count=1` | ok |

### 已知限制

- 嵌套滚动容器与跨域 iframe 坐标换算留 M2；当前只保证主 frame 与同源页面。
- 稳定判定以 rect 为准，合成层动画在矩形不变时可能视为稳定（与票据风险一致）。
## 修订（2026-12-12 复查）

- 读操作（`Text`/`Attribute`）改为 `AttachedOnly`：隐藏元素可立即读取，不滚屏、不等满 ActionTimeout。
- 显式 `Timeout` 现在是两阶段共享总预算；此前每阶段各计一次，实际耗时可达 2×。
- `Scroll` 改为滚动元素自身（inject 的 `scrollElement`），只要求 attached：禁用控件/隐藏容器的滚动不再被拦。