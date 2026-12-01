package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
