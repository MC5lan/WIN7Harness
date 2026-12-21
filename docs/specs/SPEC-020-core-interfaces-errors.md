---
id: SPEC-020
title: 定义浏览器核心接口与错误模型
status: done
priority: P1
depends-on: []
source:
  - docs/browser-core-requirements.md#FR-1.1
  - docs/browser-core-requirements.md#FR-1.11
  - docs/browser-core-requirements.md#FR-1.12
  - docs/browser-core-requirements.md#NFR-10
  - docs/browser-core-decisions.md#ADR-003
owner: unassigned
---

# SPEC-020: 定义浏览器核心接口与错误模型

## 背景

M1 之后所有能力都要经 `Engine → Context → Page → Frame → Locator` 暴露，未来还要能换成 Sidecar Playwright。现在没有接口层，`internal/tools` 直接依赖 `Manager` 具体类型。本票只建"契约"，不实现任何 CDP 行为。

## 范围

- 包含：
  - 新包 `internal/browser/core`：`engine.go`、`context.go`、`page.go`、`frame.go`、`locator.go`、`errors.go`、`obs.go`
  - `Locator` 方法集：`Click/Fill/Type/Press/Select/Check/Hover/Focus/Scroll/Wait/Count/Text/Attribute`（签名本票冻结）
  - 错误模型：`ErrTimeout`、`ErrStrictMode`、`ErrNotVisible`、`ErrDetached`、`ErrBlocked`，统一 `PwError{Code, Op, Selector, Cause, Hint}` 且实现 `error`/`Unwrap`/`Code()`
  - 三类超时配置：`LocatorTimeout`(5s)、`ActionTimeout`(8s)、`NavigationTimeout`(30s)，可被 `EngineOptions` 覆盖
  - 结构化观测接口 `Observer`（动作、耗时、错误码、target/page/frame 标识），默认实现为 no-op
  - `core/fake`：内存 fake engine，实现全部接口用于上层单测
- 不包含：任何 CDP 实现（021–025）、工具层接入（026）、真实选择器解析（021）

## 验收标准

- [x] AC-1：`go test ./internal/browser/core/... -count=1` 通过，覆盖接口契约测试（对 fake engine 跑同一套 contract test）
- [x] AC-2：`go list -deps ./internal/browser/core` 输出中不含 `net/http`、`internal/browser/cdp`、`internal/browser/chromium`、`internal/tools`（ADR-003 依赖方向）
- [x] AC-3：五类错误各自可被 `errors.As` 命中，且 `Code()` 返回稳定字符串常量
- [x] AC-4：三类超时有独立默认值，`EngineOptions` 覆盖后 `Page` 行为读取新值（用 fake 断言）
- [x] AC-5：`Observer` 在 fake engine 上能收到至少 `action.start` / `action.end` 事件，字段含 action、duration、error_code
- [x] AC-6：`Locator` 方法集与本票清单完全一致（提供编译期断言文件，方法缺失即编译失败）
- [x] AC-7：`go build ./...` 与 `GOARCH=386 go build ./...` 通过

## 技术说明

- 接口签名原则：每个动作方法 `(ctx context.Context, opt ActionOptions) error`，`ActionOptions` 含 `Timeout`、`Force`、`Position`、`Modifiers`，避免后续加参数改签名。
- `Context` 接口本票只声明 `NewPage/Pages/Close`，隔离相关（Cookie/Storage/Permissions）在 M2 票中扩展——但 `ContextOptions` 结构体本票就定义，字段 `StorageState/Viewport/Permissions/Locale` 先留空实现（M5 填充），避免 M5 改接口。
- `core` 包禁止出现 `cdp.` 前缀或 JSON-RPC 相关类型。
- 错误 `Hint` 用于给模型/用户可执行建议（例如"元素被遮挡：检查遮罩或改用 force"）。

## 依赖与风险

- 依赖：无（与 M0 并行）
- 风险：签名一旦冻结，后续 M6 trace 可能需要额外上下文（如 step id）；本票在 `ActionOptions` 预留 `StepName string` 与 `Meta map[string]string`

## 验证方式

```powershell
go test ./internal/browser/core/... -count=1
go list -deps ./internal/browser/core | Select-String -Pattern 'net/http|browser/cdp|browser/chromium'
go vet ./internal/browser/core/...
```

## 实现记录

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `internal/browser/core/engine.go` | `Engine` 接口（`Name/Timeouts/NewContext/Contexts/Close`）、`EngineOptions`（含 `Normalize`）、`Timeouts{Locator,Action,Navigation}` 与 `DefaultTimeouts()` / `Normalize()` |
| `internal/browser/core/context.go` | `Context` 接口、`ContextOptions`（`StorageState/Viewport/Permissions/Locale/TimezoneID`）、`Viewport`/`Cookie`/`KeyValue`/`OriginStorage`/`StorageState` 预留类型 |
| `internal/browser/core/page.go` | `Page` 接口（导航四档 `WaitUntil`、`WaitForURL`、`Locator/Frame/Screenshot/On/Close`）、`GotoOptions`/`WaitOptions`/`WaitState`/`ScreenshotOptions`/`Clip`/`Event`/`EventHandler` |
| `internal/browser/core/frame.go` | `Frame` 与 `FrameLocator`（后者保留"未解析"语义，解析失败报 NotVisible/Detached —— 具体为 `NotVisibleError`/`DetachedError`，本包不提供 `Err*` 哨兵） |
| `internal/browser/core/locator.go` | `Locator` 接口（12 个票据方法 + `First/Last/Nth` + `Uncheck`）、`ActionOptions`（`Timeout/Force/Position/Modifiers/Button/ClickCount/Delay/StepName/Meta`）、`SelectOptions`/`ScrollOptions`/`Modifier` 位掩码/`Button` |
| `internal/browser/core/errors.go` | `Code` 常量、`PwError`（字段 `Kind`，方法 `Code()`）、五类具体错误（`TimeoutError`/`StrictModeError`/`NotVisibleError`/`DetachedError`/`BlockedError`）+ 构造器、`AsPwError`、`IsCode`、`NewCanceled`/`NewNavigation`/`NewClosed` |
| `internal/browser/core/obs.go` | `Phase` 常量、`ActionEvent`（含 `TargetID/PageID/FrameID/StepName`）、`Observer`、`NopObserver`、并发安全的 `Recorder` |
| `internal/browser/core/surface.go` | 编译期契约：`locatorSurface`（票据 12 方法）/`locatorExtensions`（`First/Last/Nth/Uncheck`）/`engineSurface`/`pageSurface` |
| `internal/browser/core/fake/fake.go` | 内存实现：`Engine`/`Context`/`Page`/`frame`/`locator`，含严格模式、nth 收窄、两段超时等待、frame 解析、动作事件上报、`AddElement/RemoveElement/Clicks/ClickLog/Scrolls/Actions/Emit` 夹具 |
| `internal/browser/core/contract_test.go` | 19 个契约测试（超时、错误模型、引擎契约、严格模式、观测事件、并发 Recorder、上下文选项、关闭行为、Wait 四态、移除报 Detached、取消、事件退订、frame 作用域、导航回滚、点击变体、其余动作、URL 正则、历史导航） |
| `internal/browser/core/error_message_test.go` | 错误文案去重（timeout 包 not_visible 时只出现一条建议） |

对票据的三处落地细化（不改验收标准）：

1. **`PwError` 字段名用 `Kind`**：票据要求 `Code()` 方法，字段不能再叫 `Code`，故字段为 `Kind`，`Code()` 返回它。
2. **`Locator` 额外带 `First/Last/Nth`**：FR-1.3（严格模式收窄）是 SPEC-021 的验收项，若本票不预留，021 就得改已冻结的接口（ADR-003）。编译期断言仍严格覆盖票据列出的 12 个方法。
3. **多出 `CodeInvalidSelector`/`CodeUnsupported` 两个错误码**：分别给 SPEC-021（选择器语法）与 ADR-001 的 WebView2 降级用，属预留而非扩张。

### 修订记录（2026-12-10，按后续票据校准）

对契约实现做了一轮以票为准的修正（`SPEC-021/022/023/024/025` 的验收项倒推出的语义）：

| 修订 | 依据 | 说明 |
| :--- | :--- | :--- |
| `Wait(hidden/detached/attached)` 语义 | SPEC-025 + Playwright | `hidden` 把"不在 DOM"也算命中；`detached` 只认"不在 DOM"；`attached` 不要求可见。此前 `detached` 永远等不到 |
| 动作两段超时 | FR-1.11、SPEC-022 AC-2/技术说明 | 阶段一"等选择器出现"用 `LocatorTimeout`，阶段二"等 actionability"用 `ActionTimeout`，`ActionOptions.Timeout` 同时覆盖两段；此前 `ActionTimeout` 没有任何读取点 |
| 等待中元素被移除 → `Detached` | SPEC-022 AC-6 | 不再退化成超时 |
| 关闭资源 → `NewClosed` | SPEC-024 AC-2 | 错误码仍是 `detached`，hint 改为"重新打开页面/上下文/引擎" |
| 取消 → `CodeCanceled` | SPEC-026 需要区分 hint | `Cause` 保留 `context.Canceled`，`errors.Is` 可命中；不再与 timeout 混淆 |
| 导航失败 → `CodeNavigation` | SPEC-025 AC-5 | fake 的 `Goto` 校验 URL 前缀，`NewPage` 导航失败回滚页面 |
| `ActionEvent` 增 `TargetID`/`StepName` | NFR-8、M6 trace | `TargetID/PageID/FrameID` 三者齐全；`StepName` 不再被静默丢弃 |
| `Recorder` 加锁 | NFR-8、SPEC-024 AC-1 | `Observer` 约定要求并发安全，此前 `-race` 会报 DATA RACE |
| frame 链解析 | SPEC-021/024 预留 | iframe 不存在时等待超时（cause 指向 frame），存在时动作生效且事件带 `FrameID` |
| `Count` 反映收窄 | FR-1.3 | `First().Count()` 为 1，`Nth(越界)` 为 0 |
| `Nth` 负索引 | Playwright 语义 | `Nth(-1)` = `Last()`，不再与"未收窄"哨兵冲突 |
| `ActionOptions` 增 `Button/ClickCount/Delay` | SPEC-023 AC-1/3/4/5/7 | 纯加字段（ADR-003 允许），避免 023 改签名 |
| `Locator` 增 `Uncheck` | SPEC-023 AC-9 | 与 `Check` 成对 |
| `quoteSelector` 按 rune 截断 | 选择器含中文 | 避免日志出现半个字符 |
| 依赖方向门禁 | ADR-003 / AC-2 | `ci.yml` 的 `vet` job 增加 `go list -deps` 检查 |

### 验证

| 命令 | 结果 |
| :--- | :--- |
| `go test ./internal/browser/core/... -count=1` | `ok`，20 个测试 + `TestErrorModel` 5 个子用例全通过 |
| `go test ./internal/browser/core/... -race -count=1` | `ok`（并发 Recorder、移除期间 Detached 均无竞争） |
| `go test ./internal/browser/core -count=3` | `ok`（轮询类用例无抖动） |
| `go list -deps ./internal/browser/core` 过滤 `net/http|browser/cdp|browser/chromium|internal/tools` | 无输出（通过，且已进 CI） |
| `go vet ./internal/browser/core/...` | exit 0 |
| `gofmt -l internal/browser/core` | 无输出 |
| `go build ./...` | exit 0 |
| `GOARCH=386 go build ./...` | exit 0 |
| `go test ./internal/browser/... -count=1` | `ok internal/browser`、`ok internal/browser/core`（旧代码无回归） |
| `python scripts/check.py` | `forbidden 检查通过` |

编译期断言的失效验证（手工一次性）：临时删除 `Locator.Text` 后 `go build ./internal/browser/core` 报
`surface.go:26: Locator does not implement locatorSurface (missing method Text)`，恢复后 exit 0 —— 证明 AC-6 的机制真的会拦住漂移。

### 已知限制（不在本票范围）

- fake 不模拟真实渲染：frame 只校验"iframe 元素存在"，不隔离元素作用域；`Position`/`Modifiers` 只记录不生效（真实行为归 SPEC-023）。
- fake 的轮询间隔固定 2ms，不实现 SPEC-022 的指数退避；退避属于真实实现。
- 旧包 `internal/browser/cdp.go:193` 在 386 下 `atomic.Xadd64` 未对齐会 panic（实测 `GOARCH=386 go test ./internal/browser` 复现），与本票无关，属 SPEC-019/025 需要处理的既有问题。

### CI

`ci.yml` 的 `build` job（amd64/386 `go build ./...`）与 `test` job（windows-2022 `go test ./...`）已覆盖本包。
2026-12-10 修订给 `vet` job 增加了一步依赖方向检查（ADR-003 / AC-2），不再只靠手工命令：

```yaml
      - name: 浏览器核心依赖方向（ADR-003）
        run: |
          if go list -deps ./internal/browser/core | grep -E 'net/http|browser/cdp|browser/chromium|internal/tools'; then
            echo "::error::core 包引入了被禁止的依赖"; exit 1
          fi
```

本地校验通过；GitHub 实际运行结果见 PR 检查。

### 未决问题

- [x] `Locator` 是否对 `internal/tools` 暴露为独立工具（Q3，2026-12-21 关闭）— 不直接暴露 Locator 对象；M7 经 `browser_find`/`browser_expect`/`browser_act` 等高层工具间接暴露元素引用（见 ADR-012/SPEC-076）
- [ ] `Wait` 的语义（等待条件枚举）是否在 M1 就需要 `networkidle` — 现只定义 `attached/visible/hidden/detached` 四态
## 修订（2026-12-12 复查）

- `ActionOptions.Timeout` 语义收紧：非零值表示**本次动作总预算**（定位 + actionability + 重试共享），零值才按 `LocatorTimeout`/`ActionTimeout` 分阶段计时。
- 新增 `core.ScopeStep` 与 `Selector.Scope`：编号元素的作用域链（frame/shadow 交替）。属附加类型，未改既有接口签名。