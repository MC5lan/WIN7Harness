---
id: SPEC-023
title: 实现点击与输入动作
status: ready
priority: P1
depends-on: [SPEC-022]
source:
  - docs/browser-core-requirements.md#FR-1.9
  - docs/browser-core-requirements.md#FR-1.10
owner: unassigned
---

# SPEC-023: 实现点击与输入动作

## 背景

现有 `ClickPoint` 只发一次左键 `mousePressed/Released`，`InsertText` 走 `Input.insertText`，没有修饰键、双击、右键、逐字符输入，也没有对受控输入框的完整事件序列。本票补齐 `Locator.Click/Fill/Type/Press/Select` 的真实行为。

## 范围

- 包含：
  - 点击：左/右/中键，单击/双击（`clickCount`），修饰键（Alt/Ctrl/Meta/Shift），相对坐标（元素内偏移）
  - 输入：`fill`（focus → 全选 → `Input.insertText` → 派发 `input`+`change`）、`type`（逐字符 `Input.dispatchKeyEvent`，支持 delay）、`press`（组合键解析 `Control+A`）、`selectOption`（byValue/byLabel/byIndex）
  - `check/uncheck`（基于 `checked` 状态幂等）
  - 所有动作前置 SPEC-022 的 actionability，动作后等待短稳定（可配）
- 不包含：拖拽（M2 之后）、文件上传（M3）、剪贴板读写（M5）

## 验收标准

- [ ] AC-1：右键点击在 `form.html` 上触发 `contextmenu` 事件（fixture 记录到 `window.__lastEvent`）
- [ ] AC-2：`Ctrl+点击` 在 `popup.html` 上打开新 page（配合 SPEC-024 的 popup 纳管）
- [ ] AC-3：双击触发 `dblclick`，且 `clickCount` 序列为 1,2（可在 fixture 中记录）
- [ ] AC-4：中键点击触发 `auxclick`（`button===1`）
- [ ] AC-5：相对坐标 `{x:5,y:5}` 命中元素左上角 5px 处（fixture 在 `mousemove` 记录坐标）
- [ ] AC-6：受控输入框（React 风格：value setter 拦截 + `input` 监听）`fill` 后框架状态与 DOM 值一致
- [ ] AC-7：`type` 逐字符输入 20 字符，字符顺序与事件次数正确（fixture 记录 `keydown` 序列）
- [ ] AC-8：`selectOption(byLabel:"北京")` 选中 `<option>北京</option>`；`byIndex:0` 选中首项；`byValue` 命中 value
- [ ] AC-9：`check()` 对已勾选元素不产生重复 `change` 事件；`uncheck()` 反之
- [ ] AC-10：动作失败时错误码来自 SPEC-020 枚举，不含 panic

## 技术说明

- 点击序列：`mouseMoved` → `mousePressed{button,clickCount,modifiers}` → `mouseReleased`；双击需两组且第二组 `clickCount=2`。
- 修饰键位掩码：Alt=1, Ctrl=2, Meta=4, Shift=8。
- `fill` 对 `contenteditable` 用 `Input.insertText`；对普通 input 先 `focus` + `document.execCommand('selectAll')` 等效（用 CDP `Input.dispatchKeyEvent` Ctrl+A 也可，二选一并记录）。
- `type` 的逐字符必须走 `Input.dispatchKeyEvent{type:'keyDown'/'char'/'keyUp'}`，不能退化成 `insertText`（否则框架无法感知键盘事件）。

## 依赖与风险

- 依赖：SPEC-022（actionability）
- 风险：受控输入框的 React/Vue value setter 拦截在 109 上表现一致，但需 fixture 覆盖两类框架风格
- 风险：IME/中文输入逐字符可能触发组合事件，`type` 默认按字符而非按键，需在文档注明不支持 IME 组合

## 验证方式

```powershell
go test ./internal/browser/page -run TestClick -count=1
go test ./internal/browser/page -run TestInput -count=1
# 集成子集需 cmd/browsersite
```

## 未决问题

- [ ] `press` 的键名映射是否复用现有 `resolveKey`（`internal/browser/cdp.go`）— 建议复用并补全 F1–F12
- [ ] `type` 默认 delay 取 0 还是 10ms（0 更快，但部分页面依赖间隔）
