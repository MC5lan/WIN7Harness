//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestSaveAndDeleteAgent(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()}}

	ext, err := b.saveAgent("reviewer", "只读代码审查", "read_file, code_search", "你是一名严格的代码审查者。")
	if err != nil {
		t.Fatal(err)
	}
	agents := ext["agents"].([]map[string]interface{})
	if len(agents) != 1 || agents[0]["name"] != "reviewer" {
		t.Fatalf("agent not listed: %+v", agents)
	}
	path := filepath.Join(dir, ".harness", "agents", "reviewer.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "name: reviewer") || !strings.Contains(string(data), "你是一名严格的代码审查者") {
		t.Fatalf("agent file content wrong: %s", data)
	}

	ext, err = b.deleteAgent("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if len(ext["agents"].([]map[string]interface{})) != 0 {
		t.Fatalf("agent not deleted: %+v", ext["agents"])
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("agent file still exists: %v", err)
	}
}
