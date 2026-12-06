package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBrowserConfigDefaultsCloneAndNormalize(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Browser.Enabled || cfg.Browser.IgnoreCertErrors {
		t.Fatal("浏览器自动化及忽略证书错误默认应关闭")
	}
	if cfg.Browser.Engine != "auto" || cfg.Browser.Mode != "readonly" || cfg.Browser.IdleTimeoutSec != 300 {
		t.Fatalf("unexpected default browser config: %+v", cfg.Browser)
	}

	cfg.Browser.AllowedHosts = []string{" oa.corp.local ", "", "OA.CORP.LOCAL", "*.corp.local"}
	cfg.Browser.IgnoreCertErrors = true
	cfg.Browser.Engine = "INVALID"
	cfg.Browser.Mode = "weird"
	cfg.Browser.IdleTimeoutSec = 10
	cfg.Normalize()

	if cfg.Browser.Engine != "auto" {
		t.Fatalf("Engine=%q, want auto", cfg.Browser.Engine)
	}
	if cfg.Browser.Mode != "readonly" {
		t.Fatalf("Mode=%q, want readonly", cfg.Browser.Mode)
	}
	if cfg.Browser.IdleTimeoutSec != 60 {
		t.Fatalf("IdleTimeoutSec=%d, want 60", cfg.Browser.IdleTimeoutSec)
	}
	if len(cfg.Browser.AllowedHosts) != 2 || cfg.Browser.AllowedHosts[0] != "oa.corp.local" || cfg.Browser.AllowedHosts[1] != "*.corp.local" {
		t.Fatalf("AllowedHosts=%v", cfg.Browser.AllowedHosts)
	}

	cp := cfg.Clone()
	cp.Browser.AllowedHosts[0] = "mutated.local"
	if cfg.Browser.AllowedHosts[0] != "oa.corp.local" {
		t.Fatal("Clone() 未深拷贝 Browser.AllowedHosts")
	}

	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Config
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded.Normalize()
	if len(decoded.Browser.AllowedHosts) != 2 || !decoded.Browser.IgnoreCertErrors {
		t.Fatalf("roundtrip AllowedHosts=%v IgnoreCertErrors=%v", decoded.Browser.AllowedHosts, decoded.Browser.IgnoreCertErrors)
	}
	if !strings.HasSuffix(BrowserProfileDir(), "browser-profile") {
		t.Fatalf("BrowserProfileDir=%q", BrowserProfileDir())
	}
}
