package pluginwasm

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCapabilityHostFunctions(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "capabilities", "capabilities.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(work string, allowRead, allowWrite bool, input, output string) string {
		t.Helper()
		var errOut bytes.Buffer
		_, err := Run(context.Background(), wasm, Options{
			Stderr: &errOut, Timeout: 10 * time.Second,
			Args:    []string{"plugin", input, output},
			WorkDir: work, AllowRead: allowRead, AllowWrite: allowWrite,
		})
		if err != nil {
			t.Fatalf("Run: %v stderr=%s", err, errOut.String())
		}
		return errOut.String()
	}

	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "input.txt"), []byte("hello capability"), 0o644); err != nil {
		t.Fatal(err)
	}
	logText := run(work, true, true, "input.txt", "output.txt")
	got, err := os.ReadFile(filepath.Join(work, "output.txt"))
	if err != nil || string(got) != "hello capability" {
		t.Fatalf("output=%q err=%v log=%s", got, err, logText)
	}
	if !strings.Contains(logText, "read=16") || !strings.Contains(logText, "write=0") {
		t.Fatalf("log=%s", logText)
	}

	// 路径穿越必须被宿主拒绝，不能写到工作区外。
	outside := filepath.Join(filepath.Dir(work), "escape.txt")
	_ = os.Remove(outside)
	logText = run(work, true, true, "input.txt", "../escape.txt")
	if _, err := os.Stat(outside); err == nil {
		t.Fatalf("escape file was written: %s", outside)
	}
	if !strings.Contains(logText, "write=-3") {
		t.Fatalf("traversal log=%s", logText)
	}

	// 未开放能力时只返回拒绝码，不产生文件。
	work2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(work2, "input.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	logText = run(work2, false, false, "input.txt", "output.txt")
	if _, err := os.Stat(filepath.Join(work2, "output.txt")); err == nil {
		t.Fatal("denied write created a file")
	}
	if !strings.Contains(logText, "read=-1") {
		t.Fatalf("denied log=%s", logText)
	}
}
