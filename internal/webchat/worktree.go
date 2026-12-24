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
	if err := b.saveIsolation(rec, info.Path, info.Repo); err != nil {
		_ = worktree.Remove(info.Repo, info.Path, true)
		return nil, err
	}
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
	if err := b.saveIsolation(rec, "", ""); err != nil {
		return nil, err
	}
	core.Logf("webchat: 会话 %s 已移除隔离工作区", id)
	if err := b.rebuildIfActive(id); err != nil {
		return nil, err
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}

// Change the same record used by in-flight session saves, under their lock.
func (b *Backend) saveIsolation(rec *sessionRecord, dir, repo string) error {
	rt := b.runtimeFor(rec.ID)
	b.sessionMu.Lock()
	defer b.sessionMu.Unlock()
	if rt != nil && rt.rec != nil {
		rec = rt.rec
	} else if b.session != nil && b.session.ID == rec.ID {
		rec = b.session
	}
	oldDir, oldRepo := rec.IsolatedWorkDir, rec.IsolatedRepo
	rec.IsolatedWorkDir, rec.IsolatedRepo = dir, repo
	if err := b.store.save(rec); err != nil {
		rec.IsolatedWorkDir, rec.IsolatedRepo = oldDir, oldRepo
		return err
	}
	if b.session != nil && b.session.ID == rec.ID {
		b.session.IsolatedWorkDir, b.session.IsolatedRepo = dir, repo
	}
	return nil
}

// rebuildIfActive 在会话是当前会话时重建引擎，让新的目录立即生效。
func (b *Backend) rebuildIfActive(id string) error {
	// An inactive session can have a cached engine too; never reuse its old directory.
	b.dropRuntime(id)
	cur := b.activeSession()
	if cur == nil || cur.ID != id {
		return nil
	}
	return b.startEngine(cur)
}
