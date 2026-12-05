//go:build windows

package webchat

import (
	"errors"
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/policy"
)

// setPermMode 是输入框权限 chip 的一键切换入口。
// 同步更新正在运行的引擎策略，避免"界面显示自动执行，实际仍逐次确认"。
func (b *Backend) setPermMode(mode string) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "ask", "auto", "plan":
	default:
		return nil, errors.New("未知的权限模式")
	}
	b.cfg.PermMode = mode
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(b.cfg)
	if b.eng != nil {
		b.eng.Policy = policy.NewPolicyFromRules(mode, b.cfg.PermRules, b.cfg.PermDirs)
	}
	core.Logf("webchat: permission mode -> %s", mode)
	return map[string]interface{}{"perm_mode": mode}, nil
}
