# token 预算与估算

Win7 Harness 的上下文预算**不使用字符数**。它有两条路径：

1. **DeepSeek V4.1**：用随包分发的真实 BPE tokenizer 精确计数；
2. **其它模型**：分语种保守估算 + 真实 `prompt_tokens` 校准。

## 当前实现

- `internal/agent/tokenize.go`
  - CJK（汉字/假名/韩文/全角）按约 **1.25 token/字符**估算；
  - 其它字符按约 **3.6 字符/token**估算；
  - 消息固定开销 8 token，工具调用另加 6，图片按 800 视觉 token 粗估。
  - `agent.SetTokenizer` 可注入模型专用计数器；设置后 `estimateTokens` 优先用它，
    失败再回退估算。
- `compact.go` 用 `estimateTokens` / `estimateMessagesTokens` 判断何时压缩、工具输出
  预算和 `/context` 展示；不再拿 `len([]rune(...))` 当 token。
- 真实请求返回 `usage.prompt_tokens` 后，`calibratePromptTokens` 按
  `真实 / 估算` 计算比例（限制在 0.5–2.0）并平滑；压缩/裁剪预算用校准后的值，
  UI 展示仍保留原始估算，便于对照。
- 导出 API：`agent.EstimateTokens(s)`、`agent.EstimateMessageTokens`、
  `agent.EstimateMessagesTokens`、`Engine.TokenCalibration()`、`Engine.ContextInfo()`。

## DeepSeek V4.1 的真实 tokenizer

- 实现与词表来自 `github.com/dandandujie/dsr-go`（MIT），上游词表来自 DeepSeek（MIT），
  放在 `internal/tokenizer/deepseek/`，不新增 `go.mod` 依赖。
- 词表 **129,280** 项，`tokenizer.json` 约 **6.37 MB**，以 gzip（约 **1.8 MB**）
  入库并用 `go:embed` 编入 exe，运行时只解压一次。实现只依赖标准库，
  已用 Go 1.20.14 编译验证。
- 启动引擎时 `bootstrap.applyModelTokenizer` 检测模型 ID 同时包含 `deepseek` 与
  `v4.1` 才启用；其它模型（包括 glm / claude / gpt / 本地模型）保持估算路径，
  不会被 DeepSeek 词表污染。
- 加载/编码失败时静默回退估算，不影响请求。
- 归因与许可证文本见 `THIRD_PARTY_NOTICES.md`、`internal/tokenizer/deepseek/UPSTREAM_LICENSE`
  与 `UPSTREAM_NOTICE`。

注意：这里只做**文本 token 计数**。实际请求仍是 OpenAI 兼容的 messages 结构，
没有套用 DeepSeek 的 V4.1 conversation 特殊标记；消息/工具/图片的固定开销仍是估算，
真实 usage 校准仍然有用。

## 为什么不是所有模型都接真实 tokenizer

真实 tokenizer 是**模型相关**的：DeepSeek、Qwen、Claude、GPT 系列各有词表与合并规则。
用户可配置任意 OpenAI 兼容端点与模型，没有单一“正确词表”可选；把每个模型的词表都
塞进单文件 exe 也不现实。因此只对已确认使用 DeepSeek V4.1 词表的模型启用真实计数，
其它模型继续用“估算 + 校准”。

## 已知偏差

- 估算路径下，代码、base64、特殊符号、emoji 的比例与自然语言不同；可能高估或低估。
- 网关可能把工具定义/缓存计入 `prompt_tokens`，校准比例已限制在 0.5–2.0 防止带偏。
- 校准比例来自历史请求；换模型、换端点或大幅改变提示词结构后应重新观察。
- 视觉 token 因模型而异，800 只是粗估，不能当计费依据。
- 真实 tokenizer 只覆盖文本段，不含 chat 模板/工具定义的额外 token。

## 若要给别的模型接真实 tokenizer

需要先确定目标模型与词表来源（例如某个 Qwen 版本的 `tokenizer.json`），再评估词表体积、
32 位地址空间、许可证和是否允许例外依赖。不臆造词表，也不把它写成已完成的 P0。

## 验证

```bash
go test ./internal/tokenizer/deepseek -count=1
go test ./internal/agent -run 'TestEstimateTokens|TestStatsUsesTokenEstimate' -count=1
```
