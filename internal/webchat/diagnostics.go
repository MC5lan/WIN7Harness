//go:build windows

package webchat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/bootstrap"
	"win7harness/internal/core"
	"win7harness/internal/selftest"
)

type doctorForm struct {
	ProviderID string `json:"provider_id"`
	BaseURL    string `json:"base_url"`
	APIKey     string `json:"api_key"`
	ClearKey   bool   `json:"clear_key"`
	NoAuth     bool   `json:"no_auth"`
	Model      string `json:"model"`
	ModelsOnly bool   `json:"models_only"`
}

// diagnostics runs the same offline 77-case suite as selftest_run. It is
// synchronous because the suite takes a few seconds and the WebView page shows
// a disabled button while waiting.
func (b *Backend) diagnostics() (map[string]interface{}, error) {
	dir := filepath.Join(core.LocalDataDir(), "webui-diagnostics")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	rep := selftest.Run(selftest.Options{
		WorkDir: dir,
		Timeout: 60 * time.Second,
	})
	return map[string]interface{}{
		"ok":    rep.OK(),
		"pass":  rep.Count(selftest.StatusPass),
		"fail":  rep.Count(selftest.StatusFail),
		"skip":  rep.Count(selftest.StatusSkip),
		"total": rep.Total(),
		"text":  rep.Text(),
	}, nil
}

// probeEndpoint uses the current settings form values (even before Save) to
// test /models or run the full 3-step llm.Doctor endpoint probe.
func (b *Backend) probeEndpoint(f doctorForm) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	cfg := b.cfg.Clone()
	p := cfg.Provider()
	for _, cand := range cfg.Providers {
		if cand.ID == strings.TrimSpace(f.ProviderID) {
			p = cand
			break
		}
	}
	base := strings.TrimSpace(f.BaseURL)
	if base != "" {
		base = core.NormalizeBaseURL(base)
		if !strings.HasPrefix(base, "http") {
			base = "http://" + base
		}
		p.BaseURL = base
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		return nil, errors.New("请先填写 Base URL")
	}
	p.NoAuth = f.NoAuth
	if f.ClearKey {
		p.APIKey = ""
	} else if k := strings.TrimSpace(f.APIKey); k != "" {
		p.APIKey = k
	}
	model := core.NormalizeModelID(p.BaseURL, strings.TrimSpace(f.Model))
	if model == "" {
		model = p.Model
	}
	p.Model = model

	client, _, _ := bootstrap.NewClientFor(cfg, p, model)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	var models []string
	var caps map[string]core.ModelCapabilities
	if infos, merr := client.ListModelsWithMeta(ctx); merr == nil && len(infos) > 0 {
		caps = map[string]core.ModelCapabilities{}
		for _, info := range infos {
			models = append(models, info.ID)
			if info.ContextWindow > 0 || info.MaxOutput > 0 {
				caps[info.ID] = core.ModelCapabilities{
					ContextWindow: info.ContextWindow,
					MaxOutput:     info.MaxOutput,
					Source:        "端点 /models 元数据",
				}
			}
		}
		// 若正在操作当前已保存提供方，顺便缓存模型列表
		for i := range b.cfg.Providers {
			if b.cfg.Providers[i].ID == p.ID {
				b.cfg.Providers[i].Models = append([]string(nil), models...)
				if len(caps) > 0 {
					b.cfg.Providers[i].ModelCaps = caps
				}
				break
			}
		}
	} else if f.ModelsOnly && merr != nil {
		return nil, merr
	}

	if f.ModelsOnly {
		return map[string]interface{}{
			"ok":         true,
			"models":     models,
			"model_caps": caps,
		}, nil
	}

	rep := client.Doctor(ctx)
	return map[string]interface{}{
		"ok":         rep.OK(),
		"text":       rep.Text(),
		"models":     models,
		"model_caps": caps,
	}, nil
}
