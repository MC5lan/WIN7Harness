//go:build windows

package webchat

import (
	"context"
	"errors"
	"strings"
	"time"

	"win7harness/internal/bootstrap"
	"win7harness/internal/core"
)

// fetchModels asks the active provider's /models endpoint for the current
// model catalog and caches it in the provider configuration. It never changes
// the selected model; the UI only uses the result to refresh its choices.
func (b *Backend) fetchModels() (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再刷新模型")
	}
	cfg := b.cfg
	if cfg == nil || len(cfg.Providers) == 0 {
		return nil, errors.New("模型配置未加载")
	}
	p := cfg.Provider()
	model := strings.TrimSpace(p.Model)
	if model == "" {
		model = strings.TrimSpace(cfg.Model)
	}
	client, _, _ := bootstrap.NewClientFor(cfg, p, model)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	infos, err := client.ListModelsWithMeta(ctx)
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(infos))
	if p.ModelCaps == nil {
		p.ModelCaps = map[string]core.ModelCapabilities{}
	}
	for _, info := range infos {
		models = append(models, info.ID)
		if info.ContextWindow > 0 || info.MaxOutput > 0 {
			p.ModelCaps[info.ID] = core.ModelCapabilities{
				ContextWindow: info.ContextWindow,
				MaxOutput:     info.MaxOutput,
				Source:        "端点 /models 元数据",
			}
		}
	}
	if len(models) == 0 {
		models = append([]string(nil), p.Models...)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(models)+2)
	for _, list := range [][]string{models, {p.Model, cfg.Model}} {
		for _, m := range list {
			m = strings.TrimSpace(m)
			if m == "" || seen[m] {
				continue
			}
			seen[m] = true
			out = append(out, m)
		}
	}
	p.Models = out
	if cfg.ActiveProvider >= 0 && cfg.ActiveProvider < len(cfg.Providers) {
		cfg.Providers[cfg.ActiveProvider] = p
	}
	if err := cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(cfg)
	return map[string]interface{}{
		"provider":   p.Name,
		"models":     out,
		"model_caps": p.ModelCaps,
	}, nil
}
