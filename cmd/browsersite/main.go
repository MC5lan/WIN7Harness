// Command browsersite 提供浏览器核心迭代所需的离线 fixture 站点（SPEC-017）。
//
// 两个 loopback 监听器分别提供同源页面与跨域页面，用于跨域 iframe / OOPIF
// 场景；所有页面只依赖本机，不访问外网。
//
// 用法：
//
//	go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081
//
// 页面清单见 testdata/browsersite/README.md。端口被占用或监听地址不是
// loopback 时直接报错退出，不做静默换端口——跨域 origin 变化会让 fixture
// 断言失效。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// 固定凭证只用于本地 fixture，不涉及任何真实账号。
const (
	fixtureUser     = "user"
	fixturePass     = "pass"
	authRealm       = `Basic realm="browsersite"`
	defaultDownload = 20 << 20 // 20MB，与 SPEC-017 声明的下载体积一致
	maxDownload     = 64 << 20
	maxUploadBytes  = 32 << 20
	maxStaticFile   = 4 << 20
	altOriginToken  = "{{ALT_ORIGIN}}"

	// 仅用于 fixture 敏感值端点的固定测试串（SPEC-056 脱敏断言，不含真实凭据）。
	secureAuthHeader  = "Bearer SECRET-AUTH-TOKEN-12345"
	secureCookieValue = "COOKIE-SECRET-7c1d9a"
	secureTokenValue  = "TOKEN-SECRET-4e8b2f"
	secureSecretValue = "SECRET-VALUE-91c3"

	defaultAPILarge = 1200 * 1024 // >1MiB，用于 HAR 响应体截断断言（SPEC-056 AC-4）
	maxAPILarge     = 4 << 20
)

// siteConfig 描述一个监听器看到的站点视图。跨域指向另一个监听器。
type siteConfig struct {
	Root      string
	AltOrigin string
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "同源监听地址（必须是 loopback）")
	alt := flag.String("alt", "127.0.0.1:18081", "跨域监听地址（必须是 loopback，供 oopif.html 使用）")
	root := flag.String("root", "", "静态页面目录，默认自动定位 testdata/browsersite")
	flag.Parse()

	if err := run(*addr, *alt, *root); err != nil {
		fmt.Fprintf(os.Stderr, "browsersite: %v\n", err)
		os.Exit(1)
	}
}

func run(addr, altAddr, rootFlag string) error {
	root, err := findRoot(rootFlag)
	if err != nil {
		return err
	}
	if err := checkLoopback(addr); err != nil {
		return fmt.Errorf("-addr %q: %w", addr, err)
	}
	if err := checkLoopback(altAddr); err != nil {
		return fmt.Errorf("-alt %q: %w", altAddr, err)
	}
	if addr == altAddr {
		return fmt.Errorf("-addr 与 -alt 不能相同（跨域场景需要两个 origin）")
	}

	primary, err := listen(addr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败（端口被占用？不会自动换端口）: %w", addr, err)
	}
	defer primary.Close()
	secondary, err := listen(altAddr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败（端口被占用？不会自动换端口）: %w", altAddr, err)
	}
	defer secondary.Close()

	// 用监听后的实际地址生成 origin：-addr/-alt 传 :0 时也能拿到真实端口。
	mainOrigin := "http://" + primary.Addr().String()
	altOrigin := crossSiteOrigin(primary.Addr().String(), secondary.Addr().String())

	servers := []*http.Server{
		{Handler: newHandler(siteConfig{Root: root, AltOrigin: altOrigin})},
		{Handler: newHandler(siteConfig{Root: root, AltOrigin: mainOrigin})},
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, len(servers))
	go func() { errCh <- serve(servers[0], primary) }()
	go func() { errCh <- serve(servers[1], secondary) }()

	fmt.Printf("browsersite: root=%s\n", root)
	fmt.Printf("  同源   %s/  （fixture 页面见 testdata/browsersite/README.md）\n", mainOrigin)
	fmt.Printf("  跨域   %s/  （oopif.html 的 iframe 目标）\n", altOrigin)
	fmt.Printf("  auth   %s/auth/basic  (%s/%s)\n", mainOrigin, fixtureUser, fixturePass)
	fmt.Printf("  echo   GET|POST %s/api/echo（回显 method/url/X-* 头/body，SPEC-052/056）\n", mainOrigin)
	fmt.Printf("  上传   POST %s/upload\n", mainOrigin)
	fmt.Printf("  下载   %s/download/big.bin?size=%d\n", mainOrigin, defaultDownload)
	fmt.Println("Ctrl+C 退出")

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(shutdownCtx)
	}
	return nil
}

func serve(s *http.Server, ln net.Listener) error {
	return s.Serve(ln)
}

// crossSiteOrigin keeps the fixture cross-site when both listeners use the
// same host. A different port alone changes the origin but not the site.
func crossSiteOrigin(primary, secondary string) string {
	mainHost, _, _ := net.SplitHostPort(primary)
	altHost, altPort, _ := net.SplitHostPort(secondary)
	if mainHost == altHost {
		switch altHost {
		case "127.0.0.1", "::", "::1", "0.0.0.0":
			altHost = "localhost"
		case "localhost":
			altHost = "127.0.0.1"
		}
	}
	return "http://" + net.JoinHostPort(altHost, altPort)
}

func listen(addr string) (net.Listener, error) {
	return net.Listen("tcp", addr)
}

// checkLoopback 拒绝非 loopback 监听，保证测试站不会被外部访问。
func checkLoopback(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("地址格式应为 host:port: %w", err)
	}
	if port == "" {
		return errors.New("缺少端口")
	}
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return nil
	}
	return fmt.Errorf("只允许 loopback 监听（127.0.0.1 / localhost / ::1），收到 %q", host)
}

// findRoot 定位 fixture 页面目录：显式目录 > 工作目录向上 > 可执行文件向上。
func findRoot(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if !isSiteRoot(abs) {
			return "", fmt.Errorf("%s 不是 fixture 页面目录（缺少 form.html）", abs)
		}
		return abs, nil
	}
	for _, start := range searchBases() {
		if root := walkUp(start, "testdata/browsersite"); root != "" {
			return root, nil
		}
	}
	return "", errors.New("找不到 testdata/browsersite，请用 -root 指定")
}

func searchBases() []string {
	bases := make([]string, 0, 2)
	if wd, err := os.Getwd(); err == nil {
		bases = append(bases, wd)
	}
	if exe, err := os.Executable(); err == nil {
		bases = append(bases, filepath.Dir(exe))
	}
	return bases
}

func walkUp(start, rel string) string {
	dir, err := filepath.Abs(start)
	if err != nil {
		return ""
	}
	for i := 0; i < 6; i++ {
		candidate := filepath.Join(dir, filepath.FromSlash(rel))
		if isSiteRoot(candidate) {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
	return ""
}

func isSiteRoot(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "form.html"))
	return err == nil && !st.IsDir()
}

// newHandler 组装一个监听器的全部路由。
func newHandler(cfg siteConfig) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/basic", handleAuthBasic)
	mux.HandleFunc("/auth/check", handleAuthCheck)
	mux.HandleFunc("/api/echo", handleAPIEcho)
	mux.HandleFunc("/api/", handleAPI)
	mux.HandleFunc("/m5/echo", handleM5Echo)
	mux.HandleFunc("/secure", handleSecure)
	mux.HandleFunc("/download/big.bin", handleDownload)
	mux.HandleFunc("/upload", handleUpload)
	mux.HandleFunc("/sw.js", handleServiceWorker)
	mux.HandleFunc("/sw-marker", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, "network-hit")
	})
	// 浏览器会自动请求 /favicon.ico；返回 204 避免控制台出现 404 噪音，
	// 否则 AC-1 的"控制台无报错"无法稳定成立。
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", staticHandler(cfg))
	return mux
}

// staticHandler 提供静态页面，并把 {{ALT_ORIGIN}} 替换成当前监听器视角下的跨域 origin。
func staticHandler(cfg siteConfig) http.HandlerFunc {
	dir := http.Dir(cfg.Root)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "只支持 GET/HEAD", http.StatusMethodNotAllowed)
			return
		}
		name := path.Clean("/" + r.URL.Path)
		f, err := dir.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		if st.Size() > maxStaticFile {
			http.Error(w, "页面文件超过 4MB 上限", http.StatusInternalServerError)
			return
		}
		data, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, "读取页面失败", http.StatusInternalServerError)
			return
		}
		if strings.HasSuffix(name, ".html") {
			data = bytes.ReplaceAll(data, []byte(altOriginToken), []byte(cfg.AltOrigin))
		}
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(data)
	}
}

func handleAuthBasic(w http.ResponseWriter, r *http.Request) {
	user, pass, ok := r.BasicAuth()
	if !ok || user != fixtureUser || pass != fixturePass {
		w.Header().Set("WWW-Authenticate", authRealm)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "<!doctype html><meta charset=\"utf-8\"><title>401</title><h1 id=\"need-auth\">需要登录</h1>\n")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, "<!doctype html><meta charset=\"utf-8\"><title>已登录</title><h1 id=\"protected\">受保护页面</h1><p id=\"who\">"+user+"</p>\n")
}

func handleAuthCheck(w http.ResponseWriter, r *http.Request) {
	user, pass, ok := r.BasicAuth()
	if !ok || user != fixtureUser || pass != fixturePass {
		w.Header().Set("WWW-Authenticate", authRealm)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"ok":true}`)
}

// handleAPIEcho 把收到的 method/url/自定义 X-* 头/postData 原样回显为 JSON
// （SPEC-052 真机冒烟与 SPEC-056 api fixture 套件的最小种子端点）。
//
// CORS 全开：跨域 iframe（oopif-child.html）内的请求可直接访问本端点。
func handleAPIEcho(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Test, X-Mock, X-Rewrite, X-Custom")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		http.Error(w, "只支持 GET/POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "读取请求体失败", http.StatusInternalServerError)
		return
	}
	// 只回显自定义 X-* 头，避免把 Cookie/Authorization 之类敏感头写进 fixture 响应。
	headers := map[string]string{}
	for name, values := range r.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-") {
			headers[name] = strings.Join(values, ",")
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"method":  r.Method,
		"url":     r.URL.String(),
		"headers": headers,
		"body":    string(body),
	})
}

// handleAPI 提供 /api/* JSON 端点（SPEC-056）：
//   - /api/data：GET/POST 返回 JSON 数据（POST 回显 body/method），供 Mock/改写/HAR body 断言
//   - /api/large?size=N：返回纯文本大响应体（默认 >1MiB），供 HAR 截断断言
func handleAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Test, X-Mock, X-Rewrite, X-Custom")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch strings.TrimSuffix(r.URL.Path, "/") {
	case "/api/data":
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST, OPTIONS")
			http.Error(w, "只支持 GET/POST", http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		headers := map[string]string{}
		for name, values := range r.Header {
			if strings.HasPrefix(strings.ToLower(name), "x-") {
				headers[name] = strings.Join(values, ",")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":      true,
			"source":  "browsersite",
			"method":  r.Method,
			"url":     r.URL.String(),
			"headers": headers,
			"body":    string(body),
			"items": []map[string]interface{}{
				{"id": 1, "name": "alpha"},
				{"id": 2, "name": "beta"},
			},
		})
	case "/api/large":
		size := int64(defaultAPILarge)
		if raw := r.URL.Query().Get("size"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 || n > maxAPILarge {
				http.Error(w, "size 非法（0..4MiB）", http.StatusBadRequest)
				return
			}
			size = n
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("L", int(size)))
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ok":false,"error":"unknown api fixture"}`)
	}
}

// handleM5Echo 回显请求头与请求体（SPEC-063），供 M5 仿真的
// User-Agent/Accept-Language/Cookie 等 HTTP 层断言使用。
func handleM5Echo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Test, X-M5")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		http.Error(w, "只支持 GET/POST", http.StatusMethodNotAllowed)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	headers := map[string]string{}
	for name, values := range r.Header {
		headers[strings.ToLower(name)] = strings.Join(values, ",")
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":      true,
		"method":  r.Method,
		"url":     r.RequestURI,
		"headers": headers,
		"body":    string(body),
	})
}

// handleSecure 是敏感字段 fixture（SPEC-056 AC-3）：请求需带 Authorization，
// 响应带 Set-Cookie 与 token/secret 字段，供 HAR 脱敏端到端断言零明文。
func handleSecure(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "只支持 GET/HEAD", http.StatusMethodNotAllowed)
		return
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="browsersite-secure"`)
		http.Error(w, "缺少 Authorization", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "session_secret", Value: secureCookieValue, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":         true,
		"user":       "fixture",
		"token":      secureTokenValue,
		"api_secret": secureSecretValue,
	})
}

func handleDownload(w http.ResponseWriter, r *http.Request) {
	size := int64(defaultDownload)
	if raw := r.URL.Query().Get("size"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			http.Error(w, "size 必须是非负整数", http.StatusBadRequest)
			return
		}
		size = n
	}
	if size > maxDownload {
		http.Error(w, "size 超过上限", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="big.bin"`)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	chunk := make([]byte, 64<<10)
	for i := range chunk {
		chunk[i] = byte('a' + i%26)
	}
	remaining := size
	for remaining > 0 {
		n := int64(len(chunk))
		if remaining < n {
			n = remaining
		}
		written, err := w.Write(chunk[:n])
		if err != nil {
			return
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		remaining -= int64(written)
	}
}

// handleUpload 回显文件名与字节数，供上传相关 fixture 断言。
func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "只支持 POST", http.StatusMethodNotAllowed)
		return
	}
	// ParseMultipartForm 的参数只是内存阈值，不是请求体上限；这里显式限制总大小。
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "上传超过 32MB 上限", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "解析 multipart 失败: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	type fileInfo struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	files := make([]fileInfo, 0, 4)
	for _, headers := range r.MultipartForm.File {
		for _, fh := range headers {
			files = append(files, fileInfo{Name: filepath.Base(fh.Filename), Size: fh.Size})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "files": files})
}

// handleServiceWorker 提供最小可注册的 Service Worker 脚本。
func handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `// browsersite fixture service worker
self.addEventListener('install', function () { self.skipWaiting(); });
self.addEventListener('activate', function (e) { e.waitUntil(self.clients.claim()); });
self.addEventListener('fetch', function (e) {
  // /sw-marker 由 SW 应答（sw-hit），绕过 SW 或注销后由网络应答（network-hit），供 SPEC-054/056 断言。
  if (new URL(e.request.url).pathname === '/sw-marker') {
    e.respondWith(new Response('sw-hit', { headers: { 'Content-Type': 'text/plain; charset=utf-8' } }));
  }
});
`)
}
