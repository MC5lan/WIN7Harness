//go:build !windows

package browser

import (
	"win7harness/internal/browser/chromium"
	"win7harness/internal/core"
)

func startVisibleLoginBrowser(cfg core.BrowserConfig, profileDir, startURL string) (procHandle, error) {
	return nil, ErrUnsupportedPlatform
}

func startHeadlessBrowser(cfg core.BrowserConfig, profileDir string, port int) (procHandle, error) {
	return nil, ErrUnsupportedPlatform
}

// startHeadlessBrowserWithChromium109 与 Windows 侧同签名；非 Windows 一律不支持。
func startHeadlessBrowserWithChromium109(cfg core.BrowserConfig, profileDir string, port int, _ chromium.Options) (procHandle, error) {
	return nil, ErrUnsupportedPlatform
}

func resolveChromePath(custom string) string { return "" }
func resolveEdgePath(custom string) string   { return "" }

// resolveChromium109Path 在非 Windows 上不提供 Chromium 109（与现有浏览器托管行为一致）。
func resolveChromium109Path(string) (string, error) { return "", ErrUnsupportedPlatform }
