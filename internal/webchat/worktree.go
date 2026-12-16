//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/worktree"
)

// isolateSession 把会话切到独立 git worktree：同一仓库的多个会话各改各的目录，
// 不再互相覆盖。工作树建在主仓库同级的 .w7h-worktrees 下，会话记录保存路径。
func (b *Backend) isolateSession(id string) (map[string]interface{}, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少会话 ID")
	}
	if b.sessionRunning(id) {
		return nil, errors.New("该会话正在生成，先停止再创建隔离工作区")
	}
	rec, err := b.store.load(id)
	if err != nil {
		return nil, fmt.Errorf("读取会话失败：%v", err)
	}
	if strings.TrimSpace(rec.IsolatedWorkDir) != "" {
		return b.state(), nil
	}
	repo := strings.TrimSpace(b.workDir)
	if g := strings.TrimSpace(rec.Group); g != "" {
		if grp := loadWorkGroups().find(g); grp != nil {
			repo = grp.WorkDir
		}
	}
	info, err := worktree.Create(repo, id)
	if err != nil {
		return nil, fmt.Errorf("创建隔离工作区失败：%v", err)
	}
	rec.IsolatedWorkDir = info.Path
	rec.IsolatedRepo = info.Repo
	if err := b.store.save(rec); err != nil {
		_ = worktree.Remove(info.Repo, info.Path, true)
		return nil, err
	}
	b.syncIsolationToActive(id, info.Path, info.Repo)
	core.Logf("webchat: 会话 %s 已隔离到 %s（分支 %s）", id, info.Path, info.Branch)
	if err := b.rebuildIfActive(id); err != nil {
		return nil, err
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}

// unisolateSession 移除会话的隔离工作树并回到分组目录。
// 有未提交改动时默认拒绝，discard=true 才会强制删除。
func (b *Backend) unisolateSession(id string, discard bool) (map[string]interface{}, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少会话 ID")
	}
	if b.sessionRunning(id) {
		return nil, errors.New("该会话正在生成，先停止再移除隔离工作区")
	}
	rec, err := b.store.load(id)
	if err != nil {
		return nil, fmt.Errorf("读取会话失败：%v", err)
	}
	dir := strings.TrimSpace(rec.IsolatedWorkDir)
	if dir == "" {
		return b.state(), nil
	}
	repo := strings.TrimSpace(rec.IsolatedRepo)
	if worktree.Exists(dir) {
		if repo == "" {
			return nil, errors.New("隔离工作区缺少所属仓库记录，无法安全移除")
		}
		if err := worktree.Remove(repo, dir, discard); err != nil {
			return nil, fmt.Errorf("移除隔离工作区失败（先提交改动，或选择强制删除）：%v", err)
		}
	} else if repo != "" {
		_ = worktree.Prune(repo)
	}
	rec.IsolatedWorkDir = ""
	rec.IsolatedRepo = ""
	if err := b.store.save(rec); err != nil {
		return nil, err
	}
	b.syncIsolationToActive(id, "", "")
	core.Logf("webchat: 会话 %s 已移除隔离工作区", id)
	if err := b.rebuildIfActive(id); err != nil {
		return nil, err
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}

// syncIsolationToActive 把落盘后的隔离字段同步到内存中的活动会话。
func (b *Backend) syncIsolationToActive(id, dir, repo string) {
	b.sessionMu.Lock()
	if b.session != nil && b.session.ID == id {
		b.session.IsolatedWorkDir = dir
		b.session.IsolatedRepo = repo
	}
	b.sessionMu.Unlock()
}

// rebuildIfActive 在会话是当前会话时重建引擎，让新的目录立即生效。
func (b *Backend) rebuildIfActive(id string) error {
	cur := b.activeSession()
	if cur == nil || cur.ID != id {
		return nil
	}
	b.dropRuntime(id)
	return b.startEngine(cur)
}
