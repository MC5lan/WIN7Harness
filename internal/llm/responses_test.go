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

func TestResponsesRequestAndStream(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotBody = mustDecodeJSONBody(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{
			`{"type":"response.created","response":{"id":"r1","status":"in_progress"}}`,
			`{"type":"response.reasoning_summary_text.delta","delta":"想"}`,
			`{"type":"response.output_text.delta","delta":"你好"}`,
			`{"type":"response.output_item.added","output_index":1,"item":{"id":"item_1","type":"function_call","call_id":"call_9","name":"read_file","arguments":""}}`,
			`{"type":"response.function_call_arguments.delta","output_index":1,"item_id":"item_1","delta":"{\"path\":"}`,
			`{"type":"response.function_call_arguments.delta","output_index":1,"item_id":"item_1","delta":"\"b.txt\"}"}`,
			`{"type":"response.function_call_arguments.done","output_index":1,"item_id":"item_1","arguments":"{\"path\":\"b.txt\"}"}`,
			`{"type":"response.output_item.done","output_index":1,"item":{"id":"item_1","type":"function_call","call_id":"call_9","name":"read_file","arguments":"{\"path\":\"b.txt\"}"}}`,
			`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"message","id":"m1","content":[{"type":"output_text","text":"你好"}]},{"type":"function_call","id":"item_1","call_id":"call_9","name":"read_file","arguments":"{\"path\":\"b.txt\"}"}],"usage":{"input_tokens":100,"output_tokens":20,"total_tokens":120,"input_tokens_details":{"cached_tokens":40}}}}`,
		}
		for _, ev := range events {
			fmt.Fprintf(w, "data: %s\n\n", ev)
		}
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "sk-test", "gpt-5", 5*time.Second)
	c.Protocol = core.ProtocolResponses
	c.ReasoningEffort = "high"
	c.MaxRetries = -1

	msgs := []Message{
		{Role: "system", Content: "sys1"},
		{Role: "system", Content: "sys2"},
		{Role: "user", Content: "hello", Parts: []Part{ImagePart("data:image/png;base64,AAAA")}},
		{Role: "assistant", Content: "calling", ToolCalls: []ToolCall{{
			ID: "call_1", Type: "function",
			Function: FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`},
		}}},
		{Role: "tool", ToolCallID: "call_1", Content: "file body"},
		{Role: "user", Content: "again"},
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
	u, err := c.Chat(context.Background(), msgs, tools, 0.4, 1024, Handlers{
		OnReasoning:   func(s string) { reasoning.WriteString(s) },
		OnContent:     func(s string) { content.WriteString(s) },
		OnToolCallExt: func(tc ToolCall) { calls = append(calls, tc) },
		OnUsage:       func(u Usage) { gotUsage = u },
		OnFinish:      func(s string) { finish = s },
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotPath != "/v1/responses" || gotAuth != "Bearer sk-test" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if gotBody["model"] != "gpt-5" || gotBody["instructions"] != "sys1\n\nsys2" {
		t.Fatalf("model/instructions wrong: %+v", gotBody)
	}
	if gotBody["stream"] != true || gotBody["store"] != false {
		t.Fatalf("stream/store wrong: stream=%v store=%v", gotBody["stream"], gotBody["store"])
	}
	if gotBody["max_output_tokens"] != float64(1024) || gotBody["temperature"] != 0.4 {
		t.Fatalf("generation params wrong: %v / %v", gotBody["max_output_tokens"], gotBody["temperature"])
	}
	reasoningReq, _ := gotBody["reasoning"].(map[string]interface{})
	if reasoningReq["effort"] != "high" || reasoningReq["summary"] != "auto" {
		t.Fatalf("reasoning param wrong: %+v", gotBody["reasoning"])
	}
	if gotBody["tool_choice"] != "auto" {
		t.Fatalf("tool_choice = %v", gotBody["tool_choice"])
	}
	toolList, _ := gotBody["tools"].([]interface{})
	if len(toolList) != 1 {
		t.Fatalf("tools = %+v", gotBody["tools"])
	}
	tool0, _ := toolList[0].(map[string]interface{})
	if tool0["type"] != "function" || tool0["name"] != "read_file" || tool0["description"] != "Read file" {
		t.Fatalf("tool0 = %+v", tool0)
	}
	if _, nested := tool0["function"]; nested {
		t.Fatalf("Responses tool must not nest function: %+v", tool0)
	}
	input, _ := gotBody["input"].([]interface{})
	if len(input) != 5 {
		t.Fatalf("input len = %d: %+v", len(input), input)
	}
	u0, _ := input[0].(map[string]interface{})
	if u0["role"] != "user" {
		t.Fatalf("input[0] = %+v", u0)
	}
	contentParts, _ := u0["content"].([]interface{})
	if len(contentParts) != 2 {
		t.Fatalf("user content parts = %+v", u0["content"])
	}
	p0, _ := contentParts[0].(map[string]interface{})
	p1, _ := contentParts[1].(map[string]interface{})
	if p0["type"] != "input_text" || p0["text"] != "hello" || p1["type"] != "input_image" || p1["image_url"] != "data:image/png;base64,AAAA" {
		t.Fatalf("multimodal input wrong: %+v", contentParts)
	}
	a1, _ := input[1].(map[string]interface{})
	fc2, _ := input[2].(map[string]interface{})
	out3, _ := input[3].(map[string]interface{})
	u4, _ := input[4].(map[string]interface{})
	if a1["role"] != "assistant" || a1["content"] != "calling" {
		t.Fatalf("assistant input = %+v", a1)
	}
	if fc2["type"] != "function_call" || fc2["call_id"] != "call_1" || fc2["name"] != "read_file" || fc2["arguments"] != `{"path":"a.txt"}` {
		t.Fatalf("function_call input = %+v", fc2)
	}
	if out3["type"] != "function_call_output" || out3["call_id"] != "call_1" || out3["output"] != "file body" {
		t.Fatalf("function_call_output input = %+v", out3)
	}
	if u4["role"] != "user" || u4["content"] != "again" {
		t.Fatalf("input[4] = %+v", u4)
	}

	if content.String() != "你好" {
		t.Fatalf("content = %q", content.String())
	}
	if reasoning.String() != "想" {
		t.Fatalf("reasoning = %q", reasoning.String())
	}
	if len(calls) != 1 {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[0].ID != "call_9" || calls[0].Function.Name != "read_file" || calls[0].Function.Arguments != `{"path":"b.txt"}` {
		t.Fatalf("call = %+v", calls[0])
	}
	wantUsage := Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120, CachedTokens: 40}
	if gotUsage != wantUsage || u != wantUsage {
		t.Fatalf("usage = %+v / %+v, want %+v", gotUsage, u, wantUsage)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish = %q", finish)
	}
}

func TestResponsesNonStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = mustDecodeJSONBody(t, r)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"r","status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"想一下"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"答"}]},{"type":"function_call","call_id":"c1","name":"list_dir","arguments":"{\"dir\":\".\"}"}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15,"input_tokens_details":{"cached_tokens":3}}}`)
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "gpt-5", 5*time.Second)
	c.Protocol = core.ProtocolResponses
	c.MaxRetries = -1
	var content, reasoning strings.Builder
	var calls []ToolCall
	finish := ""
	u, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 128, Handlers{
		OnReasoning:   func(s string) { reasoning.WriteString(s) },
		OnContent:     func(s string) { content.WriteString(s) },
		OnToolCallExt: func(tc ToolCall) { calls = append(calls, tc) },
		OnFinish:      func(s string) { finish = s },
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "答" || reasoning.String() != "想一下" {
		t.Fatalf("content=%q reasoning=%q", content.String(), reasoning.String())
	}
	if len(calls) != 1 || calls[0].ID != "c1" || calls[0].Function.Name != "list_dir" || calls[0].Function.Arguments != `{"dir":"."}` {
		t.Fatalf("calls = %+v", calls)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish = %q", finish)
	}
	want := Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CachedTokens: 3}
	if u != want {
		t.Fatalf("usage = %+v, want %+v", u, want)
	}
}

func TestResponsesCompletedFallbackWithoutDeltas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"reasoning\",\"summary\":[{\"type\":\"summary_text\",\"text\":\"另一段思考\"}]},{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"完整回答\"}]},{\"type\":\"function_call\",\"call_id\":\"c2\",\"name\":\"read_file\",\"arguments\":\"{\\\"path\\\":\\\"x\\\"}\"}],\"usage\":{\"input_tokens\":7,\"output_tokens\":3,\"total_tokens\":10}}}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "gpt-5", 5*time.Second)
	c.Protocol = core.ProtocolResponses
	c.MaxRetries = -1
	var content, reasoning strings.Builder
	var calls []ToolCall
	finish := ""
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, []ToolDef{{
		Type: "function", Function: ToolFuncDef{Name: "read_file", Parameters: json.RawMessage(`{"type":"object"}`)},
	}}, 0.2, 128, Handlers{
		OnReasoning:   func(s string) { reasoning.WriteString(s) },
		OnContent:     func(s string) { content.WriteString(s) },
		OnToolCallExt: func(tc ToolCall) { calls = append(calls, tc) },
		OnFinish:      func(s string) { finish = s },
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "完整回答" || reasoning.String() != "另一段思考" {
		t.Fatalf("content=%q reasoning=%q", content.String(), reasoning.String())
	}
	if len(calls) != 1 || calls[0].ID != "c2" || calls[0].Function.Arguments != `{"path":"x"}` {
		t.Fatalf("calls = %+v", calls)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish = %q", finish)
	}
}

func TestResponsesErrorEventNoResume(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"error\",\"message\":\"bad things\"}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "gpt-5", 5*time.Second)
	c.Protocol = core.ProtocolResponses
	c.MaxRetries = -1
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 64, Handlers{})
	if err == nil || !strings.Contains(err.Error(), "bad things") {
		t.Fatalf("err = %v", err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

func TestResponsesDegradeRetry(t *testing.T) {
	var calls int32
	var firstBody, retryBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		body := mustDecodeJSONBody(t, r)
		if n == 1 {
			firstBody = body
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Unsupported parameter: reasoning"}}`)
			return
		}
		retryBody = body
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "gpt-5", 5*time.Second)
	c.Protocol = core.ProtocolResponses
	c.ReasoningEffort = "high"
	c.MaxRetries = -1
	var content strings.Builder
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.5, 64, Handlers{
		OnContent: func(s string) { content.WriteString(s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "ok" {
		t.Fatalf("content = %q", content.String())
	}
	if _, had := firstBody["reasoning"]; !had {
		t.Fatalf("first request should include reasoning: %+v", firstBody)
	}
	if _, still := retryBody["reasoning"]; still {
		t.Fatalf("degraded retry should omit reasoning: %+v", retryBody)
	}
	if _, ok := retryBody["input"]; !ok {
		t.Fatalf("degraded retry lost input: %+v", retryBody)
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Fatalf("requests = %d, want 2", n)
	}
}
