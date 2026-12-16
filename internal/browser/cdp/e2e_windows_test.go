//go:build windows

package cdp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"win7harness/internal/browser/chromium"
)

func TestCoreE2ECDPSessionRouting(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	exe, err := chromium.Resolve(chromium.Options{RepoRoot: root})
	if err != nil {
		if os.Getenv("W7H_REQUIRE_BROWSER") == "1" {
			t.Fatal(err)
		}
		t.Skipf("Chromium 109 missing: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	proc, err := chromium.Launch(ctx, chromium.LaunchOptions{Executable: exe, Headless: true, ExtraArgs: []string{"--site-per-process"}})
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Close()
	conn, err := Dial(ctx, proc.DebugURL(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	target, err := conn.CreateTarget(ctx, "about:blank", "")
	if err != nil {
		t.Fatal(err)
	}
	session, err := conn.AttachToTarget(ctx, target.TargetID)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Result struct {
			Value int `json:"value"`
		} `json:"result"`
		Exception *json.RawMessage `json:"exceptionDetails"`
	}
	err = session.Call(ctx, "Runtime.evaluate", map[string]interface{}{"expression": "1+1", "returnByValue": true}, &result)
	if err != nil {
		t.Fatal(err)
	}
	if result.Result.Value != 2 {
		t.Fatalf("Runtime.evaluate returned %d, want 2", result.Result.Value)
	}
	if err := conn.DetachFromTarget(ctx, session); err != nil {
		t.Fatal(err)
	}
	if err := session.Call(ctx, "Runtime.evaluate", nil, nil); ErrorCode(err) != "detached" {
		t.Fatalf("detached session remained usable: %v", err)
	}
}
