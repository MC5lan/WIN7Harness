# OPT-001：核心对话性能基准与观测能力

> 状态：本地确定性 Agent 基准已实现并完成基准采样。以下结果来自原始验证日志中 `DELIVERED FIXTURE AND BASELINE` 标记之后的最后一次有效运行；更早的尝试不纳入结果。未调用外部模型，未测 Win7 或 WebView2 实际呈现。

## 目标与边界

先为普通 WebChat 对话建立本地、确定性、免外部模型凭据的性能观测基线，区分模型流、Agent 工具执行、WebChat 事件派发、前端呈现和会话保存。模拟端点结果用于回归相同代码路径，不代表真实模型质量、外网 TTFT 或 Win7 实机性能。

## 已有观测能力与盲区

| 路径/源码证据 | 已有能力 | 未覆盖/解释限制 |
| --- | --- | --- |
| `internal/agent/engine_model_turn.go`（`callModelTurn`） | 模型调用总耗时；TTFT；reasoning/text/tool-argument 分段时间、块数；`TimingSpan`；首次 reasoning **或** content 回调作为首事件。 | 计时在 Agent 调用 `Client.Chat` 前开始，不覆盖消息进入 WebChat 前的排队、完整上下文构造；首事件可能只是 reasoning，不等于首个用户可见正文字符/DOM 绘制。无流回调时 tool-argument/TTFT 有估算分摊，不能当实际首包测量。 |
| `internal/llm/protocol.go`（`chatOnceProtocol`、`readStreamProtocol`）及 `internal/llm/*_test.go` | SSE/协议解析向 Handler 传 reasoning、content、tool call 与 finish 等事件；现有本地 `httptest` 测试可伪造稳定响应。 | 没有从真实网卡/外部服务测量的固定网络/模型 TTFT；协议 Parser 的 callback 到达时间不包含 UI 显示时间。 |
| `internal/agent/batch.go`、`engine_turn_exec.go` | 每个工具调用以 `time.Since` 记录 duration；只读调用最多 4 路并行，写工具串行；发 `tool_start`/`tool_end` 事件。 | 没有现成 round-level 并行墙钟等待、排队/调度耗时归因；并行工具各自耗时相加会超过真实等待时间。不能用工具 duration 总和当工具阶段 wall time。 |
| `internal/agent/stats.go`、`state.go` | 模型与工具累计耗时、TTFT、吞吐、最慢模型轮次、Top 工具 avg/max、最多 400 个时间线 spans；状态快照可保存/恢复。 | 这些是引擎统计口径，不是完整请求到像素的端到端时延；会话内累计值也不是单条消息的分布统计。 |
| `internal/webchat/webchat_windows.go`（`emitFor`、`dispatch`） | content/reasoning 事件进入 stream coalescer，边界事件会冲刷缓冲后 `agentEvent` dispatch；工具事件附 `dur_ms`。 | 后端 dispatch 时间不是 WebView2 DOM/绘制/合成时间；没有现成可靠的 UI 首字时间戳。 |
| `internal/webchat/web/`、`docs/webview2-ui.md` | 前端基于流事件渲染；文档说明生成态显示近似 tok/s、TTFT、运行时间。 | 文档中的 TTFT 从 content/reasoning chunk 起算，不等价于输入提交至页面首个正文可见；未提供本轮重新测得的渲染延迟数据。 |
| `internal/webchat/attachments.go`、`webchat_windows.go`（`saveCurrent*`）和 `session.go` | 普通消息开始调用 `SendWithImages` 后保存当前状态；会话保存包含引擎历史与 stats；结束事件还有按会话保存。 | 没有分开测量序列化、锁等待、磁盘写耗时，也没有证明保存耗时是否影响首个流事件；需从真实控制流确定插入测量边界。 |
| `internal/agent/engine_journal_test.go` | `httptest` SSE 走 Agent 一次 `read_file` 工具调用与第二次模型收尾，覆盖本地脚本流式端点和真实 Agent loop。 | 是功能回归，不是 benchmark；不经过 WebChat 事件派发或 WebView2。 |
| `internal/webchat/stream_coalesce_test.go` | 注入 `dispatchFn` 捕获事件，检查 stream 合并和 `content → tool_start → turn_end` 顺序。 | 不是实际 WebView2/DOM 呈现，也没有浏览器首字符计时。 |

## OPT-001 基准与实测结果

基准入口为 `internal/agent/engine_baseline_test.go` 的 `BenchmarkEngineSendBaseline`，含 `TextOnly` 和 `ReadFile` 两个固定场景。测试脚本由本机 `httptest` SSE 提供；不访问用户端点、代理或外网。工作区建在隔离的临时子树内，并确认合成的上级 `AGENTS.md` 不进入项目约定加载范围；HTTP_PROXY 指向本地 server，同时 client 设为 direct。ReadFile 第一次请求显式断言请求声明了 `read_file` 工具，第二次请求检查 tool call id、名称、参数和实际工具结果。

**功能断言**：纯正文场景确认 1 次模型请求、两个固定正文 chunk、正常 `turn_end`、最终 assistant 历史和引擎停止；ReadFile 场景确认 2 次请求、首轮模型工具声明与 `read_file` 调用、tool_start/tool_end、文件内容回传，随后两个正文 chunk、正常 `turn_end` 和最终历史。基准计时从每次 `Engine.Send` 前到 `OnRunDone`，`first-content` 是同一区间内第一个 Agent `content` Event；不等于首模型事件 TTFT。

**环境**：Windows NT 10.0.26300.0，Windows/amd64，Go 1.20.14，CGO_ENABLED=0，AMD Ryzen 9 8940HX，32 逻辑 CPU，GOMAXPROCS 未设置（Go 默认）。基准命令每个子场景 5 组、每组 20 次；下表展示**五组每组 20 次的组均值之中位数和最小—最大范围**，不是单次样本分布或 P95。单位：ms/op（另有 B/op、allocs/op）。

| 场景 | 指标 | 组均值中位数 [范围] |
| --- | --- | ---: |
| TextOnly | Send→OnRunDone | 7.061 [6.916–7.386] ms |
| TextOnly | Send→first-content Event | 6.828 [6.516–7.101] ms |
| TextOnly | 模型调用累计 | 1.15 [1.00–1.30] ms |
| TextOnly | B/op；allocs/op | 1,202,986 [1,182,162–1,213,530]；1,058 [1,055–1,081] |
| ReadFile | Send→OnRunDone | 18.772 [17.778–23.428] ms |
| ReadFile | Send→first-content Event | 18.615 [17.525–23.327] ms |
| ReadFile | 模型调用累计 | 2.50 [2.30–2.50] ms |
| ReadFile | read_file 工具 duration | 4.692 [4.328–5.958] ms |
| ReadFile | B/op；allocs/op | 2,389,112 [2,353,502–2,444,114]；2,396 [2,394–2,400] |

`model-ms/op` 是引擎记录的一次或多次 Client.Chat 调用累计值；ReadFile 的 `read-file-ns/op` 是工具事件 duration。组内值先由 Go benchmark 以 20 次聚合，表中再对五组聚合值计算中位数/范围；不要据此推导 P95。模拟 server 没有固定人工延迟；本机调度、HTTP、本地文件 I/O 仍会造成波动。

**计时边界与未包含**：Send→OnRunDone 包括 Engine 运行过程、上下文/工具声明处理、localhost HTTP SSE、ReadFile 场景中的工具处理与模型收尾；不含 fixture/server 创建和预热，也不含每次 Engine 构造（计时在构造后开始）。未经过 WebChat Backend dispatch/coalescer、会话保存和 WebView2 DOM/绘制；没有测真实模型网络 TTFT、Win7 设备或 UI 首字。`first-content` 是 Agent 首个正文 Event，不是页面首字呈现时间。数值只表示该 Windows 开发机的本地模拟路径。

**命令**：

```powershell
go test ./internal/agent -run '^TestEngineSendBaseline$' -count=10 -v -timeout=5m
go test ./internal/agent -run '^$' -bench '^BenchmarkEngineSendBaseline$' -benchmem -benchtime=20x -count=5 -timeout=5m
```

原始运行日志（含命令、退出码、较早失败/修复尝试和最终标记后运行）：[`validation-raw.txt`](validation-raw.txt)。复现时应确认当前 fixture 源码包含工作区隔离和 `read_file` 工具声明断言；临时目录/哈希会因运行而不同。回退基准代码需移除 `internal/agent/engine_baseline_test.go`；保留原始日志，不要删除运行记录来掩盖失败或修复过程。文档/测试均未提交。

**回归状态限制**：OPT-001 定向测试 10 次通过，最终相关定向 Agent/LLM/Tools 回归命令退出 0；但 `go test ./internal/agent ./internal/llm ./internal/tools -count=1 -timeout=5m` 在受限环境中出现 11 个顶层测试失败（涉及快照文件 rename `Access denied`、低完整性沙箱行为、浏览器子进程提前退出等），overlay 复现了这类失败；经批准的沙箱外定向重跑 11 个先前失败项通过。该定向重跑不是三个包完整测试通过的证据，完整包回归仍不可宣称全绿。

## OPT-002 至 OPT-008 后续测量建议

| 步骤 | 测量对象与方法 | 判定/边界 |
| --- | --- | --- |
| OPT-002 | Agent 准备成本：固定消息/工具定义大小，分别测 `buildContext`/token 估算/工具定义生成/请求 body 编码耗时和分配；用小/中/大固定 fixture。 | 找出模型请求前本地 CPU/分配热点；不把 mock 网络延迟混入。结果需保持上下文/工具语义一致。 |
| OPT-003 | 模型流分段：脚本 SSE 明确控制 header、首 reasoning、首 content、后续分片和 finish 的延迟；分别记录 Agent 首回调和完整请求时间。 | 区分“首模型事件”与“首正文”；注入延迟后测量应能反映变化。外部真实模型 latency 单列，不作为 deterministic gate。 |
| OPT-004 | 工具轮次：固定 1/多只读工具、混合读写工具与固定延迟 fake tool；记录单工具 duration、调度/轮次墙钟、并发数量和错误。 | 验证最多 4 个只读并行与写串行顺序；比较各工具耗时与墙钟，不把并行 durations 求和解释成 wall time。 |
| OPT-005 | WebChat 后端流：复用 `dispatchFn`/coalescer 捕获，给 Agent content 回调、事件排队、coalescer flush 和 `agentEvent` dispatch 打标。 | 只报告后端回调→dispatch；分片合并必须遵守原顺序且不丢文本。注入人工等待验证分段指标，不声称 UI 已显示。 |
| OPT-006 | 会话保存：固定消息历史、usage/timing 规模与 temp dir，单测 `sessionStore.save`/`saveCurrent` 的编码、写盘时间和 allocs；分别测小/大历史。 | 识别保存延迟和随历史规模增长的行为；与流式首事件分开。临时文件数据不视为真实用户会话基线。 |
| OPT-007 | 本地端到端模拟：复用 `httptest` SSE + 真实 Agent loop + fake 工具，覆盖用户消息→模型流→工具调用→模型收尾，并采集各阶段时间戳。 | 每阶段之和与整个测试 wall time 可对账，错误/取消也应有闭合事件；这是代码路径模拟，不包含 WebView2 绘制或外部服务。 |
| OPT-008 | WebView2 UI 呈现与 Win7 复验：在可控 WebView2 版本和固定本地模拟端点下，从输入提交到首个正文 DOM 可见/首帧绘制采集 UI 侧标记；另在 Win7 VM 重复。 | UI 首字符必须以页面呈现为终点并与后端事件对时；分别报告宿主与 Win7。没有实际 UI 运行日志时只能标待测，不用后端 TTFT 代替。 |

## 运行要求与当前缺项

本地结果为后续对比基线，不单独证明性能优劣；后续优化应使用同一 fixture、机器和命令对照，并保留原始输出。后续要声称真实模型/Win7/UI 性能改善，需另外固定模型/端点/VM 条件并归档独立证据。
