package plugin

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestRunCLILifecycle(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.Load()
	zipPath := filepath.Join("..", "..", "registry", "plugins", "example-echo-1.0.0.zip")

	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := RunCLI(args, cfg, &out, &errOut)
		return code, out.String(), errOut.String()
	}

	if code, out, _ := run("list"); code != 0 || !strings.Contains(out, "没有已安装插件") {
		t.Fatalf("list: code=%d out=%q", code, out)
	}
	if code, _, errOut := run("install", zipPath); code != 0 {
		t.Fatalf("install: code=%d err=%q", code, errOut)
	}
	if rec, ok := Find(cfg, "example-echo"); !ok || rec.Version != "1.0.0" {
		t.Fatalf("install record=%+v ok=%v", rec, ok)
	}
	if code, out, _ := run("list"); code != 0 || !strings.Contains(out, "example-echo 1.0.0") {
		t.Fatalf("list after install: code=%d out=%q", code, out)
	}
	if code, _, errOut := run("enable", "example-echo"); code != 0 {
		t.Fatalf("enable: code=%d err=%q", code, errOut)
	}
	if rec, _ := Find(cfg, "example-echo"); !rec.Enabled {
		t.Fatal("plugin should be enabled")
	}
	if code, out, errOut := run("check", "example-echo"); code != 0 || !strings.Contains(out, "通过") {
		t.Fatalf("check: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := run("disable", "example-echo"); code != 0 {
		t.Fatalf("disable: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := run("uninstall", "example-echo"); code != 0 {
		t.Fatalf("uninstall: code=%d err=%q", code, errOut)
	}
	if _, ok := Find(cfg, "example-echo"); ok {
		t.Fatal("plugin should be uninstalled")
	}
}
