---
id: SPEC-037
title: 管理元素句柄生命周期并在失效后重试
status: draft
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

- [ ] AC-1：句柄携带 session/frame/world/loader 归属；解析与动作只在该归属内执行，禁止跨 session/world 复用
- [ ] AC-2：`Page.frameNavigated`（同 frameId、新 loaderId）、`Runtime.executionContextDestroyed`、`Runtime.executionContextsCleared` 时句柄置失效
- [ ] AC-3：动作总超时内重新解析，最多 3 次；仍失败返回 `detached`，不得无限重试
- [ ] AC-4：重试不会误点同构元素——刷新后旧句柄失效，重新定位到的必须是同一语义目标或明确失败
- [ ] AC-5：能力缺失（拿不到 session/world）立即返回 `unsupported_capability`，不消耗重试预算
- [ ] AC-6：日志可区分两类失败，含 `session/page/frame` 与句柄来源（selector 或 backendNodeId）
- [ ] AC-7：`go test ./internal/browser/page -run 'TestHandle' -race -count=1` 全绿

## 技术说明

- 重试预算与动作超时共享：3 次解析不得让总耗时突破调用方给的 action timeout。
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

真实浏览器：`shadow.html` → 取句柄 → `reload` → 旧句柄动作返回 `detached` → 重新定位成功且只点一次。

## 未决问题

- [ ] 无
