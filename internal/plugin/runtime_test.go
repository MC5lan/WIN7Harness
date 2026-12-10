package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeChecker(version string, calls *int) *RuntimeChecker {
	c := NewRuntimeChecker("")
	c.Lookup = func(string) (string, error) { return "C:/fake/tool.exe", nil }
	c.Output = func(context.Context, string, []string) ([]byte, error) {
		if calls != nil {
			(*calls)++
		}
		return []byte(version), nil
	}
	return c
}

func TestCheckRuntimeEmptyPasses(t *testing.T) {
	st, err := CheckRuntime("", nil)
	if err != nil || len(st) != 0 {
		t.Fatalf("空运行时要求应通过：%v %v", st, err)
	}
}

func TestCheckRuntimeMissingBlocked(t *testing.T) {
	c := NewRuntimeChecker("")
	c.Lookup = func(string) (string, error) { return "", errors.New("not found") }
	_, err := c.Check([]RuntimeRequirement{{Command: "definitely-missing-xyz"}})
	if err == nil || !strings.Contains(err.Error(), "缺少运行时") {
		t.Fatalf("缺失运行时应阻止：%v", err)
	}
	if !errors.Is(err, &Error{Stage: StageRuntime}) {
		t.Fatalf("应为运行时阶段错误：%v", err)
	}
}

func TestCheckRuntimeLowVersionBlocked(t *testing.T) {
	c := fakeChecker("v16.1.0\n", nil)
	_, err := c.Check([]RuntimeRequirement{{Command: "node", MinVersion: "18.0.0"}})
	if err == nil || !strings.Contains(err.Error(), "16.1.0") || !strings.Contains(err.Error(), "18.0.0") {
		t.Fatalf("低版本应阻止并给出两个版本：%v", err)
	}
}

func TestCheckRuntimeParsesCommonFormats(t *testing.T) {
	cases := []struct{ out, want string }{
		{"v18.20.0", "18.20.0"},
		{"Python 3.11.4", "3.11.4"},
		{"git version 2.40.1", "2.40.1"},
		{"node v20.11.0\r\n", "20.11.0"},
	}
	for _, c := range cases {
		if got := parseToolVersion(c.out); got != c.want {
			t.Fatalf("parseToolVersion(%q)=%q, want %q", c.out, got, c.want)
		}
	}
}

func TestCheckRuntimeTimeoutFails(t *testing.T) {
	c := NewRuntimeChecker("")
	c.Lookup = func(string) (string, error) { return "C:/fake/tool.exe", nil }
	c.Timeout = 30 * time.Millisecond
	c.Output = func(ctx context.Context, _ string, _ []string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	st, err := c.Check([]RuntimeRequirement{{Command: "node"}})
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("超时应视为失败：%v", err)
	}
	if len(st) != 1 || st[0].Found != true {
		t.Fatalf("超时仍应记录已找到可执行文件：%+v", st)
	}
}

func TestCheckRuntimeRelativeInsidePlugin(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "node.exe"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := NewRuntimeChecker(dir)
	c.Output = func(context.Context, string, []string) ([]byte, error) { return []byte("v18.0.0"), nil }
	if _, err := c.Check([]RuntimeRequirement{{Command: "bin/node.exe", MinVersion: "18.0.0"}}); err != nil {
		t.Fatalf("插件内相对路径应通过：%v", err)
	}
}

func TestCheckRuntimeRelativeEscapeRejected(t *testing.T) {
	dir := t.TempDir()
	c := NewRuntimeChecker(dir)
	c.Output = func(context.Context, string, []string) ([]byte, error) { return []byte("v18.0.0"), nil }
	_, err := c.Check([]RuntimeRequirement{{Command: "../evil.exe"}})
	if err == nil || !strings.Contains(err.Error(), "逃逸") {
		t.Fatalf("逃逸应拒绝：%v", err)
	}
}

func TestCheckRuntimeAbsoluteRejected(t *testing.T) {
	c := NewRuntimeChecker("")
	_, err := c.Check([]RuntimeRequirement{{Command: `C:\Windows\system32\cmd.exe`}})
	if err == nil || !strings.Contains(err.Error(), "绝对路径") {
		t.Fatalf("绝对路径应拒绝：%v", err)
	}
}

func TestCheckRuntimeCachesPerFlow(t *testing.T) {
	calls := 0
	c := fakeChecker("v18.0.0", &calls)
	reqs := []RuntimeRequirement{{Command: "node", MinVersion: "18.0.0"}}
	if _, err := c.Check(reqs); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Check(reqs); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("同一流程内应缓存，实际执行 %d 次", calls)
	}
}
