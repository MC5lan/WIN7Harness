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
)

func TestChatResumeEmptyContinuationReturnsError(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			var ignored map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&ignored)
			hj := w.(http.Hijacker)
			conn, buf, _ := hj.Hijack()
			buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n\r\n")
			buf.WriteString(`data: {"choices":[{"delta":{"content":"前半段"}}]}` + "\n\n")
			buf.Flush()
			conn.Close()
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{})
	if err == nil {
		t.Fatal("续写未返回新内容时应报错提醒可能不完整")
	}
	if !strings.Contains(err.Error(), "自动续写") || !strings.Contains(err.Error(), "不完整") {
		t.Fatalf("报错文案不符合预期：%v", err)
	}
}

func TestReadSSEFallsBackToChoiceMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"message\":{\"content\":\"尾帧正文\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	var got strings.Builder
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{
		OnContent: func(s string) { got.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("choice.message.content 兜底应成功：%v", err)
	}
	if got.String() != "尾帧正文" {
		t.Fatalf("got = %q, want 尾帧正文", got.String())
	}
}

func TestReadSSEAllMalformedReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {bad-json\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{})
	if err == nil || !strings.Contains(err.Error(), "解析异常") {
		t.Fatalf("全损坏 SSE 数据块应报错，实际：%v", err)
	}
}

func TestReadSSEAcceptsLargeSingleDataLine(t *testing.T) {
	// A provider may coalesce a large completion into one SSE data line. The
	// parser's line limit must cover the documented 8 MiB completion cap rather
	// than rejecting a valid 5 MiB chunk at Scanner's historical 4 MiB default.
	want := strings.Repeat("x", 5<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", want)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	var got strings.Builder
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{
		OnContent: func(s string) { got.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("large single SSE data line should parse: %v", err)
	}
	if got.String() != want {
		t.Fatalf("content length = %d, want %d", got.Len(), len(want))
	}
}

func TestReadSSESupportsMultilineDataEvent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[\n")
		fmt.Fprint(w, "data: {\"delta\":{\"content\":\"multi-line\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	var got strings.Builder
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{
		OnContent: func(s string) { got.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("multiline SSE event should parse: %v", err)
	}
	if got.String() != "multi-line" {
		t.Fatalf("content = %q, want %q", got.String(), "multi-line")
	}
}
