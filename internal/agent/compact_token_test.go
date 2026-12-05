package agent

import (
	"testing"

	"win7harness/internal/llm"
)

// P0：上下文统计必须走 token 估算，而不是字符数。
// 中文 4 个字按 tokenize.go 的 CJK 比例约 3 token；若又退回 len(runes)
// 这里会得到 4，测试立即失败。
func TestEstimateTokensExported(t *testing.T) {
	// 中文按 CJK 比例估算，不应退化成 rune 计数；空串为 0。
	cjk := EstimateTokens("你好世界")
	if cjk != estimateTokens("你好世界") || cjk == len([]rune("你好世界")) {
		t.Fatalf("导出估算异常：tokens=%d runes=%d", cjk, len([]rune("你好世界")))
	}
	if EstimateTokens("") != 0 {
		t.Fatal("空串应为 0 token")
	}
	if EstimateTokens("hello world") <= 0 {
		t.Fatal("ASCII 文本估算应大于 0")
	}
}

func TestStatsUsesTokenEstimate(t *testing.T) {
	e := &Engine{}
	e.Messages = []llm.Message{{
		Role:    "user",
		Content: "你好世界",
	}}
	n, tokens := e.Stats()
	if n != 1 {
		t.Fatalf("消息条数 = %d，期望 1", n)
	}
	if tokens != estimateMessagesTokens(e.Messages) || tokens <= 0 {
		t.Fatalf("Stats 未使用 token 估算：got=%d want=%d", tokens, estimateMessagesTokens(e.Messages))
	}
	if tokens == len([]rune(e.Messages[0].Content)) {
		t.Fatalf("Stats 仍像字符计数：tokens=%d runes=%d", tokens, len([]rune(e.Messages[0].Content)))
	}

	msgs, histTokens, window, limit := e.ContextInfo()
	if msgs != 1 || histTokens != tokens {
		t.Fatalf("ContextInfo 条数/token 不符：msgs=%d tokens=%d wantTokens=%d", msgs, histTokens, tokens)
	}
	if window <= 0 || limit <= 0 || limit > window {
		t.Fatalf("ContextInfo 窗口/预算异常：window=%d limit=%d", window, limit)
	}
}
