//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
)

// saveAgent 把"专家/子代理"定义写到工作区 .harness/agents，随项目进版本库。
// 同名文件覆盖，便于用户修正提示词；名称为空或目录不可写时明确报错。
func (b *Backend) saveAgent(name, desc, tools, body string) (map[string]interface{}, error) {
	workDir := strings.TrimSpace(b.workDir)
	if workDir == "" {
		return nil, errors.New("尚未设置工作目录")
	}
	name = strings.Join(strings.Fields(strings.TrimSpace(name)), " ")
	if name == "" {
		return nil, errors.New("子代理名称不能为空")
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, errors.New("职责说明不能为空")
	}
	dir := core.AgentsDir(workDir)
	if dir == "" {
		return nil, errors.New("无法定位子代理目录")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file := safeSkillName(name)
	if file == "" {
		return nil, errors.New("子代理名称不合法")
	}
	path := filepath.Join(dir, file+".md")

	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("name: " + name + "\n")
	desc = strings.Join(strings.Fields(strings.TrimSpace(desc)), " ")
	if r := []rune(desc); len(r) > 120 {
		desc = string(r[:120])
	}
	if desc != "" {
		sb.WriteString("description: " + desc + "\n")
	}
	tools = strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(tools), "，", ",")), " ")
	if tools != "" {
		sb.WriteString("tools: " + tools + "\n")
	}
	sb.WriteString("---\n\n")
	sb.WriteString(body)
	sb.WriteString("\n")
	if err := core.WriteFileAtomic(path, []byte(sb.String()), 0o644); err != nil {
		return nil, err
	}
	core.Logf("webchat: agent saved name=%s path=%s", name, path)
	return b.extensions(), nil
}

func (b *Backend) deleteAgent(name string) (map[string]interface{}, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("缺少子代理名称")
	}
	if strings.TrimSpace(b.workDir) == "" {
		return nil, errors.New("尚未设置工作目录")
	}
	defs, _ := core.LoadAgentDefs(b.workDir)
	for _, def := range defs {
		if !strings.EqualFold(def.Name, name) {
			continue
		}
		path := filepath.Clean(def.Path)
		base := filepath.Clean(core.AgentsDir(b.workDir))
		if base == "" || !strings.HasPrefix(strings.ToLower(path), strings.ToLower(base)+string(filepath.Separator)) {
			return nil, errors.New("拒绝删除工作区之外的子代理文件")
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("删除失败：%w", err)
		}
		core.Logf("webchat: agent removed name=%s path=%s", name, path)
		return b.extensions(), nil
	}
	return nil, errors.New("未找到该子代理")
}
