package remote

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func startApproveTestServer(t *testing.T) *Server {
	t.Helper()
	s := NewServer()
	if _, err := s.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = s.Stop() })
	s.SetApprovalHub(true)
	return s
}

func waitPendingApproval(t *testing.T, s *Server) Approval {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if list := s.PendingApprovals(); len(list) > 0 {
			return list[0]
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("没有等到待审批请求")
	return Approval{}
}

func postApproval(t *testing.T, s *Server, id string, allow bool) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]interface{}{"id": id, "allow": allow})
	req := httptest.NewRequest(http.MethodPost, "/api/approve", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleApprove(rec, req)
	return rec
}

type approvalResult struct {
	allow    bool
	answered bool
}

func TestAskApprovalPhoneDecisionAndExpiry(t *testing.T) {
	s := startApproveTestServer(t)

	for _, allow := range []bool{true, false} {
		done := make(chan approvalResult, 1)
		go func() {
			a, answered := s.AskApproval("删除文件", strings.Repeat("x", MaxApprovalDetail+50), "delete", 2*time.Second)
			done <- approvalResult{a, answered}
		}()
		pending := waitPendingApproval(t, s)
		if pending.Title != "删除文件" || pending.Kind != "delete" {
			t.Fatalf("pending=%+v", pending)
		}
		if !strings.HasSuffix(pending.Detail, "…（内容过长已截断）") {
			t.Fatalf("详情未截断：%q", pending.Detail)
		}
		rec := postApproval(t, s, pending.ID, allow)
		if rec.Code != http.StatusOK {
			t.Fatalf("approve status=%d body=%s", rec.Code, rec.Body.String())
		}
		select {
		case got := <-done:
			if got.allow != allow || !got.answered {
				t.Fatalf("AskApproval=%+v, want allow=%v answered=true", got, allow)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("手机答复后 AskApproval 未返回")
		}
		if list := s.PendingApprovals(); len(list) != 0 {
			t.Fatalf("答复后仍有待审批：%+v", list)
		}
		// 电脑端已经处理过的 ID：手机再点不能成功。
		again := postApproval(t, s, pending.ID, allow)
		if again.Code != http.StatusConflict || !strings.Contains(again.Body.String(), "已失效") {
			t.Fatalf("重复答复 status=%d body=%s", again.Code, again.Body.String())
		}
	}
}

func TestHandleApproveRejectsAlreadyHandledByAnotherDevice(t *testing.T) {
	s := startApproveTestServer(t)
	s.mu.Lock()
	s.approvals["a1"] = &approvalReq{info: Approval{ID: "a1"}, ch: make(chan bool, 1), cancel: make(chan struct{}), done: true}
	s.mu.Unlock()
	rec := postApproval(t, s, "a1", false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "先答复") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleSendCarriesSessionID(t *testing.T) {
	s := NewServer()
	var got Command
	s.SetSubmit(func(c Command) { got = c })
	body := `{"text":"  hello  ","session_id":" s-42 "}`
	req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleSend(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got.Text != "hello" || got.SessionID != "s-42" {
		t.Fatalf("command=%+v", got)
	}
	if !strings.Contains(rec.Body.String(), `"session_id":"s-42"`) {
		t.Fatalf("响应应带回 session_id：%s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"text":"x","session_id":"`+strings.Repeat("s", 129)+`"}`))
	rec = httptest.NewRecorder()
	s.handleSend(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("超长 session_id 应 400，实际 %d %s", rec.Code, rec.Body.String())
	}
}

func TestAbortApprovalsCancelsPendingWithoutNotice(t *testing.T) {
	s := startApproveTestServer(t)
	done := make(chan approvalResult, 1)
	go func() {
		a, answered := s.AskApproval("写文件", "x", "write", 2*time.Second)
		done <- approvalResult{a, answered}
	}()
	pending := waitPendingApproval(t, s)
	s.AbortApprovals()
	select {
	case got := <-done:
		if got.allow || got.answered {
			t.Fatalf("AbortApprovals 后应为 (false,false)，实际 %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("AbortApprovals 未唤醒 AskApproval")
	}
	if list := s.PendingApprovals(); len(list) != 0 {
		t.Fatalf("取消后仍有待审批：%+v", list)
	}
	rec := postApproval(t, s, pending.ID, true)
	if rec.Code != http.StatusConflict {
		t.Fatalf("取消后手机答复应 409，实际 %d %s", rec.Code, rec.Body.String())
	}
}

func TestAskApprovalTimeoutAndDisabled(t *testing.T) {
	s := startApproveTestServer(t)
	start := time.Now()
	if allow, answered := s.AskApproval("超时", "x", "other", 30*time.Millisecond); allow || answered {
		t.Fatalf("超时后应 (false,false)，实际 %v %v", allow, answered)
	}
	if time.Since(start) > time.Second {
		t.Fatal("超时未生效")
	}
	if list := s.PendingApprovals(); len(list) != 0 {
		t.Fatalf("超时后仍有待审批：%+v", list)
	}

	s.SetApprovalHub(false)
	start = time.Now()
	if allow, answered := s.AskApproval("关闭", "x", "other", time.Second); allow || answered {
		t.Fatalf("关闭手机审批后应 (false,false)，实际 %v %v", allow, answered)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("关闭审批时不应等待超时")
	}

	stopped := NewServer()
	if allow, answered := stopped.AskApproval("未启动", "x", "other", time.Second); allow || answered {
		t.Fatalf("未启动时应 (false,false)，实际 %v %v", allow, answered)
	}
}

func TestDisableRevokesPendingAndReenableDoesNotRevive(t *testing.T) {
	s := startApproveTestServer(t)
	done := make(chan approvalResult, 1)
	go func() { a, b := s.AskApproval("test", "", "write", 2*time.Second); done <- approvalResult{a, b} }()
	pending := waitPendingApproval(t, s)
	s.SetApprovalHub(false)
	if got := s.PendingApprovals(); len(got) != 0 {
		t.Fatalf("pending after disable: %v", got)
	}
	s.SetApprovalHub(true)
	if rr := postApproval(t, s, pending.ID, true); rr.Code != http.StatusConflict {
		t.Fatalf("stale approval returned %d", rr.Code)
	}
	select {
	case v := <-done:
		if v.allow || v.answered {
			t.Fatal(v)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter not canceled")
	}
}
