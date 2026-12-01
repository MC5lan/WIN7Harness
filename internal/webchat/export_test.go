//go:build windows

package webchat

import (
	"strings"
	"testing"

	"win7harness/internal/llm"
)

func TestSessionMarkdownIncludesToolsAndReasoning(t *testing.T) {
	md := sessionMarkdown(&sessionRecord{
		ID:    "s1",
		Title: "导出测试",
		Messages: []llm.Message{
			{Role: "user", Content: "读取文件"},
			{
				Role:      "assistant",
				Reasoning: "先找文件",
				Content:   "已经读取",
				ToolCalls: []llm.ToolCall{{
					ID:       "c1",
					Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`},
				}},
			},
			{Role: "tool", ToolCallID: "c1", Content: "hello"},
		},
	})
	for _, want := range []string{"导出测试", "先找文件", "read_file", "hello", "已经读取"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestSessionExportName(t *testing.T) {
	if got := sessionExportName(`a/b:c*?`); strings.ContainsAny(got, `/\:*?`) {
		t.Fatalf("unsafe export name: %q", got)
	}
}
