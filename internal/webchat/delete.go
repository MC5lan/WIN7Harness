//go:build windows

package webchat

import (
	"errors"
	"strings"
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
	if err := b.store.delete(id); err != nil {
		return nil, err
	}
	removeSessionOrder(id)
	b.dropRuntime(id)
	current := b.activeSession()
	if current != nil && current.ID == id {
		var next *sessionRecord
		for _, candidate := range b.store.list() {
			if candidate.Archived {
				continue
			}
			c := candidate
			next = &c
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
	for _, rec := range b.store.list() {
		if !rec.Archived {
			continue
		}
		rec.Archived = false
		if err := b.store.save(&rec); err != nil {
			return nil, err
		}
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}
