//go:build windows

package webchat

import (
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/agent"
	"win7harness/internal/llm"
)

func TestSlashResumeWiresTurnLog(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "sessions")
	e := agent.New(nil, "test-model", dir)
	e.TurnLogDir = logDir
	e.SetSessionID("resume-ui")
	e.Messages = []llm.Message{{Role: "user", Content: "fix bug"}}

	l := agent.NewTurnLog(logDir, "resume-ui")
	if err := l.Start(llm.Message{Role: "user", Content: "fix bug"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Assistant(llm.Message{
		Role: "assistant",
		ToolCalls: []llm.ToolCall{{
			ID: "call-1", Type: "function",
			Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.go"}`},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := l.ToolCall("call-1", "read_file", `{"path":"a.go"}`); err != nil {
		t.Fatal(err)
	}

	b := &Backend{eng: e}
	res := b.slash("/resume")
	if !res.Handled || strings.TrimSpace(res.Send) == "" {
		t.Fatalf("resume 未返回续跑提示：%+v", res)
	}
	if !strings.Contains(res.Send, "继续上次中断的任务") {
		t.Fatalf("resume 提示内容异常：%s", res.Send)
	}
}

func TestSlashToleratesDuplicateLeadingSlash(t *testing.T) {
	b := &Backend{workDir: t.TempDir()}
	res := b.slash("//help")
	if !res.Handled || !strings.Contains(res.Text, "可用命令") {
		t.Fatalf("//help 应按 /help 处理：%+v", res)
	}
}

func TestSlashListNameHasSingleSlash(t *testing.T) {
	b := &Backend{workDir: t.TempDir()}
	for _, it := range b.slashList() {
		name, _ := it["name"].(string)
		if !strings.HasPrefix(name, "/") || strings.HasPrefix(name, "//") {
			t.Fatalf("命令名前导斜杠不规范：%q", name)
		}
	}
}
