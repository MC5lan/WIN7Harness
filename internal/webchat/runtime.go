//go:build windows

package webchat

import (
	"errors"
	"strings"

	"win7harness/internal/core"
)

// updateRuntime switches the active model and reasoning effort from the
// composer without opening the settings page. It persists the choice and
// rebuilds the current engine in place, preserving the active session.
func (b *Backend) updateRuntime(model, effort string) (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再切换模型")
	}
	cfg := b.cfg
	if cfg == nil {
		return nil, errors.New("配置未加载")
	}
	p := cfg.Provider()
	model = core.NormalizeModelID(p.BaseURL, strings.TrimSpace(model))
	if model == "" {
		model = strings.TrimSpace(p.Model)
	}
	if model == "" {
		return nil, errors.New("请选择模型")
	}
	effort = choose(effort, []string{"auto", "low", "medium", "high"}, "auto")
	if cfg.Model == model && cfg.ReasoningEffort == effort && b.model == model {
		return b.state(), nil
	}
	cfg.Model = model
	if cfg.ActiveProvider >= 0 && cfg.ActiveProvider < len(cfg.Providers) {
		cfg.Providers[cfg.ActiveProvider].Model = model
	}
	cfg.ReasoningEffort = effort
	_ = b.saveCurrent()
	if err := cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(cfg)
	core.Logf("webchat: runtime model=%s reasoning=%s", model, effort)
	rec := b.activeSession()
	if rec != nil {
		// 模型/推理强度变了，必须重建当前会话引擎才能生效。
		b.dropRuntime(rec.ID)
	}
	if err := b.startEngine(rec); err != nil {
		return nil, err
	}
	return b.state(), nil
}
