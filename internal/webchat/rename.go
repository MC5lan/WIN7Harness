//go:build windows

package webchat

import (
	"errors"
	"strings"
)

// renameSession updates the sidebar title without touching the conversation.
func (b *Backend) renameSession(id, title string) (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再重命名")
	}
	id = strings.TrimSpace(id)
	title = strings.TrimSpace(title)
	if id == "" {
		return nil, errors.New("缺少会话 ID")
	}
	if title == "" {
		return nil, errors.New("会话名称不能为空")
	}
	r := []rune(title)
	if len(r) > 80 {
		title = string(r[:80])
	}
	rec, err := b.store.load(id)
	if err != nil {
		return nil, err
	}
	rec.Title = title
	if err := b.store.save(rec); err != nil {
		return nil, err
	}
	b.sessionMu.Lock()
	if b.session != nil && b.session.ID == id {
		b.session.Title = title
	}
	b.sessionMu.Unlock()
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}
