package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
)

func mustDecodeJSONBody(t *testing.T, r *http.Request) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	return m
}

func TestProtocolEndpoints(t *testing.T) {
	cases := []struct {
		name     string
		protocol string
		base     string
		model    string
		want     string
	}{
		{"chat default", "", "", "m", "https://api.openai.com/v1/chat/completions"},
		{"chat bare host", "chat", "https://api.example.com", "m", "https://api.example.com/v1/chat/completions"},
		{"chat full", "chat", "https://api.example.com/v1/chat/completions", "m", "https://api.example.com/v1/chat/completions"},
		{"responses default", "responses", "", "m", "https://api.openai.com/v1/responses"},
		{"responses bare", "responses", "https://api.example.com", "m", "https://api.example.com/v1/responses"},
		{"responses v1", "responses", "https://api.example.com/v1", "m", "https://api.example.com/v1/responses"},
		{"responses full", "responses", "https://api.example.com/v1/responses", "m", "https://api.example.com/v1/responses"},
		{"anthropic default", "anthropic", "", "claude", "https://api.anthropic.com/v1/messages"},
		{"anthropic host", "anthropic", "https://api.anthropic.com", "claude", "https://api.anthropic.com/v1/messages"},
		{"anthropic v1", "anthropic", "https://api.anthropic.com/v1", "claude", "https://api.anthropic.com/v1/messages"},
		{"anthropic full", "anthropic", "https://api.anthropic.com/v1/messages", "claude", "https://api.anthropic.com/v1/messages"},
		{"anthropic proxy path", "anthropic", "https://proxy.example.com/anthropic", "claude", "https://proxy.example.com/anthropic/v1/messages"},
		{"gemini default", "gemini", "", "gemini-2.5-pro", "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse"},
		{"gemini host", "gemini", "https://generativelanguage.googleapis.com", "models/gemini-2.5-pro", "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse"},
		{"gemini v1beta", "gemini", "https://generativelanguage.googleapis.com/v1beta", "gemini-2.5-pro", "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse"},
		{"gemini full", "gemini", "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:generateContent", "gemini-2.5-pro", "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse"},
		{"gemini proxy", "gemini", "https://proxy.example.com/google", "gemini-2.5-pro", "https://proxy.example.com/google/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := New(tc.base, "k", tc.model, time.Second)
			c.Protocol = tc.protocol
			if got := c.Endpoint(); got != tc.want {
				t.Fatalf("Endpoint() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProtocolModelsURL(t *testing.T) {
	cases := []struct {
		protocol, base, model, want string
	}{
		{"chat", "https://api.example.com/v1/chat/completions", "m", "https://api.example.com/v1/models"},
		{"responses", "https://api.example.com/v1/responses", "m", "https://api.example.com/v1/models"},
		{"anthropic", "https://api.anthropic.com", "c", "https://api.anthropic.com/v1/models"},
		{"gemini", "https://generativelanguage.googleapis.com", "g", "https://generativelanguage.googleapis.com/v1beta/models"},
	}
	for _, tc := range cases {
		c := New(tc.base, "k", tc.model, time.Second)
		c.Protocol = tc.protocol
		if got := c.modelsURL(); got != tc.want {
			t.Errorf("%s modelsURL = %q, want %q", tc.protocol, got, tc.want)
		}
	}
}

func TestProtocolAuthHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	for _, tc := range []struct {
		proto string
		check func(t *testing.T, h http.Header)
	}{
		{core.ProtocolChat, func(t *testing.T, h http.Header) {
			if h.Get("Authorization") != "Bearer key" {
				t.Fatalf("chat auth = %q", h.Get("Authorization"))
			}
		}},
		{core.ProtocolResponses, func(t *testing.T, h http.Header) {
			if h.Get("Authorization") != "Bearer key" {
				t.Fatalf("responses auth = %q", h.Get("Authorization"))
			}
		}},
		{core.ProtocolAnthropic, func(t *testing.T, h http.Header) {
			if h.Get("x-api-key") != "key" || h.Get("anthropic-version") != "2023-06-01" || h.Get("Authorization") != "" {
				t.Fatalf("anthropic headers wrong: x-api-key=%q version=%q auth=%q",
					h.Get("x-api-key"), h.Get("anthropic-version"), h.Get("Authorization"))
			}
		}},
		{core.ProtocolGemini, func(t *testing.T, h http.Header) {
			if h.Get("x-goog-api-key") != "key" || h.Get("Authorization") != "" {
				t.Fatalf("gemini headers wrong: x-goog-api-key=%q auth=%q", h.Get("x-goog-api-key"), h.Get("Authorization"))
			}
		}},
	} {
		t.Run(tc.proto, func(t *testing.T) {
			got = nil
			c := New(srv.URL, "key", "m", 5*time.Second)
			c.Protocol = tc.proto
			c.MaxRetries = -1
			_, _ = c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 64, Handlers{})
			if got == nil {
				t.Fatal("server did not receive request")
			}
			tc.check(t, got)
		})
	}
}

func TestChatRequestStripsGeminiToolSignature(t *testing.T) {
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		raw = b.String()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	c.MaxRetries = -1
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []ToolCall{{
			ID: "call_1", Type: "function",
			Function:         FunctionCall{Name: "read_file", Arguments: `{"path":"a"}`},
			ThoughtSignature: "SIGNATURE123",
		}}},
		{Role: "tool", ToolCallID: "call_1", Content: "ok"},
	}
	if _, err := c.Chat(context.Background(), msgs, nil, 0.2, 128, Handlers{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "SIGNATURE123") || strings.Contains(raw, "thought_signature") {
		t.Fatalf("chat request leaked Gemini signature: %s", raw)
	}
	// 持久化（Message JSON 往返）仍应保留扩展签名。
	persisted, err := json.Marshal(msgs[1])
	if err != nil {
		t.Fatal(err)
	}
	var restored Message
	if err := json.Unmarshal(persisted, &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.ToolCalls) != 1 || restored.ToolCalls[0].ThoughtSignature != "SIGNATURE123" {
		t.Fatalf("signature lost across persistence: %s", persisted)
	}
}

func TestProtocolDegradeDispatch(t *testing.T) {
	c := &Client{Protocol: core.ProtocolResponses}
	out, stripped, ok := c.degradeBody([]byte(`{"model":"m","input":"hi","reasoning":{"effort":"high"},"temperature":0.5,"tools":[]}`), "Unsupported parameters: reasoning, temperature")
	if !ok {
		t.Fatal("responses degrade should trigger")
	}
	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if _, exists := m["reasoning"]; exists {
		t.Fatalf("reasoning not stripped: %s", out)
	}
	if _, exists := m["temperature"]; exists {
		t.Fatalf("temperature not stripped: %s", out)
	}
	if len(stripped) < 2 {
		t.Fatalf("stripped list = %v", stripped)
	}

	c.Protocol = core.ProtocolAnthropic
	out, stripped, ok = c.degradeBody([]byte(`{"model":"m","max_tokens":10,"thinking":{"type":"enabled","budget_tokens":1024},"system":[{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}],"messages":[]}`), "thinking and cache_control are not supported")
	if !ok {
		t.Fatal("anthropic degrade should trigger")
	}
	if strings.Contains(string(out), "thinking") || strings.Contains(string(out), "cache_control") {
		t.Fatalf("anthropic fields not stripped: %s (stripped=%v)", out, stripped)
	}

	c.Protocol = core.ProtocolGemini
	out, stripped, ok = c.degradeBody([]byte(`{"contents":[],"generationConfig":{"temperature":0.7,"thinkingConfig":{"includeThoughts":true}},"tools":[{"functionDeclarations":[]}]}`), "Unknown name thinkingConfig; function calling unsupported")
	if !ok {
		t.Fatal("gemini degrade should trigger")
	}
	if strings.Contains(string(out), "thinkingConfig") || strings.Contains(string(out), "tools") {
		t.Fatalf("gemini fields not stripped: %s (stripped=%v)", out, stripped)
	}
	if !strings.Contains(string(out), "temperature") {
		t.Fatalf("gemini degrade dropped unrelated generationConfig fields: %s", out)
	}
}
