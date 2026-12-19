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
          ├─ internal/update 更新清单、签名、GitHub/Gitee 源、下载/替换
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

**流式插话（Interrupt & Steer）**：每次用户请求分配 `turn_id`（`sessionState.turnID`，随所有 `agent.Event` 下发）。`Engine.Steer()` 在引擎锁内做判定：写入 `pendingSteer`、`stopReason=stopSteer` 并取消当前 ctx；模型流式调用以 `ctx.Err()` 返回后，`loop` 交回 `loopEndSteered`（含已生成正文），`runAsync` 的 `afterLoop` 在同一 goroutine 内把截断草稿（`llm.Message.Interrupted`，上限 64 KB）与插话消息（`llm.Message.Steer`）追加进 `Messages`，预分配的 `newTurnID` 切换为新 turn 并继续下一轮，不触发 `turn_end` 与 `runTurnEndHooks`；自然结束与插话在锁内互斥，若插话落在自然完成之后的收尾窗口，旧回答保持完整并发出 `turn_end`，插话作为紧随其后的新 turn。正在 `Confirm` / `ConfirmDiff` / `PlanApprove` 阻塞时 `userGates > 0`，`Steer()` 返回 `SteerNeedsUserInput` 由上层转排队。`wireMessages` 发往模型前清除本地标记并给插话消息注入 `SteerInstruction`（相邻 user 消息会合并），会话文件仍保存原话与标记。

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

- Release 产物：分架构 exe、Setup、便携 ZIP、Gitee 分片、`latest.json`、`SHA256SUMS.txt`。
- 更新清单只接受 Ed25519 `signature_v2`；v1 signature 兼容已移除。
- 发布前运行 `go run ./cmd/evalrun`（base pass@1）与 `go test ./...`。
- 详细流程见 [release-process.md](release-process.md)。

## 5. 相关文档

- [兼容性](COMPATIBILITY.md)
- [威胁模型](threat-model.md)
- [已知限制](known-limitations.md)
- [WebView2 UI](webview2-ui.md)
- [Win32 API 备注](win32-api-notes.md)
