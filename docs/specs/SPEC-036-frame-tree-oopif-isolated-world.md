---
id: SPEC-036
title: 支持 frame tree、OOPIF 纳管与每 frame isolated world
status: draft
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

- [ ] AC-1：`Page.getFrameTree` 建树；`frameAttached` / `frameDetached` / `frameNavigated` 正确更新父子关系；父 frame detach 时级联清理子 frame
- [ ] AC-2：browser 级 `setAutoAttach{autoAttach:true, waitForDebuggerOnStart:false, flatten:true}` 生效；`attachedToTarget`（`type=="iframe"`）在新 session 内 `Page.enable` 并登记为对应 frame 的 OOPIF 会话
- [ ] AC-3：每个 frame 有独立 isolated world（`createIsolatedWorld{worldName:"w7h"}`），新文档经 `addScriptToEvaluateOnNewDocument{worldName}` 自动注入；选择器引擎只在该 world 求值
- [ ] AC-4：同源 frame 保留 `contentDocument` 快路径；跨域 frame 不再走该分支，改为在对应 OOPIF session 的 world 内求值
- [ ] AC-5：事件乱序按 `loaderId` 归并，`frameNavigated` 前的子事件进缓冲并有序回放；缓冲溢出丢最旧并记 `frame_events_dropped`
- [ ] AC-6：`Page.Frame(sel)`、`frameLocator.Frame(sel)` 返回值仍是 `core.FrameLocator`，签名不变
- [ ] AC-7：拿不到 OOPIF session 时返回 `unsupported_capability`，**不得回退主文档解析**（fail closed）
- [ ] AC-8：`oopif.html` 的 `#cross-frame` 内元素可定位、可填表、可提交；事件带正确 `TargetID/PageID/FrameID`
- [ ] AC-9：`go test ./internal/browser/page/... ./internal/browser/locator/... -race -count=1` 全绿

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
