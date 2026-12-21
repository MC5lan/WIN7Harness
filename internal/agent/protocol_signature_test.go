package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestModelTurnCarriesGeminiThoughtSignature(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-2.5-pro:streamGenerateContent" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"functionCall\":{\"name\":\"read_file\",\"args\":{\"path\":\"a.txt\"}},\"thoughtSignature\":\"SIG\"}]},\"finishReason\":\"STOP\",\"index\":0}]}\n\n")
	}))
	defer srv.Close()

	c := llm.New(srv.URL, "k", "gemini-2.5-pro", 5*time.Second)
	c.Protocol = core.ProtocolGemini
	c.MaxRetries = -1
	e := New(c, "gemini-2.5-pro", t.TempDir())

	turn := e.callModelTurn(context.Background(), []llm.Message{{Role: "user", Content: "hi"}})
	if turn.err != nil {
		t.Fatalf("callModelTurn: %v", turn.err)
	}
	if len(turn.calls) != 1 || turn.calls[0].name != "read_file" || turn.calls[0].signature != "SIG" {
		t.Fatalf("turn calls = %+v", turn.calls)
	}
	e.appendAssistant(turn.content, turn.reasoning, turn.calls)
	e.mu.Lock()
	msgs := append([]llm.Message(nil), e.Messages...)
	e.mu.Unlock()
	if len(msgs) != 1 || len(msgs[0].ToolCalls) != 1 {
		t.Fatalf("history = %+v", msgs)
	}
	if msgs[0].ToolCalls[0].ThoughtSignature != "SIG" || msgs[0].ToolCalls[0].ID == "" {
		t.Fatalf("tool call lost signature/id: %+v", msgs[0].ToolCalls[0])
	}
	if !strings.HasPrefix(msgs[0].ToolCalls[0].ID, "gemcall_") {
		t.Fatalf("gemini synthetic call id expected, got %q", msgs[0].ToolCalls[0].ID)
	}
}
