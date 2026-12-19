//go:build windows

package webchat

import (
	"errors"
	"strings"
)

// archiveSession hides or restores a session in the sidebar. Archiving the
// current session switches to the newest remaining active session, or creates
// a fresh one when no active sessions remain.
func (b *Backend) archiveSession(id string, archived bool) (map[string]interface{}, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少会话 ID")
	}
	// 只拦目标会话；别的会话在跑不影响归档/恢复。
	if b.sessionRunning(id) {
		return nil, errors.New("该会话正在生成，先停止它再归档")
	}
	_ = b.saveCurrent()
	rec, err := b.store.load(id)
	if err != nil {
		return nil, err
	}
	rec.Archived = archived
	if err := b.store.save(rec); err != nil {
		return nil, err
	}

	current := b.activeSession()
	if archived && current != nil && current.ID == id {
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
