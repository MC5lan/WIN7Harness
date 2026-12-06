//go:build !windows

package browser

import "win7harness/internal/core"

func startVisibleLoginBrowser(cfg core.BrowserConfig, profileDir, startURL string) (procHandle, error) {
	return nil, ErrUnsupportedPlatform
}

func startHeadlessBrowser(cfg core.BrowserConfig, profileDir string, port int) (procHandle, error) {
	return nil, ErrUnsupportedPlatform
}

func resolveChromePath(custom string) string { return "" }
func resolveEdgePath(custom string) string   { return "" }
