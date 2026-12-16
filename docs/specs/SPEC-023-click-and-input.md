---
id: SPEC-023
title: 实现点击与输入动作
status: done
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

- [x] AC-1：右键点击在 `form.html` 上触发 `contextmenu` 事件（fixture 记录到 `window.__lastEvent`）
- [x] AC-2：`Ctrl+点击` 在 `popup.html` 上打开新 page（配合 SPEC-024 的 popup 纳管）
- [x] AC-3：双击触发 `dblclick`，且 `clickCount` 序列为 1,2（可在 fixture 中记录）
- [x] AC-4：中键点击触发 `auxclick`（`button===1`）
- [x] AC-5：相对坐标 `{x:5,y:5}` 命中元素左上角 5px 处（fixture 在 `mousemove` 记录坐标）
- [x] AC-6：受控输入框（React 风格：value setter 拦截 + `input` 监听）`fill` 后框架状态与 DOM 值一致
- [x] AC-7：`type` 逐字符输入 20 字符，字符顺序与事件次数正确（fixture 记录 `keydown` 序列）
- [x] AC-8：`selectOption(byLabel:"北京")` 选中 `<option>北京</option>`；`byIndex:0` 选中首项；`byValue` 命中 value
- [x] AC-9：`check()` 对已勾选元素不产生重复 `change` 事件；`uncheck()` 反之
- [x] AC-10：动作失败时错误码来自 SPEC-020 枚举，不含 panic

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

- [x] `press` 键名映射不复用旧包 `resolveKey`（避免 page 反向依赖父包），新表补全 F1–F12 并有单测
- [x] `type` 默认 delay = 0，调用方可通过 `ActionOptions.Delay` 指定

## 实现记录（2026-12-12）

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/page/keys.go` | `parseKeyChord`（Control+A 等）、修饰键位掩码、F1–F12 / 方向键 / 编辑键映射、逐字符 keyDown/keyUp |
| `internal/browser/page/page.go` | `ClickPoint`：左/右/中键、双击 clickCount 序列、修饰键、`buttons` 位掩码；中键临时抑制自动滚动以保证 auxclick |
| `internal/browser/page/locator_actions.go` | Click/Fill/Type/Press/Select/Check/Uncheck/Hover/Focus/Scroll；Fill 用 focus→全选→insertText→change |
| `internal/browser/locator/inject.js` | `prepareFill`/`setEmpty`/`fire`/`selectOption`/`checkedState` 页面侧辅助 |

### 决策

- 键名映射不复用旧包 `resolveKey`（`page` 不反向 import 父包），新表补全 F1–F12；用单测锁住常用键。
- `type` 默认 delay = 0（调用方可传 Delay）；逐字符必须走 `Input.dispatchKeyEvent`。
- 工具旧 `type` 的"先清空"语义由 `Fill` 承担（见 SPEC-026），Locator.Type 保持追加输入。
- 中键：Windows 自动滚动会吞掉 auxclick，点击期间在捕获阶段临时 `preventDefault` 仅禁用自动滚动。
- 相对坐标按元素左上角计算（Playwright 语义），不是中心偏移。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/browser/page -run 'TestParseKeyChord|TestClickParams' -count=1` | ok |
| `go test ./internal/browser -run TestCoreE2EActions -count=1 -v` | PASS（右键 contextmenu、中键 auxclick、双击 detail=2、相对坐标、受控输入、20 字符 type、select 三种方式、check 幂等） |
| `go test ./internal/browser -run TestCoreE2EMultiPage -count=1 -v` | PASS（Ctrl+点击打开新 page） |

### 已知限制

- IME/中文组合输入不模拟，`type` 按字符而非物理按键序列。
- 拖拽、文件上传、剪贴板留 M2/M3/M5。
## 修订（2026-12-12 复查）

- 点击错误不再一律包装成 `detached`：连接/页面已关闭 → `detached` 且不重试；其它输入故障原样返回；只有 `not_visible`/`blocked` 与显式 `RetryableAction()` 才重试。
- 收窄序号越界（`Nth(n)` 超范围）立即 `detached`，不再拿零值 Match 空等。