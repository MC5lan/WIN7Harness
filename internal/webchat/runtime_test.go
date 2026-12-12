//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/core"
)

func TestUpdateRuntimePersistsModelAndEffort(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.Providers = []core.Provider{{
		ID:      "test",
		Name:    "Test",
		BaseURL: "http://127.0.0.1:1/v1",
		APIKey:  "test-key",
		NoAuth:  true,
		Model:   "old-model",
		Models:  []string{"old-model", "new-model"},
	}}
	cfg.ActiveProvider = 0
	cfg.Model = "old-model"
	cfg.WorkDir = dir
	cfg.ReasoningEffort = "auto"

	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	st, err := b.updateRuntime("test", "new-model", "high")
	if err != nil {
		t.Fatalf("updateRuntime: %v", err)
	}
	if st["model"] != "new-model" {
		t.Fatalf("state model = %v", st["model"])
	}
	if st["reasoning_effort"] != "high" {
		t.Fatalf("state reasoning_effort = %v", st["reasoning_effort"])
	}
	if b.cfg.Model != "new-model" || b.cfg.ReasoningEffort != "high" {
		t.Fatalf("config not updated: model=%q effort=%q", b.cfg.Model, b.cfg.ReasoningEffort)
	}
}
