---
id: SPEC-026
title: 将 browser_observe/act 迁移到 Locator 且保持参数兼容
status: done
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
  - `internal/tools/browser.go`：`browser_act` 参数优先级 `element` > `selector` > `x/y`；`selector` 走新语法解析
  - 编号 → 元素句柄的映射改为"编号 → 稳定选择器"（生成 `testid` 优先，其次 `#id`，再次 `nth-of-type` 路径），避免页面重排后点错
  - 失败时返回结构化错误（错误码 + hint），不改变工具 JSON 外壳
  - `browser_open/observe/act` 从 `Manager` 切到 `core` 接口
- 不包含：`browser_tabs/downloads/export_table/close` 迁移（M2 再做），以及任何新工具

## 验收标准

- [x] AC-1：`browser_observe` 输出仍含 `[1] ...` 编号行，且新增 `role=button name=登录 testid=login-btn` 形式的属性段
- [x] AC-2：`browser_act{element:3}` 与 `browser_act{selector:"role=button[name=\"登录\"]"}` 点击同一元素（fixture 断言只触发一次点击）
- [x] AC-3：`browser_observe` 输出里新增字段不改变 `FormatSnapshot` 的既有 Markdown 结构（表格/正文段落位置不变）
- [x] AC-4：页面重排（插入一个元素导致序号偏移）后，旧编号不再静默点错：编号映射基于稳定选择器，偏移后返回 `ErrDetached` + hint"重新 observe"
- [x] AC-5：`internal/tools/browser_test.go` 与 `internal/browser/snapshot_test.go` 全通过；新增至少 3 个断言
- [x] AC-6：只读模式（`Mode=readonly`）下 `browser_act` 的写操作仍被拦截，错误文案不退化
- [ ] AC-7：`browser_open/observe/act` 在 `engine=chromium109` 与 `engine=webview2` 下行为一致（同一 fixture 断言）——**Chromium 109 已实测；WebView2 待复测（本机无 Fixed 109 运行时）**

## 技术说明

- 稳定选择器生成规则：`data-testid` > `id`（非自动生成）> `name` 属性 > `aria-label` > 结构路径 `div:nth-of-type(2) > button`。路径长度上限 64 段，超出则退化为"编号 + 结构校验"（fail closed）。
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

- [x] 编号映射每轮 observe 重建 + 结构校验，不持久化到 session

## 实现记录（2026-12-12）

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/core_adapter.go` | 复用 Manager 已启动的进程/baseURL：`CoreEngine`/`CorePage`/`OpenCore`/`ObserveCore`/`ActCore`；`managerTransport` 适配 `CDPConn`、`Target.getTargets`、`/json/new`、`/json/close`、白名单 |
| `internal/tools/browser.go` | `browser_open/observe/act` 切到 `core` 路径；`browser_tabs/downloads/export_table/close` 仍走旧 Manager |
| `internal/browser/snapshot.go` | 元素行追加 `role=/name=/testid=`（有值才输出）；快照新增 `stable` 稳定选择器；章节顺序不变 |
| `internal/browser/page/{engine,page,locator_actions}.go` | 真实 core 页面与 Locator，作为工具迁移的底座 |
| `internal/browser/manager.go` | 新增 core 引擎生命周期字段；`closeAutomationLocked` 同步关闭 core 连接；`Tabs close` 改走 HTTP，避免关闭自身导致误报 |
| `internal/browser/chromium/launch.go`、`manager_windows.go` | 禁用 `MiddleClickAutoscroll`（配合 SPEC-023 AC-4） |

### 决策

- 一次只迁 open/observe/act：三者通过 `Manager.CorePage` 连接**同一活动标签**，不另起浏览器；每次工具调用重新附加，避免跨调用缓存失效。
- `element` 优先级 `element > selector > x/y`；selector 非法直接报 `invalid_selector`，不静默回落。
- 编号到稳定选择器：testid > 非自动 id > name > aria-label > 不超过 64 段结构路径；重排后稳定选择器命中错误元素或结构校验失败时返回 `detached` + "重新 observe"，绝不点错。
- 旧 `type` 用 `Fill`（保留"清空再输入"）；旧 `select` 按 option 文档顺序单遍历，依次匹配 `trim(text)`、`value`、`text` 子串（首个命中即选中，仅派发 `change`）；无目标 `press_key` 仍可用。
- readonly 拦截仍由 tools 层 `InspectTarget` + Confirm 负责，错误文案不变；新页面连接也安装 Fetch guard（只读/白名单双保险）。
- 编号映射每次 observe 重建（关闭原未决项），不持久化到 session。

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/tools -run TestBrowser -count=1` | ok（工具元数据、白名单、只读注册） |
| `go test ./internal/browser -run 'TestCoreE2EToolsAct|TestFormatSnapshot' -count=1 -v` | PASS（元素行 role/name/testid、编号与 selector 各点一次、重排不误点、readonly 判定） |
| `go test ./internal/browser/... ./internal/tools -count=1 -timeout 15m` | 全部 ok（Chromium 109 实测 E2E，无运行时自动 skip） |
| `go test -race ./internal/browser/page ./internal/browser/locator -count=1` | ok |

### AC 说明

- AC-7 的 WebView2 一半 **尚未实测**：本机只有常青版 WebView2（158），仓库要求的 Fixed 109 运行时不在位。实现层不依赖具体引擎（core 只走 CDP），但按"不把未验证写成通过"的约定，AC-7 保持未勾选，待 `scripts/fetch_webview2.ps1` + 实机复测后关闭。

### 已知限制

- 旧 `browser_tabs` 切换后，core 引擎的页面注册表由轮询发现同步，存在不超过 250ms 延迟。
- `browser_export_table/downloads` 仍复用旧快照与 Manager 连接；M2 再迁。
## 修订（2026-12-12 复查）

- 写操作守卫改用选择器引擎：`role=/text=/testid=/xpath=` 不再抛 DOMException；多匹配直接报严格模式；目标不存在时 fail closed（不再"查不到就当非写操作"放行）。
- 目标优先级收敛为唯一实现 `element > selector > x/y`（`normalizeActRequest`，守卫与执行共用），修掉"守卫检查 A、动作点 B"的只读绕过。
- guard 读取实时配置（独立锁，不抢 Manager 主锁）：切换只读/交互、修改白名单不需要重启浏览器。
- 编号校验在元素自身作用域链内进行：testid/id 命中不到返回 `detached`（不再跳过校验后空等超时）；iframe 内编号动作 fail closed，绝不按主文档同构元素点击。
- 工具 schema 的 `selector` 描述补齐九类语法。

## 复核修订（2026-12-13，第二轮）

- 只读守卫对 `iframe/frame/object/embed`、open shadow host、以及 tag 含 `-` 的自定义元素宿主 click（selector/x/y/element 三条路径）一律按写操作处理：`elementFromPoint` 只返回宿主，实际点击会落入内部控件。
- `input type=image` 与 `type=submit` 同样视为提交控件（搜索表单内维持豁免）。
- 编号引用校验对所有 kind 比较 tag 与文本前缀，testid/id 被同 tag 元素复用时返回 `detached`，补 E2E 断言不误点。
- `Tabs switch` 的 Fetch guard 改用实时快照；`SetGuardPolicy` 现在对已安装页面生效；`InstallGuard` 的 `Fetch.enable` 增加 5s 超时。
- `CloseTarget` 统一 HTTP 优先并保留响应正文，与 `Tabs close` 行为一致。
- CI 零 skip 白名单加入本轮新增回归测试；`role=...[name = "..."]` 支持空格写法。

**已知遗留（第二轮未修，第三轮已修复）**：

- `browser_act{action:"select"}` 的子串匹配在迁移后丢失（旧实现支持 `option.text` 包含匹配）。
- 无 testid/id/name/aria-label 且结构路径超过 4 段的元素没有稳定选择器，`element` 动作返回 `detached`；`stableSelector` 的深度上限需重新设计。

## 修订（2026-12-13，第三轮）

- `inject.js` v4 为旧 `browser_act select` 增加 `legacy` 单遍历匹配：按 option 文档顺序依次比较 `trim(text)`、`value`、原始 `text` 子串，首个命中即选中；仅派发 `change`（标准 `Locator.Select` 仍为 `input` + `change`）。
- 稳定结构路径上限由 4 段提升到 64 段；65 段及以上返回空选择器并保持 `detached` fail closed，不生成截断路径。
- 回归：`TestCoreE2ELegacySelect`（子串、文档顺序、事件、v3→v4 升级）与 `TestCoreE2EDeepElementRef`（14 段可点击、72 段 detached）已加入 CI `e2e-browser` required 列表。
