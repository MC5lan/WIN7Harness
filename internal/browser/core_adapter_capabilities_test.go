package browser

import (
	"testing"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/core"
)

func TestCoreEngineOptionsCapabilities(t *testing.T) {
	cases := []struct {
		engine string
		want   pwcore.Capability
	}{
		{"chromium109", pwcore.CapabilitiesM2 | pwcore.CapabilitiesM3 | pwcore.CapabilitiesM4 | pwcore.CapabilitiesM5 | pwcore.CapabilitiesM6},
		{"webview2", 0},
		{"auto", 0},
		{"", 0},
		{"chrome", 0},
		{"edge", 0},
		{"cdp_url", 0},
	}
	for _, tc := range cases {
		cfg := core.BrowserConfig{Engine: tc.engine}
		cfg.Normalize()
		got := coreEngineOptions(cfg).Capabilities
		if got != tc.want {
			t.Errorf("engine=%q 能力=%b，期望 %b", tc.engine, got, tc.want)
		}
	}
}
