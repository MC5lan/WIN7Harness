package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMessagePersistenceRoundTripSteerFlags(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "写一篇总结"},
		{Role: "assistant", Content: "这是写到一半", Interrupted: true},
		{Role: "user", Content: "改成三条要点", Steer: true},
	}
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var back Message
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.Role != m.Role || back.Content != m.Content || back.Interrupted != m.Interrupted || back.Steer != m.Steer {
			t.Fatalf("往返丢失字段：want %+v got %+v (json=%s)", m, back, string(b))
		}
	}
	// 普通消息不应带上这两个可选字段，避免旧会话文件被额外改写。
	b, _ := json.Marshal(Message{Role: "assistant", Content: "普通回答"})
	if strings.Contains(string(b), "interrupted") || strings.Contains(string(b), "is_steer") {
		t.Fatalf("普通消息不该输出插话标记：%s", string(b))
	}
}

func TestWireMessagesStripsFlagsAndInjectsSteerInstruction(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "assistant", Content: "写到一半的草稿", Interrupted: true},
		{Role: "user", Content: "改成三条要点", Steer: true},
	}
	out := wireMessages(in)
	if len(out) != 3 {
		t.Fatalf("消息数不对：%d", len(out))
	}
	if out[1].Interrupted || out[1].Steer || out[2].Interrupted || out[2].Steer {
		t.Fatalf("wireMessages 没清除本地标记：%+v", out)
	}
	if out[1].Content != "写到一半的草稿" {
		t.Fatalf("截断草稿正文被改动：%q", out[1].Content)
	}
	if !strings.Contains(out[2].Content, SteerInstruction) || !strings.HasSuffix(out[2].Content, "改成三条要点") {
		t.Fatalf("插话消息缺少指令或原文：%q", out[2].Content)
	}
	// 不能修改调用方输入。
	if !in[1].Interrupted || !in[2].Steer || in[2].Content != "改成三条要点" {
		t.Fatalf("wireMessages 修改了输入：%+v", in)
	}
	// 序列化发给模型时不能带本地标记。
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "is_steer") || strings.Contains(string(b), "interrupted") {
		t.Fatalf("发给模型的 JSON 泄漏了本地标记：%s", string(b))
	}
}

func TestWireMessagesMergesConsecutiveUserSteer(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "user", Content: "改成三条要点", Steer: true},
	}
	out := wireMessages(in)
	if len(out) != 1 {
		t.Fatalf("相邻 user 插话应合并为一条，got %d: %+v", len(out), out)
	}
	if out[0].Role != "user" || !strings.Contains(out[0].Content, "原问题") ||
		!strings.Contains(out[0].Content, SteerInstruction) || !strings.Contains(out[0].Content, "改成三条要点") {
		t.Fatalf("合并结果不对：%+v", out[0])
	}
	if out[0].Steer {
		t.Fatalf("合并后仍带本地标记：%+v", out[0])
	}
}
