# token 预算与估算

Win7 Harness 的上下文预算**不使用字符数**，而是按文本类型估算 token，并用真实请求的
`prompt_tokens` 做校准。这里记录为什么没有接入某个模型的真实 BPE tokenizer，以及
这套估算的边界。

## 当前实现

- `internal/agent/tokenize.go`
  - CJK（汉字/假名/韩文/全角）按约 **1.25 token/字符**估算；
  - 其它字符按约 **3.6 字符/token**估算；
  - 消息固定开销 8 token，工具调用另加 6，图片按 800 视觉 token 粗估。
- `compact.go` 用 `estimateTokens` / `estimateMessagesTokens` 判断何时压缩、工具输出
  预算和 `/context` 展示；不再拿 `len([]rune(...))` 当 token。
- 真实请求返回 `usage.prompt_tokens` 后，`calibratePromptTokens` 按
  `真实 / 估算` 计算比例（限制在 0.5–2.0）并平滑；压缩/裁剪预算用校准后的值，
  UI 展示仍保留原始估算，便于对照。
- 导出 API：`agent.EstimateTokens(s)`、`agent.EstimateMessageTokens`、
  `agent.EstimateMessagesTokens`、`Engine.TokenCalibration()`、`Engine.ContextInfo()`。
  单测见 `internal/agent/compact_token_test.go`。

## 为什么不是真实 BPE tokenizer

真实 tokenizer 是**模型相关**的：DeepSeek、Qwen、Claude、GPT 系列各有词表与合并规则。
接入它意味着：

1. 需要内嵌对应模型的词表文件（通常数 MB）与解码/合并逻辑；
2. 本项目锁死 Go 1.20、`CGO_ENABLED=0`、32/64 位单文件产物，且红线是不新增第三方依赖；
3. 用户可配置任意 OpenAI 兼容端点与模型，没有单一“正确词表”可选。

因此当前选择是：**分语种保守估算 + 用真实 usage 校准**。它在预算与压缩上可用，
且不会把某个模型的词表悄悄塞进所有产物。这也是 `known-limitations.md` 里
“上下文压缩仍有损”的真实含义——不是“按字符数算”，而是“估算不是精确分词”。

## 已知偏差

- 代码、base64、特殊符号、emoji 的比例与自然语言不同；可能高估或低估。
- 网关可能把工具定义/缓存计入 `prompt_tokens`，校准比例已限制在 0.5–2.0 防止带偏。
- 校准比例来自历史请求；换模型、换端点或大幅改变提示词结构后应重新观察。
- 视觉 token 因模型而异，800 只是粗估，不能当计费依据。

## 若要接入真实 tokenizer

需要你先确定目标模型与词表来源，例如“DeepSeek-v4.1-flash 官方 tokenizer 词表”。
确认后再评估：词表体积对 10MB 级单文件 exe 的影响、32 位地址空间、以及是否允许
例外依赖。未确认前不臆造词表，也不把它写进 P0 待办。

## 验证

```bash
go test ./internal/agent -run 'TestEstimateTokens|TestStatsUsesTokenEstimate' -count=1
```
