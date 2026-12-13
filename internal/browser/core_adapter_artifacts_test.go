package browser

import (
	"os"
	"path/filepath"
	"testing"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/core"
)

// SPEC-027 AC-7：默认产物目录来自 LocalDataDir，不落在工作区；保留天数默认 3。
func TestCoreEngineOptionsArtifactsDefault(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", root)

	cfg := core.BrowserConfig{}
	cfg.Normalize()
	opts := coreEngineOptions(cfg)

	want := filepath.Join(root, "browser-artifacts")
	if opts.ArtifactsDir != want {
		t.Fatalf("ArtifactsDir=%q，期望 %q", opts.ArtifactsDir, want)
	}
	if opts.ArtifactsRetentionDays != 3 {
		t.Fatalf("ArtifactsRetentionDays=%d，期望 3", opts.ArtifactsRetentionDays)
	}
	if wd, err := os.Getwd(); err == nil && opts.ArtifactsDir == wd {
		t.Fatal("默认产物目录不应落在工作区")
	}
}

// 相对目录相对 LocalDataDir；绝对目录原样使用。
func TestCoreEngineOptionsArtifactsRelative(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", root)

	cfg := core.BrowserConfig{ArtifactsDir: "browser-artifacts-test", ArtifactsRetentionDays: -1}
	cfg.Normalize()
	opts := coreEngineOptions(cfg)
	if opts.ArtifactsDir != filepath.Join(root, "browser-artifacts-test") {
		t.Fatalf("相对目录=%q", opts.ArtifactsDir)
	}
	if opts.ArtifactsRetentionDays != -1 {
		t.Fatalf("ArtifactsRetentionDays=%d，期望 -1", opts.ArtifactsRetentionDays)
	}

	abs := t.TempDir()
	cfg = core.BrowserConfig{ArtifactsDir: abs}
	cfg.Normalize()
	opts = coreEngineOptions(cfg)
	if opts.ArtifactsDir != abs {
		t.Fatalf("绝对目录=%q，期望 %q", opts.ArtifactsDir, abs)
	}
}

// SPEC-027：stale element 归为动作失败（detached），参数错误归为不抓。
func TestArtifactErrorClassification(t *testing.T) {
	detached := pwcore.NewDetached("inspect", "#9", "未找到元素编号")
	if !IsBrowserError(detached) {
		t.Fatal("detached 应被识别为浏览器动作错误")
	}
	if IsParameterError(detached) {
		t.Fatal("detached 不应被当成参数错误")
	}

	invalid := pwcore.NewInvalidSelector("locator", "role=", "缺少匹配值")
	if !IsBrowserError(invalid) {
		t.Fatal("invalid_selector 仍是浏览器错误")
	}
	if !IsParameterError(invalid) {
		t.Fatal("invalid_selector 应被识别为参数错误")
	}
}
