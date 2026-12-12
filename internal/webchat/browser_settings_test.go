//go:build windows

package webchat

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

// SPEC-018 AC-1：设置页保存非法 engine 时直接报错并列出合法取值，
// 不静默回落 auto 让用户以为生效了；被拒绝时配置保持原样。
func TestBrowserSaveRejectsInvalidEngine(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.Browser.Engine = "auto"
	b := &Backend{cfg: cfg}

	_, err := b.browserSave(browserForm{Engine: "chromium108"})
	if err == nil {
		t.Fatal("engine=chromium108 应被拒绝")
	}
	for _, want := range []string{"chromium108", "chromium109", "webview2", "cdp_url"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误信息缺少 %q：%s", want, err)
		}
	}
	if cfg.Browser.Engine != "auto" {
		t.Fatalf("被拒绝的保存不应改写配置，Engine=%q", cfg.Browser.Engine)
	}
}
