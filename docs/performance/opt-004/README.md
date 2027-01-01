# OPT-004：模型请求复用与流式解析开销

> 状态：已完成本地最小修复、定向回归和确定性解析基准。未调用真实模型，未验证 Win7/WebView2 或外部 CI。

## 复现与根因

1. `internal/llm/client.go` 的重试分支只读取失败响应体前 8192 字节就关闭响应。网关返回较大的 5xx/429 错误页时，`net/http` 无法复用 keep-alive 连接，下一次重试会重新建 TCP/TLS 连接。
2. Chat SSE 解析器在每个事件中用 `[]string + strings.Join` 聚合多行 `data:`，随后又把字符串复制成 `[]byte` 交给 `json.Unmarshal`。协议 SSE 解析器也重复了同样的切片/Join 开销。
3. 流式端点可能把大段正文合并为单个 `data:` 行；此前 4 MiB Scanner 上限会拒绝合法的 5 MiB 正文。当前工作区已有的 8 MiB 正文上限对应 Scanner 上限调整仍保留。

## 实现

- 增加 `drainResponse` 和 `readResponseError`：错误诊断仍限制为 8 KiB，但在关闭前排空剩余字节，允许传输层复用连接；重试响应和降级重试失败响应均走该路径。
- Chat 与 Responses/Anthropic/Gemini 共用的 SSE 聚合改为 `bytes.Buffer`，按 SSE 规范在多行 `data:` 之间写入换行，避免每个事件创建字符串切片和 `strings.Join` 临时对象。
- 保留并覆盖现有 `maxSSELineBytes`（8 MiB 正文上限 + 64 KiB JSON framing 余量）。新增大单行与多行 SSE 回归测试。

## 改动文件

| 文件 | 内容 |
| --- | --- |
| `internal/llm/client.go` | 错误响应排空/连接复用；Chat SSE `bytes.Buffer` 聚合 |
| `internal/llm/protocol.go` | 非 Chat SSE `bytes.Buffer` 聚合 |
| `internal/llm/retry_test.go` | 64 KiB 失败体重试只建立一个连接的回归 |
| `internal/llm/stream_completeness_test.go` | 大单行和多行 `data:` 回归 |
| `internal/llm/opt004_test.go` | 无网络确定性 SSE 解析 benchmark |

## 验证

定向回归和相关 Agent 回归命令、退出码及 benchmark 输出详见 [`validation.txt`](validation.txt)。当前 benchmark 在本机 Windows amd64（Ryzen 9 8940HX）`BenchmarkOPT004StreamParser` 三组 100 次结果约 **163–173 µs/op、239.4 KiB/op、1701–1702 allocs/op**。该数值是交付后基线；未保留同一命令的修改前采样，因此不声称绝对提速，只证明解析路径可重复测量且功能回归通过。

## 保护、恢复与限制

- 本轮未提交或推送，未覆盖其他代理已有改动；当前工作树中 `internal/agent`、`internal/webchat` 的修改均为任务开始前已有内容。
- 本轮修改文件的交付后 SHA256 记录在 `validation.txt`；`docs/performance/opt-004/*.orig` 保留了任务开始前的 LLM 源码副本。恢复时先核对工作树是否仍包含他人改动，再按文件从 `.orig` 或版本控制恢复，禁止整仓 `git restore`。
- 已验证 `internal/llm` 全包单测和 OPT-003 相关 Agent 定向集合；未验证真实 API、Win7 VM、WebView2、完整 `go test ./...` 和外部 CI。完整仓库门禁不能由本报告宣称通过。
