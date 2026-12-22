package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPushEventTurnBoundaryAllowsEmptyText(t *testing.T) {
	s := NewServer()
	s.PushEvent("turn", "")
	s.PushEvent("notice", "")
	req := httptest.NewRequest(http.MethodGet, "/api/poll?after=0&wait=1", nil)
	rec := httptest.NewRecorder()
	s.handlePoll(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, `"kind":"turn"`) {
		t.Fatalf("turn 边界事件不应被空文本过滤丢弃：%s", body)
	}
	if strings.Contains(body, `"kind":"notice"`) {
		t.Fatalf("空文本 notice 仍应被丢弃：%s", body)
	}
}
