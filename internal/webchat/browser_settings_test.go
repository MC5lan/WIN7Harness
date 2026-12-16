//go:build windows

package webchat

import (
	"encoding/json"
	"os"
	"reflect"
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

func TestBrowserSaveParsesAndPersistsAllowedLocalPaths(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	old := core.Get().Clone()
	t.Cleanup(func() { core.PublishConfig(old) })
	cfg := core.DefaultConfig()
	b := &Backend{cfg: cfg}

	st, err := b.browserSave(browserForm{
		Engine:                "auto",
		Mode:                  "readonly",
		AllowedLocalPathsText: "  C:\\allowed\\one  \r\n\r\n  D:\\allowed\\two  \n",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\allowed\one`, `D:\allowed\two`}
	if !reflect.DeepEqual(cfg.Browser.AllowedLocalPaths, want) {
		t.Fatalf("解析后的 AllowedLocalPaths=%v，期望 %v", cfg.Browser.AllowedLocalPaths, want)
	}
	if !reflect.DeepEqual(st.AllowedLocalPaths, want) {
		t.Fatalf("Status.AllowedLocalPaths=%v，期望 %v", st.AllowedLocalPaths, want)
	}
	raw, err := os.ReadFile(core.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	var disk core.Config
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(disk.Browser.AllowedLocalPaths, want) {
		t.Fatalf("落盘的 AllowedLocalPaths=%v，期望 %v", disk.Browser.AllowedLocalPaths, want)
	}

	st, err = b.browserSave(browserForm{
		Engine:                "auto",
		Mode:                  "readonly",
		AllowedLocalPathsText: " \r\n\t\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Browser.AllowedLocalPaths) != 0 || len(st.AllowedLocalPaths) != 0 {
		t.Fatalf("空文本应清空额外目录：config=%v status=%v", cfg.Browser.AllowedLocalPaths, st.AllowedLocalPaths)
	}
	raw, err = os.ReadFile(core.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	disk = core.Config{}
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if len(disk.Browser.AllowedLocalPaths) != 0 {
		t.Fatalf("空文本未清空落盘目录：%v", disk.Browser.AllowedLocalPaths)
	}
}
