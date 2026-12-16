package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git 不可用")
	}
	repo := t.TempDir()
	runGit(t, repo, "init")
	runGit(t, repo, "config", "user.email", "test@example.com")
	runGit(t, repo, "config", "user.name", "tester")
	if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "base.txt")
	runGit(t, repo, "commit", "-m", "init")
	return repo
}

func TestCreateStatusRemove(t *testing.T) {
	repo := initRepo(t)
	root, err := RepoRoot(repo)
	if err != nil {
		t.Fatalf("RepoRoot: %v", err)
	}
	// Windows 临时目录可能是 junction 或短路径，用 SameFile 比较真实身份。
	ri, err1 := os.Stat(repo)
	gi, err2 := os.Stat(root)
	if err1 != nil || err2 != nil || !os.SameFile(ri, gi) {
		t.Fatalf("root=%q repo=%q err=%v/%v", root, repo, err1, err2)
	}

	info, err := Create(repo, "session/1")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !Exists(info.Path) {
		t.Fatalf("工作树不存在：%s", info.Path)
	}
	if !strings.HasPrefix(info.Branch, "w7h/") {
		t.Fatalf("branch=%q", info.Branch)
	}
	if _, err := os.Stat(filepath.Join(info.Path, "base.txt")); err != nil {
		t.Fatalf("工作树没有检出 HEAD 内容：%v", err)
	}

	st, err := StatusOf(info.Path)
	if err != nil {
		t.Fatalf("StatusOf: %v", err)
	}
	if st.Changed != 0 || st.Branch == "" {
		t.Fatalf("unexpected status: %+v", st)
	}

	if err := os.WriteFile(filepath.Join(info.Path, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = StatusOf(info.Path)
	if err != nil || st.Changed == 0 || st.Untracked == 0 {
		t.Fatalf("status=%+v err=%v", st, err)
	}
	if err := Remove(repo, info.Path, false); err == nil {
		t.Fatal("有未提交改动时不应静默删除")
	}
	if err := Remove(repo, info.Path, true); err != nil {
		t.Fatalf("force remove: %v", err)
	}
	if Exists(info.Path) {
		t.Fatal("工作树仍存在")
	}

	// 分支保留，再次创建同一会话应复用分支。
	again, err := Create(repo, "session/1")
	if err != nil {
		t.Fatalf("recreate: %v", err)
	}
	if again.Branch != info.Branch {
		t.Fatalf("branch=%q want %q", again.Branch, info.Branch)
	}
	if err := Remove(repo, again.Path, true); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreePathStaysOutOfRepo(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	p := WorktreePath(repo, "abc")
	rel, err := filepath.Rel(repo, p)
	if err != nil {
		t.Fatal(err)
	}
	if rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..") {
		t.Fatalf("工作树不应位于仓库内：%s", p)
	}
}
