package agent

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/llm"
)

func TestFriendlyErrTimeoutsAnd5xx(t *testing.T) {
	t.Run("stream idle wait first", func(t *testing.T) {
		got := friendlyErr(&llm.StreamIdleError{Duration: 300 * time.Second, WaitFirst: true})
		if !strings.Contains(got, "等待模型首包响应超时") || !strings.Contains(got, "300s") {
			t.Fatalf("unexpected message: %s", got)
		}
	})

	t.Run("stream idle mid stream", func(t *testing.T) {
		got := friendlyErr(&llm.StreamIdleError{Duration: 90 * time.Second, WaitFirst: false})
		if !strings.Contains(got, "流式输出中途超时") || !strings.Contains(got, "90s") {
			t.Fatalf("unexpected message: %s", got)
		}
	})

	t.Run("504 with detail", func(t *testing.T) {
		got := friendlyErr(&llm.APIError{Status: 504, Message: "gateway timeout"})
		if !strings.Contains(got, "HTTP 504") || !strings.Contains(got, "gateway timeout") {
			t.Fatalf("unexpected message: %s", got)
		}
	})

	t.Run("502 without detail", func(t *testing.T) {
		got := friendlyErr(&llm.APIError{Status: 502})
		if !strings.Contains(got, "HTTP 502") {
			t.Fatalf("unexpected message: %s", got)
		}
	})

	t.Run("use of closed network connection", func(t *testing.T) {
		got := friendlyErr(errors.New("read tcp 100.100.15.100:52557->192.168.2.103:3000: use of closed network connection"))
		if !strings.Contains(got, "连接被本地中止") {
			t.Fatalf("unexpected message: %s", got)
		}
	})

	t.Run("response header timeout", func(t *testing.T) {
		got := friendlyErr(errors.New("net/http: timeout awaiting response headers"))
		if !strings.Contains(got, "等待服务端响应头超时") {
			t.Fatalf("unexpected message: %s", got)
		}
	})
}

func TestIsLengthFinishReason(t *testing.T) {
	for _, r := range []string{"length", "max_tokens", " MAX_TOKENS "} {
		if !isLengthFinishReason(r) {
			t.Fatalf("%q should be treated as length finish", r)
		}
	}
	for _, r := range []string{"stop", "tool_calls", ""} {
		if isLengthFinishReason(r) {
			t.Fatalf("%q should not be treated as length finish", r)
		}
	}
}

func TestEngineOnRunDoneAfterRunningFalse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	e := New(llm.New(srv.URL+"/v1", "k", "m", 5*time.Second), "m", t.TempDir())
	doneCh := make(chan bool, 1)
	var runningInside atomic.Int32
	e.OnRunDone = func() {
		if e.Running() {
			runningInside.Store(1)
		}
		doneCh <- true
	}
	e.Send("hi")
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("OnRunDone did not fire in time")
	}
	if runningInside.Load() != 0 {
		t.Fatal("e.Running() was still true inside OnRunDone")
	}
}
