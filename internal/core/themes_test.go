package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeThemeRef(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"light", "light"},
		{"LIGHT", "light"},
		{"dark", "dark"},
		{"hc", "hc"},
		{"high-contrast", "hc"},
		{"custom:forest-term", "custom:forest-term"},
		{"CUSTOM:My_Theme1", "custom:my_theme1"},
		{"custom:../evil", "dark"},
		{"custom:light", "dark"},
		{"custom:dark", "dark"},
		{"unknown", "dark"},
	}
	for _, tc := range cases {
		if got := NormalizeThemeRef(tc.in); got != tc.want {
			t.Errorf("NormalizeThemeRef(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUIThemeCRUDAndValidation(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())

	// Initially empty.
	list, err := ListUIThemes()
	if err != nil {
		t.Fatalf("ListUIThemes empty: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 themes, got %d", len(list))
	}

	// Save valid theme.
	saved, err := SaveUITheme(UITheme{
		ID:          "Forest_Term",
		Name:        "复古护眼绿",
		Description: "低对比深绿终端配色",
		Seeds:       UIThemeSeeds{Bg: "#111a16", Panel: "#18241f", Accent: "#4ade80"},
		Tokens: map[string]string{
			"--status-ok":     "#4ade80",
			"--border-subtle": "#24362e80",
			"--tok-kw":        "#8f8",
		},
	})
	if err != nil {
		t.Fatalf("SaveUITheme valid: %v", err)
	}
	if saved.ID != "forest_term" || saved.Base != "dark" || saved.Seeds.Accent != "#4ADE80" {
		t.Fatalf("unexpected saved theme: %+v", saved)
	}

	got, ok := GetUITheme("forest_term")
	if !ok || got.Name != "复古护眼绿" || got.Tokens["--status-ok"] != "#4ADE80" {
		t.Fatalf("GetUITheme mismatch: ok=%v got=%+v", ok, got)
	}

	// Reject reserved IDs.
	for _, badID := range []string{"light", "dark", "hc", "default", "custom"} {
		if _, err := SaveUITheme(UITheme{
			ID:    badID,
			Seeds: UIThemeSeeds{Bg: "#111111", Panel: "#222222", Accent: "#33AA66"},
		}); err == nil {
			t.Errorf("expected reserved id %q to be rejected", badID)
		}
	}

	// Reject invalid hex / CSS injection / disallowed token key.
	badThemes := []UITheme{
		{ID: "bad-hex", Seeds: UIThemeSeeds{Bg: "red", Panel: "#222222", Accent: "#33AA66"}},
		{ID: "bad-tok-key", Seeds: UIThemeSeeds{Bg: "#111111", Panel: "#222222", Accent: "#33AA66"}, Tokens: map[string]string{"--evil-bg": "#FFFFFF"}},
		{ID: "bad-tok-val", Seeds: UIThemeSeeds{Bg: "#111111", Panel: "#222222", Accent: "#33AA66"}, Tokens: map[string]string{"--accent": "url(x);"}},
	}
	for _, bt := range badThemes {
		if _, err := SaveUITheme(bt); err == nil {
			t.Errorf("expected invalid theme %q to be rejected", bt.ID)
		}
	}

	// Oversized file and bad token entry on disk are ignored safely.
	dir := ThemesDir()
	if err := os.WriteFile(filepath.Join(dir, "huge.json"), []byte(strings.Repeat(" ", maxThemeFileBytes+10)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "partial.json"), []byte(`{"id":"partial","name":"Partial","seeds":{"bg":"#FFFFFF","panel":"#F4F5F7","accent":"#2266AA"},"tokens":{"--accent":"#2266AA","--bad":"url(x)"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	invalidateThemesCache()
	list, err = ListUIThemes()
	if err != nil {
		t.Fatalf("ListUIThemes reload: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 valid themes (ignoring huge.json), got %d: %+v", len(list), list)
	}
	partial, ok := GetUITheme("partial")
	if !ok || partial.Base != "light" || len(partial.Tokens) != 1 || partial.Tokens["--accent"] != "#2266AA" {
		t.Fatalf("partial theme sanitization failed: ok=%v th=%+v", ok, partial)
	}

	// Delete theme.
	if err := DeleteUITheme("forest_term"); err != nil {
		t.Fatalf("DeleteUITheme: %v", err)
	}
	if _, ok := GetUITheme("forest_term"); ok {
		t.Fatal("deleted theme should not exist")
	}

	// Config validation preserves custom:<id> and rejects traversal.
	cfg := DefaultConfig()
	cfg.Theme = "custom:partial"
	cfg.Normalize()
	if cfg.Theme != "custom:partial" {
		t.Fatalf("cfg.Normalize dropped valid custom theme: %q", cfg.Theme)
	}
	cfg.Theme = "custom:../evil"
	cfg.Normalize()
	if cfg.Theme != "dark" {
		t.Fatalf("cfg.Normalize failed to reject invalid custom theme: %q", cfg.Theme)
	}
}
