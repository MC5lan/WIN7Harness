package bootstrap

import (
	"testing"

	"win7harness/internal/core"
)

func TestNewEngineForAutoContextParams(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	wd := t.TempDir()

	cfg := core.DefaultConfig()
	cfg.WorkDir = wd
	cfg.ToolProfile = "auto"

	// 1. 本地 Ollama 未知模型：自动按 32K / 4096，且联动 tool_profile=auto -> core
	localProv := core.Provider{
		ID:      "local",
		BaseURL: "http://127.0.0.1:11434/v1",
		Local:   true,
		NoAuth:  true,
	}
	e1, _, _, err := NewEngineFor(cfg, localProv, "my-local-model", wd, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if e1.ContextWindowValue() != 32768 || e1.MaxTok != 4096 || e1.EffectiveToolProfile() != "core" {
		t.Fatalf("local auto = ctx:%d maxTok:%d profile:%s", e1.ContextWindowValue(), e1.MaxTok, e1.EffectiveToolProfile())
	}

	// 2. Claude 模型：自动按 200K / 8192，tool_profile=auto -> full
	remoteProv := core.Provider{
		ID:      "custom",
		BaseURL: "https://api.example.com/v1",
		APIKey:  "sk-test",
		ModelCaps: map[string]core.ModelCapabilities{
			"meta-64k": {ContextWindow: 65536, MaxOutput: 4096, Source: "端点 /models 元数据"},
		},
	}
	e2, _, _, err := NewEngineFor(cfg, remoteProv, "claude-sonnet-4", wd, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if e2.ContextWindowValue() != 200000 || e2.MaxTok != 8192 || e2.EffectiveToolProfile() != "full" {
		t.Fatalf("claude auto = ctx:%d maxTok:%d profile:%s", e2.ContextWindowValue(), e2.MaxTok, e2.EffectiveToolProfile())
	}

	// 3. /models 缓存元数据优先
	e3, _, _, err := NewEngineFor(cfg, remoteProv, "meta-64k", wd, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if e3.ContextWindowValue() != 65536 || e3.MaxTok != 4096 {
		t.Fatalf("meta auto = ctx:%d maxTok:%d", e3.ContextWindowValue(), e3.MaxTok)
	}

	// 4. 用户手动指定的值始终覆盖自动
	cfg.ContextWindow = 131072
	cfg.MaxTokens = 16384
	e4, _, _, err := NewEngineFor(cfg, localProv, "my-local-model", wd, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if e4.ContextWindowValue() != 131072 || e4.MaxTok != 16384 || e4.EffectiveToolProfile() != "full" {
		t.Fatalf("manual override = ctx:%d maxTok:%d profile:%s", e4.ContextWindowValue(), e4.MaxTok, e4.EffectiveToolProfile())
	}
}
