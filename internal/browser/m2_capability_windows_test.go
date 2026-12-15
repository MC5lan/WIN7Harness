//go:build windows

package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/core"
)

// TestRealWebView2CapabilityBoundary 验证真实 WebView2 宿主仍可浏览普通页面，
// 但 M2 三类能力在 core 契约层立即返回 unsupported_capability。
// 依赖外部宿主/运行时，普通单测环境按 skip 处理。
func TestRealWebView2CapabilityBoundary(t *testing.T) {
	if strings.TrimSpace(os.Getenv("WIN7H_BROWSER_HOST_EXE")) == "" {
		t.Skip("set WIN7H_BROWSER_HOST_EXE to run real WebView2 capability boundary test")
	}
	if _, err := ResolveWebView2Runtime(); err != nil {
		t.Skipf("WebView2 runtime not available: %v", err)
	}

	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><button id="inner">inner</button>`))
	}))
	defer child.Close()
	u, err := url.Parse(child.URL)
	if err != nil {
		t.Fatal(err)
	}
	childURL := "http://localhost:" + u.Port() + "/child"

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html>
<title>webview2-boundary</title>
<button id="open" type="button">open</button>
<iframe id="cross" src="` + childURL + `"></iframe>
<div id="closed-host"></div>
<script>
var root = document.getElementById('closed-host').attachShadow({mode:'closed'});
root.innerHTML = '<button id="closed">closed</button>';
</script>`))
	}))
	defer main.Close()

	mgr := &Manager{stopIdle: make(chan struct{}), profileDirOverride: t.TempDir()}
	defer mgr.CloseAll()
	cfg := core.BrowserConfig{
		Enabled:        true,
		Engine:         "webview2",
		Mode:           "interactive",
		AllowedHosts:   []string{"127.0.0.1", "localhost"},
		IdleTimeoutSec: 60,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	eng, err := mgr.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine(webview2): %v", err)
	}
	if eng.Options().Capabilities != 0 {
		t.Fatalf("WebView2 不应声明 M2 能力，实际 %b", eng.Options().Capabilities)
	}

	if _, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true}); !pwcore.IsCode(err, pwcore.CodeUnsupported) ||
		!strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("WebView2 Context 隔离应返回 unsupported_capability + chromium109 说明，实际 %v", err)
	}

	def, err := eng.NewContext(ctx, pwcore.ContextOptions{})
	if err != nil {
		t.Fatalf("WebView2 默认 Context 应继续可用：%v", err)
	}
	defer func() { _ = def.Close(context.Background()) }()
	p, err := def.NewPage(ctx, pwcore.PageOptions{URL: main.URL, WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("WebView2 打开普通页面失败：%v", err)
	}
	if n, err := p.Locator("#open").Count(ctx); err != nil || n != 1 {
		t.Fatalf("WebView2 普通定位应可用，Count=%d err=%v", n, err)
	}

	if n, err := p.Locator("#closed").Count(ctx); err != nil || n != 0 {
		t.Fatalf("WebView2 普通零命中应返回 0，不误报能力缺失：Count=%d err=%v", n, err)
	}
	if _, err := p.Frame("#cross").Locator("#inner").Count(ctx); !pwcore.IsCode(err, pwcore.CodeUnsupported) ||
		!strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("WebView2 跨域 OOPIF 应返回 unsupported_capability + chromium109 说明，实际 %v", err)
	}
	if _, err := p.Locator("closed=#closed").Count(ctx); !pwcore.IsCode(err, pwcore.CodeUnsupported) ||
		!strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("WebView2 显式 closed shadow 应返回 unsupported_capability + chromium109 说明，实际 %v", err)
	}
}
