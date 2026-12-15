// Package worktree manages opt-in git worktrees so parallel sessions can edit
// the same repository without overwriting each other's files.
//
// A worktree lives next to the repository (never inside it), so file tools see
// an ordinary working directory and the main checkout stays clean.
package worktree

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Info describes a created worktree.
type Info struct {
	Repo   string `json:"repo"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// Status is the short state of a worktree.
type Status struct {
	Branch    string `json:"branch"`
	Changed   int    `json:"changed"`
	Untracked int    `json:"untracked"`
}

func git(dir string, args ...string) (string, error) {
	full := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text == "" {
			return "", fmt.Errorf("git %s 失败：%v", strings.Join(args, " "), err)
		}
		return "", fmt.Errorf("git %s 失败：%s", strings.Join(args, " "), text)
	}
	return text, nil
}

// RepoRoot 返回 dir 所在 git 仓库的顶层目录。
func RepoRoot(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("缺少仓库目录")
	}
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("不是 git 仓库或 git 不可用：%w", err)
	}
	return filepath.Clean(out), nil
}

// Available 判断 dir 是否在 git 仓库内。
func Available(dir string) bool {
	_, err := RepoRoot(dir)
	return err == nil
}

// WorktreePath 是某个会话隔离目录的固定位置：主仓库同级 `.w7h-worktrees`。
func WorktreePath(repoRoot, id string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(repoRoot)), ".w7h-worktrees",
		sanitize(filepath.Base(repoRoot))+"-"+sanitize(id))
}

// BranchName 是隔离会话使用的分支名。
func BranchName(id string) string { return "w7h/" + sanitize(id) }

// Create 为 id 创建（或重新检出）一个 git worktree，并从 HEAD 起一条独立分支。
func Create(repoDir, id string) (Info, error) {
	root, err := RepoRoot(repoDir)
	if err != nil {
		return Info{}, err
	}
	path := WorktreePath(root, id)
	if _, err := os.Stat(path); err == nil {
		return Info{}, fmt.Errorf("隔离目录已存在：%s", path)
	}
	branch := BranchName(id)
	if _, err := git(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		if _, err := git(root, "worktree", "add", path, branch); err != nil {
			return Info{}, err
		}
	} else {
		if _, err := git(root, "worktree", "add", "-b", branch, path, "HEAD"); err != nil {
			return Info{}, err
		}
	}
	return Info{Repo: root, Path: path, Branch: branch}, nil
}

// StatusOf 返回工作树的分支与改动数量。
func StatusOf(dir string) (Status, error) {
	st := Status{}
	if out, err := git(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		st.Branch = out
	}
	out, err := git(dir, "status", "--porcelain=v1")
	if err != nil {
		return st, err
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		st.Changed++
		if strings.HasPrefix(line, "??") {
			st.Untracked++
		}
	}
	return st, nil
}

// Remove 删除工作树；有未提交改动时 git 会拒绝，除非 force。
// 分支本身保留，便于之后重新检出或手动合并。
func Remove(repoDir, path string, force bool) error {
	repoDir = strings.TrimSpace(repoDir)
	path = strings.TrimSpace(path)
	if repoDir == "" || path == "" {
		return fmt.Errorf("缺少仓库或工作树路径")
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, path)
	if _, err := git(repoDir, args...); err != nil {
		return err
	}
	_, _ = git(repoDir, "worktree", "prune")
	return nil
}

// Prune 清理已手工删除目录留下的 worktree 元数据。
func Prune(repoDir string) error {
	repoDir = strings.TrimSpace(repoDir)
	if repoDir == "" {
		return nil
	}
	_, err := git(repoDir, "worktree", "prune")
	return err
}

// Exists 判断隔离目录是否仍存在。
func Exists(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// sanitize 只保留字母、数字、短横线和下划线，避免路径与分支注入。
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "session"
	}
	return out
}
