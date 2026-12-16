package tools

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestBrowserToolMetadataAndRegistration(t *testing.T) {
	for _, name := range []string{"browser_open", "browser_observe", "browser_act", "browser_tabs", "browser_close", "browser_export_table", "browser_downloads"} {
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
	if IsReadOnly("browser_act") || IsReadOnly("browser_export_table") || IsReadOnly("browser_downloads") {
		t.Fatal("browser_act, browser_export_table and browser_downloads must not be marked ReadOnly")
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

func TestTrustedUNCAndOfflineWebSearch(t *testing.T) {
	if !isTrustedUNC(`\\vmware-host\Shared Folders\proj\a.go`, []string{`\\vmware-host\Shared Folders`}) {
		t.Fatal("expected trusted UNC prefix to match")
	}
	if isTrustedUNC(`\\vmware-host\Shared Folders2\a.go`, []string{`\\vmware-host\Shared Folders`}) {
		t.Fatal("expected prefix boundary to reject sibling share")
	}
	cfg := core.DefaultConfig()
	cfg.OfflineMode = true
	core.PublishConfig(cfg)
	defer core.PublishConfig(core.DefaultConfig())

	if _, err := runWebSearch(&Context{}, map[string]interface{}{"query": "golang"}); err == nil || !strings.Contains(err.Error(), "离线") {
		t.Fatalf("expected offline error, got %v", err)
	}
}
