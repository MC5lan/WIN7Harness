# OPT-004～OPT-008 中文 PR 报告

> 用途：代码审查、合并评审和发布前交接。本文基于当前工作树、各 OPT 的 `README.md`/`validation.txt` 及 `docs/performance/OPT_SUMMARY.md` 整理；不替代完整 CI、Win7 真机或真实模型验收。

## 1. 评审结论

OPT-004～OPT-008 已完成各自范围内的最小实现和定向回归，建议以**分项审查、分项提交**方式合并，而不是将当前共享工作树作为一个未经拆分的大提交直接合并。当前分支为 `opt-002-lifecycle`，工作树存在多个未提交修改；本报告不表示已经提交、推送或创建 GitHub PR。

本组改动解决五类稳定性问题：LLM 错误响应连接复用与 SSE 解析、Agent 目标取消传播、后台任务句柄竞态、WebChat 流式 DOM 写入放大、Session 索引/快照长会话写放大。现有证据足以支持“定向行为修复有效”，不足以支持“全仓性能提升”或“生产环境完全验收”。

## 2. 逐项变更与审查重点

### OPT-004：LLM 重试与 SSE 解析

- **文件**：`internal/llm/client.go`、`protocol.go`、`retry_test.go`、`stream_completeness_test.go`、`opt004_test.go`。
- **问题**：失败响应只读诊断前 8 KiB 即关闭，可能阻断 keep-alive 复用；SSE 多行 `data:` 通过切片/`strings.Join` 产生额外临时对象；大正文单行可能触及解析上限。
- **实现**：新增排空响应体路径，诊断仍限制 8 KiB；Chat 与通用 SSE 使用 `bytes.Buffer` 聚合；保留 8 MiB 正文上限并覆盖大单行/多行事件。
- **证据**：重试、Chat resume/stream、SSE 大行和多行回归均通过；64 KiB 503 fixture 只建立一个连接；解析 benchmark 约 163～173 µs/op、239.4 KiB/op、1701～1702 allocs/op。
- **边界**：只有修改后 benchmark，没有同命令修改前数值，不能宣称绝对提速；未测真实 API、代理/TLS、Win7/WebView2 或全仓门禁。

### OPT-005：Agent 目标取消传播

- **文件**：`internal/agent/goal_engine.go`、`internal/agent/opt005_test.go`。
- **问题**：`RunGoalAsync` 的 coordinator context 未写入 `e.runCtx`，派生子 Agent 使用 `context.Background()`；停止目标时阻塞 HTTP 请求可继续到长超时。
- **实现**：coordinator 启动时设置 `e.runCtx`，结束时清理；子 Agent/工具因此继承同一取消信号。
- **证据**：修复前 fixture 在 8 秒门禁内超时；修复后 `Stop` 在约 3 秒内取消第二个请求并完成 `turn_end`。OPT-005、GoalRunner 和轮次限制组合回归通过。
- **边界**：只覆盖父取消向派生子任务传播；未覆盖多子任务并发策略、真实长连接和完整 Agent 包。`go test -race` 被 Windows `Illegal System DLL Relocation` 阻断，不是 race 通过证据。

### OPT-006：后台任务终止竞态

- **文件**：`internal/tools/bgtask.go`、`internal/tools/opt006_test.go`。
- **问题**：`task_kill` 可能在进程句柄挂接前到达，旧实现记录 `killed` 但不会对随后启动的进程补发 kill。
- **实现**：`setProc` 在同一锁内发布句柄并返回早到的 kill 标记；启动路径在挂接后立即补发 `p.kill()`。
- **证据**：早到 kill/正常挂接测试各运行 10 次通过；后台 TTL、调度和部分失败组合回归通过。
- **边界**：未在真实 OS 进程树、Job Object 回退、长跑命令及全仓环境验证；race 同样被系统 DLL relocation 阻断。

### OPT-007：WebChat 流式 UI 合并

- **文件**：`internal/webchat/web/app.js`、`internal/webchat/web/opt007_stream_test.ps1`。
- **问题**：连续 reasoning/content 小帧逐帧触发 `appendChild` 和滚动，增加 DOM/布局压力。
- **实现**：同一 `turn_id`、同类帧在 16 ms 窗口内批量合并；`turn_end`、`error`、停止状态和工具边界先 flush，保持顺序与终态可见。
- **证据**：真实页面 headless Chrome/Edge 夹具退出 0；100 帧的 `appendChild` 从 141 降至 42，文本长度 100，完成、错误和停止状态均可见。
- **边界**：这是 DOM 响应性门禁，不是 TTFT/FPS/吞吐/内存结论；未测 WebView2 109、Win7 或真实模型流。

### OPT-008：Session 索引与快照

- **文件**：`internal/session/sessindex.go`、`sessindex_test.go`、`snapshot.go`、`opt008_test.go`。
- **问题**：缓存清理集合在候选截断前建立，小 limit 仍可能保留全部历史；快照写入每次扫描会话目录，长会话写放大；读取后文件句柄可能影响 Windows 替换。
- **实现**：缓存绑定到截断后的候选集合（默认最多 `limit*4`）；引入最多 256 个会话根的有界计数并在首次/超限/prune 时校准；补普通/gzip 文件句柄释放测试。
- **证据**：Session 全包、三项定向回归、Snapshot 回归和 `go vet ./internal/session` 通过；旧实现缓存 200 条、新实现满足最多 4 条的 fixture 失败/通过对照；benchmark 约 10.7～12.0 ms/op、260 KiB/op、约 2139 allocs/op。
- **边界**：首次正则命令曾退出 255，修正 PowerShell 正则后通过；benchmark 无同命令修改前对照；未测真实磁盘规模、race/CGO、全仓和 Win7。

## 3. 验证汇总

| 类别 | 当前证据 |
| --- | --- |
| 定向行为 | OPT-004～008 各项新增回归及相关既有回归通过 |
| 格式/差异 | 相关轮次 `gofmt`、`git diff --check` 通过 |
| 局部包 | `internal/llm`、`internal/session` 在记录命令下通过；其他项按 README 的定向集合通过 |
| 浏览器夹具 | OPT-007 真实页面 headless fixture 退出 0 |
| 未完成门禁 | 未运行完整 `go test ./...`、完整 `go vet ./...`、depguard、amd64/386 构建、安装器、真实 API、WebView2/Win7 真机、外部 CI |

## 4. 合并风险与建议

1. 按 OPT 拆分提交，避免把 OPT-004～008 与 OPT-001～003、OPT-002 分支已有改动混在一起。
2. 合并前在干净工作树逐项运行 README 中的定向命令，再运行 `go run ./cmd/depguard`、`go vet ./...`、`go test ./... -count=1` 和 386/amd64 构建。
3. PR 描述中使用“定向验证通过”“未完成全仓/真机门禁”，不要写成“整体性能提升”或“Win7 已验收”。
4. 对 OPT-004/008 若需要性能结论，应补同主机、同 fixture、同命令的 pre/post P50/P95 对照；OPT-007 应补 WebView2 `performance.mark` 与后端事件时间对齐。

## 5. 保护与回滚

各 OPT 目录保留原始副本或 SHA256。回滚前先再次检查 `git status`，只按 OPT 反向修改目标文件：OPT-004 恢复 `client.go`/`protocol.go` 并移除其测试，OPT-005 反向 `goal_engine.go` 两处 `runCtx` 并移除测试，OPT-006 反向 `bgtask.go` 并移除测试，OPT-007 反向 `app.js` 并移除探针，OPT-008 恢复四个 session 文件并移除测试。禁止使用 `git restore .`、`git reset --hard` 或整目录覆盖，以免覆盖其他 OPT/用户改动。

