//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/llm"
)

func TestSessionStoreRoundTrip(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "web-20261201-120000.000",
		Title: "测试会话",
		Messages: []llm.Message{
			{Role: "user", Content: "你好"},
			{Role: "assistant", Content: "OK"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	list := store.list()
	if len(list) != 1 || list[0].ID != rec.ID || list[0].Title != rec.Title {
		t.Fatalf("session list = %+v", list)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Content != "你好" {
		t.Fatalf("loaded messages = %+v", got.Messages)
	}
	if got.Updated.IsZero() {
		t.Fatal("Updated not set")
	}
}

func TestSessionStoreMultimodalRoundTrip(t *testing.T) {
	// 带图消息会写成 content 数组。修复前 json.Unmarshal 到 string 失败，
	// list() 会跳过整条会话，用户看到的就是“会话丢了”。
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "web-20261205-173201.014",
		Title: "带图会话",
		Messages: []llm.Message{
			{Role: "user", Content: "这张图是什么", Parts: []llm.Part{llm.ImagePart("data:image/png;base64,AAA")}},
			{Role: "assistant", Content: "是一张图"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	list := store.list()
	if len(list) != 1 || list[0].ID != rec.ID {
		t.Fatalf("带图会话未被列出：%+v", list)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatalf("带图会话读取失败：%v", err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Content != "这张图是什么" || !got.Messages[0].HasImages() {
		t.Fatalf("带图消息未完整还原：%+v", got.Messages)
	}
}

func TestSessionViewAndSafety(t *testing.T) {
	if got := safeSessionID("../a b"); got != "ab" {
		t.Fatalf("safeSessionID = %q", got)
	}
	if got := sessionTitle("  多个   空格  "); got != "多个 空格" {
		t.Fatalf("sessionTitle = %q", got)
	}
	hist := historyView([]llm.Message{
		{Role: "user", Content: "u"},
		{Role: "tool", Content: "tool-result"},
		{Role: "assistant", Content: "a"},
		{Role: "assistant"},
	})
	if len(hist) != 2 || hist[0]["role"] != "你" || hist[1]["text"] != "a" {
		t.Fatalf("historyView = %+v", hist)
	}
}

func TestHistoryViewRestoresToolCallsAndReasoning(t *testing.T) {
	hist := historyView([]llm.Message{
		{
			Role:      "assistant",
			Reasoning: "先检查",
			ToolCalls: []llm.ToolCall{{
				ID:       "call-1",
				Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call-1", Content: "contents"},
	})
	if len(hist) != 1 || hist[0]["reasoning"] != "先检查" {
		t.Fatalf("historyView = %+v", hist)
	}
	tools, ok := hist[0]["tools"].([]map[string]interface{})
	if !ok || len(tools) != 1 || tools[0]["name"] != "read_file" || tools[0]["detail"] != "contents" {
		t.Fatalf("tools = %+v", hist[0]["tools"])
	}
}
