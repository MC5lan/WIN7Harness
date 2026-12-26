//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/core"
)

func TestBackendThemeCRUDAndDeleteFallback(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	b := &Backend{cfg: cfg}

	saved, err := b.themeSave(core.UITheme{
		ID:    "nord-calm",
		Name:  "北欧静蓝",
		Base:  "dark",
		Seeds: core.UIThemeSeeds{Bg: "#2E3440", Panel: "#3B4252", Accent: "#88C0D0"},
	})
	if err != nil {
		t.Fatalf("themeSave: %v", err)
	}
	if saved["theme"].(core.UITheme).ID != "nord-calm" {
		t.Fatalf("unexpected saved theme: %+v", saved["theme"])
	}

	ref := "custom:nord-calm"
	if _, err := b.saveLookPrefs(lookPrefsForm{Theme: &ref}); err != nil {
		t.Fatalf("saveLookPrefs custom: %v", err)
	}
	if cfg.Theme != "custom:nord-calm" {
		t.Fatalf("expected active theme custom:nord-calm, got %q", cfg.Theme)
	}

	listed := b.themeList()
	if listed["active"] != "custom:nord-calm" {
		t.Fatalf("themeList active mismatch: %v", listed["active"])
	}

	res, err := b.themeDelete("nord-calm")
	if err != nil {
		t.Fatalf("themeDelete: %v", err)
	}
	if cfg.Theme != "light" || res["active"] != "light" {
		t.Fatalf("deleting active custom theme should fall back to light: cfg=%q res=%v", cfg.Theme, res["active"])
	}
}
