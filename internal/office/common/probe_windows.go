//go:build windows

package common

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func detectSuiteCapabilities() SuiteCapabilities {
	return SuiteCapabilities{
		Word:            probeProgIDs([]string{"Word.Application", "KWPS.Application", "kwps.Application"}),
		Excel:           probeProgIDs([]string{"Excel.Application", "KET.Application", "ket.Application"}),
		PowerPoint:      probeProgIDs([]string{"PowerPoint.Application", "KWPP.Application", "kwpp.Application"}),
		Visio:           probeProgIDs([]string{"Visio.InvisibleApp", "Visio.Application"}),
		LibreOfficePath: detectLibreOffice(),
	}
}

func probeProgIDs(candidates []string) AppCapability {
	for _, pid := range candidates {
		if clsid, ver, ok := lookupProgID(pid); ok && clsid != "" {
			eng := "ms_office"
			low := strings.ToLower(pid)
			if strings.HasPrefix(low, "k") {
				eng = "wps"
			}
			return AppCapability{
				Available: true,
				Engine:    eng,
				ProgID:    pid,
				Version:   ver,
			}
		}
	}
	return AppCapability{Available: false, Engine: "none"}
}

func lookupProgID(progID string) (clsid, version string, ok bool) {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, progID+`\CLSID`, registry.QUERY_VALUE)
	if err != nil {
		return "", "", false
	}
	clsid, _, err = k.GetStringValue("")
	k.Close()
	if err != nil || strings.TrimSpace(clsid) == "" {
		return "", "", false
	}
	ck, err := registry.OpenKey(registry.CLASSES_ROOT, progID+`\CurVer`, registry.QUERY_VALUE)
	if err == nil {
		if cv, _, verr := ck.GetStringValue(""); verr == nil {
			if idx := strings.LastIndexByte(cv, '.'); idx >= 0 && idx+1 < len(cv) {
				version = cv[idx+1:]
			}
		}
		ck.Close()
	}
	return strings.TrimSpace(clsid), version, true
}

func detectLibreOffice() string {
	var cands []string
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := strings.TrimSpace(os.Getenv(envName)); base != "" {
			cands = append(cands, filepath.Join(base, "LibreOffice", "program", "soffice.exe"))
		}
	}
	for _, p := range cands {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
