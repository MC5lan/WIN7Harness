package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReasoningEffortIncludedInRequest(t *testing.T) {
	var got map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "", "test-model", time.Second)
	c.MaxRetries = -1
	c.ReasoningEffort = "high"
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0, 16, Handlers{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if got["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort = %v, want high", got["reasoning_effort"])
	}
}

func TestReasoningOnlyRetriesOnceWithoutEffort(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking\"},\"finish_reason\":\"stop\"}]}\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "", "test-model", time.Second)
	c.MaxRetries = -1
	c.ReasoningEffort = "high"
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0, 16, Handlers{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
	if c.ReasoningEffort != "" {
		t.Fatalf("fallback capability not cached: effort=%q", c.ReasoningEffort)
	}
}

// 本地消息带着 reasoning 时，请求体里也不能出现（持久化与协议发送已分离）。
func TestRequestOmitsHistoryReasoning(t *testing.T) {
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "", "test-model", time.Second)
	c.MaxRetries = -1
	if _, err := c.Chat(context.Background(), []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "上一轮", Reasoning: "不该被发回去"},
	}, nil, 0, 16, Handlers{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if strings.Contains(raw, "reasoning") || strings.Contains(raw, "不该被发回去") {
		t.Fatalf("请求体包含 reasoning：%s", raw)
	}
}

// 思考的字段名/位置各家不同：delta 的 reasoning_content/reasoning，
// 以及 message 里的同名字段，都必须能解析出来，不能静默丢弃。
func TestStreamReasoningFieldVariants(t *testing.T) {
	cases := []struct{ name, chunk string }{
		{"delta reasoning_content", `data: {"choices":[{"delta":{"content":"ok","reasoning_content":"think-a"},"finish_reason":"stop"}]}` + "\n\n"},
		{"delta reasoning", `data: {"choices":[{"delta":{"content":"ok","reasoning":"think-b"},"finish_reason":"stop"}]}` + "\n\n"},
		{"message reasoning_content", `data: {"choices":[{"message":{"content":"ok","reasoning_content":"think-c"},"finish_reason":"stop"}]}` + "\n\n"},
		{"message reasoning", `data: {"choices":[{"message":{"content":"ok","reasoning":"think-d"},"finish_reason":"stop"}]}` + "\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.chunk)
			}))
			defer srv.Close()
			var got strings.Builder
			c := New(srv.URL, "", "test-model", time.Second)
			c.MaxRetries = -1
			if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0, 16,
				Handlers{OnReasoning: func(s string) { got.WriteString(s) }}); err != nil {
				t.Fatalf("Chat: %v", err)
			}
			if got.Len() == 0 {
				t.Fatalf("reasoning 被丢弃")
			}
		})
	}
}

func TestNonStreamReasoningFieldFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok","reasoning":"whole-think"}}]}`)
	}))
	defer srv.Close()

	var got strings.Builder
	c := New(srv.URL, "", "test-model", time.Second)
	c.MaxRetries = -1
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0, 16,
		Handlers{OnReasoning: func(s string) { got.WriteString(s) }}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if got.String() != "whole-think" {
		t.Fatalf("reasoning = %q", got.String())
	}
}

func TestReasoningEffortAutoOmitted(t *testing.T) {
	var got map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "", "test-model", time.Second)
	c.MaxRetries = -1
	c.ReasoningEffort = "auto"
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0, 16, Handlers{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if _, ok := got["reasoning_effort"]; ok {
		t.Fatalf("auto effort should be omitted: %v", got["reasoning_effort"])
	}
}
