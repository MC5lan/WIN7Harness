---
id: SPEC-035
title: 支持隔离 BrowserContext 的创建、列举与销毁
status: done
priority: P1
depends-on: [SPEC-034]
source:
  - docs/browser-core-requirements.md#FR-2.1
  - docs/browser-core-m2-plan.md#WP2-Context-生命周期15d
  - docs/browser-core-m2-plan.md#0-访谈确认记录
  - docs/browser-core-requirements.md#NFR-9
owner: unassigned
---

# SPEC-035: 支持隔离 BrowserContext 的创建、列举与销毁

## 背景

现有实现只有单一持久 profile，多账号（例如两个 OA 身份）同时在线会互相覆盖 Cookie。M2 需要"登录窗口用持久 profile、业务任务用临时隔离 Context"的边界（M2-14）。

`core.Context` / `core.Engine{NewContext, Contexts, Close}` 接口已在 SPEC-020 定义，本票只补实现，不改签名。

## 范围

- 包含：
  - `Target.createBrowserContext` / `disposeBrowserContext` / `getBrowserContexts` 封装
  - `page.Engine` 的 `NewContext` / `Contexts` / `Context.Close` 实现
  - Page 归属：`Target.createTarget{browserContextId}`
  - 并发上限与空闲回收（默认值见下）
  - M5 字段的"已定义未实现"处理
- 不包含：`storageState` 导入导出、权限授予、设备仿真（M5）；Context 隔离的端到端断言（SPEC-040）

## 验收标准

- [x] AC-1：`NewContext` 调 `Target.createBrowserContext`；`Contexts()` 返回存活 Context；`Context.Close` 调 `disposeBrowserContext`
- [x] AC-2：无参默认 Context 绑定持久 user-data-dir（供登录窗口使用），与临时 Context 行为可区分
- [x] AC-3：Page 由所属 Context 创建；Context 关闭后其 Page 一律失效，后续调用返回 `detached`
- [x] AC-4：`createTarget` 请求携带正确的 `browserContextId`（假 transport 断言请求体，不依赖浏览器）
- [x] AC-5：默认上限 `MaxContexts=4`、`MaxPagesPerContext=8`；空闲 10 分钟仅回收 `Pages()==0` 的 Context；三项均可配置；超限返回结构化错误，不 panic、不 OOM
- [x] AC-6：因空闲回收被销毁的 Context，其后调用返回 `detached` 并在消息中说明"已因空闲回收关闭"
- [x] AC-7：`ContextOptions` 的 `StorageState/Viewport/Permissions/Locale/TimezoneID` 非零时返回 `unsupported_capability`；`Options()` 原样返回调用方传入值
- [x] AC-8：`go test ./internal/browser/page/... ./internal/browser/core/... -race -count=1` 全绿

## 技术说明

- 隔离口径四项：Cookie、cache、localStorage、默认权限状态。真实隔离在 SPEC-040 用 `context.html` 端到端验证；本票只保证 ContextId 正确传递与生命周期语义。
- 空闲回收的判定必须"时间 + 无 Page"双条件：只按时间会杀掉长流程，只按 Page 数会漏掉空壳 Context。
- 回收计时器不得在持有 Page 锁时触发 dispose，避免与正在执行的动作互锁。
- 若 `createBrowserContext` 在 WebView2 上不可用，返回 `unsupported_capability`，不得静默退化为单 Context。

## 依赖与风险

- 依赖：SPEC-034 的 Session/Target 封装
- 风险：`disposeBrowserContext` 会连带关闭其下 Page，若上层仍持有 Page 引用，需保证失效而非 panic
- 风险：默认 4/8 是针对开发机的经验值；Win7 真机数据在 SPEC-019 release gate 补，不影响本票

## 验证方式

```powershell
go test ./internal/browser/page -run TestContext -race -count=1
go test ./internal/browser/core/... -run TestEngineContract -count=1
```

真实浏览器冒烟：建两个 Context → 各自 `Runtime.evaluate("document.cookie='a=1'")` → 断言互不可见（完整断言在 SPEC-040）。

## 未决问题

- [ ] 无

## 实现记录

- 日期：2026-12-14
- 状态：已完成（AC-1～AC-8）。
- 说明：票据原“验证方式”引用了不存在的 `TestContract`，已改为实际存在的 `TestEngineContract`；AC 含义未变。
- 代码变更：
  - `core.ContextOptions` 增加 `Isolated`；`core.EngineOptions` 增加 `MaxContexts`、`MaxPagesPerContext`、`ContextIdleTimeout`，默认值分别为 4、8、10 分钟，`Normalize()` 自动补零值。
  - `page.ContextTransport` 增加 `CreateBrowserContext` / `BrowserContexts` / `DisposeBrowserContext` / `NewTargetIn`；`page.Engine.NewContext` 按 `Isolated` 分流，传输层未实现 ContextTransport 时返回 `unsupported_capability`，不静默退化为单 Context。
  - 默认 Context 每次返回独立包装，共享空 `browserContextId`（持久 user-data-dir）；关闭一个包装不再连带关闭其它调用方的 Context 或页面。
  - `Context.NewPage` 经 `NewTargetIn(..., browserContextId)` 建页；`Pages()` 过滤已关闭页面；`Close` 幂等并 dispose 临时 Context；Context 关闭后的页面与新建页返回 `detached`。
  - 空闲回收按“超过阈值 + `Pages()==0` + 无在建页”判定，回收原因写入错误消息；回收器先摘除再 dispose，避免持有 Page 锁时调用。
  - `cdp.Conn` 增加 `Target.createBrowserContext` / `getBrowserContexts` / `disposeBrowserContext`，`CreateTarget` 携带 `browserContextId`；装配层按需建立浏览器级 CDP 连接并实现 `ContextTransport`。
  - `core/fake` 与契约测试同步：M5 字段非零返回 `unsupported_capability`，`Isolated` 可创建，`Options()` 原样返回调用方传入值。
  - 新增 `internal/browser/page/context_test.go` 的 6 个 `TestContext*`，以及 `internal/browser/cdp/target_test.go` 的 4 个 `TestTarget*` 协议测试。
- 验收标准证据：
  - AC-1：`TestContextIsolatedLifecycle` 断言 create/dispose 调用；`TestTargetBrowserContextsParsesIDs`、`TestTargetDisposeBrowserContextSendsID` 校验 CDP 请求与响应。
  - AC-2：`TestContextDefaultUsesPersistentProfileIndependently` 断言默认 Context 不调用 create、使用空 ContextId 且可独立关闭。
  - AC-3：`TestContextIsolatedLifecycle` 断言 Context 关闭后已有页面与新建页均返回 `detached`。
  - AC-4：`TestTargetCreateTargetCarriesBrowserContextID` 与 `TestTargetCreateBrowserContextRequest` 断言请求体。
  - AC-5：`TestContextResourceLimits` 覆盖默认/可配置上限与结构化错误；`TestContextIdleReapOnlyEmpty` 覆盖仅回收空 Context。
  - AC-6：`TestContextIdleReapOnlyEmpty` 断言回收后返回 `detached`，且消息包含“已因空闲回收关闭”。
  - AC-7：`TestContextOptionsSurface` 与 `core` 契约测试逐项断言 5 个 M5 字段返回 `unsupported_capability`，`Options()` 原样返回。
  - AC-8：命令与结果见下。
- 验证命令与结果（本机 Windows，2026-12-14）：
  - `go test ./internal/browser/page -run TestContext -count=1 -v`：6/6 通过。
  - `go test ./internal/browser/cdp -run TestTarget -count=1 -v`：4/4 通过。
  - `go test ./internal/browser/page/... ./internal/browser/core/... -race -count=1`：通过（AC-8）。
  - `go test ./internal/browser/... -race -count=1`：全部包通过。
  - `go vet -unsafeptr=false ./internal/browser/...`：通过。
  - `gofmt -l internal/browser/page internal/browser/core internal/browser/cdp internal/browser`：无输出。
  - `CGO_ENABLED=0 go build ./...`、`GOARCH=386 CGO_ENABLED=0 go build ./...`：通过。
  - 沙箱内 `-race` 因 cgo 不可用会失败，以上 race 结果在沙箱外执行；Context 隔离的端到端断言按票据范围留给 SPEC-040。
- CI 变更：修改 `.github/workflows/ci.yml`，在 Linux `test` job 增加 `CGO_ENABLED=1` 的 `go test ./internal/browser/page/... ./internal/browser/core/... -race -count=1` 步骤；现有 Linux/Windows 单测与 `e2e-browser` 的 required 列表不变。本地 YAML/命令校验通过，未在 GitHub 实际运行。
- 关联提交：`b91b717`（主体实现）、`d1ae10c`（补 Context/Target 测试并修复 E2E 失败）。当前分支未 push。
- 2026-12-15（SPEC-040 联调与代码审查修复）：
  - 新增 `SharedBrowserSessionTransport`（`SharedBrowserSession() bool`）显式声明页面复用同一条 browser 级连接；只有同时实现 `ContextTransport` 且该声明为 true 的传输才启用 Context 配额，旧 page 级直传/未声明共享的传输仍保留 3 页总上限。
  - Context owned 页面与非 Context 页面（`AttachPage`/discovery）分开计数：owned 页面由 `MaxContexts × MaxPagesPerContext` 约束且不可 LRU 淘汰，非 Context 页面单独使用 3 页 LRU；active 外部页面不再挤占 Context 名额。
  - `dialAndRegister` 在 `Dial` 后持锁二次复核配额；若已满且无 victim（owned 配额已满，或非 Context/旧传输无可淘汰页面），关闭新连接、清理 `known` 占位并返回结构化 `unsupported_capability`，防止并发突破页面上限。
  - 新增 `TestEngineContextTransportPageLimitFollowsContextConfig`（含 active 外部页面）、`TestEngineContextQuotaSeparatesNonContextPages`、`TestEngineRejectsConcurrentOverflowAfterDial` 与非共享传输约束覆盖。
