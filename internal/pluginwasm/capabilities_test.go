package pluginwasm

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
)

func TestCapabilityHostFunctions(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "capabilities", "capabilities.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	type runOpts struct {
		read, write, http bool
		hosts             []string
		settings          map[string]string
		input, output     string
		httpOut, url      string
	}
	run := func(work string, o runOpts) string {
		t.Helper()
		var errOut bytes.Buffer
		_, err := Run(context.Background(), wasm, Options{
			Stderr: &errOut, Timeout: 10 * time.Second,
			Args:    []string{"plugin", o.input, o.output, o.httpOut, o.url},
			WorkDir: work, AllowRead: o.read, AllowWrite: o.write,
			AllowHTTP: o.http, HTTPHosts: o.hosts, Settings: o.settings,
		})
		if err != nil {
			t.Fatalf("Run: %v stderr=%s", err, errOut.String())
		}
		return errOut.String()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("from http"))
	}))
	defer srv.Close()

	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "input.txt"), []byte("hello capability"), 0o644); err != nil {
		t.Fatal(err)
	}
	logText := run(work, runOpts{
		read: true, write: true, http: true, hosts: []string{"127.0.0.1"},
		settings: map[string]string{"test_key": "hello-config"},
		input:    "input.txt", output: "output.txt", httpOut: "http.txt", url: srv.URL,
	})
	got, err := os.ReadFile(filepath.Join(work, "output.txt"))
	if err != nil || string(got) != "hello capability" {
		t.Fatalf("output=%q err=%v log=%s", got, err, logText)
	}
	httpGot, err := os.ReadFile(filepath.Join(work, "http.txt"))
	if err != nil || string(httpGot) != "from http" {
		t.Fatalf("http=%q err=%v log=%s", httpGot, err, logText)
	}
	for _, want := range []string{"read=16", "write=0", "http=9", "write_http=0", "config=12:hello-config", "config_unknown=-1"} {
		if !strings.Contains(logText, want) {
			t.Fatalf("log missing %s: %s", want, logText)
		}
	}

	// 路径穿越必须被宿主拒绝，不能写到工作区外。
	outside := filepath.Join(filepath.Dir(work), "escape.txt")
	_ = os.Remove(outside)
	logText = run(work, runOpts{read: true, write: true, input: "input.txt", output: "../escape.txt"})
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
	logText = run(work2, runOpts{input: "input.txt", output: "output.txt"})
	if _, err := os.Stat(filepath.Join(work2, "output.txt")); err == nil {
		t.Fatal("denied write created a file")
	}
	if !strings.Contains(logText, "read=-1") {
		t.Fatalf("denied log=%s", logText)
	}

	// HTTP 域名不在白名单时拒绝。
	logText = run(work, runOpts{
		read: true, write: true, http: true, hosts: []string{"example.com"},
		input: "input.txt", output: "output2.txt", httpOut: "http2.txt", url: srv.URL,
	})
	if !strings.Contains(logText, "http=-2") {
		t.Fatalf("host allowlist log=%s", logText)
	}
	if _, err := os.Stat(filepath.Join(work, "http2.txt")); err == nil {
		t.Fatal("disallowed host wrote a file")
	}
}

// TestWriteByteBudget 验证累计写入超过上限时返回 -7 且不落盘。
func TestWriteByteBudget(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "capabilities", "capabilities.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "input.txt"), []byte("hello capability"), 0o644); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	_, err = Run(context.Background(), wasm, Options{
		Stderr: &errOut, Timeout: 10 * time.Second,
		Args:    []string{"plugin", "input.txt", "output.txt", "http.txt", ""},
		WorkDir: work, AllowRead: true, AllowWrite: true,
		MaxWriteBytes: 8,
	})
	if err != nil {
		t.Fatalf("Run: %v stderr=%s", err, errOut.String())
	}
	if !strings.Contains(errOut.String(), "write=-7") {
		t.Fatalf("write budget log=%s", errOut.String())
	}
	if _, err := os.Stat(filepath.Join(work, "output.txt")); err == nil {
		t.Fatal("超出写预算仍创建了文件")
	}
}

// TestWriteBackupBeforeOverwrite 验证覆盖已有文件前会留下原内容备份与 manifest。
func TestWriteBackupBeforeOverwrite(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "capabilities", "capabilities.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "input.txt"), []byte("hello capability"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "output.txt"), []byte("old content"), 0o644); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "run-1")
	var errOut bytes.Buffer
	if _, err := Run(context.Background(), wasm, Options{
		Stderr: &errOut, Timeout: 10 * time.Second,
		Args:    []string{"plugin", "input.txt", "output.txt", "http.txt", ""},
		WorkDir: work, AllowRead: true, AllowWrite: true, BackupDir: backup,
	}); err != nil {
		t.Fatalf("Run: %v stderr=%s", err, errOut.String())
	}
	got, err := os.ReadFile(filepath.Join(work, "output.txt"))
	if err != nil || string(got) != "hello capability" {
		t.Fatalf("output=%q err=%v", got, err)
	}
	ents, err := os.ReadDir(backup)
	if err != nil || len(ents) != 2 {
		t.Fatalf("backup entries=%v err=%v", ents, err)
	}
	manifest, err := os.ReadFile(filepath.Join(backup, "manifest.txt"))
	if err != nil || !strings.Contains(string(manifest), "output.txt") {
		t.Fatalf("manifest=%q err=%v", manifest, err)
	}
	var restored string
	for _, e := range ents {
		if e.Name() == "manifest.txt" {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(backup, e.Name()))
		restored = string(data)
	}
	if restored != "old content" {
		t.Fatalf("backup content=%q", restored)
	}
}

// TestWriteBackupBudget 验证备份超限时拒绝写入（-8），原文件保持不变。
func TestWriteBackupBudget(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "capabilities", "capabilities.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "input.txt"), []byte("hello capability"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "output.txt"), []byte("old content"), 0o644); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	if _, err := Run(context.Background(), wasm, Options{
		Stderr: &errOut, Timeout: 10 * time.Second,
		Args:    []string{"plugin", "input.txt", "output.txt", "http.txt", ""},
		WorkDir: work, AllowRead: true, AllowWrite: true,
		BackupDir: filepath.Join(t.TempDir(), "run-1"), MaxBackupBytes: 3,
	}); err != nil {
		t.Fatalf("Run: %v stderr=%s", err, errOut.String())
	}
	if !strings.Contains(errOut.String(), "write=-8") {
		t.Fatalf("backup budget log=%s", errOut.String())
	}
	if got, _ := os.ReadFile(filepath.Join(work, "output.txt")); string(got) != "old content" {
		t.Fatalf("超限后不应改写原文件：%q", got)
	}
}

// TestHostCallBudget 验证能力调用预算耗尽后统一返回 -6，且 log 不受预算影响。
func TestHostCallBudget(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "capabilities", "capabilities.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("from http"))
	}))
	defer srv.Close()

	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "input.txt"), []byte("hello capability"), 0o644); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	_, err = Run(context.Background(), wasm, Options{
		Stderr: &errOut, Timeout: 10 * time.Second,
		Args:      []string{"plugin", "input.txt", "output.txt", "http.txt", srv.URL},
		WorkDir:   work,
		AllowRead: true, AllowWrite: true, AllowHTTP: true, HTTPHosts: []string{"127.0.0.1"},
		MaxHostCalls: 1,
	})
	if err != nil {
		t.Fatalf("Run: %v stderr=%s", err, errOut.String())
	}
	logText := errOut.String()
	for _, want := range []string{"read=16", "write=-6", "http=-6"} {
		if !strings.Contains(logText, want) {
			t.Fatalf("budget log missing %s: %s", want, logText)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "output.txt")); err == nil {
		t.Fatal("budget-exhausted write created a file")
	}
	if _, err := os.Stat(filepath.Join(work, "http.txt")); err == nil {
		t.Fatal("budget-exhausted http created a file")
	}
}
