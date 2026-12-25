package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 页面是内联脚本；CSP 必须带 nonce，且注入的 nonce 要与响应头一致，
// 否则现代浏览器会拒绝执行整页 JS（配对/轮询/审批全部失效）。
func TestIndexPageCSPNonce(t *testing.T) {
	s := &Server{}
	h := securityHeaders(http.HandlerFunc(s.handleIndex))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	csp := rec.Header().Get("Content-Security-Policy")
	const marker = "script-src 'nonce-"
	i := strings.Index(csp, marker)
	if i < 0 {
		t.Fatalf("CSP 缺少 script-src nonce：%q", csp)
	}
	rest := csp[i+len(marker):]
	j := strings.IndexByte(rest, '\'')
	if j <= 0 {
		t.Fatalf("CSP nonce 格式异常：%q", csp)
	}
	nonce := rest[:j]

	body := rec.Body.String()
	if !strings.Contains(body, `<script nonce="`+nonce+`">`) {
		t.Fatalf("页面脚本没有注入请求 nonce；body=%q", body)
	}
	if !strings.Contains(body, "harness_token") {
		t.Fatal("页面内容不完整")
	}
}

func TestIndexOnlyRoot(t *testing.T) {
	s := &Server{}
	h := securityHeaders(http.HandlerFunc(s.handleIndex))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/app.js 应 404，实际 %d", rec.Code)
	}
}

func TestRemoteLang(t *testing.T) {
	cases := []struct{ accept, want string }{
		{"", "zh"},
		{"zh-CN,zh;q=0.9,en;q=0.8", "zh"},
		{"en-US,en;q=0.9", "en"},
		{"en-GB,zh;q=0.5", "en"},
		{"ja-JP,en;q=0.7", "en"},
		{"fr-FR", "zh"},
	}
	for _, c := range cases {
		if got := remoteLang(c.accept); got != c.want {
			t.Errorf("remoteLang(%q) = %q, want %q", c.accept, got, c.want)
		}
	}
}

func TestHandleIndexInjectsLanguage(t *testing.T) {
	srv := &Server{}
	do := func(accept string) string {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Language", accept)
		rec := httptest.NewRecorder()
		srv.handleIndex(rec, req)
		return rec.Body.String()
	}
	en := do("en-US,en;q=0.9")
	if !strings.Contains(en, `<html lang="en">`) || !strings.Contains(en, `var LANG = "en";`) || strings.Contains(en, "__REMOTE_LANG__") {
		t.Fatalf("English page did not inject lang: %.120s", en)
	}
	zh := do("zh-CN,zh;q=0.9")
	if !strings.Contains(zh, `<html lang="zh-CN">`) || !strings.Contains(zh, `var LANG = "zh";`) || strings.Contains(zh, "__REMOTE_LANG__") {
		t.Fatalf("Chinese page did not inject lang: %.120s", zh)
	}
	for _, html := range []string{en, zh} {
		if !strings.Contains(html, `img class="brand" src="data:image/png;base64,`) {
			t.Fatal("页面品牌图标应内嵌真实 logo data URL")
		}
		if strings.Contains(html, "__REMOTE_LOGO__") {
			t.Fatal("页面仍残留 __REMOTE_LOGO__ 占位符")
		}
		if !strings.Contains(html, `id="targetSel"`) {
			t.Fatal("页面缺少发送目标会话选择器")
		}
	}
}

// 回调模式下指令由 SetSubmit 直接消费，不能继续堆积 s.cmds；
// 否则超过 MaxCommands 后永久 429，pending 也会虚增。
func TestHandleSendCallbackDoesNotQueue(t *testing.T) {
	s := NewServer()
	var got int
	s.SetSubmit(func(cmd Command) { got++ })
	for i := 0; i < MaxCommands+5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"text":"hello"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.handleSend(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 条应返回 200，实际 %d：%s", i+1, rec.Code, rec.Body.String())
		}
	}
	if got != MaxCommands+5 {
		t.Fatalf("submit 回调应收到 %d 条，实际 %d", MaxCommands+5, got)
	}
	if p := s.Pending(); p != 0 {
		t.Fatalf("回调模式下 pending 应为 0，实际 %d", p)
	}
}

// 拉取模式（未注入 SetSubmit）仍保留 MaxCommands 上限与 429 拒绝。
func TestHandleSendPullModeLimit(t *testing.T) {
	s := NewServer()
	for i := 0; i < MaxCommands; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"text":"hello"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.handleSend(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 条应返回 200，实际 %d", i+1, rec.Code)
		}
	}
	if p := s.Pending(); p != MaxCommands {
		t.Fatalf("pending 应为 %d，实际 %d", MaxCommands, p)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"text":"overflow"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.handleSend(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("队列满后应返回 429，实际 %d", rec.Code)
	}
}

// 客户端断开后 handlePoll 必须立即退出并释放并发槽位，避免僵尸连接占满上限。
func TestHandlePollCancelsOnDisconnect(t *testing.T) {
	s := NewServer()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/poll?after=0&wait=15", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handlePoll(rec, req)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	if n := atomic.LoadInt32(&s.pollInFlight); n != 1 {
		t.Fatalf("长轮询期间 pollInFlight 应为 1，实际 %d", n)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("取消请求上下文后 handlePoll 未及时返回")
	}
	if n := atomic.LoadInt32(&s.pollInFlight); n != 0 {
		t.Fatalf("返回后 pollInFlight 应归零，实际 %d", n)
	}
}

// 英文客户端收到本地化错误消息。
func TestV129EnglishErrors(t *testing.T) {
	s := NewServer()
	req := httptest.NewRequest(http.MethodPost, "/api/stop", nil)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	rec := httptest.NewRecorder()
	s.handleStop(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "not available") {
		t.Fatalf("英文错误消息未本地化：code=%d body=%s", rec.Code, rec.Body.String())
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/stop", nil)
	req2.Header.Set("Accept-Language", "en")
	rec2 := httptest.NewRecorder()
	s.handleStop(rec2, req2)
	if rec2.Code != http.StatusMethodNotAllowed || !strings.Contains(rec2.Body.String(), "POST only") {
		t.Fatalf("英文 405 未本地化：code=%d body=%s", rec2.Code, rec2.Body.String())
	}
}

// /api/send 的 mode 字段透传到 Command.Mode，非法值明确拒绝。
func TestHandleSendModePassthrough(t *testing.T) {
	s := NewServer()
	var got []Command
	s.SetSubmit(func(cmd Command) { got = append(got, cmd) })
	req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"text":"稍后做","mode":"queue"}`))
	rec := httptest.NewRecorder()
	s.handleSend(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("queue 模式应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	if len(got) != 1 || got[0].Mode != "queue" {
		t.Fatalf("Command.Mode 未透传：%+v", got)
	}
	bad := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"text":"x","mode":"bogus"}`))
	recBad := httptest.NewRecorder()
	s.handleSend(recBad, bad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("非法 mode 应 400，实际 %d", recBad.Code)
	}
}
