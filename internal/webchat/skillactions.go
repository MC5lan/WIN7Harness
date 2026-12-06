//go:build windows

package webchat

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"win7harness/internal/core"
	"win7harness/internal/skills"
)

// copySkill 把内置/全局技能复制一份到项目或全局目录，变成用户可编辑的 Markdown。
// 同名目标已存在时不覆盖，避免把用户改过的内容冲掉。
func (b *Backend) copySkill(name, scope string) (string, error) {
	sk, ok := skills.Find(b.workDir, name)
	if !ok {
		return "", errors.New("找不到技能：" + name)
	}
	var dir string
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "project":
		if strings.TrimSpace(b.workDir) == "" {
			return "", errors.New("尚未设置工作目录")
		}
		dir = skills.ProjectDir(b.workDir)
	case "global":
		dir = skills.GlobalDir()
	default:
		return "", errors.New("目标范围只能是 project 或 global")
	}
	safe := safeSkillName(sk.Name)
	if safe == "" {
		return "", errors.New("技能名称不合法")
	}
	target := filepath.Join(dir, safe+".md")
	if _, err := os.Stat(target); err == nil {
		return "", errors.New("目标已存在：" + target)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := core.WriteFileAtomic(target, []byte(skillMarkdown(sk)), 0o644); err != nil {
		return "", err
	}
	core.Logf("webchat: skill copied name=%s scope=%s path=%s", sk.Name, scope, target)
	return target, nil
}

func safeSkillName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	r := []rune(out)
	if len(r) > 60 {
		out = string(r[:60])
	}
	return out
}

func skillMarkdown(sk skills.Skill) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + sk.Name + "\n")
	if sk.Desc != "" {
		b.WriteString("description: " + sk.Desc + "\n")
	}
	if sk.When != "" {
		b.WriteString("when: " + sk.When + "\n")
	}
	if sk.Category != "" {
		b.WriteString("category: " + sk.Category + "\n")
	}
	if sk.Tags != "" {
		b.WriteString("tags: " + sk.Tags + "\n")
	}
	b.WriteString("version: 1\n")
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(sk.Body))
	b.WriteString("\n")
	return b.String()
}

// toggleSkill 启用或禁用指定技能（含内置/全局/项目技能），持久化至 config.disabled_skills 并立即发布配置。
func (b *Backend) toggleSkill(name string, enabled bool) (map[string]interface{}, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("技能名称不能为空")
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	seen := map[string]bool{}
	next := make([]string, 0, len(b.cfg.DisabledSkills)+1)
	for _, existing := range b.cfg.DisabledSkills {
		trimmed := strings.TrimSpace(existing)
		low := strings.ToLower(trimmed)
		if low == "" || seen[low] {
			continue
		}
		if strings.EqualFold(trimmed, name) {
			if !enabled {
				seen[low] = true
				next = append(next, trimmed)
			}
			continue
		}
		seen[low] = true
		next = append(next, trimmed)
	}
	if !enabled && !seen[strings.ToLower(name)] {
		next = append(next, name)
	}
	b.cfg.DisabledSkills = next
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(b.cfg)
	core.Logf("webchat: skill toggled name=%s enabled=%v", name, enabled)
	return b.extensions(), nil
}
