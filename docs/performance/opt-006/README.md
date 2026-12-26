# OPT-006：工具调度与后台任务终止竞态

> 状态：已完成本地确定性复现边界、最小修复和定向验证。此轮只修改
> `internal/tools/bgtask.go`，新增工具层回归测试与本报告；未修改 Agent、
> WebChat、Session 或 Core 生产代码。未验证真实模型、Win7 VM、WebView2
> 和外部 CI。

## 范围与前置状态

- 工作目录：`C:\Users\zarak\Desktop\harness`
- 分支：`main`，基线提交 `6bee083`
- OPT-001~005 及其他代理的未提交修改均保留；没有执行整仓 `git restore`、提交或推送。
- 关注点：工具调度/执行中的并发、取消和权限边界；本轮选定后台任务 `task_kill`
  与 `StartBackgroundSandboxed` 之间的进程句柄挂接竞态。

## 可复现问题与根因

`StartBackgroundSandboxed` 先把 `bgTask` 放入全局任务表并释放 `bgStore` 锁，
再调用平台层 `startBgProc`。在这段窗口内，另一个调用可以通过 `task_kill`：

1. 找到任务并设置 `t.killed=true`；
2. 读取 `t.proc`，但句柄尚未挂接，因此得到 `nil`，不会发送 kill；
3. 返回“已向任务发出终止信号”或等待超时。

随后 `startBgProc` 成功启动进程，旧代码只执行 `t.setProc(p)`，不会重新检查
`killed` 标记。结果是任务状态已经标记为“用户终止”，实际进程却继续运行到 TTL，
造成端口/文件锁泄漏并违背终止操作的权限语义。任务记录已经带有 `killed` 标记，
但进程仍可能继续运行。该边界不依赖真实 shell 内容，
在句柄挂接前发生一次并发 `task_kill` 即可触发。

## 最小修复

`bgTask.setProc` 现在在同一把 `t.mu` 下写入进程句柄并读取 `killed`，返回是否有
“句柄挂接前已到达”的终止请求。`StartBackgroundSandboxed` 收到 `true` 后立即调用
`p.kill()`，因此无论 `task_kill` 与进程启动的先后顺序如何，都会补发终止信号。
锁顺序没有改变：`bgStore` 仍只保护任务索引，`bgTask.mu` 保护任务状态和句柄；
没有扩大后台任务上限或改变高风险命令的确认策略。

新增 `internal/tools/opt006_test.go` 的确定性回归：

- `TestOPT006SetProcReportsEarlyKill` 验证早到的 kill 标记由句柄挂接路径观察到；
- `TestOPT006SetProcWithoutKillIsClean` 验证正常挂接不会误报终止。

## 验证

原始命令、退出码和完整输出见 [`validation.txt`](validation.txt)。本轮关键结果：

```text
go test ./internal/tools -run '^TestOPT006' -count=10 -timeout=30s => 0
go test ./internal/tools -run '^(TestOPT006|TestBackground(DefaultTTL|ExplicitTTL)|TestRunTask(ReadOnlyParallel|WriteFallsBackToSerial|PartialFailure))$' -count=3 -timeout=2m => 0
git diff --check => 0
```

`go test -race` 已尝试，但当前受限 Windows 环境在启动测试二进制时报告
`Illegal System DLL Relocation`，没有产生 Go race 报告；因此不能宣称 race 通过。
完整 `go test ./internal/tools` 仍包含需要 WebView2、沙箱完整性和快照目录写权限的
既有用例，当前环境会失败，这些失败不是本轮后台任务回归的证据。

## 保护、恢复与 SHA256

修改前：

```text
internal/tools/bgtask.go  B744FE88AC0C0A02E7B52C36E3DCB340229456D65B4309739B5D26C717F3D705
```

交付后：

```text
internal/tools/bgtask.go       8C55B2896C99810BC071405B036B066EA29AF464F58988355437FF0AE8594B7C
internal/tools/opt006_test.go 2F265338A52FE7C03FBC9B9C103DEACFC4874532105BB754DA96EDF89741089C
```

回退时先检查共享工作树仍保留其他 OPT/用户改动，再仅反向应用 `bgtask.go` 中
`setProc` 返回值和 `StartBackgroundSandboxed` 补杀两处改动，并删除本轮新增测试与
`docs/performance/opt-006/`。不要使用整仓恢复命令。

## 未验证项

- 真实长跑命令、真实代理/模型、Win7 VM、WebView2、外部 CI；
- `task_kill` 在 OS 级进程树、Job Object 失败回退和极端句柄关闭时序下的真机行为；
- 完整工具包和全仓测试。定向通过只证明本轮竞态的锁内状态传递和现有调度回归没有退化。
