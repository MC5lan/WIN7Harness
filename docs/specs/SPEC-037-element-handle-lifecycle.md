---
id: SPEC-037
title: 管理元素句柄生命周期并在失效后重试
status: done
priority: P1
depends-on: [SPEC-036]
source:
  - docs/browser-core-requirements.md#FR-2.3
  - docs/browser-core-m2-plan.md#WP4-句柄与-Shadow-DOM15d
  - docs/browser-core-m2-plan.md#0-访谈确认记录
owner: unassigned
---

# SPEC-037: 管理元素句柄生命周期并在失效后重试

## 背景

`backendNodeId` / `objectId` 只在特定 session、frame 与 execution context 内有效。跨域 frame 与 isolated world 引入后，"拿到一个句柄然后在别处用"会命中同构元素或直接报错。页面刷新、frame detach、world 重建都会让旧句柄失效，必须有明确失效与重试语义。

## 范围

- 包含：
  - 句柄结构：`{sessionId, frameId, loaderId, worldId, backendNodeId, objectId}`
  - 失效检测与重试策略
  - 两类失败（`detached` 可重试 / `unsupported_capability` 不可重试）的分流
- 不包含：closed shadow 解析（SPEC-038）、动作本身的 actionability 逻辑（SPEC-022 已完成）

## 验收标准

- [x] AC-1：句柄携带 session/frame/world/loader 归属；解析与动作只在该归属内执行，禁止跨 session/world 复用
- [x] AC-2：`Page.frameNavigated`（同 frameId、新 loaderId）、`Runtime.executionContextDestroyed`、`Runtime.executionContextsCleared` 时句柄置失效
- [x] AC-3：动作总超时内重新解析，最多 3 次；仍失败返回 `detached`，不得无限重试
- [x] AC-4：重试不会误点同构元素——刷新后旧句柄失效，重新定位到的必须是同一语义目标或明确失败
- [x] AC-5：能力缺失（拿不到 session/world）立即返回 `unsupported_capability`，不消耗重试预算
- [x] AC-6：日志可区分两类失败，含 `session/page/frame` 与句柄来源（selector 或 backendNodeId）
- [x] AC-7：`go test ./internal/browser/page -run 'TestHandle' -race -count=1` 全绿

## 技术说明

- 重试预算与动作超时共享：首次解析后的 3 次重解析（总计最多 4 次解析）不得让总耗时突破调用方给的 action timeout。
- 失效判定优于启发式校验：不靠"再点一次看报不报错"，而是订阅导航与 context 销毁事件。
- 句柄失效后保留 selector 与 scope 链（`core.ScopeStep`），重解析必须还原同一条作用域，不能退回主文档。

## 依赖与风险

- 依赖：SPEC-036 的 frame 注册表与 world 管理
- 风险：重试期间页面持续变化会反复失效 → 用动作总超时兜底，超时即返回 `timeout` 而非无限 `detached`
- 风险：若把"重试"实现成"重新 querySelector 一次"，在同构元素页面上会点错——必须带 scope 与 world

## 验证方式

```powershell
go test ./internal/browser/page -run 'TestHandle' -race -count=1
go test ./internal/browser -run 'TestCoreE2EDetached' -count=1
```

真实浏览器：`shadow.html` → 取句柄 → `reload` → 旧句柄动作返回 `detached` → 重新定位成功且只点一次；`frame.html` 上验证 iframe owner 元素可在父 frame 中建立句柄并读取属性。

## 未决问题

- [ ] 无

## 实现记录（2026-12-14）

- 新增 `internal/browser/page/handle.go`：`ElementHandle` 固定保存 `{sessionId, frameId, loaderId, worldId, backendNodeId, objectId}`、selector/scope 与收窄状态；提供 `ResolveHandle`、`Resolve`、`ResolveBackendHandle`、`Release`，并记录 `handle_source=selector|backendNodeId` 的结构化失败日志。
- 解析、actionability、滚动、坐标、聚焦、填表、选择与读取均通过所属 session/world 的 `Runtime.callFunctionOn` 绑定同一 `objectId`；重解析保留 `core.ScopeStep` 与 `First/Last/Nth`。跨对象重试始终比较非易变身份字段，候选数量变化不能放宽校验；无强锚点时额外要求结构路径、文本与可访问名一致，节点仍存活时允许文案等易变字段变化。
- `frameNavigated`（loader 变化）、`Runtime.executionContextDestroyed`、`Runtime.executionContextsCleared`、frame/session detach 与 page close 均使句柄失效；OOPIF 子 session 启用 `Runtime.enable`，旧页级直连也处理 Runtime context 事件。失效匹配基于锁内捕获的旧 `frameState`/session/context，延迟到达的旧 OOPIF swap 不会误伤新句柄。
- 动作总预算由 `context.WithTimeout` 硬约束；首次解析 + 最多三次重解析（总计最多 4 次解析），保持 scope 与语义身份。能力缺失立即返回 `unsupported_capability` 且不进入重试或增加重试日志；重试耗尽返回 `detached`，预算耗尽返回 `timeout`。内部 `Runtime.releaseObject` 清理受剩余动作预算与 100ms 上限双重约束；inspect 阶段超时同样归一为 `timeout`。`backendNodeId` 句柄无安全跨归属重解析路径，陈旧时直接返回 `detached`，其失败日志标记 `retryable=false` 且不伪造 `handle_retry`。
- iframe/frame owner 的 `DOM.Node.frameId` 按其语义识别为子 frame，不作为跨 frame 拒绝条件；普通元素与父 frame 关系不匹配时仍 fail closed。
- 兼容能力缺失与正常 DOM 替换：`inject.js` 升级到 v6，增加对象级动作函数并拒绝 `isConnected === false` 的旧节点，保留 600ms 替换节点 fixture 与动画稳定等待。

### 本地验证

| 命令或检查 | 结果 |
| --- | --- |
| `go test ./internal/browser/page -run 'TestHandle' -race -count=1` | 通过（21 个顶层用例，含事件失效、OOPIF 延迟 swap、3 次重试、清理/总超时、语义目标拒绝、iframe owner、scope、backendNodeId 与日志来源） |
| `go test ./internal/browser -run 'TestCoreE2EDetached' -count=1` | 通过；Chromium 109 上 reload 后旧句柄返回 `detached`，重新定位仅点击 shadow 内按钮 1 次且不点主文档孪生；`frame.html` 的 iframe owner 句柄可建立并读取属性 |
| `go test ./internal/browser/page -race -count=1` | 通过，包含 `TestFixtures` 30/30 与全部协议单测 |
| `go test ./internal/browser -run '^TestCoreE2E\|^TestFailureArtifactsChromium109E2E$\|^TestRealChromium109Open$' -count=1` | 通过（`W7H_REQUIRE_BROWSER=1`，Chromium 109） |
| `go test ./internal/browser/cdp ./internal/browser/locator ./internal/browser/core -race -count=1` | 通过 |
| `go vet -unsafeptr=false ./...` | 通过 |
| `python scripts/check.py` | forbidden 检查通过；36 条非阻断 review 建议均位于本次未改文件 |
| `node --check internal/browser/locator/inject.js` | 通过 |
| `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...` | 通过 |
| `CGO_ENABLED=0 GOOS=windows GOARCH=386 go build ./...` | 通过 |

补充说明：`go test ./...` 未全绿，其中 tools、cdp、locator、core、page 等本次相关包通过；全量并行负载下 `internal/browser` 的 `TestCoreE2EOOPIF` 出现一次超时，单包连续 5 次通过且最终完整 Chromium E2E 通过。全仓另有与本票无关的 `internal/llm`、`internal/webchat`、`internal/selftest` 失败（本票未改这些包）。`go run ./cmd/depguard` 因拉取模块元数据 TLS 超时未完成；本次未改 `go.mod` / `go.sum`。

### CI 变更

- 增量更新 `.github/workflows/ci.yml`：保留既有 job 名，将 `TestCoreE2EDetached` 加入 `e2e-browser` 必跑清单；Linux `test` job 既有的 `go test -race ... ./internal/browser/page` 覆盖 `TestHandle`。
- 使用本机缓存 actionlint v1.6.27 校验 `ci.yml` 通过；GitHub Actions 尚未实际运行。
