//go:build windows

package webchat

import (
	"strings"
	"testing"
)

func TestRenderIndexHTMLInjectsSplitAssetsAndCSP(t *testing.T) {
	html := renderIndexHTML()
	if strings.Contains(html, "{{APP_CSS}}") || strings.Contains(html, "{{APP_JS}}") {
		t.Fatal("模板占位符没有被替换")
	}
	if !strings.Contains(html, "Content-Security-Policy") || !strings.Contains(html, "connect-src 'none'") {
		t.Fatal("页面缺少 CSP")
	}
	if strings.Contains(html, "unsafe-inline") {
		t.Fatal("CSP 不应再允许 unsafe-inline")
	}
	if strings.Contains(html, "'unsafe-eval'") {
		t.Fatal("CSP 不应再允许 unsafe-eval")
	}
	if !strings.Contains(html, `<style nonce="`) {
		t.Fatal("内联样式应使用 nonce")
	}
	if !strings.Contains(html, "script-src 'nonce-") || !strings.Contains(html, `<script nonce="`) {
		t.Fatal("内联启动脚本应使用 nonce")
	}
	if strings.Contains(html, "{{APP_NONCE}}") {
		t.Fatal("nonce 占位符没有被替换")
	}
	if strings.Contains(html, "{{APP_LOGO}}") {
		t.Fatal("logo 占位符没有被替换")
	}
	if !strings.Contains(html, `src="data:image/png;base64,`) {
		t.Fatal("品牌图标应以 data: URI 内联")
	}
	if !strings.Contains(html, `class="brand-logo"`) || !strings.Contains(html, `class="hero-logo"`) {
		t.Fatal("侧栏与空态应使用应用图标本体")
	}
	if strings.Contains(html, ` onclick="`) {
		t.Fatal("index.html 不应再保留内联 onclick")
	}
	// CSS 允许 `color-scheme: light` 带空格；只验证变量已被注入，不锁死格式。
	if !strings.Contains(html, "color-scheme: light") && !strings.Contains(html, "color-scheme:light") {
		t.Fatal("app.css 没有注入")
	}
	if !strings.Contains(html, "function onEvent") {
		t.Fatal("app.js 没有注入")
	}
	if len(html) < len(indexCSS)+len(indexJS) {
		t.Fatalf("渲染结果小于拆分资源总和：html=%d css=%d js=%d", len(html), len(indexCSS), len(indexJS))
	}
}

func TestUIPrefsSurviveNewPageWithoutChangingOriginPolicy(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	const k = "win7h.steer.mode"
	if e := saveUIPref(k, "queue"); e != nil {
		t.Fatal(e)
	}
	if e := saveUIPref("win7h.default.group", "</script>"); e != nil {
		t.Fatal(e)
	}
	html := renderIndexHTML()
	if !strings.Contains(html, `"win7h.steer.mode":"queue"`) || strings.Contains(html, `"win7h.default.group":"</script>"`) {
		t.Fatal("missing preference or unsafe embedding")
	}
	if e := saveUIPref("../unexpected", "x"); e == nil {
		t.Fatal("invalid preference accepted")
	}
	if e := saveUIPref(k, ""); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(initialUIPrefsJSON(), k) {
		t.Fatal("reset not persisted")
	}
}
