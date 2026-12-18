//go:build windows

package webchat

import (
	"testing"

	webview2 "github.com/jchv/go-webview2"
)

func TestAllowMainFrameNavigation(t *testing.T) {
	allowed := []string{"about:blank", "ABOUT:BLANK", " about:blank#section "}
	for _, u := range allowed {
		if !allowMainFrameNavigation(u) {
			t.Errorf("should allow %q", u)
		}
	}
	blocked := []string{
		"", "https://example.com/", "http://127.0.0.1:8080/", "file:///C:/Windows/win.ini",
		"javascript:alert(1)", "data:text/html,<script>alert(1)</script>", "about:srcdoc", "mailto:a@b.c",
	}
	for _, u := range blocked {
		if allowMainFrameNavigation(u) {
			t.Errorf("should block %q", u)
		}
	}
}

type navGuardFake struct {
	webview2.WebView
	allow func(string) bool
	onNew func(string)
}

func (f *navGuardFake) SetNavigationGuard(allow func(string) bool, onNew func(string)) {
	f.allow = allow
	f.onNew = onNew
}

func TestInstallNavigationGuardWiring(t *testing.T) {
	fake := &navGuardFake{}
	var opened []string
	installNavigationGuard(fake, func(u string) error {
		opened = append(opened, u)
		return nil
	})
	if fake.allow == nil || fake.onNew == nil {
		t.Fatal("guard callbacks not installed")
	}
	if !fake.allow("about:blank") || fake.allow("https://evil.example/") {
		t.Fatal("allow policy mismatch")
	}
	fake.onNew("https://example.com/a?b=1")
	fake.onNew("javascript:alert(1)")
	fake.onNew("file:///C:/secret.txt")
	if len(opened) != 1 || opened[0] != "https://example.com/a?b=1" {
		t.Fatalf("opened=%v", opened)
	}
	// nil opener 不应 panic。
	fake2 := &navGuardFake{}
	installNavigationGuard(fake2, nil)
	fake2.onNew("https://example.com/")
}
