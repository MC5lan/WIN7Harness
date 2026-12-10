---
id: SPEC-022
title: 实现 actionability 检查与自动滚动
status: ready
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

- [ ] AC-1：`blocked.html` 上点击被遮罩元素返回 `ErrBlocked`，错误含遮挡元素的选择器/文本；移除遮罩后同一操作自动通过（不需重试）
- [ ] AC-2：`slow.html`（1500ms 后才出现按钮）在 `LocatorTimeout` 内命中，命中前不会误点
- [ ] AC-3：`animated.html` 位移元素在动画期间返回"not stable"内部状态，动画结束（≤800ms）后动作成功
- [ ] AC-4：`display:none`/`visibility:hidden`/`opacity:0` 的判定与浏览器一致（opacity:0 视为不可见）
- [ ] AC-5：视口外元素（需滚动 2 屏）会自动滚动并点击成功；滚动后坐标与 `getBoundingClientRect` 一致（误差 ≤1px）
- [ ] AC-6：元素在等待期间被移除时返回 `ErrDetached` 而不是超时
- [ ] AC-7：六个条件各有独立单测（用 fake DOM 或 fixture 页），失败原因可区分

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

- [ ] `force: true` 是否跳过全部六条件（建议：跳过 receives-events 与 stable，其余保留）
