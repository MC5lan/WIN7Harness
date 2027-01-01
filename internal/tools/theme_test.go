package tools

import (
	"strings"
	"testing"
)

func TestThemeToolsCRUDAndMeta(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())

	if !IsPlanSafe("theme_list") {
		t.Fatal("theme_list 应允许在计划模式运行")
	}
	if !IsParallelSafe("theme_list") {
		t.Fatal("theme_list 应支持并行")
	}
	if NeedsApproval("theme_list", nil) {
		t.Fatal("theme_list 不应需要写审批")
	}
	if !NeedsApproval("theme_save", nil) || !NeedsApproval("theme_delete", nil) {
		t.Fatal("theme_save/theme_delete 应走审批")
	}
	if IsPlanSafe("theme_save") || IsPlanSafe("theme_delete") {
		t.Fatal("theme_save/theme_delete 不应进入计划模式白名单")
	}

	ctx := &Context{WorkDir: t.TempDir()}
	res, err := runThemeSave(ctx, map[string]interface{}{
		"id":          "paper-warm",
		"name":        "暖纸护眼",
		"description": "柔和米白阅读配色",
		"base":        "light",
		"bg":          "#FAF6EE",
		"panel":       "#F2EBDC",
		"accent":      "#B45309",
		"tokens": map[string]interface{}{
			"--status-ok": "#15803D",
		},
	})
	if err != nil {
		t.Fatalf("runThemeSave: %v", err)
	}
	if !strings.Contains(res.Output, "paper-warm") || !strings.Contains(res.Output, "暖纸护眼") {
		t.Fatalf("unexpected save output: %s", res.Output)
	}

	listRes, err := runThemeList(ctx, nil)
	if err != nil {
		t.Fatalf("runThemeList: %v", err)
	}
	if !strings.Contains(listRes.Output, "paper-warm") {
		t.Fatalf("theme_list missing saved theme: %s", listRes.Output)
	}

	if _, err := runThemeSave(ctx, map[string]interface{}{
		"id":     "bad-tok",
		"name":   "bad",
		"bg":     "#FFFFFF",
		"panel":  "#F5F5F5",
		"accent": "#2266AA",
		"tokens": map[string]interface{}{"--not-allowed": "#111111"},
	}); err == nil {
		t.Fatal("expected disallowed token to fail")
	}

	if _, err := runThemeDelete(ctx, map[string]interface{}{"id": "paper-warm"}); err != nil {
		t.Fatalf("runThemeDelete: %v", err)
	}
	listRes, err = runThemeList(ctx, nil)
	if err != nil {
		t.Fatalf("runThemeList after delete: %v", err)
	}
	if strings.Contains(listRes.Output, "paper-warm") {
		t.Fatalf("deleted theme still present: %s", listRes.Output)
	}
}
