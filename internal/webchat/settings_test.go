//go:build windows

package webchat

import (
	"path/filepath"
	"testing"

	"win7harness/internal/core"
)

func TestSaveSettingsAppliesCategories(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	if len(cfg.Providers) == 0 {
		t.Fatal("no default providers")
	}
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	form := settingsForm{
		ProviderID:         cfg.Providers[0].ID,
		BaseURL:            "https://example.com/v1",
		Protocol:           "responses",
		Model:              "example-model",
		WorkDir:            filepath.Join(t.TempDir(), "workspace"),
		Temperature:        0.4,
		MaxTokens:          4096,
		ContextWindow:      32000,
		ToolProfile:        "core",
		PromptCache:        "off",
		ParamMode:          "engineering",
		SystemPrompt:       "be concise",
		MaxToolRounds:      42,
		SubAgentTimeout:    300,
		Theme:              "dark",
		FontScale:          120,
		SendOnEnter:        false,
		ShowThinking:       false,
		CostBoard:          false,
		LowMemory:          true,
		DiffPreview:        "always",
		PermMode:           "plan",
		AutoApprove:        false,
		SandboxMode:        "restricted",
		PermRules:          "allow:read_file:*\ndeny:run_command:rm *",
		PermDirs:           "C:\\tmp\\a\nC:\\tmp\\b",
		ProxyMode:          "direct",
		ProxyURL:           "",
		TLSExtraCA:         "",
		TLSInsecure:        false,
		TimeoutSec:         90,
		UpdateSource:       core.UpdateSourceManifest,
		UpdateRepo:         "owner/repo",
		UpdateURL:          "https://example.com/latest.json",
		CheckUpdateOnStart: true,
		AutoDownloadUpdate: true,
		RemoteEnabled:      true,
		RemotePort:         9000,
		RemoteLAN:          true,
		RemoteHTTPS:        true,
		RemoteApproval:     true,
		MaxCost:            1.5,
		BudgetTokens:       10000,
		BudgetWarn:         true,
		PriceIn:            1,
		PriceOut:           2,
		VerifyMode:         "off",
		MaxSubTasks:        6,
		RouterOn:           true,
		FastModel:          "fast-model",
		Hooks: []core.Hook{
			{Event: "post_tool", Match: "*", Command: "echo ok", TimeoutSec: 30},
		},
	}
	if _, err := b.saveSettings(form); err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "dark" || cfg.FontScale != 120 || cfg.MaxTokens != 4096 {
		t.Fatalf("basic fields not applied: %+v", cfg)
	}
	if cfg.ParamMode != "engineering" || cfg.ToolProfile != "core" || cfg.PromptCache != "off" {
		t.Fatalf("param fields not applied: mode=%q profile=%q cache=%q", cfg.ParamMode, cfg.ToolProfile, cfg.PromptCache)
	}
	if got := cfg.Provider().Protocol; got != core.ProtocolResponses {
		t.Fatalf("provider protocol = %q, want responses", got)
	}
	if cfg.PermMode != "plan" || cfg.SandboxMode != "restricted" || len(cfg.PermRules) != 2 {
		t.Fatalf("permission fields not applied: mode=%s sandbox=%s rules=%v", cfg.PermMode, cfg.SandboxMode, cfg.PermRules)
	}
	if cfg.ProxyMode != "direct" || cfg.TimeoutSec != 90 || cfg.UpdateSource != core.UpdateSourceManifest {
		t.Fatalf("network fields not applied: %+v", cfg)
	}
	if !cfg.RemoteEnabled || cfg.RemotePort != 9000 || !cfg.RemoteLAN || !cfg.RemoteHTTPS {
		t.Fatalf("remote fields not applied: %+v", cfg)
	}
	if cfg.MaxCost != 1.5 || cfg.BudgetTokens != 10000 || cfg.MaxSubTasks != 6 || !cfg.RouterOn {
		t.Fatalf("budget/automation fields not applied: %+v", cfg)
	}
	if len(cfg.Hooks) != 1 || cfg.Hooks[0].Command != "echo ok" {
		t.Fatalf("hooks not applied: %+v", cfg.Hooks)
	}
}

func TestSaveLookPrefsKeepsOtherFields(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.Theme = "dark"
	cfg.Language = core.LangZhCN
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}

	en := "en"
	view, err := b.saveLookPrefs(lookPrefsForm{Language: &en})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Language != core.LangEn {
		t.Fatalf("language = %q, want en", cfg.Language)
	}
	if cfg.Theme != "dark" {
		t.Fatalf("saving language must not reset theme, got %q", cfg.Theme)
	}
	if view["language"] != core.LangEn || view["theme"] != "dark" {
		t.Fatalf("unexpected view: %+v", view)
	}

	light := "light"
	view, err = b.saveLookPrefs(lookPrefsForm{Theme: &light})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "light" || cfg.Language != core.LangEn {
		t.Fatalf("saving theme must not reset language: theme=%q lang=%q", cfg.Theme, cfg.Language)
	}
	if view["language"] != core.LangEn {
		t.Fatalf("unexpected view after theme save: %+v", view)
	}

	bad := "xx-YY"
	if _, err := b.saveLookPrefs(lookPrefsForm{Language: &bad}); err != nil {
		t.Fatal(err)
	}
	if cfg.Language != core.LangAuto {
		t.Fatalf("invalid language should normalize to auto, got %q", cfg.Language)
	}
}

func TestSaveSettingsPreservesLanguageWhenOmitted(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.Language = core.LangEn
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	form := settingsForm{
		ProviderID: cfg.Providers[0].ID,
		BaseURL:    "https://example.com/v1",
		Model:      "example-model",
		Theme:      "light",
		FontScale:  100,
	}
	if _, err := b.saveSettings(form); err != nil {
		t.Fatal(err)
	}
	if cfg.Language != core.LangEn {
		t.Fatalf("empty form language must preserve existing language, got %q", cfg.Language)
	}
	form.Language = "zh"
	if _, err := b.saveSettings(form); err != nil {
		t.Fatal(err)
	}
	if cfg.Language != core.LangZhCN {
		t.Fatalf("form language = %q, want zh-CN", cfg.Language)
	}
}

func TestSaveSettingsAllowsAutoZeroMaxTokensAndContext(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.MaxTokens = 8192
	cfg.ContextWindow = 200000
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	form := settingsForm{
		ProviderID:    cfg.Providers[0].ID,
		BaseURL:       "https://example.com/v1",
		Model:         "claude-sonnet-4",
		MaxTokens:     0,
		ContextWindow: 0,
		ToolProfile:   "auto",
		PromptCache:   "auto",
		Theme:         "light",
		FontScale:     100,
	}
	if _, err := b.saveSettings(form); err != nil {
		t.Fatal(err)
	}
	if cfg.MaxTokens != 0 || cfg.ContextWindow != 0 {
		t.Fatalf("expected MaxTokens=0 and ContextWindow=0 for auto, got %d/%d", cfg.MaxTokens, cfg.ContextWindow)
	}
}

func TestAddRemoveProviderAndNoAuth(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}

	view, err := b.addProvider("内网 vLLM", "10.0.0.8:8000/v1", true, "sk-test", "qwen2.5", "anthropic")
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := view["provider_id"].(string)
	if pid == "" || view["no_auth"] != true {
		t.Fatalf("unexpected provider view: pid=%q no_auth=%v", pid, view["no_auth"])
	}
	if view["protocol"] != core.ProtocolAnthropic {
		t.Fatalf("new provider protocol = %v, want anthropic", view["protocol"])
	}
	if view["model"] != "qwen2.5" {
		t.Fatalf("new provider model = %v", view["model"])
	}
	if _, err := b.removeProvider("custom"); err != nil {
		t.Fatal("preset provider should be removable while others remain:", err)
	}
	if _, err := b.removeProvider(pid); err != nil {
		t.Fatal(err)
	}
}
