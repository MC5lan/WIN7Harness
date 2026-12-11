package common

import (
	"fmt"
	"strings"
	"sync"
)

// AppCapability describes availability of a single desktop Office application.
type AppCapability struct {
	Available bool   `json:"available"`
	Engine    string `json:"engine"` // "ms_office" | "wps" | "none"
	ProgID    string `json:"prog_id,omitempty"`
	Version   string `json:"version,omitempty"`
}

// SuiteCapabilities summarizes local Office/WPS/LibreOffice availability.
type SuiteCapabilities struct {
	Word            AppCapability `json:"word"`
	Excel           AppCapability `json:"excel"`
	PowerPoint      AppCapability `json:"powerpoint"`
	Visio           AppCapability `json:"visio"`
	LibreOfficePath string        `json:"libreoffice_path,omitempty"`
}

var (
	probeOnce   sync.Once
	cachedSuite SuiteCapabilities
)

// ProbeSuite returns cached local Office/WPS/LibreOffice capabilities.
// On Windows it inspects HKCR ProgIDs in the registry (<5ms, 0 child processes).
func ProbeSuite(forceRefresh bool) SuiteCapabilities {
	if forceRefresh {
		cachedSuite = detectSuiteCapabilities()
		return cachedSuite
	}
	probeOnce.Do(func() {
		cachedSuite = detectSuiteCapabilities()
	})
	return cachedSuite
}

// FormatReport formats SuiteCapabilities into a concise human-readable report.
func (s SuiteCapabilities) FormatReport() string {
	var b strings.Builder
	b.WriteString("本机办公软件环境探测结果（纯 Go 引擎始终可用）：\n")
	writeCap := func(label string, c AppCapability) {
		if !c.Available {
			fmt.Fprintf(&b, "- %-11s: 未检测到（将使用内置纯 Go 高标准引擎）\n", label)
			return
		}
		eng := "Microsoft Office"
		if c.Engine == "wps" {
			eng = "WPS Office"
		}
		ver := ""
		if c.Version != "" {
			ver = " " + c.Version
		}
		fmt.Fprintf(&b, "- %-11s: 可用（%s%s, ProgID=%s）\n", label, eng, ver, c.ProgID)
	}
	writeCap("Word", s.Word)
	writeCap("Excel", s.Excel)
	writeCap("PowerPoint", s.PowerPoint)
	writeCap("Visio", s.Visio)
	if s.LibreOfficePath != "" {
		fmt.Fprintf(&b, "- LibreOffice: %s\n", s.LibreOfficePath)
	} else {
		b.WriteString("- LibreOffice: 未检测到\n")
	}
	return strings.TrimSpace(b.String())
}
