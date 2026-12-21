package core

import (
	"strings"
	"testing"
)

func TestPermissionCDPNames(t *testing.T) {
	names, err := PermissionCDPNames([]Permission{
		PermissionGeolocation, " NOTIFICATIONS ", "clipboard-read", "CLIPBOARD-WRITE", "geolocation",
	})
	if err != nil {
		t.Fatalf("PermissionCDPNames: %v", err)
	}
	want := []string{"geolocation", "notifications", "clipboardReadWrite", "clipboardSanitizedWrite"}
	if len(names) != len(want) {
		t.Fatalf("映射结果=%v，期望 %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("映射结果=%v，期望 %v", names, want)
		}
	}
	if _, err := PermissionCDPNames(nil); err == nil {
		t.Fatal("空权限列表应报错")
	}
	if _, err := PermissionCDPNames([]Permission{"camera"}); err == nil || !strings.Contains(err.Error(), "不支持的权限名") {
		t.Fatalf("未知权限应报错并给出支持列表：%v", err)
	}
}

func TestNormalizePermissionOrigin(t *testing.T) {
	if got, err := NormalizePermissionOrigin("  "); err != nil || got != "" {
		t.Fatalf("空 origin 应合法：%q %v", got, err)
	}
	if got, err := NormalizePermissionOrigin(" HTTPS://Example.TEST:8443/ "); err != nil || got != "https://example.test:8443" {
		t.Fatalf("origin 规范化异常：%q %v", got, err)
	}
	for _, bad := range []string{"not-an-origin", "https://a.test/path", "file:///x"} {
		if _, err := NormalizePermissionOrigin(bad); err == nil {
			t.Fatalf("非法 origin %q 应拒绝", bad)
		}
	}
}
