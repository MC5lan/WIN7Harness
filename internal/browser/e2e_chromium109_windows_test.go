//go:build windows

package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/chromium"
	"win7harness/internal/core"
)

// SPEC-018 端到端：engine=chromium109 能真正拉起内置 109 并跑通 Open/Observe。
// 机器上没有 109 运行时（未跑 fetch/stage）时自动跳过，不会让 CI 变红。
// 用独立 Manager + 临时 profile：不碰用户真实登录态，也不与运行中的主程序抢 profile 锁。
func TestRealChromium109Open(t *testing.T) {
	if _, err := chromium.Resolve(chromium109Options("")); err != nil {
		if os.Getenv("W7H_REQUIRE_BROWSER") == "1" {
			t.Fatalf("W7H_REQUIRE_BROWSER=1 但 Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
		}
		t.Skipf("Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>109 引擎冒烟</title></head><body>
<h1>Chromium 109 引擎</h1>
<table><thead><tr><th>单号</th><th>事项</th></tr></thead>
<tbody><tr><td>SPEC-018</td><td>engine=chromium109</td></tr></tbody></table>
</body></html>`))
	}))
	defer srv.Close()

	cfg := core.BrowserConfig{
		Enabled:        true,
		Engine:         "chromium109",
		Mode:           "readonly",
		AllowedHosts:   []string{"127.0.0.1"},
		IdleTimeoutSec: 120,
	}

	mgr := &Manager{stopIdle: make(chan struct{}), profileDirOverride: t.TempDir()}
	defer mgr.CloseAutomation()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	openRes, err := mgr.Open(ctx, cfg, srv.URL+"/")
	if err != nil {
		t.Fatalf("engine=chromium109 打开页面失败: %v", err)
	}
	if !strings.Contains(openRes.Title, "109 引擎冒烟") {
		t.Fatalf("标题不符：%q", openRes.Title)
	}

	obs, err := mgr.Observe(ctx, cfg, ObserveOptions{IncludeText: true, IncludeTables: true, MaxChars: 8000}, false)
	if err != nil {
		t.Fatalf("Observe 失败: %v", err)
	}
	if !strings.Contains(obs.Text, "SPEC-018") {
		t.Fatalf("正文缺少表格内容：\n%s", obs.Text)
	}

	// Status.EngineDetected 应显示解析到的 109 绝对路径。
	if got := mgr.Status(cfg).EngineDetected; !strings.Contains(got, "Chromium 109") || !strings.Contains(got, "chrome.exe") {
		t.Fatalf("EngineDetected=%q，应包含 Chromium 109 与绝对路径", got)
	}
}
