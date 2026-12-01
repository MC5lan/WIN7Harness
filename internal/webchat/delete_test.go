//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/core"
)

func TestDeleteCurrentSessionSwitches(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	first := &sessionRecord{ID: "delete-first", Title: "First"}
	second := &sessionRecord{ID: "delete-second", Title: "Second"}
	if err := b.store.save(first); err != nil {
		t.Fatal(err)
	}
	if err := b.store.save(second); err != nil {
		t.Fatal(err)
	}
	b.session = first
	st, err := b.deleteSession("delete-first")
	if err != nil {
		t.Fatalf("deleteSession: %v", err)
	}
	if _, err := b.store.load("delete-first"); err == nil {
		t.Fatal("deleted session still loads")
	}
	if st["session_id"] != "delete-second" || b.activeSession().ID != "delete-second" {
		t.Fatalf("active = %v", st["session_id"])
	}
}

func TestRestoreAllArchived(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	rec := &sessionRecord{ID: "restore-me", Title: "Archived", Archived: true}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	if _, err := b.restoreAllArchived(); err != nil {
		t.Fatalf("restoreAllArchived: %v", err)
	}
	loaded, err := b.store.load("restore-me")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Archived {
		t.Fatal("session remains archived")
	}
}
