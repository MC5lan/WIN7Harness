---
id: SPEC-021
title: 支持九类选择器语法与 frame 注入引擎
status: ready
priority: P1
depends-on: [SPEC-020]
source:
  - docs/browser-core-requirements.md#FR-1.2
  - docs/browser-core-requirements.md#FR-1.3
  - docs/browser-core-requirements.md#FR-1.4
  - docs/browser-core-requirements.md#FR-1.5
owner: unassigned
---

# SPEC-021: 支持九类选择器语法与 frame 注入引擎

## 背景

现有 `browser_act` 只有 `element` 编号与裸 CSS（`elementRefJS`/`elementLookupJS`）。要支持 `role=button[name="登录"]` 这类语义定位，需要在 frame 内注入选择器引擎，并处理严格模式与 shadow DOM。

## 范围

- 包含：
  - `internal/browser/core/locator.go` 中的语法解析器：`css=`、`xpath=`、`text=`、`role=<role>[name="..."]`、`label=`、`placeholder=`、`alt=`、`title=`、`testid=`
  - 无前缀默认 CSS；以 `//` 或 `..` 开头视为 XPath（兼容 Playwright 习惯）
  - 严格模式（默认开）与 `nth/first/last` 派生
  - `internal/browser/locator/inject.js` + `inject.go`：幂等注入（`window.__w7h_sel` 存在即跳过），经 `Runtime.evaluate` 注入、`Runtime.callFunctionOn` 调用
  - open shadow root 递归遍历（深度上限 10）
- 不包含：closed shadow root（M2/SPEC 序列中的 M2 票）、跨 frame 链式（M2）、actionability（SPEC-022）

## 验收标准

- [ ] AC-1：九类语法各至少 2 个正例、1 个反例单测通过（解析器层，不依赖浏览器）
- [ ] AC-2：`role=button[name="登录"]` 能命中 `<button aria-label="登录">`、`<button>登录</button>`，不命中 `role=link` 元素
- [ ] AC-3：多匹配时返回 `ErrStrictMode`，且错误中含匹配数量与首个匹配的外框描述；`nth(1)`/`first()`/`last()` 精确定位
- [ ] AC-4：同一 frame 连续注入两次，`window.__w7h_sel.version` 不变、函数计数不变（幂等）
- [ ] AC-5：`testid=` 能命中 open shadow root 内部元素（深度 ≤10）
- [ ] AC-6：`text=` 支持子串匹配与去空白（`text=" 登 录 "` 命中"登录"），不做正则（正则留 M2）
- [ ] AC-7：解析失败返回 `ErrInvalidSelector`（新增错误码，需在 SPEC-020 错误模型基础上追加）

## 技术说明

- 注入脚本单文件、无依赖、ES5 语法（Chromium 109 支持 ES2020，但 fixture 可能注入到旧页；保持 ES5 更稳）。
- `role` 计算遵循 ARIA 隐式角色映射的最小集：`button/a/link/input[type=checkbox|radio|text]/select/textarea/img/h1-h6/li/table`。
- XPath 走 `document.evaluate`，返回节点后仍需经过可见性判断（在 SPEC-022）。
- 选择器字符串会进入日志与错误信息，需截断 256 字符。

## 依赖与风险

- 依赖：SPEC-020（接口与错误模型）
- 风险：`role` 隐式映射做全等于 ARIA 规范成本高；本票只做清单内元素，其余返回 `ErrInvalidSelector` 并提示用 css
- 风险：注入脚本与页面 CSP 冲突——`Runtime.evaluate` 不受 CSP 限制，但若页面覆盖 `window.__w7h_sel` 需检测并重注入

## 验证方式

```powershell
go test ./internal/browser/core -run TestParseSelector -count=1
go test ./internal/browser/locator -count=1   # 需 browsersite + chromium109 才跑集成子集，其余 skip
```

## 未决问题

- [ ] `text=` 是否需要 `text=/regex/` 语法（M2 再定）
- [ ] 中文全角空格与换行归一化规则（建议：`\s+` → 单空格 + trim）
