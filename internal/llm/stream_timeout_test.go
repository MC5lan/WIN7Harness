package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSlowStreamingSurvivesBeyondTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		chunks := []string{"你", "好", "世", "界"}
		for _, ch := range chunks {
			time.Sleep(60 * time.Millisecond)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", ch)
			if fl != nil {
				fl.Flush()
			}
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":4,\"total_tokens\":9}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer srv.Close()

	// 4 * 60ms = 240ms > Timeout (150ms), 但每次间隔 < IdleTimeout (150ms)
	c := New(srv.URL+"/v1", "k", "m", 150*time.Millisecond)
	c.WatchdogInterval = 10 * time.Millisecond

	var got strings.Builder
	usage, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{
		OnContent: func(s string) { got.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("持续吐字的慢速流不应被总超时误杀：%v", err)
	}
	if got.String() != "你好世界" {
		t.Fatalf("内容不完整: %q", got.String())
	}
	if usage.CompletionTokens != 4 {
		t.Fatalf("用量不对: %+v", usage)
	}
}

func TestStreamIdleWaitFirstReturnsTypedError(t *testing.T) {
	var calls int32
	done := make(chan struct{})
	defer close(done)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 120*time.Millisecond)
	c.WatchdogInterval = 10 * time.Millisecond

	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{})
	if err == nil {
		t.Fatal("首包静默超时应返回错误")
	}
	var idleErr *StreamIdleError
	if !errors.As(err, &idleErr) {
		t.Fatalf("期望 *StreamIdleError，实际: %T (%v)", err, err)
	}
	if !idleErr.WaitFirst {
		t.Fatalf("期望 WaitFirst=true，实际 false")
	}
	if strings.Contains(strings.ToLower(err.Error()), "use of closed network connection") {
		t.Fatalf("不应暴露底层 use of closed network connection: %v", err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("空闲超时不应触发续写或重试，实际请求 %d 次", n)
	}
}

func TestStreamIdleMidStreamReturnsTypedErrorNoResume(t *testing.T) {
	var calls int32
	done := make(chan struct{})
	defer close(done)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"半截\"}}]}\n\n")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 120*time.Millisecond)
	c.WatchdogInterval = 10 * time.Millisecond

	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{})
	if err == nil {
		t.Fatal("流中途静默超时应返回错误")
	}
	var idleErr *StreamIdleError
	if !errors.As(err, &idleErr) {
		t.Fatalf("期望 *StreamIdleError，实际: %T (%v)", err, err)
	}
	if idleErr.WaitFirst {
		t.Fatalf("已收到首包后静默，期望 WaitFirst=false")
	}
	if strings.Contains(strings.ToLower(err.Error()), "use of closed network connection") {
		t.Fatalf("不应暴露底层 use of closed network connection: %v", err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("空闲超时不应触发续写，实际请求 %d 次", n)
	}
}

func TestResponseHeaderTimeoutHonorsClientTimeoutAndDoesNotRetry(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 120*time.Millisecond)
	c.RetryBase = 5 * time.Millisecond

	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.3, 64, Handlers{})
	if err == nil {
		t.Fatal("等待响应头超时应报错")
	}
	if !strings.Contains(err.Error(), "响应头超时") {
		t.Fatalf("期望可读的响应头超时提示，实际: %v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Fatalf("等待响应头超时不应重试 3 次，实际请求 %d 次", n)
	}
}

type trackingReadCloser struct {
	io.Reader
	closed int32
}

func (t *trackingReadCloser) Close() error {
	atomic.StoreInt32(&t.closed, 1)
	return nil
}

func TestCombinedReadCloserClosesUnderlyingBody(t *testing.T) {
	orig := &trackingReadCloser{Reader: strings.NewReader("{}")}
	wrapped := &combinedReadCloser{
		Reader: io.MultiReader(strings.NewReader("{"), orig),
		Closer: orig,
	}
	if err := wrapped.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
	if atomic.LoadInt32(&orig.closed) != 1 {
		t.Fatal("包装后的 Body 未关闭底层 ReadCloser")
	}
}
