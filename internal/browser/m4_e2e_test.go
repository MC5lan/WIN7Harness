//go:build windows

package browser

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

// 固定测试敏感值（与 cmd/browsersite 的 fixture 常量保持一致，SPEC-056 AC-3）。
const (
	m4SecureAuth   = "Bearer SECRET-AUTH-TOKEN-12345"
	m4SecureCookie = "COOKIE-SECRET-7c1d9a"
	m4SecureToken  = "TOKEN-SECRET-4e8b2f"
	m4SecureSecret = "SECRET-VALUE-91c3"
)

func m4FixtureHandler(t *testing.T, altOrigin string) http.Handler {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/basic", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user" || pass != "pass" {
			w.Header().Set("WWW-Authenticate", `Basic realm="browsersite"`)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>401</title><h1 id="need-auth">需要登录</h1>`)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><h1 id="protected">受保护页面</h1><p id="who">`+user+`</p>`)
	})
	mux.HandleFunc("/auth/check", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user" || pass != "pass" {
			w.Header().Set("WWW-Authenticate", `Basic realm="browsersite"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	mux.HandleFunc("/api/echo", routeEchoHandler)
	mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		headers := map[string]string{}
		for name, vals := range r.Header {
			if strings.HasPrefix(strings.ToLower(name), "x-") {
				headers[name] = strings.Join(vals, ",")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok": true, "source": "browsersite", "method": r.Method, "url": r.URL.String(),
			"headers": headers, "body": string(body),
			"items": []map[string]interface{}{{"id": 1, "name": "alpha"}, {"id": 2, "name": "beta"}},
		})
	})
	mux.HandleFunc("/api/large", func(w http.ResponseWriter, r *http.Request) {
		size := 1200 * 1024
		if raw := r.URL.Query().Get("size"); raw != "" {
			var n int
			if _, err := fmtSscanf(raw, &n); err == nil && n >= 0 && n <= 4<<20 {
				size = n
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, strings.Repeat("L", size))
	})
	mux.HandleFunc("/secure", func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(r.Header.Get("Authorization")) == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="browsersite-secure"`)
			http.Error(w, "缺少 Authorization", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session_secret", Value: m4SecureCookie, Path: "/", HttpOnly: true})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok": true, "user": "fixture", "token": m4SecureToken, "api_secret": m4SecureSecret,
		})
	})
	mux.HandleFunc("/sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, `self.addEventListener('install', function () { self.skipWaiting(); });
self.addEventListener('activate', function (e) { e.waitUntil(self.clients.claim()); });
self.addEventListener('fetch', function (e) {
  if (new URL(e.request.url).pathname === '/sw-marker') {
    e.respondWith(new Response('sw-hit', { headers: { 'Content-Type': 'text/plain; charset=utf-8' } }));
  }
});`)
	})
	mux.HandleFunc("/sw-marker", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, "network-hit")
	})
	mux.HandleFunc("/download/big.bin", func(w http.ResponseWriter, r *http.Request) {
		size := 4096
		if raw := r.URL.Query().Get("size"); raw != "" {
			if _, err := fmtSscanf(raw, &size); err != nil || size < 0 || size > 8<<20 {
				http.Error(w, "size 非法", http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="big.bin"`)
		_, _ = io.WriteString(w, strings.Repeat("b", size))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "只支持 GET/HEAD", http.StatusMethodNotAllowed)
			return
		}
		name := path.Clean("/" + r.URL.Path)
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(name, "/"))))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(name, ".html") {
			data = []byte(strings.ReplaceAll(string(data), "{{ALT_ORIGIN}}", altOrigin))
		}
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	})
	return mux
}

// fmtSscanf 是 strconv.Atoi 的轻封装，避免在本文件额外引入 strconv 别名冲突。
func fmtSscanf(raw string, n *int) (int, error) {
	v := 0
	for _, ch := range strings.TrimSpace(raw) {
		if ch < '0' || ch > '9' {
			return 0, io.ErrUnexpectedEOF
		}
		v = v*10 + int(ch-'0')
	}
	*n = v
	return 1, nil
}

func m4FixturePair(t *testing.T) (mainSrv, altSrv *httptest.Server) {
	t.Helper()
	altSrv = httptest.NewServer(m4FixtureHandler(t, ""))
	t.Cleanup(altSrv.Close)
	_, altPort, _ := net.SplitHostPort(strings.TrimPrefix(altSrv.URL, "http://"))
	mainSrv = httptest.NewServer(m4FixtureHandler(t, "http://localhost:"+altPort))
	t.Cleanup(mainSrv.Close)
	return mainSrv, altSrv
}

// m4NewCorePage 创建隔离上下文与页面（M4 E2E 公共起点）。
func m4NewCorePage(t *testing.T, cfg core.BrowserConfig, targetURL string) (*Manager, *page.Engine, pwcore.Context, *page.Page, error) {
	t.Helper()
	m := e2eManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	t.Cleanup(cancel)
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return m, nil, nil, nil, err
	}
	cRaw, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		return m, eng, nil, nil, err
	}
	t.Cleanup(func() { _ = cRaw.Close(context.Background()) })
	cp, err := cRaw.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		return m, eng, cRaw, nil, err
	}
	p, ok := cp.(*page.Page)
	if !ok {
		t.Fatalf("CorePage 未返回 *page.Page：%T", cp)
	}
	if targetURL != "" {
		if err := p.Goto(ctx, targetURL, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			return m, eng, cRaw, p, err
		}
	}
	return m, eng, cRaw, p, nil
}

func m4WaitEval(t *testing.T, p *page.Page, expr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		var v interface{}
		ectx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := p.EvalJS(ectx, expr, &v)
		cancel()
		if err == nil && v != nil {
			last = strings.TrimSpace(strings.Trim(strings.TrimSpace(toJSON(v)), `"`))
			if last != "" && last != "null" && last != "undefined" {
				return last
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("等待表达式 %q 超时（最后值 %q）", expr, last)
	return ""
}

func toJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func m4WaitJSState(t *testing.T, p *page.Page, expr, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		var v interface{}
		ectx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := p.EvalJS(ectx, expr, &v)
		cancel()
		if err == nil && v != nil {
			last = strings.TrimSpace(strings.Trim(strings.TrimSpace(toJSON(v)), `"`))
			if last == want {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("等待表达式 %q = %q 超时（最后值 %q）", expr, want, last)
}

// m4Fetch 在页面内执行 fetch 并等待结果写入 window.__m4Probe。
// extraJS 是 fetch 选项对象字面量（不含花括号外层），可为空。
func m4Fetch(t *testing.T, p *page.Page, rawURL, extraJS string) map[string]interface{} {
	t.Helper()
	opts := "{}"
	if strings.TrimSpace(extraJS) != "" {
		opts = "{" + extraJS + "}"
	}
	quoted, _ := json.Marshal(rawURL)
	script := `(function(){
  window.__m4Probe = null;
  var t0 = Date.now();
  fetch(` + string(quoted) + `, ` + opts + `).then(function (r) {
    return r.text().then(function (b) {
      window.__m4Probe = { ok: true, status: r.status, body: b, elapsed: Date.now() - t0,
        mock: r.headers.get('X-Mock') || '', cache: r.headers.get('Cache-Control') || '' };
    });
  }).catch(function (e) { window.__m4Probe = { ok: false, error: String(e), elapsed: Date.now() - t0 }; });
})()`
	if err := p.EvalJS(context.Background(), script, nil); err != nil {
		t.Fatalf("EvalJS fetch %s: %v", rawURL, err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var res map[string]interface{}
		if err := p.EvalJS(context.Background(), "window.__m4Probe", &res); err == nil && res != nil {
			return res
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("fetch %s 探针超时", rawURL)
	return nil
}

func assertCode(t *testing.T, err error, code pwcore.Code, label string) {
	t.Helper()
	if !pwcore.IsCode(err, code) {
		t.Fatalf("%s 期望错误码 %s，实际 err=%v", label, code, err)
	}
}

// ---- AC-1/2/3/4/9：HAR 全链路 + 脱敏 + 截断 + 隔离 ----

func TestM4E2EHARPipeline(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m4FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	m := e2eManager(t)
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Skipf("Chromium 启动失败：%v", err)
	}
	cRaw, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer cRaw.Close(context.Background())
	makePage := func() *page.Page {
		cp, err := cRaw.NewPage(ctx, pwcore.PageOptions{})
		if err != nil {
			t.Fatalf("NewPage: %v", err)
		}
		return cp.(*page.Page)
	}
	p := makePage()
	har, ok := any(p).(pwcore.HARRecorder)
	if !ok {
		t.Fatalf("Page 未实现 core.HARRecorder：%T", p)
	}
	if err := har.StartHAR(ctx, pwcore.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	if err := p.Goto(ctx, mainSrv.URL+"/api.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto api.html: %v", err)
	}
	m4WaitJSState(t, p, "window.__apiState", "done", 20*time.Second)

	// 敏感场景：从 api.html 用 JS fetch /secure（避免 HTML 源码本身含测试 token 干扰脱敏断言）。
	secureJS := `(function(){
  window.__secureProbe = null;
  fetch('/secure', { headers: { 'Authorization': ` + mustJSON(m4SecureAuth) + ` }, credentials: 'include', cache: 'no-store' })
    .then(function (r) { return r.text().then(function (b) { window.__secureProbe = { status: r.status, body: b }; }); })
    .catch(function (e) { window.__secureProbe = { error: String(e) }; });
})()`
	if err := p.EvalJS(ctx, secureJS, nil); err != nil {
		t.Fatalf("EvalJS /secure: %v", err)
	}
	m4WaitEval(t, p, "window.__secureProbe ? String(window.__secureProbe.status||'err') : ''", 20*time.Second)

	// 大响应体（>1MiB）→ HAR 截断 + _w7hTruncated。
	largeRes := m4Fetch(t, p, "/api/large?size=1200000", "cache: 'no-store'")
	if largeRes["ok"] != true {
		t.Fatalf("大响应体 fetch 失败：%+v", largeRes)
	}

	// 隔离：同 context 的第二页（不录制）的请求不应混入当前页 HAR。
	other := makePage()
	if err := other.Goto(ctx, mainSrv.URL+"/form.html?har-other=1", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("第二页 Goto: %v", err)
	}

	summary, err := har.StopHAR(ctx)
	if err != nil {
		t.Fatalf("StopHAR: %v", err)
	}
	if summary.Entries < 4 || summary.Pages != 1 {
		t.Fatalf("HAR 统计异常：%+v", summary)
	}
	if summary.TruncatedBodies < 1 {
		t.Fatalf("应至少截断 1 条 >1MiB 响应体：%+v", summary)
	}
	res, err := har.ExportHAR(ctx, pwcore.HARExportOptions{Path: "m4-full.har"})
	if err != nil {
		t.Fatalf("ExportHAR: %v", err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatalf("读取导出 HAR：%v", err)
	}
	if err := pwcore.ValidateHAR(raw, res.Summary); err != nil {
		t.Fatalf("HAR 校验失败：%v", err)
	}
	// AC-3 脱敏：测试敏感值零明文。
	text := string(raw)
	for _, secret := range []string{"SECRET-AUTH-TOKEN-12345", m4SecureCookie, m4SecureToken, m4SecureSecret} {
		if strings.Contains(text, secret) {
			t.Fatalf("HAR 泄漏敏感值 %q", secret)
		}
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatal("HAR 未出现脱敏占位 [REDACTED]")
	}
	// AC-9 隔离：第二页请求不应出现在当前页 HAR。
	if strings.Contains(text, "form.html?har-other=1") {
		t.Fatal("第二页（未录制）的请求混入了当前页 HAR")
	}
	var doc pwcore.HAR
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析 HAR：%v", err)
	}
	var foundLarge, foundSecure, foundOOPIF, foundTiming bool
	for _, e := range doc.Log.Entries {
		var e = e
		if e.Time < 0 {
			t.Fatalf("条目 Time 非法：%+v", e)
		}
		if e.Timings.Wait >= 0 && e.Timings.Receive >= 0 && e.Timings.Send >= 0 {
			foundTiming = true
		}
		if strings.Contains(e.Request.URL, "/api/large") {
			foundLarge = true
			if !e.Truncated || e.OriginalSize < 1<<20 {
				t.Fatalf("/api/large 未标记截断：%+v", e)
			}
		}
		if strings.HasSuffix(e.Request.URL, "/secure") {
			foundSecure = true
			for _, h := range e.Request.Headers {
				if strings.EqualFold(h.Name, "Authorization") && strings.Contains(h.Value, "SECRET") {
					t.Fatalf("/secure 请求头未脱敏：%+v", h)
				}
			}
			if strings.Contains(e.Response.Content.Text, "SECRET") {
				t.Fatalf("/secure 响应体未脱敏：%s", e.Response.Content.Text)
			}
		}
		if strings.Contains(e.Request.URL, "localhost:") &&
			(strings.Contains(e.Request.URL, "/oopif-child.html") || strings.Contains(e.Request.URL, "/api/echo")) &&
			e.FrameID != "" {
			// 跨域 iframe 的子文档或子页内存请求至少有一条被 OOPIF session 录制，且带 frameId。
			foundOOPIF = true
		}
	}
	if !foundLarge || !foundSecure || !foundOOPIF || !foundTiming {
		t.Fatalf("HAR 缺少必要条目：large=%v secure=%v oopif=%v timing=%v", foundLarge, foundSecure, foundOOPIF, foundTiming)
	}
	_ = res.Validate()
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ---- AC-5：Mock / 改写 / 未匹配放行（/api/*） ----

func TestM4E2ERouteMockAndRewrite(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m4FixturePair(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	_, _, cRaw, p, err := m4NewCorePage(t, cfg, mainSrv.URL+"/api.html")
	if err != nil {
		t.Fatalf("初始化失败：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := p.Goto(ctx, mainSrv.URL+"/api.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto api.html: %v", err)
	}
	m4WaitJSState(t, p, "window.__apiState", "done", 20*time.Second)
	router := cRaw.(pwcore.Router)

	t.Run("mock-fulfill", func(t *testing.T) {
		rule := pwcore.RouteRule{
			Pattern: "**/api/data", Action: pwcore.RouteActionFulfill,
			Fulfill: &pwcore.FulfillOptions{
				ResponseCode: 202,
				Headers:      []pwcore.HARNameValue{{Name: "X-Mock", Value: "spec056"}},
				Body:         []byte(`{"mocked":true}`),
				ContentType:  "application/json",
				Delay:        150 * time.Millisecond,
			},
		}
		if err := router.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		res := m4Fetch(t, p, "/api/data", "cache: 'no-store'")
		if res["ok"] != true || res["status"] != float64(202) || res["mock"] != "spec056" || res["body"] != `{"mocked":true}` {
			t.Fatalf("Mock 应答异常：%+v", res)
		}
		if el, _ := res["elapsed"].(float64); el < 120 {
			t.Fatalf("Mock delay 150ms 未生效：elapsed=%v", el)
		}
	})

	t.Run("rewrite", func(t *testing.T) {
		rule := pwcore.RouteRule{
			Pattern: "**/api/data*", Action: pwcore.RouteActionContinue,
			Rewrite: &pwcore.RewriteOptions{
				URL:      "/api/echo",
				Method:   "POST",
				Headers:  []pwcore.HARNameValue{{Name: "X-Rewrite", Value: "r5"}},
				PostData: "rewritten=1",
			},
		}
		if err := router.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		res := m4Fetch(t, p, "/api/data?orig=1", "cache: 'no-store'")
		if res["ok"] != true || res["status"] != float64(200) {
			t.Fatalf("改写请求失败：%+v", res)
		}
		body, _ := res["body"].(string)
		var echo map[string]interface{}
		if err := json.Unmarshal([]byte(body), &echo); err != nil {
			t.Fatalf("改写响应非 JSON：%v body=%s", err, body)
		}
		if echo["method"] != "POST" || echo["body"] != "rewritten=1" {
			t.Fatalf("服务端未收到改写后的 method/body：%+v", echo)
		}
		hdrs, _ := echo["headers"].(map[string]interface{})
		if hdrs["X-Rewrite"] != "r5" {
			t.Fatalf("服务端未收到改写头：%+v", hdrs)
		}
	})

	t.Run("unmatched-passes", func(t *testing.T) {
		if err := router.AddRoute(ctx, pwcore.RouteRule{Pattern: "**/api/data", Action: pwcore.RouteActionBlock}); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		res := m4Fetch(t, p, "/favicon.ico", "cache: 'no-store'")
		if res["ok"] != true || res["status"] != float64(204) {
			t.Fatalf("未匹配请求应放行：%+v", res)
		}
	})
}

// ---- AC-6：HTTP Auth 正确/错误凭据 ----

func TestM4E2EAuthBasic(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m4FixturePair(t)

	t.Run("correct-credentials", func(t *testing.T) {
		cfg := e2eConfig()
		cfg.Mode = "interactive"
		_, _, cRaw, p, err := m4NewCorePage(t, cfg, mainSrv.URL+"/api.html")
		if err != nil {
			t.Fatalf("初始化失败：%v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		auth := cRaw.(pwcore.Authenticator)
		if err := auth.SetHTTPAuth(ctx, pwcore.AuthCredential{Username: "user", Password: "pass"}); err != nil {
			t.Fatalf("SetHTTPAuth: %v", err)
		}
		defer func() { _ = auth.ClearHTTPAuth(context.Background()) }()
		// JS 导航避免 CDP Page.navigate 与认证挑战交互阻塞。
		if err := p.EvalJS(ctx, "location.href='/auth/basic'", nil); err != nil {
			t.Fatalf("EvalJS 导航：%v", err)
		}
		m4WaitEval(t, p, "document.getElementById('protected') ? 'ok' : ''", 20*time.Second)
		var who string
		if err := p.EvalJS(ctx, "document.getElementById('who').textContent", &who); err != nil || who != "user" {
			t.Fatalf("受保护页面用户异常：%q err=%v", who, err)
		}
		res := m4Fetch(t, p, "/auth/check", "credentials: 'same-origin'")
		if res["ok"] != true || res["status"] != float64(200) || !strings.Contains(strings.TrimSpace(asString(res["body"])), `"ok":true`) {
			t.Fatalf("/auth/check 应 200：%+v", res)
		}
	})

	t.Run("wrong-credentials-default-401", func(t *testing.T) {
		cfg := e2eConfig()
		cfg.Mode = "interactive"
		_, _, cRaw, p, err := m4NewCorePage(t, cfg, mainSrv.URL+"/auth.html")
		if err != nil {
			t.Fatalf("初始化失败：%v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		auth := cRaw.(pwcore.Authenticator)
		if err := auth.SetHTTPAuth(ctx, pwcore.AuthCredential{Username: "user", Password: "wrong"}); err != nil {
			t.Fatalf("SetHTTPAuth: %v", err)
		}
		defer func() { _ = auth.ClearHTTPAuth(context.Background()) }()
		if err := p.EvalJS(ctx, "location.href='/auth/basic'", nil); err != nil {
			t.Fatalf("EvalJS 导航：%v", err)
		}
		// 错误凭据 3 次后放行 401，页面应显示 #need-auth 而不是挂死。
		m4WaitEval(t, p, "document.getElementById('need-auth') ? 'need-auth' : ''", 25*time.Second)
		if title := m4WaitEval(t, p, "document.title", 5*time.Second); !strings.Contains(title, "401") {
			t.Fatalf("401 页面标题异常：%q", title)
		}
	})
}

func asString(v interface{}) string {
	s, _ := v.(string)
	return s
}

// ---- AC-7：SW bypass/unregister 与离线/限速 ----

func TestM4E2EServiceWorkerAndEmulation(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m4FixturePair(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	_, _, cRaw, p, err := m4NewCorePage(t, cfg, mainSrv.URL+"/sw.html")
	if err != nil {
		t.Fatalf("初始化失败：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	emu := cRaw.(pwcore.NetworkEmulator)

	// 1) 注册 SW 并等待控制页面（skipWaiting + clients.claim）。
	if err := p.EvalJS(ctx, "document.getElementById('sw-register').click()", nil); err != nil {
		t.Fatalf("点击注册 SW：%v", err)
	}
	m4WaitJSState(t, p, "String(window.__swState)", "ok", 20*time.Second)
	m4WaitEval(t, p, "navigator.serviceWorker.ready.then(function(){return 'ready';})", 20*time.Second)
	// 重载确保当前页受 SW 控制。
	if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	m4WaitEval(t, p, "navigator.serviceWorker.controller ? 'controlled' : ''", 20*time.Second)
	if res := m4Fetch(t, p, "/sw-marker", "cache: 'no-store'"); res["ok"] != true || asString(res["body"]) != "sw-hit" {
		t.Fatalf("SW 控制下 /sw-marker 应返回 sw-hit：%+v", res)
	}

	// 2) bypass=true 绕过 SW → network-hit；恢复 false → sw-hit。
	if err := emu.SetBypassServiceWorker(ctx, true); err != nil {
		t.Fatalf("SetBypassServiceWorker(true): %v", err)
	}
	if res := m4Fetch(t, p, "/sw-marker", "cache: 'no-store'"); res["ok"] != true || asString(res["body"]) != "network-hit" {
		t.Fatalf("bypass=true 后应绕过 SW（network-hit）：%+v", res)
	}
	if err := emu.SetBypassServiceWorker(ctx, false); err != nil {
		t.Fatalf("SetBypassServiceWorker(false): %v", err)
	}
	if res := m4Fetch(t, p, "/sw-marker", "cache: 'no-store'"); res["ok"] != true || asString(res["body"]) != "sw-hit" {
		t.Fatalf("bypass=false 后应恢复 SW（sw-hit）：%+v", res)
	}

	// 3) unregister 后注册清空，重载不再被旧 SW 拦截。
	if err := emu.UnregisterServiceWorkers(ctx, mainSrv.URL+"/"); err != nil {
		t.Fatalf("UnregisterServiceWorkers: %v", err)
	}
	m4WaitEval(t, p, "navigator.serviceWorker.getRegistrations().then(function(rs){return rs.length===0?'empty':'';})", 15*time.Second)
	if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Reload after unregister: %v", err)
	}
	if res := m4Fetch(t, p, "/sw-marker", "cache: 'no-store'"); res["ok"] != true || asString(res["body"]) != "network-hit" {
		t.Fatalf("注销后 /sw-marker 应由网络应答：%+v", res)
	}

	// 4) offline 下请求失败可观察；恢复 neutral 后成功。
	if err := emu.SetNetworkConditions(ctx, pwcore.NetworkConditionsOffline); err != nil {
		t.Fatalf("SetNetworkConditions(offline): %v", err)
	}
	if res := m4Fetch(t, p, "/api/data", "cache: 'no-store'"); res["ok"] == true {
		t.Fatalf("offline 下 fetch 应失败：%+v", res)
	}
	if err := emu.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("ResetNetworkConditions: %v", err)
	}
	if res := m4Fetch(t, p, "/api/data", "cache: 'no-store'"); res["ok"] != true || res["status"] != float64(200) {
		t.Fatalf("恢复 neutral 后 fetch 应成功：%+v", res)
	}

	// 5) slow-3G 耗时明显增加；恢复 neutral 后恢复正常。
	if err := emu.SetNetworkConditions(ctx, pwcore.NetworkConditionsSlow3G); err != nil {
		t.Fatalf("SetNetworkConditions(slow-3g): %v", err)
	}
	slow := m4Fetch(t, p, "/api/large?size=100000", "cache: 'no-store'")
	if slow["ok"] != true {
		t.Fatalf("slow-3G 请求失败：%+v", slow)
	}
	slowElapsed, _ := slow["elapsed"].(float64)
	if slowElapsed < 1200 {
		t.Fatalf("slow-3G 耗时应在预设区间（>=1200ms），实际 %vms", slowElapsed)
	}
	if err := emu.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("ResetNetworkConditions 2: %v", err)
	}
	fast := m4Fetch(t, p, "/api/large?size=100000", "cache: 'no-store'")
	if fast["ok"] != true {
		t.Fatalf("neutral 请求失败：%+v", fast)
	}
	fastElapsed, _ := fast["elapsed"].(float64)
	if fastElapsed >= slowElapsed {
		t.Fatalf("neutral 后耗时应恢复（fast=%vms slow=%vms）", fastElapsed, slowElapsed)
	}
	// 自定义数值生效路径（单位转换）由假传输单测覆盖，这里做一次参数接受性验证。
	if err := emu.SetNetworkConditions(ctx, pwcore.NetworkConditions{Latency: 30 * time.Millisecond, DownloadThroughput: 100000, UploadThroughput: 100000}); err != nil {
		t.Fatalf("自定义条件：%v", err)
	}
	_ = emu.ResetNetworkConditions(ctx)

	// 6) 离线 longpoll 页面请求失败可观察（独立页，避免 SW 影响）。
	lp, err := cRaw.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage longpoll: %v", err)
	}
	lpPage := lp.(*page.Page)
	if err := lpPage.Goto(ctx, mainSrv.URL+"/longpoll.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto longpoll: %v", err)
	}
	if err := emu.SetNetworkConditions(ctx, pwcore.NetworkConditionsOffline); err != nil {
		t.Fatalf("offline longpoll: %v", err)
	}
	if res := m4Fetch(t, lpPage, "/form.html?offline-probe=1", "cache: 'no-store'"); res["ok"] == true {
		t.Fatalf("offline longpoll fetch 应失败：%+v", res)
	}
	if err := emu.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("reset longpoll: %v", err)
	}
}

// ---- AC-8：只读决策表 ----

func TestM4E2EReadOnlyPolicy(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m4FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "readonly"
	cfg.AllowedLocalPaths = []string{exportRoot}
	_, _, cRaw, p, err := m4NewCorePage(t, cfg, mainSrv.URL+"/api.html")
	if err != nil {
		t.Fatalf("初始化失败：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := p.Goto(ctx, mainSrv.URL+"/api.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto api.html: %v", err)
	}
	m4WaitJSState(t, p, "window.__apiState", "done", 20*time.Second)

	router := cRaw.(pwcore.Router)
	auth := cRaw.(pwcore.Authenticator)
	emu := cRaw.(pwcore.NetworkEmulator)
	har := any(p).(pwcore.HARRecorder)

	// R4 fulfill deny / R5 rewrite deny。
	assertCode(t, router.AddRoute(ctx, pwcore.RouteRule{
		Pattern: "**/api/data", Action: pwcore.RouteActionFulfill,
		Fulfill: &pwcore.FulfillOptions{ResponseCode: 200, Body: []byte("ok")},
	}), pwcore.CodeReadOnly, "R4 fulfill")
	assertCode(t, router.AddRoute(ctx, pwcore.RouteRule{
		Pattern: "**/api/data", Action: pwcore.RouteActionContinue,
		Rewrite: &pwcore.RewriteOptions{Method: "POST"},
	}), pwcore.CodeReadOnly, "R5 rewrite")
	// R3 allow / block 允许。
	if err := router.AddRoute(ctx, pwcore.RouteRule{Pattern: "**/api/blocked-only", Action: pwcore.RouteActionBlock}); err != nil {
		t.Fatalf("R3 block 应允许：%v", err)
	}
	if err := router.ClearRoutes(ctx); err != nil {
		t.Fatalf("ClearRoutes: %v", err)
	}
	// R6 auth deny；R7 unregister deny；R8 bypass=true deny；R9 offline deny；R10 throttle deny。
	assertCode(t, auth.SetHTTPAuth(ctx, pwcore.AuthCredential{Username: "u", Password: "p"}), pwcore.CodeReadOnly, "R6 auth")
	assertCode(t, emu.UnregisterServiceWorkers(ctx, mainSrv.URL+"/"), pwcore.CodeReadOnly, "R7 sw_unregister")
	assertCode(t, emu.SetBypassServiceWorker(ctx, true), pwcore.CodeReadOnly, "R8 sw_bypass")
	assertCode(t, emu.SetNetworkConditions(ctx, pwcore.NetworkConditionsOffline), pwcore.CodeReadOnly, "R9 offline")
	assertCode(t, emu.SetNetworkConditions(ctx, pwcore.NetworkConditionsSlow3G), pwcore.CodeReadOnly, "R10 throttle")
	// R11 恢复 neutral 允许。
	if err := emu.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("R11 reset 应允许：%v", err)
	}
	if err := emu.SetBypassServiceWorker(ctx, false); err != nil {
		t.Fatalf("R11 bypass=false 应允许：%v", err)
	}
	if err := emu.SetNetworkConditions(ctx, pwcore.NetworkConditions{}); err != nil {
		t.Fatalf("R11 neutral set 应允许：%v", err)
	}
	// R2 HAR 导出允许（被动产物）。
	if err := har.StartHAR(ctx, pwcore.HAROptions{MaxEntries: 200}); err != nil {
		t.Fatalf("R2 StartHAR 应允许：%v", err)
	}
	if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	m4WaitJSState(t, p, "window.__apiState", "done", 20*time.Second)
	if _, err := har.StopHAR(ctx); err != nil {
		t.Fatalf("R2 StopHAR 应允许：%v", err)
	}
	if res, err := har.ExportHAR(ctx, pwcore.HARExportOptions{Path: "m4-readonly.har"}); err != nil {
		t.Fatalf("R2 ExportHAR 应允许：%v err=%v", res, err)
	}
}
