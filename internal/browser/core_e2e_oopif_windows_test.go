//go:build windows

package browser

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

func TestCoreE2EOOPIF(t *testing.T) {
	requireChromium109(t)
	// Port changes affect origin, but Chromium site isolation also needs a different host.
	alt := fixtureServer(t)
	altOrigin := strings.Replace(alt.URL, "127.0.0.1", "localhost", 1)
	html, err := os.ReadFile(filepath.Join("..", "..", "testdata", "browsersite", "oopif.html"))
	if err != nil {
		t.Fatal(err)
	}
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oopif.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(bytes.ReplaceAll(html, []byte("{{ALT_ORIGIN}}"), []byte(altOrigin)))
			return
		}
		http.ServeFile(w, r, filepath.Join("..", "..", "testdata", "browsersite", "oopif-child.html"))
	}))
	defer parent.Close()
	m := e2eManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p, err := m.CorePage(ctx, e2eConfig())
	if err != nil {
		t.Fatal(err)
	}
	nav := make(chan pwcore.Event, 32)
	p.On("framenavigated", func(ev pwcore.Event) { nav <- ev })
	if err := p.Goto(ctx, parent.URL+"/oopif.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	waitForRemote := func(expectedURL string) {
		t.Helper()
		for {
			select {
			case ev := <-nav:
				if ev.URL != expectedURL {
					continue
				}
				if ev.PageID != p.ID() || ev.Data["targetId"] == "" || ev.Data["targetId"] == p.ID() || ev.Data["frameId"] != ev.Data["targetId"] {
					t.Fatalf("OOPIF identity: %+v", ev)
				}
				return
			case <-ctx.Done():
				t.Fatalf("No navigation event from a distinct OOPIF target for %s", expectedURL)
			}
		}
	}
	waitForRemote(altOrigin + "/oopif-child.html")
	for _, selector := range []string{"#cross-frame", "#same-frame"} {
		frame := p.Frame(selector)
		if count, err := frame.Locator("#child-input").Count(ctx); err != nil || count != 1 {
			t.Fatalf("%s count = %d: %v", selector, count, err)
		}
		if err := frame.Locator("#child-input").Fill(ctx, "frame value", pwcore.ActionOptions{}); err != nil {
			t.Fatalf("%s fill: %v", selector, err)
		}
		if err := frame.Locator("#child-btn").Click(ctx, pwcore.ActionOptions{}); err != nil {
			t.Fatalf("%s submit: %v", selector, err)
		}
		if got, err := frame.Locator("#child-result").Text(ctx); err != nil || got != "submitted:frame value" {
			t.Fatalf("%s result = %q: %v", selector, got, err)
		}
	}
	// A new loader must replace the isolated context in the existing route.
	if err := p.EvalJS(ctx, `document.getElementById('cross-frame').src += '?reloaded'`, nil); err != nil {
		t.Fatal(err)
	}
	waitForRemote(altOrigin + "/oopif-child.html?reloaded")
	if got, err := p.Frame("#cross-frame").Locator("#child-result").Text(ctx); err != nil || got != "未提交" {
		t.Fatalf("new frame document result = %q: %v", got, err)
	}

	if evalValue[bool](t, p, "typeof window.__w7h_sel !== 'undefined'") {
		t.Fatal("selector engine leaked into main world")
	}
}
