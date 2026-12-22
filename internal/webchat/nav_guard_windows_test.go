//go:build windows

package webchat

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

const testAppURL = "http://127.0.0.1:51234/0123456789abcdef0123456789abcdef/"

func TestAllowMainFrameNavigation(t *testing.T) {
	allowed := []string{
		"about:blank", "ABOUT:BLANK", " about:blank#section ",
		testAppURL, testAppURL + "?x=1", testAppURL + "#tab",
	}
	for _, u := range allowed {
		if !allowMainFrameNavigation(u, testAppURL) {
			t.Errorf("should allow %q", u)
		}
	}
	blocked := []string{
		"", "https://example.com/", "http://127.0.0.1:8080/",
		"http://127.0.0.1:51234/", "http://127.0.0.1:51234/other/",
		"http://127.0.0.1:51234/0123456789abcdef0123456789abcdef/../secret",
		"http://127.0.0.1:51234/0123456789abcdef0123456789abcdef", "file:///C:/Windows/win.ini",
		"javascript:alert(1)", "data:text/html,<script>alert(1)</script>", "about:srcdoc", "mailto:a@b.c",
	}
	for _, u := range blocked {
		if allowMainFrameNavigation(u, testAppURL) {
			t.Errorf("should block %q", u)
		}
	}
	if allowMainFrameNavigation(testAppURL, "") {
		t.Error("without appURL any http URL should be blocked")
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
	installNavigationGuard(fake, testAppURL, func(u string) error {
		opened = append(opened, u)
		return nil
	})
	if fake.allow == nil || fake.onNew == nil {
		t.Fatal("guard callbacks not installed")
	}
	if !fake.allow("about:blank") || !fake.allow(testAppURL) || fake.allow("https://evil.example/") || fake.allow("http://127.0.0.1:8080/") {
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
	installNavigationGuard(fake2, testAppURL, nil)
	fake2.onNew("https://example.com/")
}

func TestLocalPageServer(t *testing.T) {
	const body = "<!doctype html><title>probe</title><p>ok</p>"
	srv, err := startLocalPageServer(body)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if !strings.HasPrefix(srv.URL(), "http://127.0.0.1:") {
		t.Fatalf("unexpected base URL: %s", srv.URL())
	}
	if !allowMainFrameNavigation(srv.URL(), srv.URL()) {
		t.Fatal("local page URL must be allowed by navigation guard")
	}

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(srv.URL())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if string(got) != body {
		t.Fatalf("body mismatch: %q", got)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type=%q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control=%q", cc)
	}

	base := srv.URL()
	path := strings.TrimPrefix(base, "http://"+strings.Split(strings.TrimPrefix(base, "http://"), "/")[0])
	rootBase := strings.TrimSuffix(base, path)
	resp2, err := client.Get(rootBase + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("tokenless root should be 404, got %d", resp2.StatusCode)
	}
	resp3, err := client.Get(base + "favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusNoContent {
		t.Fatalf("favicon status=%d", resp3.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, base, strings.NewReader("x"))
	resp4, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp4.Body.Close()
	if resp4.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status=%d", resp4.StatusCode)
	}
}

func TestLocalPageServerCloseStopsListener(t *testing.T) {
	srv, err := startLocalPageServer("<html></html>")
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	client := &http.Client{Timeout: 500 * time.Millisecond}
	if resp, err := client.Get(srv.URL()); err == nil {
		resp.Body.Close()
		t.Fatal("server should be closed")
	}
}
