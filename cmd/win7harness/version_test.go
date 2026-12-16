//go:build windows

package main

import (
	"runtime"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestVersionStringUsesSingleSource(t *testing.T) {
	got := versionString()
	if !strings.Contains(got, "v"+core.Version) {
		t.Fatalf("-version 输出未包含 core.Version：%q", got)
	}
	if !strings.Contains(got, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("-version 输出未包含平台信息：%q", got)
	}
	if !strings.Contains(got, "build "+buildTime) {
		t.Fatalf("-version 输出未包含 buildTime：%q", got)
	}
}

func TestCoreVersionIsSemver(t *testing.T) {
	if _, _, _, _, err := core.ParseVersion(core.Version); err != nil {
		t.Fatalf("core.Version 不是合法版本号：%v", err)
	}
}

func TestParseUIMode(t *testing.T) {
	t.Setenv("WIN7H_UI", "")
	if got := parseUIMode(nil); got != "" {
		t.Fatalf("default = %q", got)
	}
	if got := parseUIMode([]string{"-ui=webview2"}); got != "webview2" {
		t.Fatalf("-ui=webview2 = %q", got)
	}
	if got := parseUIMode([]string{"--ui", "webview2"}); got != "webview2" {
		t.Fatalf("--ui webview2 = %q", got)
	}
	t.Setenv("WIN7H_UI", "webview2")
	if got := parseUIMode(nil); got != "webview2" {
		t.Fatalf("WIN7H_UI = %q", got)
	}
}
