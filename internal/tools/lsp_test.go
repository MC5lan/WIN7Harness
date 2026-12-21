package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLSPLanguageMapping(t *testing.T) {
	if _, _, ok := lspCommandFor("archive.unknown"); ok {
		t.Fatal("unsupported extension should not resolve a server")
	}
}

func TestLSPCommandForFindsNewLanguageServer(t *testing.T) {
	dir := t.TempDir()
	exe := "clangd"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, exe), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	cmd, _, ok := lspCommandFor(filepath.Join(dir, "main.cpp"))
	if !ok || cmd != "clangd" {
		t.Fatalf("lspCommandFor(.cpp) = %q, %v; want clangd", cmd, ok)
	}
	// Java 需要 pom.xml / build.gradle 等作为根。
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "pom.xml"), []byte("<project/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(proj, "src", "main")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := lspRoot("", filepath.Join(sub, "Main.java")); got != proj {
		t.Fatalf("lspRoot = %q, want %q", got, proj)
	}
}

func TestLSPGoDiagnostics(t *testing.T) {
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skipf("gopls 不在 PATH：%v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module lspdiag\n\ngo 1.20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte("package main\n\nfunc main() { var x int = \"bad\"; _ = x }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := runLSP(&Context{WorkDir: dir}, map[string]interface{}{"action": "diagnostics", "path": file})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "cannot use") {
		t.Fatalf("LSP 没有返回类型错误:\n%s", res.Output)
	}
}
