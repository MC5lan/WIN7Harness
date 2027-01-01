package agent

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/llm"
)

// RunGoalAsync has its own coordinator (rather than runAsync), so cancellation
// must still flow through parentCtx into the child agent's HTTP request.
func TestOPT005RunGoalAsyncCancelsNestedSubAgent(t *testing.T) {
	planned := make(chan struct{})
	childStarted := make(chan struct{})
	childCanceled := make(chan struct{})
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.Body.Close()
		switch requests.Add(1) {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"[\\\"step\\\"]\"},\"finish_reason\":\"stop\"}]}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			close(planned)
		case 2:
			close(childStarted)
			<-r.Context().Done()
			close(childCanceled)
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	client := llm.New(srv.URL+"/v1", "", "opt-005-fixture", 10*time.Second)
	client.SetProxy("direct", "")
	client.MaxRetries = -1
	e := New(client, "opt-005-fixture", t.TempDir())
	e.VerifyMode = VerifyModeOff
	e.SubAgentTimeoutSec = 30
	ended := make(chan struct{})
	e.Emit = func(ev Event) {
		if ev.Kind == "turn_end" {
			close(ended)
		}
	}
	if !e.RunGoalAsync("cancel nested work") {
		t.Fatal("RunGoalAsync rejected an idle engine")
	}
	select {
	case <-planned:
	case <-time.After(3 * time.Second):
		t.Fatal("goal planner did not complete")
	}
	select {
	case <-childStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("goal child did not start")
	}
	e.Stop()
	select {
	case <-childCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop did not cancel the nested child request")
	}
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("goal coordinator did not emit turn_end after cancellation")
	}
	if e.Running() {
		t.Fatal("engine still owns the goal after turn_end")
	}
	if requests.Load() != 2 {
		t.Fatalf("expected planner + one child request, got %d", requests.Load())
	}
}
