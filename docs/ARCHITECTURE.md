# 架构 / Architecture

本文是 WIN7 Harness 的当前架构入口。版本化设计/审计文档保留在 `docs/` 作为历史记录，但以本文和代码为准。

## 1. 目标与边界

- 目标：Windows 7 SP1 上可运行的本地 AI 编程智能体，自带 WebView2 Fixed 109，不依赖系统 Evergreen / .NET / Electron。
- 边界：单用户本地开发工具；不是容器级隔离，也不是多租户 SaaS。
- 兼容底线：Go 1.20.14、Win32 API、Windows 7 SP1；不使用 Win8+ 专用 API。

## 2. 分层

```text
WebView2 Fixed 109 UI
  └─ internal/webchat      页面、会话、设置、绑定、托盘、远程台
      └─ internal/agent    Agent 状态机、工具轮次、压缩、验证、子代理
          ├─ internal/llm  多协议模型客户端（OpenAI Chat/Responses、Anthropic Messages、Gemini）、TLS/代理、流式、重试
          ├─ internal/tools 文件/命令/Git/测试/索引/MCP/技能/浏览器/办公工具
          ├─ internal/office/{common,xlsx,docx,pptx,vsdx} 纯 Go 高标准 OOXML 引擎与质检/探测
          ├─ internal/browser WebView2 CDP 自动化宿主、白名单、登录态与受控下载
          ├─ pkg/plugin 插件包/清单/索引/验签/依赖/生命周期
          ├─ internal/update 更新清单、签名、GitHub/多线镜像源（github.akams.cn 列表）、下载/替换
          ├─ internal/session 会话索引、轮次日志、快照/撤销、checkpoint
          └─ internal/core 配置、路径、存储基座与通用基础
```

插件是标准 MCP stdio 子进程，不是进程内 DLL/SO；宿主负责安装、验签、权限展示、启停和生命周期守卫，但不提供运行时沙箱。浏览器自动化使用独立的 `--browser-host` 子进程和 `browser-profile`，与主界面隔离。

### Agent 状态机

`internal/agent/loop_state.go` 定义 `thinking → tool → thinking / await → done`，接近上下文预算时插入 `compact`。每次迁移写入 turnlog 的 `phase` 事件。

- `thinking`：构造上下文并调用模型
- `tool`：执行工具批次（只读并行、写工具串行）
- `await`：自动验证 / 计划审批
- `compact`：按 token 预算压缩早期对话
- `done`：本轮结束

`internal/agent/turnlog.go` 记录 turn_start / assistant / tool_call / tool_result / phase / turn_end。崩溃后用 `/resume` 重建历史；缺失工具结果补“结果未知”。

**流式插话（Interrupt & Steer）**：每次用户请求分配 `turn_id`（`sessionState.turnID`，随所有 `agent.Event` 下发）。`Engine.Steer()` / `SteerWithOptions(..., forceInterrupt)` 在引擎锁内做判定：处于文本流式/思考阶段（`inToolPhase == false`）时走硬打断——写入 `pendingSteer`、`stopReason=stopSteer` 并取消当前 ctx；`loop` 以 `loopEndSteered` 返回，`runAsync` 的 `afterLoop` 在同一 goroutine 内把截断草稿（`llm.Message.Interrupted`，上限 64 KB）与插话消息（`llm.Message.Steer`）追加进 `Messages`，预分配的 `newTurnID` 切换为新 turn 并继续下一轮，不触发 `turn_end` 与 `runTurnEndHooks`。处于工具执行阶段（`phaseTool` 期间 `inToolPhase == true`）且未显式 `force_interrupt` 时走 **Soft Steer**：写入 `pendingSoftSteer` 并返回 `SteerSoftAccepted`，不调用 `cancel()`；`execBatch` 在工具段之间检查 `hasSoftSteer()`，跳过后续未开始的工具并回填「（因用户中途插话，跳过后续未执行工具）」，保证当前工具安全收尾且 `tool_calls`/`tool` 严格闭合；阶段结束后 `consumeSoftSteer()` 把插话写入 `Messages` 与 turnlog、发出 `turn_soft_steered` 与 `turn_start(steer:true)`，带着已完成工具结果直接进入下一轮 `callModelTurn`。工具阶段被硬取消（插话或用户停止）时 `executeToolRound` 不再误发「已停止」，未执行工具按原因回填「（因用户插话跳过未执行的工具调用）」/「错误：任务已停止，未执行」，压缩阶段被插话取消也不发失败 notice。`Engine.Stop()` 绝对优先：无条件转为 `stopUser`、清空 `pendingSteer`/`pendingSoftSteer` 并记录 `WasUserStopped()`（保留到下一次 Send/Retry 清零），`webchat` 据此在 `onSessionRunDone` 中暂停而非自动消费排队队列。自然结束与插话在锁内互斥：若插话落在自然完成之后的收尾窗口，旧回答保持完整并发出 `turn_end`，插话作为紧随其后的新 turn；正在 `Confirm` / `ConfirmDiff` / `PlanApprove` 阻塞时 `userGates > 0`，`Steer()` 返回 `SteerNeedsUserInput` 由上层转排队。`wireMessages` 发往模型前清除本地标记：按 `filtered` 边遍历边合并相邻 user（连同 `Parts` 复制合并，不污染入参底层数组），只给最新且未被后续完整 assistant 回复消费的插话注入 `SteerInstruction`，其余历史插话仅保留 `[途中插话] ` 静态标签；会话文件仍保存原话与标记。`webchat` 侧每会话维护仅内存的排队队列（上限 `maxSteerQueue=16`），`steer` 在 `mode=queue` 但引擎已空闲的竞态下直接降级 `sent_as_new`；提供 `steerQueueRemove` / `steerQueuePromote` / `steerQueueClear` / `steerQueueDrain` 绑定与 `state.steer_queue_items` 快照，队列变化通过轻量 `steerQueueChanged` 事件广播；`drainSteerQueue` 在同一把 `steerMu` 内取队并发送，`steer_sent` 在 `runGate`/确认引擎空闲后、真正启动新一轮之前下发，避免并发抢跑重复绘制与乱序。

### 工具与权限

- `internal/tools/registry.go` 定义工具元数据、读写/执行属性与并行安全性。
- `internal/core/guard.go` 做命令风险分级：只读白名单直接放行，未知/写命令默认询问，高危命令拒绝或强制确认。
- `internal/policy/policy.go` 实现 ask / auto / plan、allow/deny/ask 规则与目录白名单。
- 文件路径先 `Clean` 再 `EvalSymlinks`，junction/符号链接越界按工作区外处理。

### 上下文与输出

- `internal/agent/tokenize.go` 估算 CJK/ASCII token，并导出 `EstimateTokens` 等 API；`compact.go` 用 token 预算与真实 usage 校准，不再用字符数。详见 [token-budget.md](token-budget.md)。
- 工具输出按类型投影（编译错误定位、grep 去重、测试统计），再交给通用摘要/artifact 落盘。

## 3. 数据目录

| 目录 | 内容 |
| :--- | :--- |
| `%APPDATA%\Win7Harness` | config、skills、commands |
| `%LOCALAPPDATA%\Win7Harness` | 会话、日志、快照、索引、更新、诊断 |
| `%LOCALAPPDATA%\Win7Harness\plugins` | 插件版本目录、`.tmp` 与 `.index` 签名索引缓存 |
| `%LOCALAPPDATA%\Win7Harness\browser-profile` | 浏览器自动化登录态（独立于主界面） |
| `%LOCALAPPDATA%\Win7Harness\browser-downloads` | 受控下载目录 |
| 便携模式 `exe\data` | 上述数据随 U 盘走 |
| `%TEMP%\harness-eval-*` | 评测临时沙箱 |

## 4. 更新与发布

- Release 产物：分架构 exe、Setup、便携 ZIP、小分发包 `WIN7Harness-Downloader.exe`（自动识别架构并从多线镜像站下载 Setup）、`latest.json`、`SHA256SUMS.txt`；国内下载经多线镜像前缀（github.tbap.top 优先）访问 GitHub Release 资产。
- 更新清单只接受 Ed25519 `signature_v2`；v1 signature 兼容已移除。
- 发布前运行 `go run ./cmd/evalrun`（base pass@1）与 `go test ./...`。
- 详细流程见 [release-process.md](release-process.md)。

## 5. 相关文档

- [兼容性](COMPATIBILITY.md)
- [威胁模型](threat-model.md)
- [已知限制](known-limitations.md)
- [WebView2 UI](webview2-ui.md)
- [Win32 API 备注](win32-api-notes.md)
