---
id: SPEC-036
title: 支持 frame tree、OOPIF 纳管与每 frame isolated world
status: done
priority: P1
depends-on: [SPEC-035]
source:
  - docs/browser-core-requirements.md#FR-2.2
  - docs/browser-core-requirements.md#FR-2.3
  - docs/browser-core-m2-plan.md#WP3-Frame-OOPIF2d
owner: unassigned
---

# SPEC-036: 支持 frame tree、OOPIF 纳管与每 frame isolated world

## 背景

现有同源 frame 定位靠注入脚本读 `contentDocument`（`internal/browser/locator/inject.js:172-181`）。跨域时 `contentDocument` 恒为 null，跨域子 frame 在独立进程里，必须经 `Target.setAutoAttach(flatten:true)` 拿到子 session，再在该 session 的 isolated world 内求值。

这是 M2 的技术核心：没有这一步，OOPIF 内的元素既定位不到也点不了。

## 范围

- 包含：
  - `page/frame.go`：frame 注册表（frameId ↔ session ↔ world ↔ 父 frame）
  - `page/frame_events.go`：`Page.frameAttached/frameDetached/frameNavigated` → frame 状态
  - browser 级 `Target.setAutoAttach{flatten:true}` + `Target.attachedToTarget` 纳管 OOPIF
  - 每 frame `Page.createIsolatedWorld` + `Page.addScriptToEvaluateOnNewDocument`
  - 跨域定位分支
- 不包含：句柄生命周期与重试（SPEC-037）、closed shadow（SPEC-038）、新工具

## 验收标准

- [x] AC-1：`Page.getFrameTree` 建树；`frameAttached` / `frameDetached` / `frameNavigated` 正确更新父子关系；父 frame detach 时级联清理子 frame
- [x] AC-2：browser 级 `setAutoAttach{autoAttach:true, waitForDebuggerOnStart:false, flatten:true}` 生效；`attachedToTarget`（`type=="iframe"`）在新 session 内 `Page.enable` 并登记为对应 frame 的 OOPIF 会话
- [x] AC-3：每个 frame 有独立 isolated world（`createIsolatedWorld{worldName:"w7h"}`），新文档经 `addScriptToEvaluateOnNewDocument{worldName}` 自动注入；选择器引擎只在该 world 求值
- [x] AC-4：同源 frame 保留 `contentDocument` 快路径；跨域 frame 不再走该分支，改为在对应 OOPIF session 的 world 内求值
- [x] AC-5：事件乱序按 `loaderId` 归并，`frameNavigated` 前的子事件进缓冲并有序回放；缓冲溢出丢最旧并记 `frame_events_dropped`
- [x] AC-6：`Page.Frame(sel)`、`frameLocator.Frame(sel)` 返回值仍是 `core.FrameLocator`，签名不变
- [x] AC-7：拿不到 OOPIF session 时返回 `unsupported_capability`，**不得回退主文档解析**（fail closed）
- [x] AC-8：`oopif.html` 的 `#cross-frame` 内元素可定位、可填表、可提交；事件带正确 `TargetID/PageID/FrameID`
- [x] AC-9：`go test ./internal/browser/page/... ./internal/browser/locator/... -race -count=1` 全绿

## 技术说明

- 109 的 `setAutoAttach.filter` 未证实支持，按客户端 `TargetInfo.type` 过滤设计。
- `frameLocator` 已存在（`page/page.go:810-835`），本票让其 `Frames []string` 真正作用于跨域 session，不改结构与签名。
- isolated world 的 `executionContextId` 会随导航变化，注册表必须按 frame 记录"当前 world"，旧 world 对应句柄一律失效（交接给 SPEC-037）。
- 测试环境必须带 `--site-per-process`，否则跨域 iframe 不产生独立 target，OOPIF 用例会假通过。

## 依赖与风险

- 依赖：SPEC-035 的 Context（OOPIF 子 session 归属于 Page 所在 Context）
- 风险：OOPIF 事件与主 frame 事件乱序，处理不当会出现"frame 已导航但子 session 还是旧的"——用 `loaderId` 归并，不接受"睡一会儿"式修复
- 风险：`attachedToTarget` 可能重复投递，注册必须幂等（复用 SPEC-034 的幂等 attach）

## 验证方式

```powershell
go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081
go test ./internal/browser -run 'TestCoreE2EOOPIF' -race -count=1
go test ./internal/browser/page -run TestFrame -race -count=1
```

## 未决问题

- [ ] `setAutoAttach.filter` 在 109 的支持情况——影响：是否可省掉客户端过滤；不阻塞实现

## 实现记录（2026-12-14）

- Core Page 通过 SPEC-034 的 browser WebSocket 附加目标，与 BrowserContext 共用连接。browser 和 Page session 递归 AutoAttach，按 `type=iframe` 识别子 session。在 Chromium 109 的弹窗回归中，browser 级自动附加后须向新 Page 发送 `Runtime.runIfWaitingForDebugger`，否则触发弹窗的输入命令可能迟迟不返回。
- Frame 注册表用 `Page.getFrameTree` 初始化。导航、进程切换与 detach 更新父子关系和当前 world。生命周期事件按 session、frame 和 `loaderId` 归并，最多缓冲 128 条，溢出记录 `frame_events_dropped`。
- 同源通过 `contentDocument` 判断并在原 session 的 frame world 内执行。跨域定位进入相应 OOPIF session 的 `w7h` world。新文档预加载选择器脚本，现有文档按需创建和初始化 world。跨域会话缺失时返回 `unsupported_capability`。
- `TestFrame*` 覆盖建树、detach 级联、loader 回放与溢出、远程切回本地、重复附加与隔离上下文、`core.FrameLocator` 签名和缺失 OOPIF 的处理（AC-1 至 AC-7）。`TestCoreE2EOOPIF` 在 `--site-per-process` 下断言独立目标的 TargetID、PageID、FrameID，并验证同源和跨域 iframe 均可定位、填表、提交，跨域 frame 导航后可重新定位（AC-2 至 AC-4、AC-8）。

### 本地验证

| 命令或检查 | 结果 |
| --- | --- |
| `go test ./internal/browser -run '^TestCoreE2EOOPIF$' -race -count=5 -v` | Chromium 109 连续 5 次通过，设置 `W7H_REQUIRE_BROWSER=1` |
| `go test ./internal/browser/page -run TestFrame -race -count=1` | 通过 |
| `go test ./internal/browser/page/... ./internal/browser/locator/... -race -count=1` | 通过（AC-9） |
| `go test ./internal/browser/... ./cmd/browsersite -race -count=1 -timeout 5m` | 通过 |
| `go vet -unsafeptr=false ./...` | 通过 |
| `CGO_ENABLED=0`，按 `windows/amd64`、`windows/386` 分别运行 `go build ./...` | 两种架构均通过 |
| 构建并启动 `browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081` | 两端 fixture 返回 HTTP 200，父文档引用 `localhost:18081` 的子 frame |
| `.github/workflows/ci.yml` 的 `e2e-browser` Go 命令和必跑项校验 | 本机 87 个测试通过、0 跳过，全部必跑项都有 pass 事件 |

CI 将 `TestCoreE2EOOPIF` 加入 `e2e-browser` 的必跑项，复用既有 Windows Chromium 109 执行步骤。workflow YAML 本地解析通过，GitHub Actions 尚未运行本改动。真实浏览器验证使用 Chromium 109，未复测 Win7 真机和 WebView2 Fixed 109。
