package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/core"
)

func TestAnthropicRequestAndStream(t *testing.T) {
	var gotPath, gotKey, gotVersion, gotAuth string
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotAuth = r.Header.Get("Authorization")
		gotBody = mustDecodeJSONBody(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{
			`{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":5,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"思索"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"好的"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_9","name":"read_file","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"c.txt\"}"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":30}}`,
			`{"type":"message_stop"}`,
		}
		for _, ev := range events {
			fmt.Fprintf(w, "data: %s\n\n", ev)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "ak", "claude-sonnet-4", 5*time.Second)
	c.Protocol = core.ProtocolAnthropic
	c.PromptCache = "anthropic"
	c.ReasoningEffort = "medium"
	c.MaxRetries = -1

	msgs := []Message{
		{Role: "system", Content: "stable system"},
		{Role: "system", Content: "dynamic rules"},
		{Role: "user", Content: "hello", Parts: []Part{ImagePart("data:image/png;base64,AAAA")}},
		{Role: "assistant", Content: "调用工具", ToolCalls: []ToolCall{
			{ID: "toolu_1", Type: "function", Function: FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}},
			{ID: "toolu_2", Type: "function", Function: FunctionCall{Name: "list_dir", Arguments: ""}},
		}},
		{Role: "tool", ToolCallID: "toolu_1", Content: "内容A"},
		{Role: "tool", ToolCallID: "toolu_2", Content: "内容B"},
		{Role: "user", Content: "继续"},
	}
	tools := []ToolDef{{
		Type: "function",
		Function: ToolFuncDef{
			Name:        "read_file",
			Description: "Read file",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
		},
	}}

	var content, reasoning strings.Builder
	var calls []ToolCall
	var gotUsage Usage
	finish := ""
	u, err := c.Chat(context.Background(), msgs, tools, 0.7, 8192, Handlers{
		OnReasoning:   func(s string) { reasoning.WriteString(s) },
		OnContent:     func(s string) { content.WriteString(s) },
		OnToolCallExt: func(tc ToolCall) { calls = append(calls, tc) },
		OnUsage:       func(u Usage) { gotUsage = u },
		OnFinish:      func(s string) { finish = s },
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotPath != "/v1/messages" || gotKey != "ak" || gotVersion != "2023-06-01" || gotAuth != "" {
		t.Fatalf("path=%q key=%q version=%q auth=%q", gotPath, gotKey, gotVersion, gotAuth)
	}
	if gotBody["model"] != "claude-sonnet-4" || gotBody["max_tokens"] != float64(8192) || gotBody["stream"] != true {
		t.Fatalf("basic body wrong: %+v", gotBody)
	}
	if _, hasTemp := gotBody["temperature"]; hasTemp {
		t.Fatalf("thinking request should omit temperature: %+v", gotBody)
	}
	thinking, _ := gotBody["thinking"].(map[string]interface{})
	if thinking["type"] != "enabled" || thinking["budget_tokens"] != float64(4096) {
		t.Fatalf("thinking = %+v", gotBody["thinking"])
	}
	sys, _ := gotBody["system"].([]interface{})
	if len(sys) != 2 {
		t.Fatalf("system blocks = %+v", gotBody["system"])
	}
	sb0, _ := sys[0].(map[string]interface{})
	sb1, _ := sys[1].(map[string]interface{})
	cc, _ := sb0["cache_control"].(map[string]interface{})
	if sb0["text"] != "stable system" || cc["type"] != "ephemeral" {
		t.Fatalf("system block 0 = %+v", sb0)
	}
	if sb1["text"] != "dynamic rules" {
		t.Fatalf("system block 1 = %+v", sb1)
	}
	if _, has := sb1["cache_control"]; has {
		t.Fatalf("second system block should not carry cache_control: %+v", sb1)
	}
	toolList, _ := gotBody["tools"].([]interface{})
	if len(toolList) != 1 {
		t.Fatalf("tools = %+v", gotBody["tools"])
	}
	t0, _ := toolList[0].(map[string]interface{})
	if t0["name"] != "read_file" || t0["description"] != "Read file" {
		t.Fatalf("tool0 = %+v", t0)
	}
	schema, _ := t0["input_schema"].(map[string]interface{})
	if schema["type"] != "object" {
		t.Fatalf("input_schema = %+v", schema)
	}
	tc0, _ := gotBody["tool_choice"].(map[string]interface{})
	if tc0["type"] != "auto" {
		t.Fatalf("tool_choice = %+v", gotBody["tool_choice"])
	}

	reqMsgs, _ := gotBody["messages"].([]interface{})
	if len(reqMsgs) != 3 {
		t.Fatalf("messages len = %d: %+v", len(reqMsgs), reqMsgs)
	}
	m0, _ := reqMsgs[0].(map[string]interface{})
	if m0["role"] != "user" {
		t.Fatalf("m0 = %+v", m0)
	}
	b0, _ := m0["content"].([]interface{})
	if len(b0) != 2 {
		t.Fatalf("user blocks = %+v", m0["content"])
	}
	ub0, _ := b0[0].(map[string]interface{})
	ub1, _ := b0[1].(map[string]interface{})
	imgSrc, _ := ub1["source"].(map[string]interface{})
	if ub0["type"] != "text" || ub0["text"] != "hello" || ub1["type"] != "image" || imgSrc["type"] != "base64" || imgSrc["media_type"] != "image/png" || imgSrc["data"] != "AAAA" {
		t.Fatalf("user blocks wrong: %+v", b0)
	}
	m1, _ := reqMsgs[1].(map[string]interface{})
	if m1["role"] != "assistant" {
		t.Fatalf("m1 = %+v", m1)
	}
	ab, _ := m1["content"].([]interface{})
	if len(ab) != 3 {
		t.Fatalf("assistant blocks = %+v", m1["content"])
	}
	aText, _ := ab[0].(map[string]interface{})
	aTool1, _ := ab[1].(map[string]interface{})
	aTool2, _ := ab[2].(map[string]interface{})
	ti1, _ := aTool1["input"].(map[string]interface{})
	ti2, _ := aTool2["input"].(map[string]interface{})
	if aText["type"] != "text" || aText["text"] != "调用工具" {
		t.Fatalf("assistant text block = %+v", aText)
	}
	if aTool1["type"] != "tool_use" || aTool1["id"] != "toolu_1" || aTool1["name"] != "read_file" || ti1["path"] != "a.txt" {
		t.Fatalf("tool_use 1 = %+v", aTool1)
	}
	if aTool2["type"] != "tool_use" || aTool2["id"] != "toolu_2" || aTool2["name"] != "list_dir" || len(ti2) != 0 {
		t.Fatalf("tool_use 2 = %+v", aTool2)
	}
	m2, _ := reqMsgs[2].(map[string]interface{})
	if m2["role"] != "user" {
		t.Fatalf("m2 = %+v", m2)
	}
	tb, _ := m2["content"].([]interface{})
	if len(tb) != 3 {
		t.Fatalf("merged tool result blocks = %+v", m2["content"])
	}
	r0, _ := tb[0].(map[string]interface{})
	r1, _ := tb[1].(map[string]interface{})
	r2, _ := tb[2].(map[string]interface{})
	if r0["type"] != "tool_result" || r0["tool_use_id"] != "toolu_1" || r0["content"] != "内容A" {
		t.Fatalf("tool_result 0 = %+v", r0)
	}
	if r1["type"] != "tool_result" || r1["tool_use_id"] != "toolu_2" || r1["content"] != "内容B" {
		t.Fatalf("tool_result 1 = %+v", r1)
	}
	if r2["type"] != "text" || r2["text"] != "继续" {
		t.Fatalf("merged user text = %+v", r2)
	}

	if content.String() != "好的" || reasoning.String() != "思索" {
		t.Fatalf("content=%q reasoning=%q", content.String(), reasoning.String())
	}
	if len(calls) != 1 || calls[0].ID != "toolu_9" || calls[0].Function.Name != "read_file" || calls[0].Function.Arguments != `{"path":"c.txt"}` {
		t.Fatalf("calls = %+v", calls)
	}
	wantUsage := Usage{PromptTokens: 35, CompletionTokens: 30, TotalTokens: 65, CachedTokens: 20, CacheWriteTokens: 5}
	if gotUsage != wantUsage || u != wantUsage {
		t.Fatalf("usage = %+v / %+v, want %+v", gotUsage, u, wantUsage)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish = %q", finish)
	}
}

func TestAnthropicNonStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = mustDecodeJSONBody(t, r)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"type":"message","content":[{"type":"thinking","thinking":"想"},{"type":"text","text":"答复"},{"type":"tool_use","id":"toolu_2","name":"list_dir","input":{"path":"."}}],"stop_reason":"tool_use","usage":{"input_tokens":12,"output_tokens":7,"cache_read_input_tokens":3}}`)
	}))
	defer srv.Close()

	c := New(srv.URL, "ak", "claude-sonnet-4", 5*time.Second)
	c.Protocol = core.ProtocolAnthropic
	c.MaxRetries = -1
	var content, reasoning strings.Builder
	var calls []ToolCall
	finish := ""
	u, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 512, Handlers{
		OnReasoning:   func(s string) { reasoning.WriteString(s) },
		OnContent:     func(s string) { content.WriteString(s) },
		OnToolCallExt: func(tc ToolCall) { calls = append(calls, tc) },
		OnFinish:      func(s string) { finish = s },
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "答复" || reasoning.String() != "想" {
		t.Fatalf("content=%q reasoning=%q", content.String(), reasoning.String())
	}
	if len(calls) != 1 || calls[0].ID != "toolu_2" || calls[0].Function.Name != "list_dir" || calls[0].Function.Arguments != `{"path":"."}` {
		t.Fatalf("calls = %+v", calls)
	}
	want := Usage{PromptTokens: 15, CompletionTokens: 7, TotalTokens: 22, CachedTokens: 3}
	if u != want {
		t.Fatalf("usage = %+v, want %+v", u, want)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish = %q", finish)
	}
}

func TestAnthropicFinishReasons(t *testing.T) {
	cases := []struct {
		stop  string
		tools bool
		want  string
	}{
		{"end_turn", false, "stop"},
		{"stop_sequence", false, "stop"},
		{"max_tokens", false, "length"},
		{"max_tokens", true, "length"},
		{"tool_use", true, "tool_calls"},
		{"refusal", false, "content_filter"},
		{"", true, "tool_calls"},
		{"", false, "stop"},
	}
	for _, tc := range cases {
		if got := anthropicFinishReason(tc.stop, tc.tools); got != tc.want {
			t.Errorf("anthropicFinishReason(%q,%v) = %q, want %q", tc.stop, tc.tools, got, tc.want)
		}
	}
}

func TestAnthropicErrorEventNoResume(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"过载\"}}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "ak", "claude-sonnet-4", 5*time.Second)
	c.Protocol = core.ProtocolAnthropic
	c.MaxRetries = -1
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 512, Handlers{})
	if err == nil || !strings.Contains(err.Error(), "过载") {
		t.Fatalf("err = %v", err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

func TestAnthropicThinkingDegradeRetry(t *testing.T) {
	var calls int32
	var firstBody, retryBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		body := mustDecodeJSONBody(t, r)
		if n == 1 {
			firstBody = body
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking budget_tokens is not supported"}}`)
			return
		}
		retryBody = body
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"type":"message","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1}}`)
	}))
	defer srv.Close()

	c := New(srv.URL, "ak", "claude-sonnet-4", 5*time.Second)
	c.Protocol = core.ProtocolAnthropic
	c.ReasoningEffort = "high"
	c.MaxRetries = -1
	var content strings.Builder
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.7, 8192, Handlers{
		OnContent: func(s string) { content.WriteString(s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "ok" {
		t.Fatalf("content = %q", content.String())
	}
	if _, had := firstBody["thinking"]; !had {
		t.Fatalf("first request should include thinking: %+v", firstBody)
	}
	if _, still := retryBody["thinking"]; still {
		t.Fatalf("degraded retry should omit thinking: %+v", retryBody)
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Fatalf("requests = %d, want 2", n)
	}
}
