---
id: SPEC-021
title: 支持九类选择器语法与 frame 注入引擎
status: done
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

- [x] AC-1：九类语法各至少 2 个正例、1 个反例单测通过（解析器层，不依赖浏览器）
- [x] AC-2：`role=button[name="登录"]` 能命中 `<button aria-label="登录">`、`<button>登录</button>`，不命中 `role=link` 元素
- [x] AC-3：多匹配时返回 `ErrStrictMode`，且错误中含匹配数量与首个匹配的外框描述；`nth(1)`/`first()`/`last()` 精确定位
- [x] AC-4：同一 frame 连续注入两次，`window.__w7h_sel.version` 不变、函数计数不变（幂等）
- [x] AC-5：`testid=` 能命中 open shadow root 内部元素（深度 ≤10）
- [x] AC-6：`text=` 支持子串匹配与去空白（`text=" 登 录 "` 命中"登录"），不做正则（正则留 M2）
- [x] AC-7：解析失败返回 `ErrInvalidSelector`（新增错误码，需在 SPEC-020 错误模型基础上追加）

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

- [ ] `text=` 是否需要 `text=/regex/` 语法（M2 再定，本票不做）
- [x] 中文全角空格与换行归一化规则：`text=` 移除全部空白（含全角空格），其它语法 `\s+` → 单空格 + trim

## 实现记录（2026-12-12）

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/core/locator.go` | 九类语法解析器 `ParseSelector`（css/xpath/text/role/label/placeholder/alt/title/testid）、`CompactText`/`NormalizeText`，解析失败统一 `NewInvalidSelector` |
| `internal/browser/locator/inject.js` | ES5 单文件引擎：`window.__w7h_sel`、open shadow 递归（深度 10）、role/accessible name、text 去空白、stableSelector、actionability 探针 |
| `internal/browser/locator/inject.go` | `go:embed` + `Ensure` 幂等注入、FindAll/Center/Scroll/Text/Attribute 等调用封装 |
| `internal/browser/locator/match.go` | 纯 Go DOM 匹配器（单测用）：CSS 子集、role/name、text/testid、shadow 深度边界 |
| `internal/browser/locator/stable.go` | 稳定选择器生成（testid > 非自动 id > name > aria-label > ≤4 段结构路径） |
| `internal/browser/page/{engine,page,locator_actions}.go` | 真实 `core.Engine/Page/Locator`：page 级 CDP 直连、每 page 独立连接、两段等待、协议调用 |
| `internal/browser/core/fake/fake.go` | fake 元素增加 Role/Name/TestID，按 `core.ParseSelector` 语义匹配，非法选择器直接报错 |
| `testdata/browsersite/shadow.html` | 开放根按钮补 `data-testid`，用于 AC-5 |

### 决策

- `text=` 比较移除双方全部空白（满足 AC-6 的 `" 登 录 "` 命中"登录"），不做正则；正则留 M2。
- 解析器落在 `core`（票据指定位置），`locator` 只做别名，避免两套类型。
- 真实 role/可见性/shadow 以注入 JS 为准；Go 匹配器只服务离线单测，不承诺 100% 等价。
- 严格模式错误在 `Cause` 中补充"命中数量 + 首个匹配标签/文本/外框"，满足 AC-3。
- 无前缀按 CSS；以 `//`/`..` 开头按 XPath；`[data-x=1]` 不会被误判为未知前缀。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/browser/core/... ./internal/browser/locator ./internal/browser/page -count=1` | ok |
| `go test ./internal/browser -run TestCoreE2ESelectors -count=1 -v` | PASS（Chromium 109 实测：role/text/testid/shadow/严格模式/幂等注入） |
| `go test -race ./internal/browser/locator ./internal/browser/page -count=1` | ok |
| `go build ./...` / `GOARCH=386 go build ./...` | 通过 |

### 已知限制

- closed shadow root、跨 frame 链式（M2）未实现；XPath 的 Go 离线匹配器返回空，真实路径走 `document.evaluate`。
- role 隐式映射只覆盖票据清单；其它元素需显式 `role` 或用 CSS。

### CI

Windows `go test ./...` 覆盖全部单测与 E2E（无 Chromium 时自动 skip）；Linux 侧新增 `browser/core`、`browser/locator`、`browser/page` 三个纯 Go 包。
## 修订（2026-12-12 复查）

- `text=` 改为只保留"没有匹配后代"的最深元素（Playwright 语义）。此前 html/body/容器都会命中，严格模式首个匹配是 `<html>`，按 hint 用 `first()` 会点到整页。
- 注入引擎版本升到 v2：text 语义、`describeTarget`（守卫）、`scrollElement`、作用域解析。
- 编号元素保存作用域链：`Selector.Scope` 由 `resolveScoped` 逐层进入 frame / open shadow；查不到时 `frame_not_found`，**不回退主文档**。
- 跨 frame 定位/动作在 M1 快速失败（`unsupported_capability`），不做半成品坐标换算（见 SPEC-026 修订）。