# OPT-005：Agent 主循环调度与取消边界

> 状态：已完成本地确定性复现、最小修复和定向验证。此轮只涉及 Agent 目标收敛后台调度；未改工具实现、会话持久化或 WebChat。未调用真实模型，未验证 Win7 VM、WebView2 或外部 CI。

## 范围与前置状态

- 工作目录：`C:\Users\zarak\Desktop\harness`
- 分支：`main`（基线提交 `6bee083`）；未提交、未推送。
- OPT-001~004 的未提交修改和测试均保留，未使用整仓 `git restore` 或覆盖备份。
- 目标：检查 Agent 主循环、轮次调度、取消、重试和插话边界，优先处理可真实复现的取消传播问题。

## 复现与根因

`RunGoalAsync` 使用独立的 coordinator goroutine，不经过普通 `runAsync → loop` 路径。它创建了可由 `Stop` 取消的 `ctx`，但原先没有把该上下文写入 `e.runCtx`。目标收敛的步骤通过 `spawnSub` 派生子 Agent；`spawnSub` 通过 `parentCtx()` 取得父上下文。由于 `e.runCtx` 为空，子 Agent 使用 `context.Background()`，因此：

1. 规划请求完成后，步骤子 Agent 发起一个持续阻塞的 HTTP 请求；
2. 调用 `Engine.Stop()` 只取消目标 coordinator 的上下文；
3. 子请求不会收到取消，继续占用直到自己的长超时（默认可达 20 分钟）。

新测试 `TestOPT005RunGoalAsyncCancelsNestedSubAgent` 用本地 `httptest` 端点固定复现该边界：第一请求返回 `[\"step\"]` 规划，第二请求阻塞等待请求上下文取消。应用修复前，测试在 8 秒门禁内超时，堆栈显示阻塞于 `llm.Client.tryPost`；应用修复后，`Stop` 在 3 秒门禁内取消第二请求并完成 `turn_end`。

## 最小改动

`internal/agent/goal_engine.go` 的 `RunGoalAsync`：

- 取得 coordinator `ctx` 后设置 `e.runCtx = ctx`，使 `parentCtx()`、子 Agent 和工具继承同一取消信号；
- coordinator 结束时清理 `e.runCtx = nil`，避免已完成目标残留上下文。

没有改变 `GoalRunner` 的轮次策略、工具执行代码、历史持久化或 WebChat 事件协议。

## 验证

详细原始命令、退出码和失败输出见 [`validation.txt`](validation.txt)。关键结果：

```text
go test ./internal/agent -run '^TestOPT005RunGoalAsyncCancelsNestedSubAgent$' -count=3 -timeout=30s  => 0
go test ./internal/agent -run '^(TestOPT005RunGoalAsyncCancelsNestedSubAgent|TestGoalRunner|TestEnforceRoundLimit)' -count=3 -timeout=2m => 0
git diff --check => 0
```

`go test -race` 的定向命令已尝试，但当前 Windows 受限运行环境在启动测试二进制时报告 `Illegal System DLL Relocation`，退出码 1；这不是该测试的 Go race 报告，不能据此宣称 race 通过。此轮未新增数值性能 benchmark：取消传播是正确性/生命周期门禁，HTTP 阻塞 fixture 的墙钟仅用于有界验证，不作为吞吐基线。

## 保护、恢复与 SHA256

修改前 `internal/agent/goal_engine.go` SHA256：

```text
CA772C4332DB347E0A2F28AC3C8A80697C223580C0D681D411D1E0234D7A8B3E
```

交付后：

```text
internal/agent/goal_engine.go  0D524999096B645DC19A10020975B20625E8095278128282A34E0AF78BC80BA1
internal/agent/opt005_test.go  3FBF5BB4A7E1D4EE723F9510E5742AC70193C68B730DFBA4F9E9EE32B69275A3
```

如需恢复，仅在确认工作树仍保留其他 OPT/用户改动后，将 `internal/agent/goal_engine.go` 恢复为上述原始 SHA 对应版本（或反向应用本轮两处 `runCtx` 变更）；删除本轮新增的 `internal/agent/opt005_test.go` 与 `docs/performance/opt-005/`。禁止整仓覆盖。

## 未验证项

- 真实模型、真实网络、长连接代理、Win7 VM、WebView2 UI 和外部 CI；
- 完整 `go test ./...` 及完整 Agent 包回归；
- 目标收敛中多个并发子任务的额外调度策略。此次修复只保证父取消上下文能传到派生子 Agent/工具。

