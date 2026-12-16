//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/core"
)

func TestArchiveCurrentSwitchesToActiveSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	first := &sessionRecord{ID: "first", Title: "First"}
	second := &sessionRecord{ID: "second", Title: "Second"}
	if err := b.store.save(first); err != nil {
		t.Fatal(err)
	}
	if err := b.store.save(second); err != nil {
		t.Fatal(err)
	}
	b.session = first

	st, err := b.archiveSession("first", true)
	if err != nil {
		t.Fatalf("archiveSession: %v", err)
	}
	archived, err := b.store.load("first")
	if err != nil {
		t.Fatal(err)
	}
	if !archived.Archived {
		t.Fatal("archived flag not persisted")
	}
	if st["session_id"] != "second" || b.activeSession().ID != "second" {
		t.Fatalf("active session = %v, want second", st["session_id"])
	}
}
