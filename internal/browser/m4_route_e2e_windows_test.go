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
)

// routeEchoHandler 与 cmd/browsersite 的 handleAPIEcho 语义一致（测试内联副本，
// 避免 internal/browser import cmd 包）：回显 method/url/X-* 头/body，CORS 全开。
func routeEchoHandler(w http.ResponseWriter, r *http.Request) {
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
	headers := map[string]string{}
	for name, values := range r.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-") {
			headers[name] = strings.Join(values, ",")
		}
	}
	out, err := json.Marshal(map[string]interface{}{
		"method":  r.Method,
		"url":     r.URL.String(),
		"headers": headers,
		"body":    string(body),
	})
	if err != nil {
		http.Error(w, "序列化失败", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// routeFixturePair 启动一对跨站 fixture 服务器：主站 127.0.0.1、副站 localhost
// （同机不同 host 即跨站，与 cmd/browsersite 的 crossSiteOrigin 口径一致），
// 提供 /api/echo、/favicon.ico 与 {{ALT_ORIGIN}} 注入的静态页，供路由真机冒烟使用。
func routeFixturePair(t *testing.T) (mainSrv, altSrv *httptest.Server) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "form.html")); err != nil {
		t.Fatalf("fixture 目录缺失：%v", err)
	}
	build := func(altOrigin string) http.Handler {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/echo", routeEchoHandler)
		mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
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
	altSrv = httptest.NewServer(build(""))
	t.Cleanup(altSrv.Close)
	_, altPort, _ := net.SplitHostPort(strings.TrimPrefix(altSrv.URL, "http://"))
	mainSrv = httptest.NewServer(build("http://localhost:" + altPort))
	t.Cleanup(mainSrv.Close)
	return mainSrv, altSrv
}

// TestM4RouteFixturePair 不依赖浏览器：先验证冒烟 fixture 对自身的行为
// （/api/echo 回显与 CORS、api.html 的 {{ALT_ORIGIN}} 注入指向跨站副站），
// 这样真机用例 SKIP 时 fixture 逻辑仍有确定证据。
func TestM4RouteFixturePair(t *testing.T) {
	mainSrv, altSrv := routeFixturePair(t)

	resp, err := http.Post(mainSrv.URL+"/api/echo", "text/plain", strings.NewReader("probe"))
	if err != nil {
		t.Fatalf("POST /api/echo: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/api/echo status=%d body=%s", resp.StatusCode, body)
	}
	if aco := resp.Header.Get("Access-Control-Allow-Origin"); aco != "*" {
		t.Fatalf("缺少 CORS 头：%q", aco)
	}
	var echoed map[string]interface{}
	if err := json.Unmarshal(body, &echoed); err != nil {
		t.Fatalf("解析回显 JSON 失败：%v body=%s", err, body)
	}
	if echoed["method"] != "POST" || echoed["body"] != "probe" {
		t.Fatalf("回显内容异常：%+v", echoed)
	}

	// 副站同样提供 /api/echo（OOPIF 子页请求自身 origin）。
	resp, err = http.Get(altSrv.URL + "/api/echo")
	if err != nil {
		t.Fatalf("GET 副站 /api/echo: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("副站 /api/echo status=%d", resp.StatusCode)
	}

	// api.html 的跨域 iframe 指向副站（跨站：主站 127.0.0.1 vs 副站 localhost 同端口不同 host）。
	resp, err = http.Get(mainSrv.URL + "/api.html")
	if err != nil {
		t.Fatalf("GET api.html: %v", err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	_, altPort, _ := net.SplitHostPort(strings.TrimPrefix(altSrv.URL, "http://"))
	if !strings.Contains(string(page), "http://localhost:"+altPort+"/oopif-child.html") {
		t.Fatalf("api.html 未注入副站 origin（期望 http://localhost:%s）", altPort)
	}
	if strings.Contains(string(page), "{{ALT_ORIGIN}}") {
		t.Fatalf("api.html 占位符未被替换")
	}
}

// TestM4RouteSmoke 是 SPEC-052 的最小真机冒烟：block/fulfill/改写/未匹配放行/
// context 扇出（第二 page + OOPIF）/动态只读降级。完整 M4 端到端回归归 SPEC-056。
func TestM4RouteSmoke(t *testing.T) {
	srv, _ := routeFixturePair(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine: %v", err)
	}
	cRaw, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer cRaw.Close(context.Background())
	router, ok := cRaw.(pwcore.Router)
	if !ok {
		t.Fatalf("Context 未实现 core.Router：%T", cRaw)
	}

	newPage := func(t *testing.T) *page.Page {
		cp, err := cRaw.NewPage(ctx, pwcore.PageOptions{})
		if err != nil {
			t.Fatalf("NewPage: %v", err)
		}
		p := cp.(*page.Page)
		if err := p.Goto(ctx, srv.URL+"/api.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("Goto api.html: %v", err)
		}
		return p
	}
	mainPage := newPage(t)

	// routeProbe 在页面上发起 fetch 并把结果写入 window.__routeProbe；
	// 返回轮询到的结果对象（fetch 失败记 error 字段）。t 必须传当前子测试。
	routeProbe := func(t *testing.T, p *page.Page, js string) map[string]interface{} {
		if err := p.EvalJS(ctx, js, nil); err != nil {
			t.Fatalf("EvalJS 启动探针失败：%v", err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			res := evalValue[map[string]interface{}](t, p, "window.__routeProbe")
			if res != nil {
				return res
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("探针未在期限内返回（15s）")
		return nil
	}
	// routeFetchJS 是标准探针脚本：按 method 发起 fetch，可选拦截响应头。
	routeFetchJS := func(method string) string {
		return `(function(){
  window.__routeProbe = null;
  fetch('/api/echo', { method: '` + method + `' }).then(function (r) {
    return r.text().then(function (b) {
      window.__routeProbe = { ok: true, status: r.status, mock: r.headers.get('X-Mock'), body: b };
    });
  }).catch(function (e) {
    window.__routeProbe = { ok: false, error: String(e) };
  });
})()`
	}

	// 1) block：命中规则的中断为页面可见失败。
	t.Run("block", func(t *testing.T) {
		if err := router.AddRoute(ctx, pwcore.RouteRule{Pattern: "**/api/echo", Action: pwcore.RouteActionBlock}); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		res := routeProbe(t, mainPage, routeFetchJS("POST"))
		if res["ok"] == true {
			t.Fatalf("block 后 fetch 应失败：%+v", res)
		}
	})

	// 2) fulfill/Mock：201 + 自定义头 + body + Delay 生效。
	t.Run("fulfill", func(t *testing.T) {
		rule := pwcore.RouteRule{
			Pattern: "**/api/echo", Action: pwcore.RouteActionFulfill,
			Fulfill: &pwcore.FulfillOptions{
				ResponseCode: 201,
				Headers:      []pwcore.HARNameValue{{Name: "X-Mock", Value: "yes"}},
				Body:         []byte(`{"mocked":true}`),
				Delay:        200 * time.Millisecond,
			},
		}
		if err := router.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		probe := `(function(){
  window.__routeProbe = null;
  var t0 = Date.now();
  fetch('/api/echo').then(function (r) {
    return r.text().then(function (b) {
      window.__routeElapsed = Date.now() - t0;
      window.__routeProbe = { ok: true, status: r.status, mock: r.headers.get('X-Mock'), body: b };
    });
  }).catch(function (e) {
    window.__routeProbe = { ok: false, error: String(e) };
  });
})()`
		res := routeProbe(t, mainPage, probe)
		if res["ok"] != true || res["status"] != float64(201) || res["mock"] != "yes" || res["body"] != `{"mocked":true}` {
			t.Fatalf("Mock 应答异常：%+v", res)
		}
		if elapsed := evalValue[float64](t, mainPage, "window.__routeElapsed||0"); elapsed < 150 {
			t.Fatalf("Delay 200ms 未生效，实际耗时 %vms", elapsed)
		}
	})

	// 3) 改写：method→POST、追加 X-Rewrite 头、替换 postData，服务端收到改写后请求。
	t.Run("rewrite", func(t *testing.T) {
		rule := pwcore.RouteRule{
			Pattern: "**/api/echo", Action: pwcore.RouteActionContinue,
			Rewrite: &pwcore.RewriteOptions{
				Method:   "POST",
				Headers:  []pwcore.HARNameValue{{Name: "X-Rewrite", Value: "1"}},
				PostData: `{"rewritten":true}`,
			},
		}
		if err := router.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		probe := `(function(){
  window.__routeProbe = null;
  fetch('/api/echo').then(function (r) {
    return r.json().then(function (j) { window.__routeProbe = { ok: true, echo: j }; });
  }).catch(function (e) { window.__routeProbe = { ok: false, error: String(e) }; });
})()`
		res := routeProbe(t, mainPage, probe)
		echo, _ := res["echo"].(map[string]interface{})
		if res["ok"] != true || echo == nil {
			t.Fatalf("改写请求失败：%+v", res)
		}
		if echo["method"] != "POST" || echo["body"] != `{"rewritten":true}` {
			t.Fatalf("服务端未收到改写后的 method/postData：%+v", echo)
		}
		echoHeaders, _ := echo["headers"].(map[string]interface{})
		if echoHeaders["X-Rewrite"] != "1" {
			t.Fatalf("服务端未收到 X-Rewrite 头：%+v", echoHeaders)
		}
	})

	// 4) 未匹配放行：规则只匹配 /api/echo，静态资源请求正常返回。
	t.Run("unmatched-passes", func(t *testing.T) {
		if err := router.AddRoute(ctx, pwcore.RouteRule{Pattern: "**/api/echo", Action: pwcore.RouteActionBlock}); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()
		probe := `(function(){
  window.__routeProbe = null;
  fetch('/favicon.ico').then(function (r) {
    window.__routeProbe = { ok: true, status: r.status };
  }).catch(function (e) { window.__routeProbe = { ok: false, error: String(e) }; });
})()`
		res := routeProbe(t, mainPage, probe)
		if res["ok"] != true || res["status"] != float64(204) {
			t.Fatalf("未匹配请求应正常放行（204）：%+v", res)
		}
	})

	// 5) context 级扇出：第二 page 与跨域 iframe（OOPIF）内请求命中同一规则。
	t.Run("context-fanout", func(t *testing.T) {
		rule := pwcore.RouteRule{
			Pattern: "**/api/echo", Action: pwcore.RouteActionFulfill,
			Fulfill: &pwcore.FulfillOptions{
				ResponseCode: 201,
				Headers:      []pwcore.HARNameValue{{Name: "X-Mock", Value: "yes"}},
				Body:         []byte(`{"mocked":true}`),
			},
		}
		if err := router.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() { _ = router.ClearRoutes(ctx) }()

		// 同 context 第二个 page：自动对齐 Fetch 拦截。
		second := newPage(t)
		res := routeProbe(t, second, routeFetchJS("GET"))
		if res["ok"] != true || res["status"] != float64(201) || res["mock"] != "yes" {
			t.Fatalf("第二 page 未命中 Mock 规则：%+v", res)
		}

		// 跨域 iframe（OOPIF session）：父页监听 postMessage，重载 iframe 触发子页 fetch。
		listen := `(function(){
  window.__oopifProbe = null;
  window.addEventListener('message', function (e) {
    if (e.data && e.data.type === 'w7h-child-echo') { window.__oopifProbe = e.data; }
  });
  var f = document.getElementById('cross-frame');
  f.src = f.src;
})()`
		if err := mainPage.EvalJS(ctx, listen, nil); err != nil {
			t.Fatalf("EvalJS 安装 OOPIF 监听失败：%v", err)
		}
		deadline := time.Now().Add(20 * time.Second)
		var oopif map[string]interface{}
		for time.Now().Before(deadline) {
			oopif = evalValue[map[string]interface{}](t, mainPage, "window.__oopifProbe")
			if oopif != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if oopif == nil {
			t.Fatalf("OOPIF 子页 postMessage 未在期限内到达（20s）")
		}
		if oopif["status"] != float64(201) || oopif["mock"] != "yes" {
			t.Fatalf("OOPIF 内请求未命中 Mock 规则：%+v", oopif)
		}
	})

	// 6) 动态只读降级：切 readonly 后 fulfill 降级为 block；切回 interactive 不还原。
	t.Run("dynamic-readonly-downgrade", func(t *testing.T) {
		rule := pwcore.RouteRule{
			Pattern: "**/api/echo", Action: pwcore.RouteActionFulfill,
			Fulfill: &pwcore.FulfillOptions{
				ResponseCode: 201,
				Headers:      []pwcore.HARNameValue{{Name: "X-Mock", Value: "yes"}},
				Body:         []byte(`{"mocked":true}`),
			},
		}
		if err := router.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
		defer func() {
			_ = router.ClearRoutes(ctx)
			eng.SetGuardPolicy(func() (string, bool, []string) { return "interactive", false, nil })
		}()

		// interactive 基线：Mock 生效。
		if res := routeProbe(t, mainPage, routeFetchJS("GET")); res["ok"] != true || res["status"] != float64(201) {
			t.Fatalf("interactive 下 Mock 应生效：%+v", res)
		}
		// 切只读：降级 block，页面观察到失败。
		eng.SetGuardPolicy(func() (string, bool, []string) { return "readonly", true, nil })
		if res := routeProbe(t, mainPage, routeFetchJS("GET")); res["ok"] == true {
			t.Fatalf("只读下 fulfill 规则应降级为 block：%+v", res)
		}
		// 切回 interactive：不自动还原（仍是 block）。
		eng.SetGuardPolicy(func() (string, bool, []string) { return "interactive", false, nil })
		if res := routeProbe(t, mainPage, routeFetchJS("GET")); res["ok"] == true {
			t.Fatalf("恢复交互后降级规则不应自动还原：%+v", res)
		}
	})
}
