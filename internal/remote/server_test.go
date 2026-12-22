package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
