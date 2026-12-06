package tools

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestBrowserToolMetadataAndRegistration(t *testing.T) {
	for _, name := range []string{"browser_open", "browser_observe", "browser_act", "browser_tabs", "browser_close", "browser_export_table"} {
		if _, ok := Find(name); !ok {
			t.Fatalf("missing tool %s", name)
		}
		if IsPlanSafe(name) {
			t.Fatalf("%s should not be in planSafeTools", name)
		}
	}
	if !IsReadOnly("browser_open") || !IsReadOnly("browser_observe") || !IsReadOnly("browser_tabs") || !IsReadOnly("browser_close") {
		t.Fatal("read-only browser tools must be marked ReadOnly")
	}
	if IsReadOnly("browser_act") || IsReadOnly("browser_export_table") {
		t.Fatal("browser_act and browser_export_table must not be marked ReadOnly")
	}
}

func TestBrowserOpenRejectsDisabledOrUnlisted(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.Browser.Enabled = false
	core.PublishConfig(cfg)

	_, err := runBrowserOpen(&Context{}, map[string]interface{}{"url": "http://oa.corp.local"})
	if err == nil || !strings.Contains(err.Error(), "尚未启用") {
		t.Fatalf("expected disabled error, got %v", err)
	}

	cfg.Browser.Enabled = true
	cfg.Browser.AllowedHosts = []string{"oa.corp.local"}
	core.PublishConfig(cfg)

	_, err = runBrowserOpen(&Context{}, map[string]interface{}{"url": "https://www.baidu.com"})
	if err == nil || !strings.Contains(err.Error(), "白名单") {
		t.Fatalf("expected allowlist error, got %v", err)
	}
}
