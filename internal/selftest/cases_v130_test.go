package selftest

import (
	"errors"
	"testing"
)

func TestBrowserSmokeSkipDecision(t *testing.T) {
	if got := browserSmokeSkipReason("windows", "amd64", func() (string, error) { return "chrome.exe", nil }); got != "" {
		t.Fatalf("windows/amd64 且有运行时应执行冒烟，实际 skip=%q", got)
	}
	if got := browserSmokeSkipReason("windows", "amd64", func() (string, error) { return "", errors.New("runtime missing") }); got == "" {
		t.Fatal("amd64 缺运行时应 skip 并给出原因")
	}
	if got := browserSmokeSkipReason("windows", "386", func() (string, error) { return "chrome.exe", nil }); got == "" {
		t.Fatal("386 应 skip 而非 fail（ADR-008）")
	}
	if got := browserSmokeSkipReason("linux", "amd64", func() (string, error) { return "chrome.exe", nil }); got == "" {
		t.Fatal("非 Windows 平台应 skip 而非执行 Windows 运行时")
	}
}
