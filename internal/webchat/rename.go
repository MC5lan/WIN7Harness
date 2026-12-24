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
	if b.sessionRunning(id) {
		return nil, errors.New("目标会话正在生成，先停止再重命名")
	}
	rt := b.runtimeFor(id)
	b.sessionMu.Lock()
	var rec *sessionRecord
	var err error
	switch {
	case rt != nil && rt.rec != nil:
		rec = rt.rec
	case b.session != nil && b.session.ID == id:
		rec = b.session
	default:
		rec, err = b.store.load(id)
	}
	if err == nil {
		old := rec.Title
		rec.Title = title
		err = b.store.save(rec)
		if err != nil {
			rec.Title = old
		} else if b.session != nil && b.session.ID == id {
			b.session.Title = title
		}
	}
	b.sessionMu.Unlock()
	if err != nil {
		return nil, err
	}
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}
