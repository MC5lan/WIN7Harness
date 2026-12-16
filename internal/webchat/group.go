//go:build windows

package webchat

import (
	"errors"
	"strings"
)

// sessionGroup 把会话放进工作目录分组；空字符串表示"未分组"。
// 若该分组绑定了别的工作目录，会一并切换后端工作区并重建引擎：
// 这与 WorkBuddy "一个分组就是一个项目" 的行为一致。
func (b *Backend) sessionGroup(id, group string) (map[string]interface{}, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("缺少会话 ID")
	}
	if b.sessionRunning(id) {
		return nil, errors.New("该会话正在生成，先停止它再改分组")
	}
	group = normalizeSessionGroup(group)

	if group != "" {
		f := loadWorkGroups()
		g := f.find(group)
		if g == nil {
			// 新名字直接登记为分组，沿用当前工作目录，省掉一次"先建分组再选"的操作。
			f.Groups = append(f.Groups, workGroup{Name: group, WorkDir: b.workDir})
		}
		f.Current = group
		if err := saveWorkGroups(f); err != nil {
			return nil, err
		}
		if g != nil {
			if err := b.switchWorkDir(g.WorkDir); err != nil {
				return nil, err
			}
		}
	}

	_ = b.saveCurrent()
	rec, err := b.store.load(id)
	if err != nil {
		return nil, err
	}
	rec.Group = group
	if err := b.store.save(rec); err != nil {
		return nil, err
	}
	// 换组后旧组的手动顺序没有意义，回到“最新在前”。
	removeSessionOrder(id)
	b.sessionMu.Lock()
	if b.session != nil && b.session.ID == id {
		b.session.Group = group
	}
	b.sessionMu.Unlock()
	b.dispatch("sessionsChanged", b.sessionsView())
	return b.state(), nil
}

func normalizeSessionGroup(group string) string {
	group = strings.Join(strings.Fields(strings.TrimSpace(group)), " ")
	r := []rune(group)
	if len(r) > 40 {
		group = string(r[:40])
	}
	return group
}
