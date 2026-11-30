package agent

import (
	"strings"
	"testing"

	"win7harness/internal/llm"
)

func TestCompactionFactsExtractsStructuredState(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "修好构建并保持测试通过"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "1", Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"internal/a.go","content":"x"}`}},
			{ID: "2", Function: llm.FunctionCall{Name: "apply_patch", Arguments: `{"patch":"*** Begin Patch\n*** Update File: internal/b.go\n@@\n-x\n+y\n*** End Patch"}`}},
			{ID: "3", Function: llm.FunctionCall{Name: "run_command", Arguments: `{"command":"go test ./internal/agent"}`}},
			{ID: "4", Function: llm.FunctionCall{Name: "todo_write", Arguments: `{"items":[{"text":"改 a.go","status":"done"},{"text":"跑测试","status":"doing"}]}`}},
		}},
		{Role: "tool", Name: "run_command", Content: "错误：build failed\n更多细节"},
	}
	f := collectCompactionFacts(msgs)
	text := f.Render()
	for _, want := range []string{
		"internal/a.go", "internal/b.go", "go test ./internal/agent",
		"build failed", "[done] 改 a.go", "[doing] 跑测试", "用户目标与约束",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("确定性事实缺少 %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "更多细节") {
		t.Fatal("失败事实应只保留首行，避免摘要膨胀")
	}
}

func TestCompactionFactsDeduplicatesAndLimits(t *testing.T) {
	var calls []llm.ToolCall
	for i := 0; i < 30; i++ {
		calls = append(calls, llm.ToolCall{Function: llm.FunctionCall{
			Name: "write_file", Arguments: `{"path":"same.go"}`,
		}})
	}
	f := collectCompactionFacts([]llm.Message{{Role: "assistant", ToolCalls: calls}})
	if len(f.Files) != 1 || f.Files[0] != "same.go" {
		t.Fatalf("重复文件应去重: %+v", f.Files)
	}
}

func TestCompactionFactsEmpty(t *testing.T) {
	if got := compactionFactsBlock([]llm.Message{{Role: "assistant", Content: "hello"}}); got != "" {
		t.Fatalf("无事实时不应生成小节: %q", got)
	}
}
