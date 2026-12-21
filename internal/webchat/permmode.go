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
	plan := mode == "plan"
	// 计划模式同时切引擎的 PlanMode（只读工具集/提示词/审批拦截）与 Policy，
	// 并同步到所有会话的运行时引擎，避免只有当前引擎生效。
	if b.eng != nil {
		b.eng.PlanMode = plan
		b.eng.Policy = policy.NewPolicyFromRules(mode, b.cfg.PermRules, b.cfg.PermDirs)
	}
	b.runtimesMu.Lock()
	for _, rt := range b.runtimes {
		if rt == nil || rt.eng == nil {
			continue
		}
		rt.eng.PlanMode = plan
		rt.eng.Policy = policy.NewPolicyFromRules(mode, b.cfg.PermRules, b.cfg.PermDirs)
	}
	b.runtimesMu.Unlock()
	core.Logf("webchat: permission mode -> %s", mode)
	return map[string]interface{}{"perm_mode": mode}, nil
}
