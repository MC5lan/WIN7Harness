//go:build !windows

package common

func detectSuiteCapabilities() SuiteCapabilities {
	return SuiteCapabilities{
		Word:       AppCapability{Engine: "none"},
		Excel:      AppCapability{Engine: "none"},
		PowerPoint: AppCapability{Engine: "none"},
		Visio:      AppCapability{Engine: "none"},
	}
}
