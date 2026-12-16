package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMessageJSONPlainTextUnchanged(t *testing.T) {
	m := Message{Role: "user", Content: "你好"}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"content":"你好"`) {
		t.Fatalf("纯文本消息 content 仍是字符串，实际：%s", s)
	}
	if strings.Contains(s, `"parts"`) {
		t.Fatalf("不应出现 parts 字段：%s", s)
	}
}

func TestMessageJSONWithImage(t *testing.T) {
	m := Message{
		Role:    "user",
		Content: "这张图是什么",
		Parts:   []Part{ImagePart("data:image/png;base64,AAA")},
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Role    string `json:"role"`
		Content []Part `json:"content"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("content 应为数组，实际：%s", string(b))
	}
	if len(got.Content) != 2 {
		t.Fatalf("期望 2 段（文本+图片），实际 %d 段：%s", len(got.Content), string(b))
	}
	if got.Content[0].Type != "text" || got.Content[0].Text != "这张图是什么" {
		t.Fatalf("第一段应为文本：%+v", got.Content[0])
	}
	if got.Content[1].Type != "image_url" || got.Content[1].ImageURL == nil {
		t.Fatalf("第二段应为图片：%+v", got.Content[1])
	}
	if got.Content[1].ImageURL.URL != "data:image/png;base64,AAA" {
		t.Fatalf("图片 URL 不符：%s", got.Content[1].ImageURL.URL)
	}
}

func TestMessageUnmarshalContentArray(t *testing.T) {
	// 会话磁盘往返：Marshal 写出 content 数组，Unmarshal 必须能读回，
	// 否则整条带图会话会被判定为损坏并从侧栏消失。
	src := Message{
		Role:    "user",
		Content: "这张图是什么",
		Parts:   []Part{ImagePart("data:image/png;base64,AAA")},
	}
	b, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	var got Message
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("反序列化 content 数组失败：%v（%s）", err, string(b))
	}
	if got.Role != "user" || got.Content != "这张图是什么" {
		t.Fatalf("文本段未还原：%+v", got)
	}
	if len(got.Parts) != 1 || got.Parts[0].ImageURL == nil || got.Parts[0].ImageURL.URL != "data:image/png;base64,AAA" {
		t.Fatalf("图片段未还原：%+v", got.Parts)
	}
}

func TestMessageUnmarshalPlainAndNull(t *testing.T) {
	var got Message
	if err := json.Unmarshal([]byte(`{"role":"assistant","content":"普通文本"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Content != "普通文本" || got.Parts != nil {
		t.Fatalf("普通字符串解析异常：%+v", got)
	}
	var toolOnly Message
	if err := json.Unmarshal([]byte(`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"read_file","arguments":"{}"}}]}`), &toolOnly); err != nil {
		t.Fatalf("content=null 应允许：%v", err)
	}
	if toolOnly.Content != "" || len(toolOnly.ToolCalls) != 1 {
		t.Fatalf("工具消息解析异常：%+v", toolOnly)
	}
}

func TestMessageUnmarshalPromptCache(t *testing.T) {
	raw := `{"role":"system","content":[{"type":"text","text":"稳定前缀","cache_control":{"type":"ephemeral"}}]}`
	var got Message
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Content != "稳定前缀" || !got.Cache {
		t.Fatalf("缓存标记未还原：%+v", got)
	}
}

func TestMessageJSONImageOnly(t *testing.T) {
	// 只有图片、没有文本时不能生成空的 text 段
	m := Message{Role: "user", Parts: []Part{ImagePart("data:image/png;base64,BBB")}}
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), `"type":"text"`) {
		t.Fatalf("不应有空文本段：%s", string(b))
	}
	if !m.HasImages() {
		t.Fatal("HasImages 应为 true")
	}
}

func TestMessageToolFieldsPreserved(t *testing.T) {
	m := Message{
		Role: "assistant",
		ToolCalls: []ToolCall{{
			ID:       "call_1",
			Type:     "function",
			Function: FunctionCall{Name: "read_file", Arguments: `{"path":"a"}`},
		}},
	}
	b, _ := json.Marshal(m)
	s := string(b)
	if !strings.Contains(s, `"tool_calls"`) || !strings.Contains(s, `"read_file"`) {
		t.Fatalf("工具调用字段丢失：%s", s)
	}
	if !strings.Contains(s, `"role":"assistant"`) {
		t.Fatalf("role 丢失：%s", s)
	}
}

// 持久化（会话文件/journal）必须保住思考内容；发给模型前才由 wireMessages 剥掉。
func TestMessageJSONRoundTripsReasoning(t *testing.T) {
	m := Message{Role: "assistant", Content: "结论", Reasoning: "很长的思考过程"}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "reasoning_content") || !strings.Contains(string(b), "思考过程") {
		t.Fatalf("持久化序列化丢了 reasoning：%s", string(b))
	}
	var back Message
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Reasoning != m.Reasoning || back.Content != m.Content {
		t.Fatalf("往返失败：%+v", back)
	}
}

func TestWireMessagesStripsReasoning(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "答", Reasoning: "上一轮思考"},
	}
	out := wireMessages(in)
	if out[1].Reasoning != "" {
		t.Fatalf("wireMessages 没剥掉 reasoning：%q", out[1].Reasoning)
	}
	if out[1].Content != "答" || out[0].Content != "hi" {
		t.Fatalf("wireMessages 改坏了正常字段：%+v", out)
	}
	// 不能修改调用方的消息（切片元素是值拷贝，但这里显式断言一下）。
	if in[1].Reasoning != "上一轮思考" {
		t.Fatalf("wireMessages 修改了输入：%+v", in)
	}
}

func TestMessageJSONPromptCache(t *testing.T) {
	m := Message{Role: "system", Content: "稳定前缀", Cache: true}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Content []Part `json:"content"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("cache 消息 content 应为数组：%s", string(b))
	}
	if len(got.Content) != 1 || got.Content[0].CacheControl == nil || got.Content[0].CacheControl.Type != "ephemeral" {
		t.Fatalf("cache_control 未写入：%s", string(b))
	}
	// 未打标的消息必须保持字符串，不能影响普通端点。
	plain, _ := json.Marshal(Message{Role: "system", Content: "普通"})
	if !strings.Contains(string(plain), `"content":"普通"`) {
		t.Fatalf("普通消息被改成数组：%s", string(plain))
	}
}

func TestShouldCacheSystem(t *testing.T) {
	c := &Client{BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-3.5-sonnet", PromptCache: "auto"}
	if !c.shouldCacheSystem() {
		t.Fatal("OpenRouter + Claude 应自动启用")
	}
	c.Model = "deepseek-chat"
	if c.shouldCacheSystem() {
		t.Fatal("未知模型不应自动启用")
	}
	c.PromptCache = "anthropic"
	if !c.shouldCacheSystem() {
		t.Fatal("显式 anthropic 应启用")
	}
	c.PromptCache = "off"
	if c.shouldCacheSystem() {
		t.Fatal("off 应关闭")
	}
}

func TestImageDataURL(t *testing.T) {
	u := ImageDataURL("", []byte{1, 2, 3})
	if !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Fatalf("data URL 前缀不符：%s", u)
	}
}

func TestMessageText(t *testing.T) {
	m := Message{Content: "原文"}
	if m.MessageText() != "原文" {
		t.Fatal("MessageText 应返回 Content")
	}
	m2 := Message{Parts: []Part{TextPart("来自 Parts")}}
	if m2.MessageText() != "来自 Parts" {
		t.Fatal("MessageText 应回落到 Parts 文本")
	}
}
