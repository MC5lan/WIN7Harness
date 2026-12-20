package llm

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// 插话消息经过 wireMessages 后，必须对 Chat 与 Responses / Anthropic / Gemini 三种
// 协议都生效：带上插话指令与截断草稿，且本地标记（interrupted / is_steer）不外泄。
func TestProtocolBodiesCarrySteerInstruction(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "系统提示"},
		{Role: "user", Content: "原问题"},
		{Role: "assistant", Content: "写到一半的截断草稿", Interrupted: true},
		{Role: "user", Content: "改成三点总结", Steer: true},
	}
	wire := wireMessages(msgs)
	if len(wire) != 4 {
		t.Fatalf("wireMessages 条数不对：%d", len(wire))
	}

	check := func(name, body string) {
		t.Helper()
		if !strings.Contains(body, "改成三点总结") {
			t.Errorf("%s 请求体缺少插话原文", name)
		}
		if !strings.Contains(body, "写到一半的截断草稿") {
			t.Errorf("%s 请求体缺少截断草稿", name)
		}
		// SteerInstruction 的独有前缀（JSON 编码不会转义中文）。
		if !strings.Contains(body, "用户在你上一条回复生成途中追加了消息") {
			t.Errorf("%s 请求体缺少插话指令：%s", name, body)
		}
		if strings.Contains(body, "is_steer") || strings.Contains(body, "interrupted") {
			t.Errorf("%s 请求体泄漏了本地标记：%s", name, body)
		}
	}

	// Chat Completions：与 chatOnce 使用相同的 chatRequest 结构。
	chatBody, err := json.Marshal(chatRequest{Model: "m", Messages: wire, Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	check("chat", string(chatBody))

	// 三种非 Chat 协议共用 chatOnceProtocol → wireMessages → buildProtocolBody 路径。
	for _, proto := range []string{"responses", "anthropic", "gemini"} {
		c := New("https://api.example.com/v1", "k", "m", time.Second)
		c.Protocol = proto
		body, err := c.buildProtocolBody(wire, nil, 0.3, 512, true)
		if err != nil {
			t.Fatalf("%s buildProtocolBody: %v", proto, err)
		}
		check(proto, string(body))
	}
}
