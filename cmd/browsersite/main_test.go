package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pages 是 fixture 页面（含 SPEC-040 的 context.html、SPEC-047 的 sensitive.html、SPEC-049 的 api.html）；oopif-child.html 是 iframe 子资源，不计入。
var pages = []string{
	"form.html", "multipart.html", "download.html", "pdf.html", "screenshot.html", "shadow.html",
	"oopif.html", "slow.html", "animated.html", "blocked.html", "auth.html",
	"sw.html", "canvas.html", "popup.html", "dialog.html", "table.html",
	"frame.html", "longpoll.html", "context.html", "sensitive.html", "api.html", "secure.html", "emulation.html",
	"trace.html", "visual.html", "screencast.html",
}

func siteRoot(t *testing.T) string {
	t.Helper()
	root, err := findRoot("")
	if err != nil {
		t.Fatalf("findRoot: %v", err)
	}
	return root
}

func newTestHandler(t *testing.T, altOrigin string) http.Handler {
	t.Helper()
	return newHandler(siteConfig{Root: siteRoot(t), AltOrigin: altOrigin})
}

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestAllPagesServed(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	for _, page := range pages {
		rec := get(t, h, "/"+page)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status=%d body=%q", page, rec.Code, rec.Body.String())
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: content-type=%q", page, ct)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("%s: 空页面", page)
		}
	}
}

func TestCrossSiteOrigin(t *testing.T) {
	for _, tc := range []struct{ primary, alt, want string }{
		{"127.0.0.1:18080", "127.0.0.1:18081", "http://localhost:18081"},
		{"[::1]:18080", "[::1]:18081", "http://localhost:18081"},
		{"localhost:18080", "localhost:18081", "http://127.0.0.1:18081"},
		{"0.0.0.0:18080", "0.0.0.0:18081", "http://localhost:18081"},
		{"[::]:18080", "[::]:18081", "http://localhost:18081"},
		{"127.0.0.1:18080", "[::1]:18081", "http://[::1]:18081"},
	} {
		if got := crossSiteOrigin(tc.primary, tc.alt); got != tc.want {
			t.Errorf("crossSiteOrigin(%q,%q)=%q, want %q", tc.primary, tc.alt, got, tc.want)
		}
	}
}

func TestOOPIFPageRewritesAltOrigin(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	body := get(t, h, "/oopif.html").Body.String()
	if !strings.Contains(body, "http://127.0.0.1:18081/oopif-child.html") {
		t.Fatalf("跨域 origin 未注入: %s", body)
	}
	if strings.Contains(body, altOriginToken) {
		t.Fatalf("占位符未被替换: %s", body)
	}
}

func TestShadowPageHasOpenAndClosedRoots(t *testing.T) {
	body := get(t, newTestHandler(t, "http://127.0.0.1:18081"), "/shadow.html").Body.String()
	for _, want := range []string{"mode: 'open'", "mode: 'closed'", "shadow-open-btn", "shadow-closed-btn"} {
		if !strings.Contains(body, want) {
			t.Errorf("shadow.html 缺少 %q", want)
		}
	}
}

func TestAuthBasic(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")

	rec := get(t, h, "/auth/basic")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("无凭据应 401，实际 %d", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); !strings.Contains(got, "Basic") {
		t.Fatalf("缺少 WWW-Authenticate: %q", got)
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/basic", nil)
	req.SetBasicAuth(fixtureUser, fixturePass)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确凭据应 200，实际 %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `id="protected"`) {
		t.Fatalf("受保护页内容缺失: %s", rec.Body.String())
	}
}

func TestAuthCheck(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	if rec := get(t, h, "/auth/check"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("无凭据应 401，实际 %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/auth/check", nil)
	req.SetBasicAuth(fixtureUser, fixturePass)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("带凭据应 200，实际 %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"ok":true}` {
		t.Fatalf("响应体异常: %q", rec.Body.String())
	}
}

func TestAPIFixtureEndpoints(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")

	rec := get(t, h, "/api/data")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("GET /api/data status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("/api/data 缺少 CORS 头")
	}
	var out map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析 /api/data JSON 失败：%v body=%s", err, rec.Body.String())
	}
	items, _ := out["items"].([]interface{})
	if out["ok"] != true || out["source"] != "browsersite" || len(items) != 2 {
		t.Fatalf("/api/data 响应形态异常：%+v", out)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/data", strings.NewReader("payload=1"))
	req.Header.Set("X-Test", "v")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/data status=%d body=%s", rec.Code, rec.Body.String())
	}
	out = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析 POST /api/data 失败：%v", err)
	}
	if out["method"] != "POST" || out["body"] != "payload=1" {
		t.Fatalf("POST /api/data 回显异常：%+v", out)
	}
	hdrs, _ := out["headers"].(map[string]interface{})
	if hdrs["X-Test"] != "v" {
		t.Fatalf("POST /api/data 未回显 X-Test：%+v", out)
	}

	// OPTIONS 预检 204；未知端点 404 JSON。
	req = httptest.NewRequest(http.MethodOptions, "/api/data", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /api/data 应 204，实际 %d", rec.Code)
	}
	if rec := get(t, h, "/api/not-exist"); rec.Code != http.StatusNotFound {
		t.Fatalf("未知 /api 端点应 404，实际 %d", rec.Code)
	}

	rec = get(t, h, "/api/large?size=4096")
	if rec.Code != http.StatusOK || rec.Body.Len() != 4096 {
		t.Fatalf("/api/large 应返回 4096 字节，实际 status=%d len=%d", rec.Code, rec.Body.Len())
	}
	if rec := get(t, h, "/api/large?size=99999999"); rec.Code != http.StatusBadRequest {
		t.Fatalf("/api/large 超限应 400，实际 %d", rec.Code)
	}
}

func TestSecureFixtureEndpoint(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")

	// 缺 Authorization → 401。
	if rec := get(t, h, "/secure"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("无 Authorization 应 401，实际 %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/secure", nil)
	req.Header.Set("Authorization", secureAuthHeader)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/secure status=%d body=%s", rec.Code, rec.Body.String())
	}
	var cookies []*http.Cookie
	for _, sc := range rec.Result().Cookies() {
		cookies = append(cookies, sc)
	}
	foundCookie := false
	for _, c := range cookies {
		if c.Name == "session_secret" && c.Value == secureCookieValue {
			foundCookie = true
		}
	}
	if !foundCookie {
		t.Fatalf("/secure 缺少 Set-Cookie session_secret：%+v", cookies)
	}
	body := rec.Body.String()
	for _, want := range []string{secureTokenValue, secureSecretValue} {
		if !strings.Contains(body, want) {
			t.Fatalf("/secure 响应缺少敏感测试字段 %q：%s", want, body)
		}
	}
	page := get(t, h, "/secure.html").Body.String()
	for _, want := range []string{"/secure", secureAuthHeader} {
		if !strings.Contains(page, want) {
			t.Fatalf("secure.html 缺少 %q", want)
		}
	}
}

func TestUploadEchoFiles(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range map[string]string{"one": "abc", "two": "0123456789"} {
		fw, err := mw.CreateFormFile(name, name+".txt")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("mw.Close: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var out struct {
		OK    bool `json:"ok"`
		Files []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析 JSON 失败: %v body=%s", err, rec.Body.String())
	}
	if !out.OK || len(out.Files) != 2 {
		t.Fatalf("回显异常: %+v", out)
	}
	sizes := map[string]int64{}
	for _, f := range out.Files {
		sizes[f.Name] = f.Size
	}
	if sizes["one.txt"] != 3 || sizes["two.txt"] != 10 {
		t.Fatalf("文件大小回显错误: %+v", sizes)
	}
}

func TestUploadRejectsGet(t *testing.T) {
	if rec := get(t, newTestHandler(t, "http://127.0.0.1:18081"), "/upload"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /upload 应 405，实际 %d", rec.Code)
	}
}

func TestUploadRejectsOversize(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")

	// 构造一个合法的 multipart 表单，文件部分刚好超过 maxUploadBytes。
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("big", "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte("a"), 1<<20)
	for remaining := maxUploadBytes + 1; remaining > 0; {
		n := len(chunk)
		if remaining < n {
			n = remaining
		}
		if _, err := fw.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		remaining -= n
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/upload", bytes.NewReader(buf.Bytes()))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超限上传应 413，实际 %d body=%q", rec.Code, truncate(rec.Body.String(), 120))
	}
}

func TestDownloadExactSize(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	rec := get(t, h, "/download/big.bin?size=4096")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if rec.Body.Len() != 4096 {
		t.Fatalf("应为 4096 字节，实际 %d", rec.Body.Len())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "big.bin") {
		t.Fatalf("Content-Disposition 异常: %q", cd)
	}
}

func TestDownloadDeclaredDefaultMatchesFixture(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	rec := get(t, h, "/download/big.bin")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if int64(rec.Body.Len()) != defaultDownload {
		t.Fatalf("默认下载应为 %d 字节，实际 %d", defaultDownload, rec.Body.Len())
	}
	body := get(t, h, "/download.html").Body.String()
	if !strings.Contains(body, "20971520") {
		t.Fatalf("download.html 声明的体积与默认值不一致")
	}
}

func TestDownloadRejectsOversizeAndBadSize(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	if rec := get(t, h, "/download/big.bin?size=99999999999"); rec.Code != http.StatusBadRequest {
		t.Fatalf("超上限应 400，实际 %d", rec.Code)
	}
	if rec := get(t, h, "/download/big.bin?size=abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 size 应 400，实际 %d", rec.Code)
	}
}

func TestFaviconHasNoNoise(t *testing.T) {
	rec := get(t, newTestHandler(t, "http://127.0.0.1:18081"), "/favicon.ico")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("favicon 应 204，实际 %d", rec.Code)
	}
}

// SPEC-052/056 的 /api/echo：回显 method/url/X-* 头/postData，CORS 允许跨源。
func TestM5EchoEndpoint(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	req := httptest.NewRequest(http.MethodGet, "/m5/echo?from=m5", nil)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("User-Agent", "M5E2E-UA/1.0")
	req.Header.Set("Cookie", "w7h_m5_sid=abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /m5/echo status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS 头缺失：%v", rec.Header())
	}
	var doc struct {
		OK      bool              `json:"ok"`
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("解析 /m5/echo：%v", err)
	}
	if !doc.OK || doc.Method != "GET" || doc.URL != "/m5/echo?from=m5" ||
		doc.Headers["accept-language"] != "zh-CN,zh;q=0.9" || doc.Headers["user-agent"] != "M5E2E-UA/1.0" ||
		doc.Headers["cookie"] != "w7h_m5_sid=abc" {
		t.Fatalf("/m5/echo 回显异常：%+v", doc)
	}

	// POST 回显 body；OPTIONS 204；非法方法 405。
	post := httptest.NewRequest(http.MethodPost, "/m5/echo", strings.NewReader("hello-m5"))
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, post)
	if postRec.Code != http.StatusOK || !strings.Contains(postRec.Body.String(), `"body":"hello-m5"`) {
		t.Fatalf("POST /m5/echo 异常：%d %s", postRec.Code, postRec.Body.String())
	}
	opt := httptest.NewRequest(http.MethodOptions, "/m5/echo", nil)
	optRec := httptest.NewRecorder()
	h.ServeHTTP(optRec, opt)
	if optRec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /m5/echo status=%d", optRec.Code)
	}
	put := httptest.NewRequest(http.MethodPut, "/m5/echo", nil)
	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, put)
	if putRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT /m5/echo status=%d", putRec.Code)
	}
}

func TestEmulationFixturePage(t *testing.T) {
	body := get(t, newTestHandler(t, "http://127.0.0.1:18081"), "/emulation.html").Body.String()
	for _, want := range []string{"name=\"viewport\"", "__emuState", "__emuRefresh", "__emuGeo", "__emuPermission"} {
		if !strings.Contains(body, want) {
			t.Fatalf("emulation.html 缺少 %q", want)
		}
	}
}

func TestAPIEcho(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")

	// GET：回显 method 与 url。
	rec := get(t, h, "/api/echo")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/echo status=%d body=%q", rec.Code, rec.Body.String())
	}
	if aco := rec.Header().Get("Access-Control-Allow-Origin"); aco != "*" {
		t.Fatalf("缺少 CORS 头: %q", aco)
	}
	var got struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析 JSON 失败: %v body=%s", err, rec.Body.String())
	}
	if got.Method != "GET" || got.URL != "/api/echo" || got.Body != "" {
		t.Fatalf("GET 回显异常: %+v", got)
	}

	// POST：回显自定义 X-* 头与 postData。
	req := httptest.NewRequest(http.MethodPost, "/api/echo", strings.NewReader(`{"rewritten":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Rewrite", "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/echo status=%d body=%q", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析 JSON 失败: %v body=%s", err, rec.Body.String())
	}
	if got.Method != "POST" || got.Body != `{"rewritten":true}` {
		t.Fatalf("POST 回显异常: %+v", got)
	}
	if got.Headers["X-Rewrite"] != "1" {
		t.Fatalf("X-Rewrite 头未回显: %+v", got.Headers)
	}

	// OPTIONS 预检：204 + CORS 头。
	req = httptest.NewRequest(http.MethodOptions, "/api/echo", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS 预检应 204，实际 %d", rec.Code)
	}
	if aco := rec.Header().Get("Access-Control-Allow-Origin"); aco != "*" {
		t.Fatalf("预检缺少 CORS 头: %q", aco)
	}

	// 其它方法 405。
	req = httptest.NewRequest(http.MethodDelete, "/api/echo", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE 应 405，实际 %d", rec.Code)
	}
}

func TestStaticRejectsTraversalAndMethods(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	// ServeMux 会对含 ".." 的路径先做 301 清洗，其后仍落到 404；
	// 关键断言是"不泄漏 root 之外的文件内容"。
	for _, target := range []string{"/../go.mod", "/..%2F..%2Fgo.mod", "/missing.html"} {
		rec := get(t, h, target)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMovedPermanently {
			t.Errorf("%s 应 404/301，实际 %d", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "module win7harness") {
			t.Errorf("%s 泄漏了仓库文件内容", target)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/form.html", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST 静态页应 405，实际 %d", rec.Code)
	}
}

func TestStaticRejectsOversize(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "form.html"), []byte("<!doctype html><title>ok</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.html"), bytes.Repeat([]byte("a"), maxStaticFile+1), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHandler(siteConfig{Root: dir, AltOrigin: "http://127.0.0.1:18081"})
	if rec := get(t, h, "/big.html"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("超 4MB 静态文件应 500，实际 %d", rec.Code)
	}
}

func TestCheckLoopback(t *testing.T) {
	ok := []string{"127.0.0.1:18080", "localhost:18080", "[::1]:18080", "127.0.0.1:0"}
	for _, addr := range ok {
		if err := checkLoopback(addr); err != nil {
			t.Errorf("%s 应允许: %v", addr, err)
		}
	}
	bad := []string{"0.0.0.0:18080", ":18080", "192.168.1.10:18080", "example.com:80", "127.0.0.1"}
	for _, addr := range bad {
		if err := checkLoopback(addr); err == nil {
			t.Errorf("%s 应拒绝", addr)
		}
	}
}

func TestRunRejectsBadArgsBeforeListening(t *testing.T) {
	if err := run("127.0.0.1:18080", "127.0.0.1:18080", ""); err == nil {
		t.Fatal("相同地址应报错")
	}
	if err := run("0.0.0.0:18080", "127.0.0.1:18081", ""); err == nil {
		t.Fatal("非 loopback 应报错")
	}
	if err := run("127.0.0.1:18080", "127.0.0.1:18081", filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("不存在的 root 应报错")
	}
}

// AC-7：测试站页面不得引用外网资源。
func TestPagesHaveNoExternalResources(t *testing.T) {
	root := siteRoot(t)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	checked := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		checked++
		data, err := os.ReadFile(filepath.Join(root, e.Name()))
		if err != nil {
			t.Fatalf("读取 %s: %v", e.Name(), err)
		}
		text := string(data)
		for _, scheme := range []string{"http://", "https://"} {
			rest := text
			for {
				idx := strings.Index(rest, scheme)
				if idx < 0 {
					break
				}
				tail := rest[idx:]
				if !strings.HasPrefix(tail, "http://127.0.0.1") &&
					!strings.HasPrefix(tail, "https://127.0.0.1") &&
					!strings.HasPrefix(tail, "http://localhost") &&
					!strings.HasPrefix(tail, "https://localhost") {
					t.Errorf("%s 引用了外部资源: %s", e.Name(), truncate(tail, 80))
				}
				rest = tail[len(scheme):]
			}
		}
	}
	if checked != len(pages)+1 { // 17 页 + oopif-child.html
		t.Fatalf("预期检查 %d 个页面，实际 %d", len(pages)+1, checked)
	}
}

func TestTablePageShape(t *testing.T) {
	body := get(t, newTestHandler(t, "http://127.0.0.1:18081"), "/table.html").Body.String()
	for _, want := range []string{`<table id="bugs"`, "<thead>", "<tbody>", "下一页", "BUG-001", "BUG-005"} {
		if !strings.Contains(body, want) {
			t.Errorf("table.html 缺少 %q", want)
		}
	}
	rows := strings.Count(body, "<tr>")
	if rows < 6 { // 1 表头 + 5 数据
		t.Errorf("table.html 数据行不足: <tr> 计数 %d", rows)
	}
}

func TestTimingFixturesUseDeclaredNumbers(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	if body := get(t, h, "/slow.html").Body.String(); !strings.Contains(body, "1500") {
		t.Error("slow.html 未使用 1500ms 延迟")
	}
	if body := get(t, h, "/animated.html").Body.String(); !strings.Contains(body, "800ms") {
		t.Error("animated.html 未使用 800ms 动画")
	}
	if body := get(t, h, "/blocked.html").Body.String(); !strings.Contains(body, "__removeOverlay") {
		t.Error("blocked.html 未暴露遮罩移除入口")
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func TestM6FixturePages(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:18081")
	for page, wants := range map[string][]string{
		"trace.html":      {`id="trace-action"`, "TRACE-PASSWORD-SECRET-M6", "TRACE-CONSOLE-SECRET-M6", "/m5/echo?token=TRACE-URL-SECRET-M6"},
		"visual.html":     {`id="visual-target"`, `id="visual-mark"`, "__visualShift", "__visualReady"},
		"screencast.html": {`id="sc-box"`, "__scDone", "__scFrames", "requestAnimationFrame"},
	} {
		rec := get(t, h, "/"+page)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d", page, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Fatalf("%s 缺少 %q", page, want)
			}
		}
		for _, external := range []string{"http://", "https://", "//cdn"} {
			if strings.Contains(body, external) {
				t.Fatalf("%s 不应引用外网资源 %q", page, external)
			}
		}
	}
}
