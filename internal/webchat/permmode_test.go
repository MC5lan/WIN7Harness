//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/policy"
)

func TestSetPermModeUpdatesConfigAndLivePolicy(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	b := &Backend{cfg: cfg, workDir: t.TempDir(), store: &sessionStore{dir: t.TempDir()}}
	eng := &agent.Engine{}
	b.eng = eng
	res, err := b.setPermMode("auto")
	if err != nil {
		t.Fatal(err)
	}
	if res["perm_mode"] != "auto" || cfg.PermMode != "auto" {
		t.Fatalf("mode not applied: res=%v cfg=%s", res, cfg.PermMode)
	}
	if eng.Policy == nil || eng.Policy.Mode != policy.PermAuto {
		t.Fatalf("live policy not updated: %+v", eng.Policy)
	}
	if _, err := b.setPermMode("bogus"); err == nil {
		t.Fatal("invalid mode should fail")
	}
}
