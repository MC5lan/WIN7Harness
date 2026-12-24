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

func TestRenameInactiveRuntimeSurvivesSave(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore(), session: &sessionRecord{ID: "B"}}
	rec := &sessionRecord{ID: "A", Title: "old"}
	if e := b.store.save(rec); e != nil {
		t.Fatal(e)
	}
	b.putRuntime(&sessionRuntime{rec: rec})
	if _, e := b.renameSession("A", "new"); e != nil {
		t.Fatal(e)
	}
	loaded, e := b.store.load("A")
	if e != nil {
		t.Fatal(e)
	}
	if e = b.activateSession(loaded); e != nil {
		t.Fatal(e)
	}
	if e = b.saveCurrent(); e != nil {
		t.Fatal(e)
	}
	loaded, e = b.store.load("A")
	if e != nil || loaded.Title != "new" {
		t.Fatalf("title=%v err=%v", loaded, e)
	}
}
