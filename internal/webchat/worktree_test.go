//go:build windows

package webchat

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"win7harness/internal/core"
)

func initGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git 不可用")
	}
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init"}, {"config", "user.email", "test@example.com"},
		{"config", "user.name", "tester"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "base.txt"}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return repo
}

func TestSessionIsolationLifecycle(t *testing.T) {
	repo := initGitRepo(t)
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = repo
	b := &Backend{cfg: cfg, workDir: repo, store: newSessionStore()}
	rec := &sessionRecord{ID: "iso-1", Title: "Iso"}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	b.session = rec

	if _, err := b.isolateSession("iso-1"); err != nil {
		t.Fatalf("isolateSession: %v", err)
	}
	loaded, err := b.store.load("iso-1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.IsolatedWorkDir == "" || loaded.IsolatedRepo == "" {
		t.Fatalf("隔离字段未保存：%+v", loaded)
	}
	if st, err := os.Stat(loaded.IsolatedWorkDir); err != nil || !st.IsDir() {
		t.Fatalf("隔离目录不存在：%v", err)
	}
	if b.activeSession().IsolatedWorkDir != loaded.IsolatedWorkDir {
		t.Fatal("活动会话没有同步隔离目录")
	}

	isoDir := loaded.IsolatedWorkDir
	// 有未提交改动时默认拒绝移除。
	if err := os.WriteFile(filepath.Join(isoDir, "dirty.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.unisolateSession("iso-1", false); err == nil {
		t.Fatal("有未提交改动时应拒绝移除")
	}
	if _, err := b.unisolateSession("iso-1", true); err != nil {
		t.Fatalf("强制移除：%v", err)
	}
	loaded, err = b.store.load("iso-1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.IsolatedWorkDir != "" || loaded.IsolatedRepo != "" {
		t.Fatalf("隔离字段未清空：%+v", loaded)
	}
	if _, err := os.Stat(isoDir); err == nil {
		t.Fatalf("隔离目录仍存在：%s", isoDir)
	}
}

func TestInactiveWorktreeChangeDropsCachedRuntime(t *testing.T) {
	repo := initGitRepo(t)
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = repo
	b := &Backend{cfg: cfg, workDir: repo, store: newSessionStore(), session: &sessionRecord{ID: "B"}}
	rec := &sessionRecord{ID: "A", Title: "A"}
	if e := b.store.save(rec); e != nil {
		t.Fatal(e)
	}
	b.putRuntime(&sessionRuntime{rec: rec})
	if _, e := b.isolateSession("A"); e != nil {
		t.Fatal(e)
	}
	if rt := b.runtimeFor("A"); rt != nil || rec.IsolatedWorkDir == "" {
		t.Fatal("created worktree but kept stale runtime")
	}
	b.putRuntime(&sessionRuntime{rec: rec})
	if _, e := b.unisolateSession("A", false); e != nil {
		t.Fatal(e)
	}
	if rt := b.runtimeFor("A"); rt != nil || rec.IsolatedWorkDir != "" {
		t.Fatal("removed worktree but kept stale runtime")
	}
	got, e := b.store.load("A")
	if e != nil || got.IsolatedWorkDir != "" || b.activeSession().ID != "B" {
		t.Fatalf("record %v, err %v", got, e)
	}
}
