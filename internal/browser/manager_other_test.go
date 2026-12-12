//go:build !windows

package browser

import (
	"errors"
	"testing"

	"win7harness/internal/browser/chromium"
	"win7harness/internal/core"
)

// AC-4：非 Windows 平台上 chromium109 的用法返回 ErrUnsupportedPlatform（不 panic）。
func TestChromium109UnsupportedOnNonWindows(t *testing.T) {
	if _, err := resolveChromium109Path(""); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("resolveChromium109Path 应返回 ErrUnsupportedPlatform，实际 %v", err)
	}

	cfg := core.BrowserConfig{Engine: "chromium109"}
	cfg.Normalize()
	if _, err := startHeadlessBrowser(cfg, t.TempDir(), 9222); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("startHeadlessBrowser 应返回 ErrUnsupportedPlatform，实际 %v", err)
	}
	if _, err := startHeadlessBrowserWithChromium109(cfg, t.TempDir(), 9222, chromium.Options{}); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("startHeadlessBrowserWithChromium109 应返回 ErrUnsupportedPlatform，实际 %v", err)
	}
	if _, err := startVisibleLoginBrowser(cfg, t.TempDir(), ""); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("startVisibleLoginBrowser 应返回 ErrUnsupportedPlatform，实际 %v", err)
	}
}
