//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/core"
)

func TestRenameSessionUpdatesCurrent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	rec := &sessionRecord{ID: "rename-me", Title: "旧标题"}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	b.session = rec
	st, err := b.renameSession("rename-me", "新标题")
	if err != nil {
		t.Fatalf("renameSession: %v", err)
	}
	loaded, err := b.store.load("rename-me")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Title != "新标题" || b.activeSession().Title != "新标题" {
		t.Fatalf("title = %q / %q", loaded.Title, b.activeSession().Title)
	}
	if st["session_id"] != "rename-me" {
		t.Fatalf("state session = %v", st["session_id"])
	}
}
