package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 引擎必须把会话级 ReadTracker 注入每个工具调用；否则工具层单测全绿、
// 真实 Agent 路径却完全没有 stale 防护。
func TestEngineInjectsReadTracker(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := New(nil, "test-model", dir)
	out, _ := e.execToolRaw("read_file", `{"path":"a.txt"}`)
	if strings.Contains(out, "错误") {
		t.Fatalf("read_file 失败: %s", out)
	}

	if err := os.WriteFile(p, []byte("external-change"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _ = e.execToolRaw("write_file", `{"path":"a.txt","content":"agent"}`)
	if !strings.Contains(out, "读取后已变化") {
		t.Fatalf("引擎路径应触发 stale 拦截，实际: %s", out)
	}
	if got, _ := os.ReadFile(p); string(got) != "external-change" {
		t.Fatalf("拒绝后文件不应被改，实际: %q", got)
	}

	e.Confirm = func(string, string) bool { return true }
	out, _ = e.execToolRaw("write_file", `{"path":"a.txt","content":"agent"}`)
	if strings.Contains(out, "错误") {
		t.Fatalf("用户确认后应允许写入: %s", out)
	}
	if got, _ := os.ReadFile(p); string(got) != "agent" {
		t.Fatalf("确认后应写入，实际: %q", got)
	}
}

func TestEngineResetClearsReadTracker(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := New(nil, "test-model", dir)
	if out, _ := e.execToolRaw("read_file", `{"path":"a.txt"}`); strings.Contains(out, "错误") {
		t.Fatalf("read_file 失败: %s", out)
	}
	e.Reset()
	if err := os.WriteFile(p, []byte("external-change"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Reset 后是全新会话，没有旧基线；保持 write_file 的旧行为，不误报 stale。
	out, _ := e.execToolRaw("write_file", `{"path":"a.txt","content":"agent"}`)
	if strings.Contains(out, "读取后已变化") {
		t.Fatalf("Reset 后不应保留旧会话的 stale 基线: %s", out)
	}
}
