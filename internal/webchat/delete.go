//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"strings"

	"win7harness/internal/worktree"
)

// deleteSession removes a conversation from disk. Deleting the active session
// switches to the newest remaining active session, or creates a fresh one.
func (b *Backend) deleteSession(id string) (map[string]interface{}, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少会话 ID")
	}
	// 只拦目标会话；别的会话在跑不影响删除。
	if b.sessionRunning(id) {
		return nil, errors.New("该会话正在生成，先停止它再删除")
	}
	_ = b.saveCurrent()
	// 隔离工作树先清理：有未提交改动时拒绝删除，避免丢代码。
	if rec, err := b.store.load(id); err == nil && strings.TrimSpace(rec.IsolatedWorkDir) != "" {
		if worktree.Exists(rec.IsolatedWorkDir) {
			if err := worktree.Remove(rec.IsolatedRepo, rec.IsolatedWorkDir, false); err != nil {
				return nil, fmt.Errorf("该会话有隔离工作区，先提交/清理改动或手动移除：%v", err)
			}
		} else if strings.TrimSpace(rec.IsolatedRepo) != "" {
			_ = worktree.Prune(rec.IsolatedRepo)
		}
	}
	if err := b.store.delete(id); err != nil {
		return nil, err
	}
	// 清理该会话的工具卡展开状态等界面偏好，避免 web-ui-prefs.json 长期累积撞上 1 MiB 上限。
	deleteUIPref("w7h.tools." + id)
	removeSessionOrder(id)
	b.dropRuntime(id)
	current := b.activeSession()
	if current != nil && current.ID == id {
		var next *sessionRecord
		for _, candidate := range b.store.list() {
			if candidate.Archived {
				continue
			}
			loaded, err := b.store.load(candidate.ID)
			if err != nil {
				continue
			}
			next = loaded
			break
		}
		if next == nil {
			next = &sessionRecord{ID: newSessionID(), Title: "新会话"}
			if err := b.store.save(next); err != nil {
				return nil, err
			}
		}
		b.dropRuntime(id)
		b.eng = nil
		b.sessionMu.Lock()
		b.session = next
		b.sessionMu.Unlock()
		if err := b.activateSession(next); err != nil {
			return nil, err
		}
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}

// restoreAllArchived returns every archived conversation to the active list.
func (b *Backend) restoreAllArchived() (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再恢复会话")
	}
	for _, meta := range b.store.list() {
		if !meta.Archived {
			continue
		}
		rec, err := b.store.load(meta.ID)
		if err != nil {
			return nil, err
		}
		rec.Archived = false
		if err := b.store.save(rec); err != nil {
			return nil, err
		}
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}
