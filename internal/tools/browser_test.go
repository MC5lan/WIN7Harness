package tools

import (
	"crypto/sha256"
	"fmt"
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

// SPEC-039 AC-1：迁移前后四个旧工具（以及 open/observe/act）的名称与
// 参数 schema 必须逐字节保持不变；工具结果结构仍由原 Run 返回值承载。
func TestBrowserLegacyToolSchemasUnchanged(t *testing.T) {
	want := map[string]string{
		"browser_open":         "91f28f46d2f864d579670eb9aaf10c15f677b4e00cc19722d102dacac2f5331c",
		"browser_observe":      "7f9b88f207341e95fb22dead147c2ca346c86c7d10c1e7314b51b30c21e79236",
		"browser_act":          "38d20ed18946b60f52e245a26432806e3b401f3339ee02a41a7dcbb86fc876d6",
		"browser_tabs":         "3e6c75878a6c2186f1c72b4082b387db1a655fc504d1e5ebad9c013dbc9f2753",
		"browser_close":        "3c151da23e9b34c916b60c7c5abb82dcb513e4cdb6899726dc512b23c46e1a9c",
		"browser_export_table": "d27491fd61cb91212ddd3214041035a3406083480439b87ee32d39ad0a795de6",
		"browser_downloads":    "cd9c17993c57e11f0873757e2037da2963fd4b0cc6d7aa87cb292a5a9c6ec978",
	}
	for name, hash := range want {
		tool, ok := Find(name)
		if !ok {
			t.Fatalf("missing tool %s", name)
		}
		got := fmt.Sprintf("%x", sha256.Sum256([]byte(tool.Schema)))
		if got != hash {
			t.Fatalf("%s schema 发生变化：got=%s want=%s", name, got, hash)
		}
	}
}

func TestBrowserDownloadsRejectsUnknownAction(t *testing.T) {
	res, err := runBrowserDownloads(&Context{}, map[string]interface{}{"action": "remove"})
	if err == nil || !strings.Contains(err.Error(), "不支持的 action：remove") {
		t.Fatalf("未知 action 应保持原错误：res=%+v err=%v", res, err)
	}
}
