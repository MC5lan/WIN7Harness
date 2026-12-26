# OPT-002：Agent 收尾与 WebChat 生命周期

> 状态：本地最终实现和定向验证已交付。当前代码/结果对应两份日志的最终段；性能对比是同一脚本 SSE fixture 的宿主机观测，不足以证明生命周期改动造成提速。

## 改动摘要

| 文件 | 改动与行为 |
| --- | --- |
| `internal/agent/multimodal.go`, `state.go`, `engine.go`, `steer.go` | 拒绝忙时发送不能清除 active turn 的 write 标记/路径；引入 `finishing` 持有权，阻止终态回调/收尾期间 Send/Retry/Steer 抢占；正常完成先发 `turn_end` 再跑 turn-end hooks；Stop 可取消仍在运行的 hook 上下文，但不会把已完成答复重分类为 user stop。收尾/日志完成后再释放引擎、调用 `OnRunDone`。 |
| `internal/agent/engine_lifecycle_test.go`, `steer_test.go` | 覆盖忙时拒绝写状态、日志完成前拒绝 successor、panic 保留可恢复日志、Stop 取消慢 hook 且保留正常答复语义。 |
| `internal/webchat/attachments.go`, `webchat_windows.go` | busy 检查后才消费 pending settings/重建引擎；终态即时保存但把 idle/sidebar 刷新推迟到 `OnRunDone`，避免旧 running 状态通知/重复保存。 |
| `internal/webchat/steer_windows.go`, `send_lifecycle_test.go` | 修复 pending settings 令当前 runtime 重建后错读旧引擎 turn ID：调用方返回 `sendWithAttachmentsEx` 给出的实际新 turn ID。此前复现返回 `t2`、新引擎事件为 `t1`，修复后对齐。 |

## 验证记录

原始完整输出见 [`agent-validation.txt`](agent-validation.txt) 与 [`webchat-validation.txt`](webchat-validation.txt)。环境：Windows amd64、Go 1.20.14、CGO=0、Ryzen 9 8940HX；本地脚本 `httptest` SSE，不访问真实模型。

- 前置回归明确复现：忙时发送会清除本轮写标记/路径；turn_end callback 尚在执行时竞态发送能抢占；WebChat busy send 先消费 pending settings；sidebar 在引擎仍 running 时刷新；无 run 的错误错误地标记 endSaved。新测试在修复前失败。
- **Agent 最终行为测试**：`Test(RejectedSendPreservesActiveTurnWrites|EngineFinishesJournalBeforeAdmittingNextTurn|EnginePanicCompletionKeepsRecoveryJournal|StopCancelsFinishingHookWithoutReclassifyingTurn)`，`-count=5`，全部通过。
- **WebChat turn ID 回归**：`TestSendPlainToRuntimeReturnsReplacementEngineTurnID` 先复现旧值 `t2` 对新 `turn_start` 的 `t1`；修复后 `-count=3` 通过。
- **WebChat 最终选定回归**：合并发送、设置、事件终态保存、sidebar、stream coalescer、steer queue 等 25 项，退出码 0；`gofmt -l` 和 `git diff --check` 均退出码 0。这个是选定回归集合，不是 `internal/webchat` 全包全测。
- **其他包**：最终 `internal/agent`, `internal/llm`, `cmd/win7harness`, `cmd/pluginchat`, `cmd/evolve`, `cmd/bench` 测试命令退出 0；`internal/tools` 仅两项 read-file fast-path 定向测试退出 0，不代表 tools 全包。较早组合命令中 `internal/eval/TestRunAllBasePass` 因受限沙箱 ICMP fixture 失败，批准的沙箱外定向重跑该用例通过。没有全仓 `go test ./...` 通过证据。

## BEFORE vs DELIVERED BENCHMARK

相同 OPT-001 脚本 SSE fixture、`-benchmem -benchtime=20x -count=5`；每个场景 5 组各 20 次。数值是五个**组均值的中位数**，不是 P95。`ReadFile` 工具本身未改，但它的耗时也显著变化，所以端到端差值不能归因于 lifecycle patch，不能宣称此改动提速。

| 指标 | BEFORE | DELIVERED BENCHMARK |
| --- | ---: | ---: |
| TextOnly：Send→OnRunDone | 9.570 ms/op | 7.403 ms/op |
| ReadFile：Send→OnRunDone | 35.227 ms/op | 19.718 ms/op |
| ReadFile：read_file tool duration（自身未改） | 8.962 ms/op | 5.370 ms/op |
| TextOnly 分配 | 1,220,182 B/op；1,061 allocs/op | 1,203,839 B/op；1,060 allocs/op |
| ReadFile 分配 | 2,365,918 B/op；2,400 allocs/op | 2,397,473 B/op；2,429 allocs/op |

**解释**：端到端普通和工具场景均值下降，但 unchanged `read_file` 工具耗时从 8.962 到 5.370 ms/op，足以显示两次运行间存在明显环境/调度漂移；工具案例 allocs/op 也略增。因此这组宿主本地数据不能证明 Agent 生命周期修复带来性能提升；核心验收依据是行为与竞态修复，不是速度主张。该基准不含 WebView2 DOM/绘制或真实模型网络。

## 重要边界

- Agent `turn_end` 现在先于 hooks 派发，Stop 可取消正在运行的慢 hook 并保持已完成答复的结果语义；但 `tools.RunHooks` 当前没有在每个 hook 启动前再检查取消，不能保证 Stop 后后续 hook 绝不开始。
- 前端 `app.js` 收到 `turn_end` 会隐藏 Stop 按钮。因此后端提供 hook 取消能力，不代表用户在 hook 阶段一定能通过当前 UI 点击 Stop。按要求本次未改前端或工具层。
- 25 项 WebChat 回归及选定 Agent/LLM/CLI 包测试均非完整全仓测试；未验证 Win7 VM、真实 API 或实际 UI 绘制。

## 回退与工作区

原始 Agent 源码备份：`.gocache/opt002-agent-original-9e879951c693452b90cfcc665c5125c6`；原始 WebChat 源码备份：`.gocache/opt002-webchat-original`。日志记录了源文件原始 SHA256；WebChat `steer_windows.go` 的备份 SHA256 还经复制到 restore-verification 检查一致。回退前逐文件核对哈希，并恢复对应备份；不要用整仓 `git restore` 覆盖其他代理/用户工作。测试文件是 `internal/agent/engine_lifecycle_test.go`、`internal/webchat/send_lifecycle_test.go`；OPT-001 fixture 不变。所有改动目前未提交。
