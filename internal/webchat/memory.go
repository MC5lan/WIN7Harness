//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"strings"

	"win7harness/internal/core"
)

const memoryFormMaxRunes = 400

// memoryList 返回用户级与当前项目级长期记忆，供设置页“记忆”面板展示与管理。
func (b *Backend) memoryList() (map[string]interface{}, error) {
	return b.memoryView(), nil
}

func (b *Backend) memoryView() map[string]interface{} {
	workDir := strings.TrimSpace(b.workDir)
	user := core.LoadUserMemory()
	if user == nil {
		user = []core.MemEntry{}
	}
	project := []core.MemEntry{}
	projectFile := ""
	if workDir != "" {
		project = core.LoadMemory(workDir)
		if project == nil {
			project = []core.MemEntry{}
		}
		projectFile = core.MemoryFile(workDir)
	}
	return map[string]interface{}{
		"work_dir":     workDir,
		"user_file":    core.UserMemoryFile(),
		"project_file": projectFile,
		"user":         user,
		"project":      project,
		"auto_summary": b.cfg != nil && b.cfg.MemoryAutoSummary,
		"limits": map[string]int{
			"max_entries":    core.MemoryMaxEntries,
			"max_text_runes": memoryFormMaxRunes,
		},
	}
}

// memorySetConfig 保存自动沉淀长期记忆开关（默认关闭；开启后额外调用模型）。
func (b *Backend) memorySetConfig(autoSummary bool) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.cfg.MemoryAutoSummary = autoSummary
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(b.cfg)
	return b.memoryView(), nil
}

func memoryFormScope(scope string) (string, error) {
	sc := core.NormalizeMemoryScope(scope)
	if sc != core.MemoryScopeProject && sc != core.MemoryScopeUser {
		return "", errors.New("记忆作用域只能是 user 或 project")
	}
	return sc, nil
}

func memoryFormText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("记忆内容不能为空")
	}
	if n := len([]rune(text)); n > memoryFormMaxRunes {
		return "", fmt.Errorf("单条记忆请控制在 %d 字以内（当前 %d 字）", memoryFormMaxRunes, n)
	}
	return text, nil
}

func memoryFormTag(tag string) string {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return "note"
	}
	return tag
}

func memoryDuplicate(scope, workDir, text, skipID string) bool {
	entries, err := core.LoadMemories(scope, workDir)
	if err != nil {
		return false
	}
	text = strings.TrimSpace(text)
	for _, e := range entries {
		if skipID != "" && e.ID == skipID {
			continue
		}
		if strings.TrimSpace(e.Text) == text {
			return true
		}
	}
	return false
}

// memoryAdd 新增一条用户级或项目级记忆。
func (b *Backend) memoryAdd(scope, tag, text string) (map[string]interface{}, error) {
	sc, err := memoryFormScope(scope)
	if err != nil {
		return nil, err
	}
	text, err = memoryFormText(text)
	if err != nil {
		return nil, err
	}
	tag = memoryFormTag(tag)
	if memoryDuplicate(sc, b.workDir, text, "") {
		return nil, errors.New("该作用域已存在相同内容的记忆")
	}
	if _, err := core.AppendMemoryScoped(sc, b.workDir, tag, text); err != nil {
		return nil, err
	}
	return b.memoryView(), nil
}

// memoryUpdate 修改指定作用域的一条记忆。
func (b *Backend) memoryUpdate(scope, id, tag, text string) (map[string]interface{}, error) {
	sc, err := memoryFormScope(scope)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, core.ErrMemoryNotFound
	}
	text, err = memoryFormText(text)
	if err != nil {
		return nil, err
	}
	tag = memoryFormTag(tag)
	if memoryDuplicate(sc, b.workDir, text, id) {
		return nil, errors.New("该作用域已存在相同内容的记忆")
	}
	if err := core.UpdateMemory(sc, b.workDir, id, tag, text); err != nil {
		return nil, err
	}
	return b.memoryView(), nil
}

// memoryDelete 删除指定作用域的一条记忆。
func (b *Backend) memoryDelete(scope, id string) (map[string]interface{}, error) {
	sc, err := memoryFormScope(scope)
	if err != nil {
		return nil, err
	}
	if err := core.DeleteMemory(sc, b.workDir, strings.TrimSpace(id)); err != nil {
		return nil, err
	}
	return b.memoryView(), nil
}

// memoryClear 清空指定作用域的全部记忆。
func (b *Backend) memoryClear(scope string) (map[string]interface{}, error) {
	sc, err := memoryFormScope(scope)
	if err != nil {
		return nil, err
	}
	if err := core.ClearMemories(sc, b.workDir); err != nil {
		return nil, err
	}
	return b.memoryView(), nil
}
