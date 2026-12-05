//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestWorkGroupRoundTrip(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	f := workGroupFile{Groups: []workGroup{{Name: "win7", WorkDir: dir}}, Current: "win7"}
	if err := saveWorkGroups(f); err != nil {
		t.Fatal(err)
	}
	got := loadWorkGroups()
	if len(got.Groups) != 1 || got.Current != "win7" {
		t.Fatalf("round trip failed: %+v", got)
	}
	if g := got.find("WIN7"); g == nil || g.WorkDir != dir {
		t.Fatalf("case-insensitive find failed: %+v", got.Groups)
	}
}

func TestSessionGroupSwitchesWorkDir(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	dir1 := t.TempDir()
	cfg.WorkDir = dir1
	b := &Backend{cfg: cfg, workDir: dir1, store: &sessionStore{dir: t.TempDir()}}
	rec := &sessionRecord{ID: "s1", Title: "t"}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	b.session = rec
	dir2 := t.TempDir()
	if _, err := b.workGroupAdd("p2", dir2); err != nil {
		t.Fatal(err)
	}
	st, err := b.sessionGroup("s1", "p2")
	if err != nil {
		t.Fatal(err)
	}
	if b.workDir != dir2 || cfg.WorkDir != dir2 || st["workdir"] != dir2 {
		t.Fatalf("workdir not switched: backend=%s cfg=%s state=%v", b.workDir, cfg.WorkDir, st["workdir"])
	}
	loaded, err := b.store.load("s1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Group != "p2" {
		t.Fatalf("session group not saved: %q", loaded.Group)
	}
}

func TestNormalizeSessionGroup(t *testing.T) {
	if got := normalizeSessionGroup("  项目  一  "); got != "项目 一" {
		t.Fatalf("spaces not normalized: %q", got)
	}
	if got := normalizeSessionGroup(strings.Repeat("a", 50)); len([]rune(got)) != 40 {
		t.Fatalf("group name not capped: %d", len([]rune(got)))
	}
}

func TestContextResolveFile(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	p := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(p, []byte("hello context"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &Backend{workDir: dir, store: &sessionStore{dir: t.TempDir()}}
	out, err := b.contextResolve(`[{"kind":"file","ref":"note.txt"}]`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "hello context") || !strings.Contains(out, "note.txt") {
		t.Fatalf("file context missing: %q", out)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	raw := `[{"kind":"file","ref":"` + strings.ReplaceAll(outside, `\`, `\\`) + `"}]`
	out, err = b.contextResolve(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "已拒绝") || strings.Contains(out, "secret") {
		t.Fatalf("outside workspace not rejected: %q", out)
	}
}
